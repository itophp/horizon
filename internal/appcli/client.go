// Package appcli is the standalone Horizon application client. It consumes the
// live, authorized remote catalog and does not link deployment or server code.
package appcli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type bearer struct {
	endpoint, token string
}

func (b bearer) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.String() != b.endpoint {
		return nil, errors.New("refusing to forward credential to a different endpoint")
	}
	r := req.Clone(req.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	r.Header.Set("X-Horizon-App", "1")
	return http.DefaultTransport.RoundTrip(r)
}

type identity struct {
	TenantID  string `json:"tenantId" yaml:"tenantId"`
	AccountID int64  `json:"accountId" yaml:"accountId"`
	Binding   string `json:"identityBindingId" yaml:"identityBindingId,omitempty"`
}

type capability struct {
	Name        string          `json:"name"`
	Version     string          `json:"version"`
	Default     bool            `json:"default"`
	Tool        string          `json:"tool"`
	Application string          `json:"application"`
	Domain      string          `json:"domain"`
	Title       string          `json:"title"`
	Description string          `json:"description,omitempty"`
	ReadOnly    bool            `json:"readOnly"`
	Risk        string          `json:"risk"`
	Approval    string          `json:"approval"`
	KeyRequired bool            `json:"idempotencyRequired"`
	Input       json.RawMessage `json:"inputSchema,omitempty"`
	Output      json.RawMessage `json:"outputSchema,omitempty"`
	wire        string
}

func (d capability) ref() string { return d.Name + "@" + d.Version }

type remote struct {
	session *sdk.ClientSession
	catalog []capability
	who     identity
}

type receipt struct {
	ID        string          `json:"invocationId"`
	Status    string          `json:"status"`
	Data      json.RawMessage `json:"data"`
	ErrorCode string          `json:"errorCode"`
}

func connect(ctx context.Context, p profile, token string) (*remote, error) {
	client := sdk.NewClient(&sdk.Implementation{Name: "horizon-app", Version: "1.0.0"}, nil)
	hc := &http.Client{Transport: bearer{p.Endpoint, token}, Timeout: 35 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	session, err := client.Connect(ctx, &sdk.StreamableClientTransport{Endpoint: p.Endpoint, HTTPClient: hc, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if err != nil {
		return nil, transportError(ctx, err)
	}
	c := &remote{session: session}
	if err = c.discover(ctx); err != nil {
		session.Close()
		return nil, err
	}
	return c, nil
}

func transportError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// Never return untrusted response bodies or transport headers.
	for _, code := range []string{"401", "403", "429", "503"} {
		if strings.Contains(err.Error(), code) {
			return fmt.Errorf("remote MCP error %s (check endpoint, token, permissions or rate limit)", code)
		}
	}
	return errors.New("MCP connection or request failed; check endpoint, TLS and server support")
}

func (c *remote) discover(ctx context.Context) error {
	params := &sdk.ListToolsParams{}
	seen := map[string]bool{}
	for {
		page, err := c.session.ListTools(ctx, params)
		if err != nil {
			return transportError(ctx, err)
		}
		for _, tool := range page.Tools {
			var d capability
			meta, err := json.Marshal(tool.Meta["horizon"])
			if err != nil || json.Unmarshal(meta, &d) != nil || d.Name == "" || d.Version == "" || d.Tool == "" || tool.Name != "app."+d.Tool+"."+d.Version {
				return errors.New("server does not advertise the Horizon App v1 catalog; check service version and X-Horizon-App proxy header")
			}
			if seen[d.ref()] {
				return fmt.Errorf("duplicate remote capability %s", d.ref())
			}
			seen[d.ref()] = true
			d.Input, err = json.Marshal(tool.InputSchema)
			if err != nil {
				return err
			}
			d.wire, d.Description = tool.Name, tool.Description
			c.catalog = append(c.catalog, d)
		}
		if page.NextCursor == "" {
			break
		}
		if params.Cursor == page.NextCursor {
			return errors.New("invalid catalog cursor")
		}
		params.Cursor = page.NextCursor
	}
	d, err := c.resolve("mcp.context.get")
	if err != nil {
		return err
	}
	_, r, err := c.invoke(ctx, d, json.RawMessage("{}"), "")
	if err != nil {
		return err
	}
	if r.Status != "succeeded" || json.Unmarshal(r.Data, &c.who) != nil || c.who.TenantID == "" || c.who.AccountID <= 0 {
		return errors.New("invalid remote identity")
	}
	return nil
}

func (c *remote) resolve(ref string) (capability, error) {
	name, version, pinned := strings.Cut(ref, "@")
	var match *capability
	for i := range c.catalog {
		d := &c.catalog[i]
		if d.Name != name && d.Tool != name {
			continue
		}
		if pinned && d.Version != version || !pinned && !d.Default {
			continue
		}
		if match != nil {
			return capability{}, fmt.Errorf("ambiguous name %q; use the full capability name and version", ref)
		}
		match = d
	}
	if match == nil {
		return capability{}, fmt.Errorf("%q unavailable for this identity; list authorized versions and use name@version", ref)
	}
	return *match, nil
}

func (c *remote) invoke(ctx context.Context, d capability, in json.RawMessage, key string) (json.RawMessage, receipt, error) {
	var r receipt
	if d.KeyRequired && (strings.TrimSpace(key) == "" || len(key) > 128) {
		return nil, r, errors.New("supply a stable --key (1 to 128 bytes) for this operation")
	}
	params := &sdk.CallToolParams{Name: d.wire, Arguments: in}
	if key != "" {
		params.Meta = sdk.Meta{"idempotencyKey": key}
	}
	res, err := c.session.CallTool(ctx, params)
	if err != nil {
		e := transportError(ctx, err)
		if !d.ReadOnly {
			return nil, r, fmt.Errorf("%w; write outcome unknown, reconcile before retrying with the same --key", e)
		}
		return nil, r, e
	}
	// The server mirrors the structured receipt in JSON text. Preserve its bytes
	// so large integer IDs in the original response do not pass through float64.
	var raw json.RawMessage
	if len(res.Content) > 0 {
		if body, ok := res.Content[0].(*sdk.TextContent); ok && json.Valid([]byte(body.Text)) {
			raw = json.RawMessage(body.Text)
		}
	}
	if raw == nil && res.StructuredContent != nil {
		raw, err = json.Marshal(res.StructuredContent)
	}
	if err != nil || raw == nil || json.Unmarshal(raw, &r) != nil {
		if res.IsError && len(res.Content) > 0 {
			if body, ok := res.Content[0].(*sdk.TextContent); ok && safeCode.MatchString(body.Text) {
				problem, err := json.Marshal(map[string]string{"code": body.Text})
				if err != nil {
					return nil, r, err
				}
				return problem, r, errors.New(body.Text)
			}
		}
		return nil, r, errors.New("invalid remote receipt")
	}
	if res.IsError {
		return raw, r, errors.New("tool returned an error; check receipt before retrying")
	}
	if r.Status == "" || r.ID == "" {
		return nil, r, errors.New("incomplete remote receipt")
	}
	return raw, r, nil
}
