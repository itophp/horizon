package outbound

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	einoschema "github.com/eino-contrib/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

type descriptor struct {
	ID         int64      `json:"id"`
	Revision   int32      `json:"revision"`
	Connection string     `json:"connection"`
	Digest     string     `json:"digest"`
	Tool       remoteTool `json:"tool"`
}

type runKey struct{}

type runSessions struct {
	ctx      context.Context
	task     gateway.TaskReference
	mu       sync.Mutex
	sessions map[sessionKey]*remoteSession
}

type sessionKey struct {
	id         int64
	revision   int32
	credential int32
}

func (r *runSessions) close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, session := range r.sessions {
		session.Close()
	}
	clear(r.sessions)
}

func runActor(ctx context.Context) (*identity.Principal, *runSessions, error) {
	p, err := actor(ctx)
	if err != nil {
		return nil, nil, err
	}
	binding, ok := ctx.Value(runKey{}).(*runSessions)
	if !ok {
		return p, nil, nil
	}
	task, hasTask := gateway.CurrentTaskReference(ctx)
	if !hasTask || task.RunID <= 0 || task != binding.task ||
		task.TenantID != p.TenantID || task.AccountID != p.Account.ID || task.IdentityBindingID != p.IdentityBindingID {
		return nil, nil, contracts.Problem("forbidden")
	}
	return p, binding, nil
}

func (s *Service) directory(ctx context.Context, _ contracts.Input) (contracts.Output, error) {
	p, err := actor(ctx)
	if err != nil || !p.CanPermanent(directoryName) {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	rows, err := s.Q.MCPOutboundAvailable(ctx, dbgen.MCPOutboundAvailableParams{TenantID: tenant(p), AccountID: governance.Int(p.Account.ID)})
	if err != nil {
		return contracts.Output{}, err
	}
	items := make([]descriptor, 0)
	for _, row := range rows {
		var tools []remoteTool
		if err := json.Unmarshal(row.Approved, &tools); err != nil {
			return contracts.Output{}, err
		}
		for _, t := range tools {
			items = append(items, descriptor{ID: row.ID, Revision: row.Revision, Connection: row.Name, Digest: t.digest(), Tool: t})
			if len(items) == maxTools {
				return contracts.Output{Data: contracts.Input{"items": items}}, nil
			}
		}
	}
	return contracts.Output{Data: contracts.Input{"items": items}}, nil
}

func (s *Service) invoke(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, run, err := runActor(ctx)
	if err != nil || !p.CanPermanent(invokeName) {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	var input struct {
		ID           int64
		Revision     int32
		Name, Digest string
		Arguments    map[string]any
	}
	if err := contracts.Bind(in, &input); err != nil {
		return contracts.Output{}, err
	}
	if run == nil {
		// A caller outside a remote tool adapter owns a single-call session.
		run = &runSessions{ctx: ctx, sessions: map[sessionKey]*remoteSession{}}
		defer run.close()
	}
	// Serialize all tools in this run. A server may carry state between tools.
	run.mu.Lock()
	defer run.mu.Unlock()
	d, err := s.Q.MCPOutboundInvocation(ctx, dbgen.MCPOutboundInvocationParams{TenantID: tenant(p), ID: input.ID, Revision: input.Revision, AccountID: governance.Int(p.Account.ID)})
	if err != nil {
		return contracts.Output{}, databaseError(err)
	}
	var tools []remoteTool
	if err := json.Unmarshal(d.Approved, &tools); err != nil {
		return contracts.Output{}, err
	}
	index := slices.IndexFunc(tools, func(t remoteTool) bool { return t.Name == input.Name && t.reviewable() && t.digest() == input.Digest })
	if index == -1 {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	validator, err := resolveInput(tools[index].Schema)
	if err != nil || validator.Validate(input.Arguments) != nil {
		return contracts.Output{}, contracts.Invalid("remoteToolSchema", "arguments", "")
	}
	key := sessionKey{input.ID, input.Revision, d.CredentialVersion}
	session := run.sessions[key]
	if session == nil {
		token, err := s.token(p.TenantID, input.ID, d.CredentialVersion, d.Credential, d.CredentialOrigin, d.Endpoint)
		if err != nil {
			return contracts.Output{}, err
		}
		link, cancel := context.WithCancel(run.ctx)
		timer := time.AfterFunc(12*time.Second, cancel)
		session, err = s.connect(link, d.Endpoint, d.Transport, d.ProtocolPolicy, token)
		timer.Stop()
		if err != nil {
			cancel()
			return contracts.Output{}, err
		}
		if session.version != d.ProtocolVersion || session.mode != d.SessionMode {
			cancel()
			session.Close()
			return contracts.Output{}, contracts.Problem("conflict")
		}
		run.sessions[key] = session
	}
	callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	live, err := listTools(callCtx, session.client)
	if err != nil {
		delete(run.sessions, key)
		session.Close()
		return contracts.Output{}, err
	}
	if !slices.ContainsFunc(live, func(t remoteTool) bool { return t.Name == input.Name && t.digest() == input.Digest }) {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	result, err := session.client.CallTool(callCtx, &mcp.CallToolParams{Name: input.Name, Arguments: input.Arguments})
	if err != nil {
		delete(run.sessions, key)
		session.Close()
		return contracts.Output{}, remoteError(err)
	}
	text, err := textResult(result)
	return contracts.Output{Data: contracts.Input{"text": text}}, err
}

type agentTool struct {
	descriptor
	gateway *gateway.Gateway
	run     *runSessions
	traceID string
}

// DiscoveryRef identifies the exact published tool across searches and resumes.
func (t *agentTool) DiscoveryRef() string {
	return contracts.Digest(contracts.Input{"connection": t.ID, "revision": t.Revision, "name": t.Tool.Name, "digest": t.Digest})
}

func (t *agentTool) Info(context.Context) (*schema.ToolInfo, error) {
	var input einoschema.Schema
	if err := json.Unmarshal(t.Tool.Schema, &input); err != nil {
		return nil, err
	}
	name := strings.NewReplacer(".", "_", "-", "_").Replace(t.Tool.Name)
	if len(name) > 28 {
		name = name[:28]
	}
	digest := contracts.Digest(contracts.Input{"name": t.Tool.Name})
	name = fmt.Sprintf("remote_%d_%s_%s", t.ID, name, digest[:12])
	return &schema.ToolInfo{Name: name, Desc: fmt.Sprintf("External MCP (%s): %s", t.Connection, t.Tool.Description),
		ParamsOneOf: schema.NewParamsOneOfByJSONSchema(&input)}, nil
}

func (t *agentTool) InvokableRun(ctx context.Context, raw string, _ ...tool.Option) (string, error) {
	var args map[string]any
	if len(raw) > 16<<10 {
		return `{"ok":false,"errorCode":"invalid","issue":{"reason":"maxBytes","field":"arguments","constraint":"16384"}}`, nil
	}
	if json.Unmarshal([]byte(raw), &args) != nil || args == nil {
		return `{"ok":false,"errorCode":"invalid","issue":{"reason":"type","field":"arguments","constraint":"object"}}`, nil
	}
	ctx = gateway.WithTaskReference(context.WithValue(ctx, runKey{}, t.run), t.run.task)
	result, err := t.gateway.Invoke(ctx, gateway.Request{
		Name: invokeName, Version: Version, Origin: contracts.OriginAgent, CorrelationID: t.traceID,
		CausationID: fmt.Sprintf("run:%d", t.run.task.RunID),
		Input:       contracts.Input{"id": t.ID, "revision": t.Revision, "name": t.Tool.Name, "digest": t.Digest, "arguments": args},
	})
	code := "unavailable"
	var issue *contracts.ValidationIssue
	if result != nil {
		if result.Status == contracts.StatusSucceeded {
			data, marshalErr := json.Marshal(contracts.Input{"ok": true, "data": result.Data})
			return string(data), marshalErr
		}
		code = result.ErrorCode
		issue = result.Issue
	}
	if err != nil {
		code = governance.Code(err)
		issue = governance.PublicIssue(err)
	}
	failure := contracts.Input{"ok": false, "errorCode": code}
	if issue != nil {
		failure["issue"] = issue
	}
	data, marshalErr := json.Marshal(failure)
	return string(data), marshalErr
}

// AgentTools discovers a bounded catalog through the Gateway. Its cleanup is
// owned by the Agent run, including cancellation and provider errors.
func AgentTools(ctx context.Context, g *gateway.Gateway, task gateway.TaskReference, traceID string) ([]tool.BaseTool, func(), error) {
	p, err := actor(ctx)
	if err != nil || !p.CanPermanent(directoryName) || !p.CanPermanent(invokeName) {
		return nil, func() {}, nil
	}
	runCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	run := &runSessions{ctx: runCtx, task: task, sessions: map[sessionKey]*remoteSession{}}
	cleanup := func() { cancel(); run.close() }
	ctx = gateway.WithTaskReference(context.WithValue(ctx, runKey{}, run), task)
	result, err := g.Invoke(ctx, gateway.Request{Name: directoryName, Version: Version, Origin: contracts.OriginAgent,
		// Discovery is linked to the run without appearing as a model-selected invocation.
		CorrelationID: traceID + ":mcp-catalog", CausationID: fmt.Sprintf("run:%d", task.RunID)})
	if err != nil || result == nil || result.Status != contracts.StatusSucceeded {
		cleanup()
		return nil, func() {}, contracts.Problem("unavailable")
	}
	var catalog struct{ Items []descriptor }
	path, err := json.Marshal(result.Data)
	if err == nil {
		err = json.Unmarshal(path, &catalog)
	}
	if err != nil {
		cleanup()
		return nil, func() {}, err
	}
	tools := make([]tool.BaseTool, 0, len(catalog.Items))
	for _, entry := range catalog.Items {
		tools = append(tools, &agentTool{descriptor: entry, gateway: g, run: run, traceID: traceID})
	}
	return tools, cleanup, nil
}
