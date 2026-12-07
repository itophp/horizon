package outbound

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"horizon/foundation/kernel/capability/contracts"
)

const (
	modernVersion = "2026-07-28"
	maxTools      = 64
	maxSchema     = 12 << 10
	maxResponse   = 4 << 20
)

var toolNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

type remoteTool struct {
	Name         string          `json:"name"`
	Description  string          `json:"description"`
	Schema       json.RawMessage `json:"schema"`
	ReadOnlyHint *bool           `json:"readOnlyHint"`
}

func (t remoteTool) reviewable() bool { return t.ReadOnlyHint == nil || *t.ReadOnlyHint }

func (t remoteTool) digest() string {
	return contracts.Digest(contracts.Input{"name": t.Name, "schema": t.Schema, "readOnlyHint": t.ReadOnlyHint})
}

type remoteSession struct {
	client  *mcp.ClientSession
	http    *http.Transport
	version string
	mode    string
}

func (s *remoteSession) Close() {
	_ = s.client.Close()
	if s.http != nil {
		s.http.CloseIdleConnections()
	}
}

func endpointURL(value string) (*url.URL, error) {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.ForceQuery {
		return nil, contracts.Invalid("mcpEndpoint", "endpoint", "")
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && !publicAddress(ip) {
		return nil, contracts.Invalid("mcpAddress", "endpoint", "")
	}
	return u, nil
}

var reservedAddresses = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2001::/32"), netip.MustParsePrefix("2002::/16"),
}

func publicAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && ip.Zone() == "" && !slices.ContainsFunc(reservedAddresses, func(p netip.Prefix) bool { return p.Contains(ip) })
}

func publicDial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(addresses) == 0 {
		return nil, errors.New("MCP endpoint resolution failed")
	}
	for _, addr := range addresses {
		if !publicAddress(addr) {
			return nil, errors.New("MCP endpoint resolved to a restricted address")
		}
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	for _, addr := range addresses {
		conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(addr.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		err = dialErr
	}
	return nil, err
}

type endpointTransport struct {
	base     http.RoundTripper
	endpoint *url.URL
	token    string
}

func (t endpointTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != t.endpoint.Scheme || !strings.EqualFold(req.URL.Host, t.endpoint.Host) || req.URL.User != nil {
		return nil, errors.New("MCP request left the configured origin")
	}
	copy := req.Clone(req.Context())
	if t.token != "" {
		copy.Header.Set("Authorization", "Bearer "+t.token)
	}
	resp, err := t.base.RoundTrip(copy)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		resp.Body.Close()
		return nil, contracts.Problem("forbidden")
	}
	if resp.ContentLength > maxResponse {
		resp.Body.Close()
		return nil, errors.New("MCP response exceeds the limit")
	}
	resp.Body = &boundedBody{ReadCloser: resp.Body, remaining: maxResponse}
	return resp, nil
}

type boundedBody struct {
	io.ReadCloser
	remaining int
}

func (b *boundedBody) Read(p []byte) (int, error) {
	if len(p) > b.remaining+1 {
		p = p[:b.remaining+1]
	}
	n, err := b.ReadCloser.Read(p)
	if n > b.remaining {
		return 0, errors.New("MCP response exceeds the limit")
	}
	b.remaining -= n
	return n, err
}

func connect(ctx context.Context, endpoint, transport, policy, token string) (*remoteSession, error) {
	u, err := endpointURL(endpoint)
	if err != nil {
		return nil, err
	}
	base := &http.Transport{DialContext: publicDial, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 8 * time.Second, IdleConnTimeout: 30 * time.Second, MaxResponseHeaderBytes: 32 << 10}
	httpClient := &http.Client{Transport: endpointTransport{base, u, token}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	session, err := connectHTTP(ctx, endpoint, transport, policy, httpClient)
	if err != nil {
		base.CloseIdleConnections()
		return nil, err
	}
	session.http = base
	return session, nil
}

func connectHTTP(ctx context.Context, endpoint, transport, policy string, httpClient *http.Client) (*remoteSession, error) {
	var wire mcp.Transport
	preferred := modernVersion
	switch transport {
	case "sse":
		wire = &mcp.SSEClientTransport{Endpoint: endpoint, HTTPClient: httpClient, MaxEventSize: maxResponse}
		preferred = "2024-11-05"
	case "streamable_http":
		wire = &mcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: httpClient, DisableStandaloneSSE: true, MaxRetries: -1, MaxEventSize: maxResponse}
		if policy == "legacy" {
			preferred = "2025-11-25"
		}
	default:
		return nil, contracts.Invalid("mcpProtocol", "", "")
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "horizon", Version: "1.0.0"}, &mcp.ClientOptions{Capabilities: &mcp.ClientCapabilities{}})
	session, err := client.Connect(ctx, wire, &mcp.ClientSessionOptions{ProtocolVersion: preferred})
	if err != nil {
		return nil, remoteError(err)
	}
	version := session.InitializeResult().ProtocolVersion
	mode := "stateless"
	if transport == "sse" || session.ID() != "" {
		mode = "stateful"
	}
	remote := &remoteSession{client: session, version: version, mode: mode}
	if policy == "modern" && version != modernVersion || policy == "legacy" && version >= modernVersion || transport == "sse" && version != "2024-11-05" {
		remote.Close()
		return nil, contracts.Problem("conflict")
	}
	return remote, nil
}

func remoteError(err error) error {
	var problem *contracts.Error
	if errors.As(err, &problem) {
		return problem
	}
	return contracts.Problem("unavailable")
}

func listTools(ctx context.Context, session *mcp.ClientSession) ([]remoteTool, error) {
	tools := make([]remoteTool, 0)
	names := map[string]bool{}
	cursors := map[string]bool{}
	cursor := ""
	for page := 0; page < 8; page++ {
		result, err := session.ListTools(ctx, &mcp.ListToolsParams{Cursor: cursor})
		if err != nil {
			return nil, remoteError(err)
		}
		for _, tool := range result.Tools {
			if len(tools) == maxTools || names[tool.Name] {
				return nil, contracts.Invalid("mcpCatalog", "", "")
			}
			names[tool.Name] = true
			raw, err := json.Marshal(tool.InputSchema)
			if err != nil || !toolNamePattern.MatchString(tool.Name) || len(raw) > maxSchema {
				continue
			}
			// Canonicalize the JSON representation before hashing the contract.
			var object map[string]any
			if json.Unmarshal(raw, &object) != nil || object["type"] != "object" {
				continue
			}
			raw, err = json.Marshal(object)
			if err != nil {
				continue
			}
			if _, err := resolveInput(raw); err != nil {
				continue
			}
			description := []rune(strings.ToValidUTF8(tool.Description, ""))
			if len(description) > 512 {
				description = description[:512]
			}
			var readOnly *bool
			if tool.Annotations != nil {
				readOnly = &tool.Annotations.ReadOnlyHint
			}
			tools = append(tools, remoteTool{Name: tool.Name, Description: string(description), Schema: raw, ReadOnlyHint: readOnly})
		}
		cursor = result.NextCursor
		if cursor == "" {
			slices.SortFunc(tools, func(a, b remoteTool) int { return strings.Compare(a.Name, b.Name) })
			return tools, nil
		}
		if cursors[cursor] {
			break
		}
		cursors[cursor] = true
	}
	return nil, contracts.Invalid("mcpPagination", "", "")
}

func resolveInput(raw json.RawMessage) (*jsonschema.Resolved, error) {
	var input jsonschema.Schema
	if err := json.Unmarshal(raw, &input); err != nil {
		return nil, err
	}
	return input.Resolve(nil)
}

func textResult(result *mcp.CallToolResult) (string, error) {
	if result == nil || result.IsError || result.RequestState != "" || len(result.InputRequests) != 0 {
		return "", contracts.Problem("unavailable")
	}
	var text strings.Builder
	for _, item := range result.Content {
		if part, ok := item.(*mcp.TextContent); ok {
			if text.Len()+len(part.Text)+1 > 10000 || !utf8.ValidString(part.Text) {
				return "", contracts.Invalid("mcpTextResult", "", "")
			}
			if text.Len() > 0 {
				text.WriteByte('\n')
			}
			fmt.Fprint(&text, part.Text)
		}
	}
	if text.Len() == 0 && result.StructuredContent != nil {
		data, err := json.Marshal(result.StructuredContent)
		if err != nil || len(data) > 10000 {
			return "", contracts.Invalid("mcpStructuredResult", "", "")
		}
		return string(data), nil
	}
	return text.String(), nil
}
