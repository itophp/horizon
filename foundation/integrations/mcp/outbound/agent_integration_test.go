//go:build integration

package outbound

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"horizon/deployment/database"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

type lookupModel struct{ tool string }

func (m *lookupModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	if len(tools) != 1 {
		return nil, errors.New("expected one approved tool")
	}
	m.tool = tools[0].Name
	return m, nil
}

func (m *lookupModel) Generate(_ context.Context, messages []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	last := messages[len(messages)-1]
	if last.Role == schema.Tool {
		return schema.AssistantMessage(last.Content, nil), nil
	}
	return &schema.Message{Role: schema.Assistant, ToolCalls: []schema.ToolCall{{
		ID: "fixture-call", Type: "function", Function: schema.FunctionCall{Name: m.tool, Arguments: "{}"},
	}}}, nil
}

func (m *lookupModel) Stream(context.Context, []*schema.Message, ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, errors.New("fixture is non-streaming")
}

func outboundTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	admin, err := pgx.Connect(t.Context(), dsn)
	if dsn == "" || err != nil {
		t.Fatalf("TEST_DATABASE_URL must provide an isolated test database: %v", err)
	}
	key := pgx.Identifier{"mcp_outbound_" + strconv.FormatInt(time.Now().UnixNano(), 10)}
	if _, err := admin.Exec(t.Context(), "CREATE SCHEMA "+key.Sanitize()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(context.Background(), "DROP SCHEMA "+key.Sanitize()+" CASCADE"); err != nil {
			t.Error(err)
		}
		if err := admin.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	query := u.Query()
	query.Set("search_path", key[0]+",public")
	u.RawQuery = query.Encode()
	if _, err := database.Initialize(t.Context(), u.String(), database.Options{SkipAdministrator: true}); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(t.Context(), u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestEinoExecutesPublishedMCPToolAndRespectsRevocation(t *testing.T) {
	pool := outboundTestPool(t)
	ctx := t.Context()
	const workspace = "mcp-agent-test"
	account, err := identity.Bootstrap(ctx, pool, workspace, "fixture-admin", "FixtureOnly!2026Secure")
	if err != nil {
		t.Fatal(err)
	}

	var calls atomic.Int32
	server := mcp.NewServer(&mcp.Implementation{Name: "references", Version: "1"}, nil)
	server.AddTool(&mcp.Tool{Name: "lookup", InputSchema: json.RawMessage(`{"type":"object"}`)},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			calls.Add(1)
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "fixture-reference"}}}, nil
		})
	wire := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true})
	httpServer := httptest.NewServer(wire)
	defer httpServer.Close()

	iam := identity.New(pool, false)
	core := governance.New(pool, iam, governance.Options{})
	s := New(core)
	s.connect = func(ctx context.Context, _ string, transport, policy, _ string) (*remoteSession, error) {
		return connectHTTP(ctx, httpServer.URL, transport, policy, httpServer.Client())
	}
	session, err := s.connect(ctx, "", "streamable_http", "auto", "")
	if err != nil {
		t.Fatal(err)
	}
	live, err := listTools(ctx, session.client)
	session.Close()
	if err != nil || len(live) != 1 {
		t.Fatalf("fixture tools: %v, %v", live, err)
	}
	reviewed, err := json.Marshal(live)
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	err = pool.QueryRow(ctx, `INSERT INTO mcp_connections
 (tenant_id, name, scope, enabled, published_revision) VALUES ($1, 'Reference', 'organization', true, 1) RETURNING id`, workspace).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO mcp_connection_revisions
 (connection_id, revision, endpoint, transport, protocol_policy, protocol_version, session_mode, manifest, approved, released)
 VALUES ($1, 1, 'https://example.com/mcp', 'streamable_http', 'auto', $2, 'stateless', $3, $3, true)`,
		id, modernVersion, reviewed)
	if err != nil {
		t.Fatal(err)
	}
	q := dbgen.New(pool)
	if err := q.MCPOutboundGrant(ctx, dbgen.MCPOutboundGrantParams{TenantID: tenant(&identity.Principal{TenantID: workspace}), ConnectionID: id, AccountID: account.ID}); err != nil {
		t.Fatal(err)
	}
	catalog := registry.New(s.Entries())
	if err := catalog.Err(); err != nil {
		t.Fatal(err)
	}
	iam.BindAuthorizationCatalog(catalog)
	principal, err := iam.PrincipalForTask(ctx, workspace, account.ID)
	if err != nil {
		t.Fatal(err)
	}
	ctx = identity.WithPrincipal(ctx, principal)
	g := gateway.New(gateway.Options{Pool: pool, Registry: catalog, Identity: iam})
	task := gateway.TaskReference{RunID: 1, TenantID: workspace, AccountID: account.ID}
	tools, cleanup, err := AgentTools(ctx, g, task, "mcp-test")
	if err != nil || len(tools) != 1 {
		t.Fatalf("expected one authorized Eino tool: %v, %v", tools, err)
	}
	defer cleanup()
	info, err := tools[0].Info(ctx)
	if err != nil {
		t.Fatal(err)
	}
	run := func() string {
		t.Helper()
		agent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
			Name: "fixture", Model: &lookupModel{tool: info.Name},
			ToolsConfig: adk.ToolsConfig{ToolsNodeConfig: compose.ToolsNodeConfig{Tools: tools}},
		})
		if err != nil {
			t.Fatal(err)
		}
		stream := agent.Run(ctx, &adk.AgentInput{Messages: []adk.Message{schema.UserMessage("Query reference")}})
		var answer string
		for event, ok := stream.Next(); ok; event, ok = stream.Next() {
			if event.Err != nil {
				t.Fatal(event.Err)
			}
			if event.Output != nil && event.Output.MessageOutput != nil {
				output := event.Output.MessageOutput
				if output.Role == schema.Assistant && output.Message != nil {
					answer = output.Message.Content
				}
			}
		}
		return answer
	}
	if answer := run(); !strings.Contains(answer, "fixture-reference") || calls.Load() != 1 {
		t.Fatalf("expected an actual remote result, got %q after %d calls", answer, calls.Load())
	}
	for _, origin := range []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAPI, contracts.OriginAgent, contracts.OriginWorkflow} {
		result, err := g.Invoke(ctx, gateway.Request{Name: directoryName, Version: Version, Origin: origin, Input: contracts.Input{}})
		if err != nil || result.Status != contracts.StatusSucceeded {
			t.Fatalf("%s could not discover remote tools: %+v, %v", origin, result, err)
		}
		items := result.Data.(contracts.Input)["items"].([]descriptor)
		if len(items) != 1 || items[0].Digest != live[0].digest() {
			t.Fatalf("%s received an incomplete published tool: %+v", origin, items)
		}
		result, err = g.Invoke(ctx, gateway.Request{Name: invokeName, Version: Version, Origin: origin,
			Input: contracts.Input{"id": id, "revision": 1, "name": live[0].Name, "digest": items[0].Digest, "arguments": map[string]any{}},
		})
		if err != nil || result.Status != contracts.StatusSucceeded || result.Data.(contracts.Input)["text"] != "fixture-reference" {
			t.Fatalf("%s could not invoke a published remote tool: %+v, %v", origin, result, err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO mcp_connection_revisions
		(connection_id, revision, endpoint, transport, protocol_policy, protocol_version, session_mode, manifest, approved, released)
		VALUES ($1, 2, 'https://example.com/mcp', 'streamable_http', 'auto', $2, 'stateless', $3, $3, true)`, id, modernVersion, reviewed); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE mcp_connections SET published_revision = 2 WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	request := gateway.Request{Name: invokeName, Version: Version, Origin: contracts.OriginAPI,
		Input: contracts.Input{"id": id, "revision": 1, "name": live[0].Name, "digest": live[0].digest(), "arguments": map[string]any{}},
	}
	result, err := g.Invoke(ctx, request)
	if err != nil || result.Status != contracts.StatusFailed || result.ErrorCode != "not_found" || calls.Load() != 5 {
		t.Fatalf("an old revision was usable: %+v, %v", result, err)
	}
	if err := q.MCPOutboundRevoke(ctx, dbgen.MCPOutboundRevokeParams{TenantID: workspace, ConnectionID: id, AccountID: account.ID}); err != nil {
		t.Fatal(err)
	}
	if answer := run(); !strings.Contains(answer, `"ok":false`) || calls.Load() != 5 {
		t.Fatalf("an already loaded tool survived revocation: %q after %d calls", answer, calls.Load())
	}
	request.Input["revision"] = 2
	result, err = g.Invoke(ctx, request)
	if err != nil || result.Status != contracts.StatusFailed || result.ErrorCode != "not_found" || calls.Load() != 5 {
		t.Fatalf("a revoked connection was usable: %+v, %v", result, err)
	}
}
