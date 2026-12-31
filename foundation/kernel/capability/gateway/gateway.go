// Package gateway is the single runtime entry point for business capabilities.
// Every origin — React button, agent tool, workflow node, external API, event or
// approval resumption — passes through the same identity, permission, schema,
// policy, idempotency, execution, outbox and audit pipeline.
package gateway

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"horizon/foundation/kernel/approval"
	"horizon/foundation/kernel/audit"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/eventhub"
	"horizon/foundation/kernel/executionplan"
	canonical "horizon/foundation/kernel/memory"
	"horizon/foundation/kernel/policy"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// ApprovalTTL keeps a reviewed payload executable for a short window only.
	ApprovalTTL = 10 * time.Minute
	// MaxDepth is the hard ceiling for event → agent → capability chains.
	MaxDepth = 8
)

const anonymousKeyPrefix = "anonymous:"

var anonymousKeyPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// Request is one invocation request. Security fields are not part of it: the
// principal comes from the trusted context, the origin from the adapter.
type Request struct {
	decision            *approvalDecision
	executionBinding    contracts.ExecutionBinding
	authorizationOrigin contracts.Origin
	authorization       *identity.AuthorizationDecision
	secureSession       string
	Runtime             *contracts.RuntimeReference
	Name                string
	Version             string
	Input               contracts.Input
	IdempotencyKey      string
	Origin              contracts.Origin
	CorrelationID       string
	CausationID         string
	TriggerDepth        int
}

// Options wires the gateway.
type Options struct {
	// DevelopmentCompatible recognizes an active, compiled local definition.
	DevelopmentCompatible func(string, dbgen.RuntimeInstallationRow, dbgen.RuntimeDefinitionHeadRow) bool

	RuntimeCheck   func(context.Context, *contracts.RuntimeReference, contracts.Definition, *dbgen.Queries) error
	Registry       *registry.Registry
	Identity       *identity.Service
	Pool           *pgxpool.Pool
	Approvals      *approval.Store
	ApprovalCipher ApprovalCipher
	Audit          *audit.Store
	Events         *eventhub.Store
	Now            func() time.Time
	Observations   ObservationSink
}

type ObservationSink interface{ Submit(canonical.Envelope) }

// Gateway executes capabilities.
type Gateway struct {
	developmentCompatible func(string, dbgen.RuntimeInstallationRow, dbgen.RuntimeDefinitionHeadRow) bool

	workflowPlans  WorkflowPlanRuntime
	runtimeCheck   func(context.Context, *contracts.RuntimeReference, contracts.Definition, *dbgen.Queries) error
	registry       *registry.Registry
	identity       *identity.Service
	pool           *pgxpool.Pool
	approvals      *approval.Store
	approvalCipher ApprovalCipher
	audit          *audit.Store
	events         *eventhub.Store
	now            func() time.Time
	observations   ObservationSink
}

// New builds a gateway.
func New(options Options) *Gateway {
	now := options.Now
	if now == nil {
		now = time.Now
	}
	return &Gateway{
		developmentCompatible: options.DevelopmentCompatible,
		registry:              options.Registry, runtimeCheck: options.RuntimeCheck, identity: options.Identity, pool: options.Pool,
		approvals: options.Approvals, approvalCipher: options.ApprovalCipher,
		audit: options.Audit, events: options.Events, now: now, observations: options.Observations,
	}
}

// Invoke runs the full pipeline and always returns a result for business
// outcomes. Request level denials (unauthenticated, forbidden, invalid, not
// found, conflict) are returned as coded errors so the transport can map them.
func (g *Gateway) Invoke(ctx context.Context, request Request) (*contracts.Result, error) {
	return g.invoke(ctx, request, nil)
}

// InvokeAnonymous uses the deployment workspace and the visitor's own grantless context.
func (g *Gateway) InvokeAnonymous(ctx context.Context, name, version string, input contracts.Input, key, correlationID string) (*contracts.Result, error) {
	return g.Invoke(identity.WithAnonymousPrincipal(ctx), Request{
		Name: name, Version: version, Input: input, IdempotencyKey: key,
		Origin: contracts.OriginAnonymous, CorrelationID: correlationID,
	})
}

func (g *Gateway) invoke(ctx context.Context, request Request, selection *contracts.ExecutionBinding) (*contracts.Result, error) {
	if request.Origin == contracts.OriginAgent {
		ctx = WithModelContext(ctx)
	}
	parent, hasParent := CurrentInvocation(ctx)
	if err := inheritRequest(ctx, &request); err != nil {
		return nil, err
	}
	p, err := identity.Current(ctx)
	if err != nil {
		return nil, contracts.Problem("unauthenticated")
	}
	if p.IsAnonymous() != (request.Origin == contracts.OriginAnonymous) {
		return nil, contracts.Problem("forbidden")
	}
	if p.IsAnonymous() && request.Version == "" {
		return nil, contracts.Invalid("required", "version", "")
	}
	if g.identity != nil && p.Account.ID > 0 {
		var refreshed *identity.Principal
		if p.MachineCredentialID() != "" {
			refreshed, err = g.identity.RefreshMachine(ctx, p, false)
			if err != nil {
				return nil, err
			}
		} else if p.TokenHash != "" {
			sessionGrant := (request.Origin == contracts.OriginHumanUI || request.Origin == contracts.OriginAgent) && !remoteCredential(ctx)
			refreshed, err = g.identity.PrincipalForSessionInvocation(ctx, p, sessionGrant)
			if err != nil {
				return nil, err
			}
		} else {
			refreshed, err = g.identity.RefreshTaskPrincipal(ctx, p)
			if err != nil {
				return nil, contracts.Problem("forbidden")
			}
		}
		p = refreshed
		ctx = identity.WithPrincipal(ctx, p)
	}
	if err = g.validateRequest(&request); err != nil {
		return nil, err
	}
	entry, ok := g.registry.Resolve(request.Name, request.Version)
	if !ok {
		return nil, contracts.Problem("not_found")
	}
	if entry.Definition.TransientResult && entry.Definition.ReadOnly {
		request.IdempotencyKey = ""
	}
	definition := entry.Definition
	if _, owned := definition.WorkflowExecutorRef(); owned && (g.identity == nil || p.Account.ID < 1 || p.MachineCredentialID() != "" || p.AgentDelegationID() != "") {
		return nil, contracts.Problem("forbidden")
	}
	if p.IsAnonymous() {
		if !definition.AllowsAnonymous() {
			return nil, contracts.Problem("not_found")
		}
		if definition.ReadOnly {
			request.IdempotencyKey = ""
		} else {
			if !anonymousKeyPattern.MatchString(request.IdempotencyKey) {
				return nil, contracts.Invalid("format", "idempotencyKey", "UUID v4")
			}
			request.IdempotencyKey = anonymousKeyPrefix + contracts.Digest(contracts.Input{"version": definition.Version, "key": request.IdempotencyKey})
		}
		direct := contracts.DefaultExecutionBinding(definition)
		selection = &direct
	} else if strings.HasPrefix(request.IdempotencyKey, anonymousKeyPrefix) {
		return nil, contracts.Invalid("reservedPrefix", "idempotencyKey", "")
	}
	if request.Origin == contracts.OriginAutomation {
		if p.MachineCredentialID() == "" || !serviceAutomationTarget(entry) {
			g.observeDenied(ctx, p, request, definition.Name, "service_automation_scope")
			return nil, contracts.Problem("forbidden")
		}
		direct := contracts.DefaultExecutionBinding(definition)
		selection = &direct
	}
	if !hasParent && remoteCredential(ctx) && request.CausationID == "" {
		request.CausationID = remoteCredentialCause
	}
	if (p.IsDedicatedWorker() || slices.Contains(definition.Tags, "durable-system")) &&
		(request.Origin != contracts.OriginEvent || !p.AllowsSystemCapability(definition.Key())) {
		return nil, contracts.Problem("forbidden")
	}
	task, insideWorkflow := CurrentTaskReference(ctx)
	if credential := p.MachineCredentialID(); credential != "" {
		if g.identity == nil || hasParent || request.Version == "" || request.Runtime != nil ||
			!p.MachineAllows(definition, request.Input, request.Origin) || !MachineDirectEntry(entry) {
			g.observeDenied(ctx, p, request, definition.Name, "machine_scope")
			return nil, contracts.Problem("forbidden")
		}
		prefix := "machine:"
		if insideWorkflow || request.Origin == contracts.OriginWorkflow {
			if !insideWorkflow || (request.Origin != contracts.OriginWorkflow && request.Origin != contracts.OriginAgent) ||
				!g.activeMachineRun(ctx, dbgen.New(g.pool), p, task, request.CausationID) {
				return nil, contracts.Problem("forbidden")
			}
			prefix = "orch:" + strconv.FormatInt(task.RunID, 10) + ":machine:"
		} else if request.Origin == contracts.OriginAgent && p.AgentDelegationID() == "" {
			return nil, contracts.Problem("forbidden")
		}
		if request.IdempotencyKey != "" {
			request.IdempotencyKey = prefix + contracts.Digest(contracts.Input{"credential": credential, "delegation": p.AgentDelegationID(), "key": request.IdempotencyKey})
		}
	}
	if slices.Contains(definition.Tags, "system-only") && (p.Account.ID != 0 || request.Origin != contracts.OriginEvent) {
		return nil, contracts.Problem("forbidden")
	}
	if !definition.AllowsOrigin(request.Origin) {
		return nil, contracts.Problem("forbidden")
	}
	if slices.Contains(definition.Tags, contracts.TagRemoteMCPRequired) && !remoteMCP(ctx) {
		return nil, contracts.Problem("forbidden")
	}
	if err = checkInputAccess(p, definition, request.Input); err != nil {
		return nil, err
	}
	for _, tag := range definition.Tags {
		if strings.HasPrefix(tag, "parent:") && (!hasParent || request.Origin != contracts.OriginCapability || parent.Capability+"@"+parent.Version != strings.TrimPrefix(tag, "parent:")) {
			g.observeDenied(ctx, p, request, definition.Name, "origin")
			return nil, contracts.Problem("forbidden")
		}
	}
	caller := invocationCaller(p, definition)
	if !p.MayInvoke(definition) || !caller.Allowed(definition.Authority()) {
		g.observeDenied(ctx, p, request, definition.Name, "permission")
		return nil, contracts.Problem("forbidden")
	}
	inputSchema := definition.Input
	if modelContext(ctx) && (inputSchema.NeedsConfidentialInput(request.Input) || definition.Output.HasConfidentialFields()) {
		request.secureSession = secureInputSession(ctx, p, request, definition)
		if request.secureSession == "" {
			return nil, contracts.Problem("secure_exchange_required")
		}
		inputSchema = inputSchema.ModelInput()
	}
	if err = inputSchema.Validate(request.Input); err != nil {
		return nil, err
	}
	if err = g.checkEntry(ctx, dbgen.New(g.pool), p, entry, request, false); err != nil {
		return nil, err
	}
	if request.secureSession != "" && entry.Handler.NeedsProof != nil {
		needed, e := entry.Handler.NeedsProof(ctx, definition.Name, request.Input)
		if e != nil {
			return nil, e
		}
		if !needed {
			request.Input = maps.Clone(request.Input)
			request.Input["proof"] = ""
			request.secureSession = ""
			if err = definition.Input.Validate(request.Input); err != nil {
				return nil, err
			}
		}
	}
	if definition.Idempotency.Required && strings.TrimSpace(request.IdempotencyKey) == "" {
		return nil, contracts.Invalid("required", "idempotencyKey", "")
	}
	if request.Runtime != nil {
		if g.runtimeCheck == nil {
			return nil, contracts.Problem("unavailable")
		}
		if err = g.runtimeCheck(ctx, request.Runtime, definition, dbgen.New(g.pool)); err != nil {
			return nil, err
		}
	}
	digest := contracts.Digest(request.Input)
	if request.IdempotencyKey != "" {
		if replay, found, e := g.replayWait(ctx, p, definition, request.IdempotencyKey, digest); e != nil {
			return nil, e
		} else if found {
			return replay, nil
		}
	}
	decision := policy.Admit(definition, caller, request.Origin)
	if !decision.Allowed {
		g.observeDenied(ctx, p, request, definition.Name, "policy")
		return nil, contracts.Problem(decision.Code)
	}
	if slices.Contains(definition.Tags, contracts.TagSessionRequired) && !interactiveSession(ctx, p) {
		g.observeDenied(ctx, p, request, definition.Name, "session")
		return nil, contracts.Problem("forbidden")
	}
	if definition.TransientResult && !definition.ReadOnly && decision.Approval != contracts.ApprovalAuto {
		return nil, contracts.Problem("forbidden")
	}
	// A secure exchange reuses the durable card transport, never the
	// business approval decision. It cannot displace a separate reviewer.
	cardKind := decision.Approval
	if request.secureSession != "" {
		if decision.Approval != contracts.ApprovalAuto || slices.Contains(definition.Tags, contracts.TagSeparatePrincipalApproval) {
			return nil, contracts.Problem("secure_exchange_required")
		}
		cardKind = contracts.ApprovalConfirm
	}
	if cardKind != contracts.ApprovalAuto {
		if existing, err := g.pendingApproval(ctx, p, definition, request, digest); err != nil || existing != nil {
			return existing, err
		}
	}
	if selection != nil {
		request.executionBinding = *selection
	} else {
		request.executionBinding, err = executionplan.Resolve(ctx, dbgen.New(g.pool), p.TenantID, definition)
	}
	if err != nil {
		return nil, err
	}
	if request.secureSession != "" && request.executionBinding.Plan.Mode != "direct" {
		return nil, contracts.Problem("secure_exchange_required")
	}
	if len(definition.RowFilterAttributes) > 0 && request.executionBinding.Plan.Mode != "direct" {
		return nil, contracts.Problem("forbidden")
	}
	if err := checkOwnedWorkflowStepBinding(ctx, request.executionBinding); err != nil {
		return nil, err
	}
	if p.MachineCredentialID() != "" && request.executionBinding.Plan.Mode != "direct" &&
		(request.executionBinding.Plan.Mode != "workflow" || insideWorkflow) {
		return nil, contracts.Problem("forbidden")
	}
	traceID := strings.TrimSpace(request.CorrelationID)
	if traceID == "" {
		traceID = identifier("trace_")
	}
	invocationID := identifier("inv_")
	var redacted json.RawMessage = []byte(`{}`)
	if !p.IsAnonymous() {
		redacted, err = json.Marshal(definition.Redact(request.Input))
	}
	if err != nil {
		return nil, contracts.Problem("internal")
	}
	if cardKind != contracts.ApprovalAuto {
		result, e := g.requestApproval(ctx, p, entry, request, invocationID, traceID, digest, redacted, cardKind)
		if e != nil {
			// Booking failed, so its transaction rolled back: there is no
			// invocation and no card to inspect afterwards. Without this line the
			// caller only sees a bare internal code and the evidence is gone.
			slog.Error("capability approval booking failed", "capability", definition.Name,
				"origin", string(request.Origin), "tenant", p.TenantID, "error", e)
		}
		return result, e
	}
	return g.run(ctx, p, entry, request, invocationID, traceID, digest, redacted)
}

func (g *Gateway) validateRequest(request *Request) error {
	if request.Name == "" {
		return contracts.Invalid("required", "name", "")
	}
	if request.TriggerDepth < 0 {
		return contracts.Invalid("minimum", "triggerDepth", "0")
	}
	if request.TriggerDepth > MaxDepth {
		return contracts.Invalid("maximum", "triggerDepth", strconv.Itoa(MaxDepth))
	}
	if request.Input == nil {
		request.Input = contracts.Input{}
	}
	if request.Origin == "" {
		return contracts.Invalid("required", "origin", "")
	}
	switch request.Origin {
	case contracts.OriginCapability, contracts.OriginHumanUI, contracts.OriginAgent, contracts.OriginWorkflow, contracts.OriginAPI, contracts.OriginEvent, contracts.OriginApproval, contracts.OriginAutomation, contracts.OriginAnonymous:
	default:
		return contracts.Invalid("enum", "origin", "capability, human-ui, agent, workflow, api, event, approval, automation, anonymous")
	}
	if request.CorrelationID != "" && (len(request.CorrelationID) > 120 || strings.ContainsAny(request.CorrelationID, "\r\n")) {
		return contracts.Invalid("requestIdentifier", "correlationId", "120")
	}
	if request.CausationID != "" && (len(request.CausationID) > 120 || strings.ContainsAny(request.CausationID, "\r\n")) {
		return contracts.Invalid("requestIdentifier", "causationId", "120")
	}
	return nil
}

// replay returns a stored idempotent outcome.
func (g *Gateway) replay(ctx context.Context, p *identity.Principal, definition contracts.Definition, key string, digest string) (*contracts.Result, bool, error) {
	q := dbgen.New(g.pool)
	lookup := dbgen.CapFindIdempotentParams{TenantID: p.TenantID, Capability: definition.Name, IdempotencyKey: key}
	row, err := q.CapFindIdempotent(ctx, lookup)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if row.AccountID != p.Account.ID || row.IdentityBindingID != p.IdentityBindingID ||
		row.MachineCredentialID != p.MachineCredentialID() || row.AgentDelegationID != p.AgentDelegationID() || row.InputDigest != digest || row.CapabilityVersion != definition.Version {
		return nil, false, contracts.Problem("conflict")
	}
	if row.MembershipRevokedSinceInvocation {
		return nil, true, contracts.Problem("forbidden")
	}
	if contracts.Status(row.Status) == contracts.StatusAwaitingApproval {
		if err := g.approvals.Expire(ctx, p.TenantID); err != nil {
			return nil, true, err
		}
		row, err = q.CapFindIdempotent(ctx, lookup)
		if err != nil {
			return nil, true, err
		}
	}
	result := &contracts.Result{
		InvocationID: row.InvocationID, TraceID: row.TraceID, ApprovalID: row.ApprovalID,
		Status: contracts.Status(row.Status), Replayed: true,
	}
	switch contracts.Status(row.Status) {
	case contracts.StatusSucceeded:
		stored := storedResult{}
		if len(row.Result) > 0 {
			if err := json.Unmarshal(row.Result, &stored); err != nil {
				return nil, true, err
			}
		}
		if !definition.TransientResult && !p.IsAnonymous() {
			result.Data, err = projectOutput(p, definition, stored.Data)
			if err != nil {
				return nil, false, err
			}
		}
		result.EventIDs = stored.EventIDs
	case contracts.StatusFailed, contracts.StatusCancelled:
		result.ErrorCode = row.ErrorCode
		if len(row.Result) > 0 {
			var stored storedResult
			if err := json.Unmarshal(row.Result, &stored); err != nil {
				return nil, true, err
			}
			result.Issue = stored.Issue
		}
	case contracts.StatusAwaitingApproval:
		result.ApprovalID = row.ApprovalID
	case contracts.StatusExecuting, contracts.StatusRequested:
		run, e := dbgen.New(g.pool).ExecutionRunForInvocation(ctx, dbgen.ExecutionRunForInvocationParams{TenantID: p.TenantID, AccountID: p.Account.ID, InvocationID: row.InvocationID})
		if e != nil {
			return nil, true, e
		}
		if run.Valid {
			return result, true, nil
		}
		return nil, true, contracts.Problem("conflict")
	}
	return result, true, nil
}

// replayWait tolerates a concurrent in-flight winner: the unique index makes one
// caller the owner, the other waits briefly and returns the stored outcome.
func (g *Gateway) replayWait(ctx context.Context, p *identity.Principal, definition contracts.Definition, key string, digest string) (*contracts.Result, bool, error) {
	deadline := g.now().Add(time.Second)
	for {
		result, found, err := g.replay(ctx, p, definition, key, digest)
		if err == nil || !isConflict(err) {
			return result, found, err
		}
		if g.now().After(deadline) {
			return nil, false, err
		}
		select {
		case <-ctx.Done():
			return nil, false, ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func isConflict(err error) bool {
	var coded *contracts.Error
	return errors.As(err, &coded) && coded.Code == "conflict"
}

func (g *Gateway) pendingApproval(ctx context.Context, p *identity.Principal, d contracts.Definition, r Request, digest string) (*contracts.Result, error) {
	row, err := dbgen.New(g.pool).CapPendingApprovalFor(ctx, dbgen.CapPendingApprovalForParams{
		TenantID: p.TenantID, Capability: d.Name, CapabilityVersion: d.Version,
		AccountID: p.Account.ID, ArgumentsDigest: digest, ActionKey: approvalActionKey(r),
		IdentityBindingID: p.IdentityBindingID, MachineCredentialID: p.MachineCredentialID(), AgentDelegationID: p.AgentDelegationID(),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &contracts.Result{InvocationID: row.InvocationID, Status: contracts.StatusAwaitingApproval, ApprovalID: row.ID, TraceID: row.TraceID, EventIDs: []string{}}, nil
}

// requestApproval books the invocation and the confirmation card in one
// transaction, so a pending call never exists without its approval.
func (g *Gateway) requestApproval(ctx context.Context, p *identity.Principal, entry registry.Entry, request Request, invocationID, traceID, digest string, redacted json.RawMessage, kind contracts.Approval) (*contracts.Result, error) {
	arguments, err := g.approvalArguments(p.TenantID, invocationID, entry.Definition, request.Input, request.secureSession)
	if err != nil {
		return nil, err
	}
	tx, err := g.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	q := dbgen.New(tx)
	if p.MachineCredentialID() != "" {
		p, err = g.identity.WithReadQueries(q).RefreshMachine(ctx, p, true)
		if err != nil {
			return nil, err
		}
		if err = checkInputAccess(p, entry.Definition, request.Input); err != nil {
			return nil, err
		}
	}
	if err = g.checkEntry(ctx, q, p, entry, request, true); err != nil {
		return nil, err
	}
	if err = q.CapExpireApprovals(ctx, p.TenantID); err != nil {
		return nil, err
	}
	if replay, err := g.bookInvocation(ctx, tx, p, entry.Definition, request, invocationID, traceID, digest, redacted, contracts.StatusAwaitingApproval); err != nil || replay != nil {
		return replay, err
	}
	refs, sourceErr := entrySources(entry, request.Input)
	if sourceErr != nil {
		return nil, sourceErr
	}
	for _, ref := range refs {
		if err = q.RuntimeBindInvocation(ctx, dbgen.RuntimeBindInvocationParams{TenantID: p.TenantID, InvocationID: invocationID, PluginID: ref.Installation}); err != nil {
			return nil, err
		}
	}
	approvalID, err := g.approvals.Create(ctx, q, approval.Approval{
		TenantID: p.TenantID, AccountID: p.Account.ID,
		IdentityBindingID: p.IdentityBindingID,
		Capability:        entry.Definition.Name, Version: entry.Definition.Version, InvocationID: invocationID,
		Risk: string(entry.Definition.Risk), Kind: string(kind), Arguments: arguments, Digest: digest, ActionKey: approvalActionKey(request),
	}, ApprovalTTL)
	if errors.Is(err, pgx.ErrNoRows) {
		// A competing booking won the pending-card index. Discard all our
		// invocation records before looking up the winner under the same authority.
		if err = tx.Rollback(ctx); err != nil {
			return nil, err
		}
		existing, err := g.pendingApproval(ctx, p, entry.Definition, request, digest)
		if err == nil && existing == nil {
			return nil, contracts.Problem("conflict")
		}
		return existing, err
	}
	if err != nil {
		return nil, err
	}
	changed, err := q.CapSetInvocationStatus(ctx, dbgen.CapSetInvocationStatusParams{
		TenantID: p.TenantID, InvocationID: invocationID,
		Status: string(contracts.StatusAwaitingApproval), ApprovalID: approvalID,
	})
	if err != nil {
		return nil, err
	}
	if changed != 1 {
		return nil, contracts.Problem("conflict")
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &contracts.Result{
		InvocationID: invocationID, Status: contracts.StatusAwaitingApproval,
		ApprovalID: approvalID, TraceID: traceID, EventIDs: []string{},
	}, nil
}

// Decide approves or rejects a pending card and, on approval, resumes the exact
// payload under the requester's re-resolved authority.
func (g *Gateway) Decide(ctx context.Context, id int64, approve bool, note string) (*contracts.Result, error) {
	return g.DecideWithSecureInput(ctx, id, approve, note, nil)
}

// DecideWithSecureInput completes a pending protected form through the original approval and invocation.
func (g *Gateway) DecideWithSecureInput(ctx context.Context, id int64, approve bool, note string, values map[string]string) (*contracts.Result, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return nil, contracts.Problem("unauthenticated")
	}
	if p.MachineCredentialID() != "" {
		return nil, contracts.Problem("forbidden")
	}
	if p.TokenHash != "" {
		p, err = g.identity.PrincipalForSessionInvocation(ctx, p, false)
		if err != nil {
			return nil, err
		}
	}
	card, err := g.approvals.Get(ctx, p.TenantID, id)
	if err != nil {
		return nil, err
	}
	if card.Status != approval.Pending {
		return nil, contracts.Problem("conflict")
	}
	other := card.AccountID != p.Account.ID
	if !other && (card.IdentityBindingID != p.IdentityBindingID) {
		return nil, contracts.Problem("forbidden")
	}
	if other && !tenantApprovalReviewer(p) {
		return nil, contracts.Problem("forbidden")
	}
	if card.Kind == string(contracts.ApprovalFourEyes) && !other {
		return nil, contracts.Problem("forbidden")
	}
	if entry, ok := g.registry.Resolve(card.Capability, card.Version); ok && slices.Contains(entry.Definition.Tags, contracts.TagSeparatePrincipalApproval) {
		requester, lookupErr := dbgen.New(g.pool).IAMActiveAccountSubject(ctx, dbgen.IAMActiveAccountSubjectParams{TenantID: p.TenantID, AccountID: card.AccountID})
		if lookupErr != nil || p.SubjectID == "" || requester.PrincipalID.String() == p.SubjectID {
			return nil, contracts.Problem("forbidden")
		}
	}
	if !card.ExpiresAt.IsZero() && g.now().After(card.ExpiresAt) {
		if err := g.approvals.Expire(ctx, p.TenantID); err != nil {
			return nil, err
		}
		return nil, contracts.Problem("conflict")
	}
	if _, secure := g.SecureApprovalFields(card, p); secure && p.TokenHash != "" {
		// Only the very same live session can complete a form. Re-query
		// its grants at submission time, including any still-valid lease.
		p, err = g.identity.PrincipalForSessionInvocation(ctx, p, true)
		if err != nil {
			return nil, err
		}
	}
	secureInput, err := g.confirmSecureInput(ctx, card, p, approve, note, values)
	if err != nil {
		return nil, err
	}
	q := dbgen.New(g.pool)
	trace, err := q.CapInvocationTrace(ctx, dbgen.CapInvocationTraceParams{TenantID: p.TenantID, InvocationID: card.InvocationID})
	if err != nil {
		return nil, err
	}
	decision := &approvalDecision{id: id, reviewer: p.Account.ID, note: strings.TrimSpace(note)}
	if !approve {
		decided, err := g.approvals.Decide(ctx, q, p.TenantID, id, decision.reviewer, false, decision.note)
		if err != nil {
			return nil, err
		}
		if !decided {
			return nil, contracts.Problem("conflict")
		}
		return &contracts.Result{InvocationID: card.InvocationID, Status: contracts.StatusCancelled, ErrorCode: "rejected", TraceID: trace.TraceID, EventIDs: []string{}}, nil
	}

	// If authorization or validation changed while the card waited, record the
	// approved but failed attempt atomically. A concurrent decision wins once.
	fail := func(cause error) (*contracts.Result, error) {
		if err := pgx.BeginFunc(ctx, g.pool, func(tx pgx.Tx) error {
			queries := dbgen.New(tx)
			decided, err := g.approvals.Decide(ctx, queries, p.TenantID, id, decision.reviewer, true, decision.note)
			if err != nil || !decided {
				return err
			}
			return finishFailure(ctx, queries, p.TenantID, card.InvocationID, cause, 0)
		}); err != nil {
			return nil, err
		}
		return nil, cause
	}
	entry, ok := g.registry.Resolve(card.Capability, card.Version)
	if !ok {
		return fail(contracts.Problem("unavailable"))
	}
	if secureInput == nil && entry.Definition.TransientResult && !entry.Definition.ReadOnly {
		return fail(contracts.Problem("forbidden"))
	}
	input := secureInput
	if input == nil {
		input, err = g.openApprovalArguments(card, entry.Definition)
	}
	if err == nil {
		err = entry.Definition.Input.Validate(input)
	}
	if err != nil {
		return fail(err)
	}
	var requester *identity.Principal
	if secureInput != nil {
		requester = p
	} else if trace.MachineCredentialID != "" {
		requester, err = g.identity.PrincipalForMachineInvocation(ctx, p.TenantID, card.AccountID, trace.MachineCredentialID, trace.AgentDelegationID)
	} else {
		requester, err = g.identity.PrincipalForBoundTask(ctx, p.TenantID, card.AccountID, card.IdentityBindingID)
	}
	if err != nil {
		return fail(contracts.Problem("forbidden"))
	}
	resumed := requestFrom(card, trace, input)
	resumed.decision = decision
	if secureInput == nil && resumed.authorizationOrigin == contracts.OriginAgent {
		ctx = WithModelContext(ctx)
		if remoteInvocation(trace.CausationID, trace.IdempotencyKey) {
			ctx = WithRemoteCredential(ctx)
		}
	}
	ctx, err = g.restoreOwnedWorkflowStep(ctx, requester, card.InvocationID, trace.CausationID)
	if err == nil {
		err = g.checkEntry(ctx, q, requester, entry, resumed, false)
	}
	if err != nil {
		return fail(err)
	}
	if err = checkInputAccess(requester, entry.Definition, input); err != nil {
		return fail(err)
	}
	if !requester.MayInvoke(entry.Definition) || !invocationCaller(requester, entry.Definition).Allowed(entry.Definition.Authority()) {
		return fail(contracts.Problem("forbidden"))
	}
	// A workflow cancelled while this card waited must not execute afterwards.
	if runStatus, e := q.OrchRunForInvocation(ctx, dbgen.OrchRunForInvocationParams{TenantID: p.TenantID, AccountID: card.AccountID, InvocationID: card.InvocationID}); e == nil {
		if runStatus != "running" && runStatus != "awaiting_approval" {
			return fail(contracts.Problem("conflict"))
		}
	} else if !errors.Is(e, pgx.ErrNoRows) {
		return nil, e
	}
	result, err := g.run(identity.WithPrincipal(ctx, requester), requester, entry, resumed, card.InvocationID, trace.TraceID, card.Digest, nil)
	if err != nil {
		return fail(err)
	}
	if trace.MachineCredentialID != "" {
		result.Data = nil
	}
	return result, nil
}

type approvalDecision struct {
	id, reviewer int64
	note         string
}

// resume must run in the same transaction as the invocation transition.
func (g *Gateway) resume(ctx context.Context, q *dbgen.Queries, tenant, id string, decision *approvalDecision) error {
	ok, err := g.approvals.Decide(ctx, q, tenant, decision.id, decision.reviewer, true, decision.note)
	if err != nil {
		return err
	}
	if !ok {
		return contracts.Problem("conflict")
	}
	n, err := q.CapResumeInvocation(ctx, dbgen.CapResumeInvocationParams{TenantID: tenant, InvocationID: id})
	if err == nil && n != 1 {
		return contracts.Problem("conflict")
	}
	return err
}

func requestFrom(card *approval.Approval, trace dbgen.CapInvocationTraceRow, input contracts.Input) Request {
	return Request{
		Name: card.Capability, Version: card.Version, Input: input, IdempotencyKey: trace.IdempotencyKey,
		Origin: contracts.OriginApproval, CorrelationID: trace.TraceID,
		authorizationOrigin: contracts.Origin(trace.Origin),
		CausationID:         trace.CausationID, TriggerDepth: int(trace.TriggerDepth),
	}
}

// sourceProducers is the common contract for discovery, dispatch and resume.
// An event name alone cannot identify the kind of object being reported.
func sourceProducers(source contracts.Definition, definitions []contracts.Definition) map[string][]string {
	if !source.ReadOnly || source.Application == "" || source.Entity == "" || source.ObjectKey == "" {
		return nil
	}
	events := make(map[string][]string)
	for i := range definitions {
		p := &definitions[i]
		if p.ReadOnly || p.Application != source.Application || p.Installation != source.Installation ||
			p.Entity != source.Entity || p.ObjectKey != source.ObjectKey {
			continue
		}
		for _, event := range p.ObjectEvents {
			if len(source.ReadEvents) > 0 && !slices.Contains(source.ReadEvents, event) {
				continue
			}
			events[event] = append(events[event], p.Key())
		}
	}
	return events
}

// SourceEvents returns candidates for an already authorized read. The
// subscription never grants access to a producer's input, output or payload.
func (g *Gateway) SourceEvents(source contracts.Definition) []string {
	names := []string{}
	for event := range sourceProducers(source, g.registry.All()) {
		names = append(names, event)
	}
	slices.Sort(names)
	return names
}

// ObjectEventBindings is the immutable deployment's routing snapshot for a
// subscriber. Keys are exact read versions, event names and producer versions.
// The subscriber still authorizes the configured read under the live identity.
func (g *Gateway) ObjectEventBindings() map[string]map[string][]string {
	definitions := g.registry.All()
	routes := make(map[string]map[string][]string)
	for i := range definitions {
		source := &definitions[i]
		if source.ReadOnly && source.ObjectKey != "" {
			if events := sourceProducers(*source, definitions); len(events) != 0 {
				routes[source.Key()] = events
			}
		}
	}
	return routes
}

// MatchesObjectEvent rechecks a previously queued event on resumption.
func (g *Gateway) MatchesObjectEvent(source contracts.Definition, event, producer string) bool {
	return slices.Contains(sourceProducers(source, g.registry.All())[event], producer)
}

// Definitions is the catalogs a caller may use.
func (g *Gateway) Definitions(ctx context.Context) ([]contracts.Definition, error) {
	return g.definitions(ctx, contracts.OriginHumanUI, nil)
}

// AgentDefinitions projects the shared catalog for a workspace Agent.
func (g *Gateway) AgentDefinitions(ctx context.Context) ([]contracts.Definition, error) {
	return g.definitions(ctx, contracts.OriginAgent, nil)
}

// AgentVersions projects individually addressable versions. The default for
// unpinned calls is selected by source before grants, just as in discovery.
func (g *Gateway) AgentVersions(ctx context.Context) ([]contracts.Definition, map[string]string, error) {
	candidates := []contracts.Definition{}
	defaults := map[string]string{}
	for _, d := range g.registry.All() {
		if !registry.Discoverable(d, contracts.OriginAgent) {
			continue
		}
		if current := defaults[d.Name]; current == "" || registry.NewerVersion(d.Version, current) {
			defaults[d.Name] = d.Version
		}
		candidates = append(candidates, d)
	}
	defs, err := g.definitions(ctx, contracts.OriginAgent, candidates)
	return defs, defaults, err
}

// AgentDefinitionsFor projects exact published references through the same
// discovery, permission, installation and field checks as the live catalog.
func (g *Gateway) AgentDefinitionsFor(ctx context.Context, refs []string) ([]contracts.Definition, error) {
	return g.definitionsFor(ctx, contracts.OriginAgent, refs)
}

func (g *Gateway) DefinitionsFor(ctx context.Context, refs []string) ([]contracts.Definition, error) {
	return g.definitionsFor(ctx, contracts.OriginHumanUI, refs)
}

func (g *Gateway) definitionsFor(ctx context.Context, origin contracts.Origin, refs []string) ([]contracts.Definition, error) {
	candidates := make([]contracts.Definition, 0, len(refs))
	for _, ref := range refs {
		name, version, pinned := strings.Cut(ref, "@")
		if !pinned || version == "" {
			continue
		}
		entry, ok := g.registry.Resolve(name, version)
		if !ok {
			continue
		}
		d := entry.Definition
		if !registry.Discoverable(d, origin) {
			continue
		}
		candidates = append(candidates, d)
	}
	return g.definitions(ctx, origin, candidates)
}

func (g *Gateway) definitions(ctx context.Context, origin contracts.Origin, pinned []contracts.Definition) ([]contracts.Definition, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return nil, contracts.Problem("unauthenticated")
	}
	// Only a live session can use its current lease. A task or remote
	// credential cannot inherit a lease from the authoring session.
	if g.identity != nil && p.TokenHash != "" {
		p, err = g.identity.PrincipalForSessionInvocation(ctx, p, !remoteCredential(ctx))
		if err != nil {
			return nil, err
		}
	}
	disabled, err := g.disabledResources(ctx, p)
	if err != nil {
		return nil, err
	}
	var allowsOrigin func(contracts.Definition) bool
	if g.identity != nil && g.pool != nil && p.Account.ID != 0 {
		allowsOrigin, err = g.identity.CatalogOriginFilter(ctx, p, origin, remoteCredential(ctx))
		if err != nil {
			return nil, contracts.Problem("unavailable")
		}
	}
	caller := callerOf(p)
	var definitions []contracts.Definition
	if pinned != nil {
		definitions = pinned
	} else {
		definitions = g.registry.DiscoverFor(caller, origin)
	}
	q := dbgen.New(g.pool)
	type availabilityKey struct {
		installation, application string
		organizationScoped        bool
	}
	availability := map[availabilityKey]bool{}
	out := []contracts.Definition{}
	for _, d := range definitions {
		if !p.MayInvoke(d) || disabled[d.Entity] || (slices.Contains(d.Tags, identity.PlatformOperatorTag) && (g.identity == nil || !g.identity.IsPlatformOperator(p))) ||
			(allowsOrigin != nil && !allowsOrigin(d)) || !catalogAccess(ctx, p, caller, d, origin) {
			continue
		}
		key := availabilityKey{d.Installation, d.Application, slices.Contains(d.Tags, contracts.OrganizationScopedTag)}
		available, checked := availability[key]
		if !checked {
			available = g.available(ctx, q, p, d, false) == nil
			availability[key] = available
		}
		if available {
			d.Input = contracts.AuthorizedSchema(d.Input, d.InputAccess, p.Can)
			if d.Input == nil {
				continue
			}
			d.Output = contracts.AuthorizedSchema(d.Output, d.OutputAccess, p.Can)
			if d.Output == nil {
				continue
			}
			out = append(out, d)
		}
	}
	return out, nil
}

// Both default and pinned catalogs use the same policy, identity, field
// rules and execution context. A remote token must not borrow a browser.
func catalogAccess(ctx context.Context, p *identity.Principal, caller contracts.Caller, d contracts.Definition, origin contracts.Origin) bool {
	if slices.Contains(d.Tags, contracts.TagRemoteMCPRequired) && !remoteMCP(ctx) {
		return false
	}
	if (slices.Contains(d.Tags, contracts.TagSessionRequired) || d.RequiresSecureExchange()) && !interactiveSession(ctx, p) {
		return false
	}
	return !p.IsAnonymous() && !p.IsDedicatedWorker() && policy.Admit(d, caller, origin).Allowed
}

// Entities is the metadata projection for the caller.
func (g *Gateway) Entities(ctx context.Context) ([]contracts.Entity, error) {
	allowed := map[string]bool{}
	definitions, err := g.Definitions(ctx)
	if err != nil {
		return nil, err
	}
	for _, definition := range definitions {
		for _, name := range definition.EntityNames() {
			allowed[name] = true
		}
	}
	out := []contracts.Entity{}
	for _, entity := range g.registry.Entities() {
		if allowed[entity.Name] {
			out = append(out, entity)
		}
	}
	return out, nil
}

// Invocations lists the caller's own audit trail.
func (g *Gateway) Invocations(ctx context.Context, limit int) ([]audit.Invocation, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return nil, contracts.Problem("unauthenticated")
	}
	return g.audit.List(ctx, p.TenantID, p.Account.ID, p.IdentityBindingID, limit)
}

// Invocation returns one audited call.
func (g *Gateway) Invocation(ctx context.Context, invocationID string) (*audit.Invocation, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return nil, contracts.Problem("unauthenticated")
	}
	return g.audit.Get(ctx, p.TenantID, p.Account.ID, p.IdentityBindingID, invocationID)
}

// Approvals lists pending confirmations for the caller or, for reviewers, all.
func (g *Gateway) Approvals(ctx context.Context) ([]approval.Approval, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return nil, contracts.Problem("unauthenticated")
	}
	if err = g.approvals.Expire(ctx, p.TenantID); err != nil {
		return nil, err
	}
	return g.approvals.List(ctx, p.TenantID, p.Account.ID, p.IdentityBindingID, tenantApprovalReviewer(p))
}

// Events lists business events the caller may see, with their AI trigger status.
func (g *Gateway) Events(ctx context.Context, limit int) ([]eventhub.Event, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return nil, contracts.Problem("unauthenticated")
	}
	return g.events.List(ctx, p.TenantID, p.Account.ID, p.IdentityBindingID, tenantApprovalReviewer(p), limit)
}

func tenantApprovalReviewer(p *identity.Principal) bool {
	return p.IdentityBindingID == "" && p.MachineCredentialID() == "" && p.HasTenantWideGrant("capability:approve")
}

// Admission needs the current capability's authority only. Discovery still
// needs the full set because it considers every registered capability.
func invocationCaller(p *identity.Principal, d contracts.Definition) contracts.Caller {
	caller := contracts.Caller{TenantID: p.TenantID, AccountID: p.Account.ID, Admin: p.Account.IsAdmin, RestrictAdmin: true, Machine: p.MachineCredentialID() != ""}
	if authority := d.Authority(); authority != "" && p.Can(authority) {
		caller.Grants = []string{authority}
	}
	return caller
}

func callerOf(p *identity.Principal) contracts.Caller {
	return contracts.Caller{
		TenantID: p.TenantID, AccountID: p.Account.ID,
		Admin: p.Account.IsAdmin, RestrictAdmin: true, Grants: p.Effective(), Machine: p.MachineCredentialID() != "",
	}
}

func identifier(prefix string) string {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return prefix + "unknown"
	}
	return prefix + hex.EncodeToString(raw[:])
}

func approvalActionKey(r Request) string {
	if r.secureSession != "" {
		return "secure:" + contracts.Digest(contracts.Input{"key": r.IdempotencyKey, "session": r.secureSession})
	}
	if strings.HasPrefix(r.IdempotencyKey, "orch:") || strings.HasPrefix(r.Name, "orchestration.workflow.") {
		return r.IdempotencyKey
	}
	return ""
}
