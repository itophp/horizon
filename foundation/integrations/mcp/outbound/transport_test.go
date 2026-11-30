package outbound

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestProtocolCompatibility(t *testing.T) {
	for _, tc := range []struct {
		name, transport, version, mode string
		stateless                      bool
	}{
		{"modern", "streamable_http", modernVersion, "stateless", true},
		{"legacy stateless", "streamable_http", "2025-11-25", "stateless", true},
		{"legacy stateful", "streamable_http", "2025-11-25", "stateful", false},
		{"legacy SSE", "sse", "2024-11-05", "stateful", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "1"},
				&mcp.ServerOptions{SupportedProtocolVersions: []string{tc.version}})
			server.AddTool(&mcp.Tool{Name: "read_reference", InputSchema: json.RawMessage(`{"type":"object"}`)},
				func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
					return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "fixture result"}}}, nil
				})
			get := func(*http.Request) *mcp.Server { return server }
			var handler http.Handler = mcp.NewStreamableHTTPHandler(get, &mcp.StreamableHTTPOptions{Stateless: tc.stateless})
			if tc.transport == "sse" {
				handler = mcp.NewSSEHandler(get, nil)
			}
			httpServer := httptest.NewServer(handler)
			defer httpServer.Close()
			session, err := connectHTTP(t.Context(), httpServer.URL, tc.transport, "auto", httpServer.Client())
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			if session.version != tc.version || session.mode != tc.mode {
				t.Fatalf("got %s/%s, want %s/%s", session.version, session.mode, tc.version, tc.mode)
			}
			catalog, err := listTools(t.Context(), session.client)
			if err != nil || len(catalog) != 1 || catalog[0].Name != "read_reference" {
				t.Fatalf("unexpected catalog: %v, %v", catalog, err)
			}
			result, err := session.client.CallTool(t.Context(), &mcp.CallToolParams{Name: "read_reference"})
			if err != nil {
				t.Fatal(err)
			}
			if text, err := textResult(result); text != "fixture result" || err != nil {
				t.Fatalf("unexpected tool result %q: %v", text, err)
			}
		})
	}
}

func TestPublicEndpointPolicy(t *testing.T) {
	for _, addr := range []string{"127.0.0.1", "10.0.0.1", "169.254.169.254", "100.64.1.2", "::1", "::ffff:127.0.0.1", "64:ff9b::a00:1"} {
		if publicAddress(netip.MustParseAddr(addr)) {
			t.Errorf("restricted address %s was accepted", addr)
		}
	}
	for _, url := range []string{"http://example.com/mcp", "https://user:secret@example.com", "https://127.0.0.1/mcp", "https://example.com/mcp?token=test"} {
		if _, err := endpointURL(url); err == nil {
			t.Errorf("invalid endpoint %s was accepted", url)
		}
	}
	if _, err := endpointURL("https://example.com/mcp"); err != nil {
		t.Fatal(err)
	}
}

func TestReviewRequiresExplicitApproval(t *testing.T) {
	manifest := []byte(`[
		{"name":"legacy","schema":{"type":"object"}},
		{"name":"lookup","schema":{"type":"object"},"readOnlyHint":true},
		{"name":"write","schema":{"type":"object"},"readOnlyHint":false}
	]`)
	approved, err := selectTools(manifest, []toolApproval{{Name: "legacy", Approved: true}, {Name: "lookup"}})
	if err != nil || len(approved) != 1 || approved[0].Name != "legacy" {
		t.Fatalf("unexpected selection: %v, %v", approved, err)
	}
	if _, err := selectTools(manifest, []toolApproval{{Name: "write", Approved: true}}); err == nil {
		t.Fatal("published a tool declaring write behavior")
	}
}
