package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"horizon/foundation/kernel/audit"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/executionplan"
	"horizon/foundation/kernel/outbox"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// storedResult is the durable projection returned on idempotent replay.
type storedResult struct {
	Issue            *contracts.ValidationIssue  `json:"issue,omitempty"`
	ExecutionBinding *contracts.ExecutionBinding `json:"executionBinding,omitempty"`
	Data             any                         `json:"data"`
	Summary          string                      `json:"summary"`
	EventIDs         []string                    `json:"eventIds"`
}

// bookInvocation reserves one idempotency key for all execution modes. A
// resumed approval already owns its invocation. If a competing request wins,
// release our connection before reading the winner, including on a size-one pool.
func (g *Gateway) bookInvocation(ctx context.Context, tx pgx.Tx, p *identity.Principal, d contracts.Definition, request Request, id, trace, digest string, input json.RawMessage, initial contracts.Status) (*contracts.Result, error) {
	q := dbgen.New(g.pool)
	if tx != nil {
		q = dbgen.New(tx)
	}
	if request.decision != nil {
		if tx != nil {
			return nil, g.resume(ctx, q, p.TenantID, id, request.decision)
		}
		// A self-committing handler has no transaction supplied by Gateway.
		return nil, pgx.BeginFunc(ctx, g.pool, func(tx pgx.Tx) error {
			return g.resume(ctx, dbgen.New(tx), p.TenantID, id, request.decision)
		})
	}
	_, err := q.CapCreateInvocation(ctx, dbgen.CapCreateInvocationParams{
		TenantID: p.TenantID, AccountID: p.Account.ID, IdentityBindingID: p.IdentityBindingID,
		MachineCredentialID: p.MachineCredentialID(), AgentDelegationID: p.AgentDelegationID(),
		ActingOrganizationID: p.ActingOrganization.OrganizationID, ActorPortal: p.ActingOrganization.Portal,
		InvocationID: id, Capability: d.Name, CapabilityVersion: d.Version, Origin: string(request.Origin),
		IdempotencyKey: request.IdempotencyKey, Status: string(initial), Input: input, InputDigest: digest,
		CorrelationID: trace, TraceID: trace, CausationID: request.CausationID, TriggerDepth: int32(request.TriggerDepth),
		ExecutionBinding: bindingJSON(request.executionBinding),
	})
	if err == nil || !isUnique(err) || request.IdempotencyKey == "" {
		return nil, err
	}
	if tx != nil {
		if rollbackErr := tx.Rollback(ctx); rollbackErr != nil {
			return nil, rollbackErr
		}
	}
	if replay, found, replayErr := g.replayWait(ctx, p, d, request.IdempotencyKey, digest); replayErr != nil || found {
		return replay, replayErr
	}
	return nil, err
}

// run books, executes and closes one invocation. The approval resumption path
// reuses the already booked row instead of creating a second one.
func (g *Gateway) run(ctx context.Context, p *identity.Principal, entry registry.Entry, request Request, invocationID, traceID, digest string, redacted json.RawMessage) (*contracts.Result, error) {
	started := g.now()
	q := dbgen.New(g.pool)
	if request.decision != nil {
		raw, err := q.ExecutionGetRecord(ctx, dbgen.ExecutionGetRecordParams{TenantID: p.TenantID, InvocationID: invocationID, AccountID: p.Account.ID})
		if err != nil {
			return nil, err
		}
		request.executionBinding, err = executionplan.Decode(raw, entry.Definition)
		if err != nil {
			return nil, err
		}
		if err := checkOwnedWorkflowStepBinding(ctx, request.executionBinding); err != nil {
			return nil, err
		}
		if p.MachineCredentialID() != "" && request.executionBinding.Plan.Mode != "direct" &&
			(request.executionBinding.Plan.Mode != "workflow" || request.authorizationOrigin == contracts.OriginWorkflow) {
			return nil, contracts.Problem("unavailable")
		}
	}
	if entry.Definition.TransientResult && request.executionBinding.Plan.Mode != "direct" {
		return nil, contracts.Problem("unavailable")
	}
	if request.executionBinding.Plan.Mode == "workflow" || request.executionBinding.Plan.Mode == "graph" {
		return g.startWorkflowInvocation(ctx, p, entry, request, invocationID, traceID, digest, redacted)
	}

	// Hold the idempotency reservation until the receipt is durable. A savepoint
	// allows an ordinary handler failure to retain its audit row but no writes.
	transactional := entry.Handler.ExecuteTx != nil || entry.Handler.ExecuteScopedTx != nil
	var booking pgx.Tx
	var err error
	if transactional {
		booking, err = g.pool.Begin(ctx)
		if err != nil {
			return nil, err
		}
		defer booking.Rollback(ctx)
		q = dbgen.New(booking)
	}

	if replay, err := g.bookInvocation(ctx, booking, p, entry.Definition, request, invocationID, traceID, digest, redacted, contracts.StatusExecuting); err != nil || replay != nil {
		return replay, err
	}

	var business pgx.Tx
	if transactional {
		business, err = booking.Begin(ctx)
		if err != nil {
			return nil, err
		}
	}
	observation := &aiObservation{}
	output, err := g.execute(context.WithValue(ctx, aiObservationKey{}, observation), business, p, entry, request, invocationID, traceID)
	// Executors owning their own transaction cannot share the business commit.
	// Their outbox and receipt still commit atomically after the handler returns.
	if err == nil && !transactional {
		business, err = g.pool.Begin(ctx)
	}
	var eventIDs []string
	var raw []byte
	if err == nil {
		defer business.Rollback(ctx)
		meta := outbox.Meta{
			InvocationID: invocationID, AccountID: p.Account.ID,
			IdentityBindingID: p.IdentityBindingID,
			CorrelationID:     traceID, CausationID: request.CausationID, Depth: request.TriggerDepth,
		}
		eventIDs, err = appendEvents(ctx, dbgen.New(business), entry.Definition, output.Events, p.TenantID, meta)
	}
	if err == nil {
		stored := storedResult{ExecutionBinding: &request.executionBinding, Data: output.Data, Summary: output.Summary, EventIDs: eventIDs}
		if entry.Definition.TransientResult || entry.Definition.Output.HasConfidentialFields() {
			stored.Data = nil
		}
		if p.IsAnonymous() {
			stored.Data, stored.Summary = nil, ""
		}
		raw, err = json.Marshal(stored)
	}
	if err != nil {
		write, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if business != nil {
			if rollbackErr := business.Rollback(write); rollbackErr != nil {
				return nil, rollbackErr
			}
		}
		if finishErr := finishFailure(write, q, p.TenantID, invocationID, err, g.now().Sub(started)); finishErr != nil {
			return nil, finishErr
		}
		if booking != nil {
			if commitErr := booking.Commit(write); commitErr != nil {
				return nil, commitErr
			}
		}
		g.persistAIObservation(ctx, p.TenantID, invocationID, observation, output.Data, true)
		code := mapCode(err)
		if code == "forbidden" || code == "unauthenticated" {
			return nil, contracts.Problem(code)
		}
		return &contracts.Result{
			InvocationID: invocationID, Status: contracts.StatusFailed, ErrorCode: code, Issue: governance.PublicIssue(err),
			TraceID: traceID, EventIDs: []string{},
		}, nil
	}
	if err = finish(ctx, dbgen.New(business), p.TenantID, invocationID, contracts.StatusSucceeded, raw, "", g.now().Sub(started)); err != nil {
		return nil, err
	}
	if err = business.Commit(ctx); err != nil {
		return nil, err
	}
	if booking != nil {
		if err = booking.Commit(ctx); err != nil {
			return nil, err
		}
	}
	g.persistAIObservation(ctx, p.TenantID, invocationID, observation, output.Data, false)
	return &contracts.Result{
		InvocationID: invocationID, Status: contracts.StatusSucceeded, Data: output.Data,
		EventIDs: eventIDs, TraceID: traceID,
	}, nil
}

func (g *Gateway) execute(ctx context.Context, tx pgx.Tx, p *identity.Principal, entry registry.Entry, request Request, invocationID, traceID string) (contracts.Output, error) {
	binding := request.executionBinding
	if binding.Plan.Mode != "direct" || binding.Plan.ImplementationRef != entry.Definition.Key() {
		return contracts.Output{}, contracts.Problem("unavailable")
	}
	transactional := tx != nil
	var authorization identity.AuthorizationDecision
	request.authorization = &authorization
	ctx = audit.WithCorrelation(ctx, traceID)
	ctx = withInvocation(ctx, InvocationContext{ExecutionBinding: binding, Runtime: request.Runtime, CausationID: request.CausationID, Capability: entry.Definition.Name, Version: entry.Definition.Version, InvocationID: invocationID, CorrelationID: traceID, Depth: request.TriggerDepth, IdempotencyKey: request.IdempotencyKey, Origin: request.Origin, authorizationOrigin: request.authorizationOrigin, InTransaction: transactional})
	if transactional {
		var err error
		if p.MachineCredentialID() != "" {
			p, err = g.identity.WithReadQueries(dbgen.New(tx)).RefreshMachine(ctx, p, true)
			if err != nil {
				return contracts.Output{}, err
			}
			if err = checkInputAccess(p, entry.Definition, request.Input); err != nil {
				return contracts.Output{}, err
			}
			ctx = identity.WithPrincipal(ctx, p)
			if task, ok := CurrentTaskReference(ctx); ok || request.Origin == contracts.OriginWorkflow {
				if !ok || !g.activeMachineRun(ctx, dbgen.New(tx), p, task, request.CausationID) {
					return contracts.Output{}, contracts.Problem("forbidden")
				}
			}
		}
		if err = g.checkEntry(ctx, dbgen.New(tx), p, entry, request, true); err != nil {
			return contracts.Output{}, err
		}
		if request.Runtime != nil {
			if err = g.runtimeCheck(ctx, request.Runtime, entry.Definition, dbgen.New(tx)); err != nil {
				return contracts.Output{}, err
			}
		}
		if p.AgentDelegationID() != "" {
			if err = g.identity.ConsumeAgentDelegation(ctx, dbgen.New(tx), p); err != nil {
				return contracts.Output{}, err
			}
		}
		var output contracts.Output
		if entry.Handler.ExecuteScopedTx != nil {
			output, err = entry.Handler.ExecuteScopedTx(ctx, tx, request.Input, authorization.RowPredicates)
		} else {
			output, err = entry.Handler.ExecuteTx(ctx, tx, request.Input)
		}
		if err != nil {
			return contracts.Output{}, err
		}
		output.Data, err = projectOutput(p, entry.Definition, output.Data, authorization.MaskedOutput...)
		if err != nil {
			return contracts.Output{}, err
		}
		if p.MachineCredentialID() != "" {
			if err = g.identity.AuditMachineExecution(ctx, dbgen.New(tx), p, entry.Definition.Name, traceID); err != nil {
				return contracts.Output{}, err
			}
		}
		return output, nil
	}
	if err := g.checkEntry(ctx, dbgen.New(g.pool), p, entry, request, false); err != nil {
		return contracts.Output{}, err
	}
	output, err := entry.Handler.Execute(ctx, request.Input)
	if err != nil {
		return contracts.Output{}, err
	}
	output.Data, err = projectOutput(p, entry.Definition, output.Data, authorization.MaskedOutput...)
	return output, err
}

// appendEvents enforces the declared event contract before writing the outbox.
func appendEvents(ctx context.Context, q *dbgen.Queries, definition contracts.Definition, events []contracts.Event, tenant string, meta outbox.Meta) ([]string, error) {
	if len(events) == 0 {
		if definition.ReadOnly {
			return []string{}, nil
		}
		return nil, contracts.Problem("event_missing")
	}
	ids := make([]string, 0, len(events))
	for _, event := range events {
		if !declared(definition.SuccessEvents, event.Type) {
			return nil, contracts.Invalid("eventUndeclared", "", "")
		}
		if event.AggregateType == "" || event.AggregateID == "" ||
			(declared(definition.ObjectEvents, event.Type) && event.AggregateType != definition.Entity) {
			return nil, contracts.Invalid("eventAggregate", "", "")
		}
		pending := outbox.NewEvent(tenant, event.Type, event.AggregateType, event.AggregateID, event.Payload, meta)
		if !pending.Valid() {
			return nil, contracts.Problem("internal")
		}
		if err := outbox.AppendTx(ctx, q, pending); err != nil {
			return nil, err
		}
		ids = append(ids, pending.EventID)
	}
	return ids, nil
}

func isUnique(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func declared(events []string, eventType string) bool {
	for _, event := range events {
		if event == eventType {
			return true
		}
	}
	return false
}

// Persist the same public issue returned on the first attempt for idempotent replay.
func finishFailure(ctx context.Context, q *dbgen.Queries, tenant, invocationID string, cause error, duration time.Duration) error {
	var result []byte
	if issue := governance.PublicIssue(cause); issue != nil {
		var err error
		result, err = json.Marshal(struct {
			Issue *contracts.ValidationIssue `json:"issue"`
		}{issue})
		if err != nil {
			return err
		}
	}
	return finish(ctx, q, tenant, invocationID, contracts.StatusFailed, result, mapCode(cause), duration)
}

func finish(ctx context.Context, q *dbgen.Queries, tenant, invocationID string, status contracts.Status, result []byte, code string, duration time.Duration) error {
	changed, err := q.CapFinishInvocation(ctx, dbgen.CapFinishInvocationParams{
		TenantID: tenant, InvocationID: invocationID, Status: string(status),
		Result: result, ErrorCode: code, DurationMs: int32(duration.Milliseconds()),
	})
	if err == nil && !changed {
		return contracts.Problem("conflict")
	}
	return err
}

// mapCode normalizes domain and infrastructure failures to stable codes.
func mapCode(err error) string {
	if err == nil {
		return ""
	}
	var coded *contracts.Error
	if errors.As(err, &coded) {
		return coded.Code
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return "not_found"
	}
	return governance.Code(err)
}

func bindingJSON(binding contracts.ExecutionBinding) []byte {
	raw, _ := json.Marshal(binding) // Contains only scalar, serialization-safe metadata.
	return raw
}
