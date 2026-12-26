// Package triggers turns business events into AI tasks. It owns the policy
// lookup, deduplication, depth limiting and the independent status of each
// trigger execution; the agent itself runs in the harness.
package triggers

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"horizon/foundation/ai/configuration"
	"horizon/foundation/ai/harness"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/eventhub"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Execution status values.
const (
	Queued    = "queued"
	Running   = "running"
	Completed = "completed"
	Failed    = "failed"
	Skipped   = "skipped"
)

// Policy is one event → agent rule.
type Policy = configuration.TriggerPolicy

// Launcher runs an event triggered task and returns its task id.
type Launcher interface {
	RunTrigger(ctx context.Context, in harness.TriggerInput) (*harness.Run, error)
}

// Store reads policies and records executions.
type Store struct{ pool *pgxpool.Pool }

// NewStore builds the store.
func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// PoliciesForEvent returns the most specific policy per policy id: a tenant
// policy wins over the global one for the same id.
func (s *Store) PoliciesForEvent(ctx context.Context, tenant, eventType string) ([]Policy, error) {
	if s == nil || s.pool == nil {
		return nil, nil
	}
	return policiesForEvent(ctx, dbgen.New(s.pool), tenant, eventType)
}

func policiesForEvent(ctx context.Context, q *dbgen.Queries, tenant, eventType string) ([]Policy, error) {
	rows, err := q.AITriggerPoliciesForEvent(ctx, dbgen.AITriggerPoliciesForEventParams{TenantID: tenant, EventType: eventType})
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := make([]Policy, 0, len(rows))
	for _, row := range rows {
		if seen[row.PolicyID] {
			continue
		}
		seen[row.PolicyID] = true
		out = append(out, Policy{
			ID: row.PolicyID, Version: int(row.Version), TenantID: row.TenantID,
			EventType: row.EventType, Agent: row.Agent, Mode: row.Mode,
			Instruction: row.Instruction, MaxDepth: int(row.MaxDepth),
		})
	}
	return out, nil
}

// Claim creates the execution row. It returns false when the event was already
// handled by the same policy, which is the at-least-once deduplication.
func (s *Store) Claim(ctx context.Context, tenant string, policy Policy, eventID string) (int64, bool, error) {
	if s == nil || s.pool == nil {
		return 0, false, nil
	}
	id, err := dbgen.New(s.pool).AITriggerExecutionCreate(ctx, dbgen.AITriggerExecutionCreateParams{
		TenantID: tenant, PolicyID: policy.ID, PolicyVersion: int32(policy.Version), EventID: eventID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return id, true, nil
}

// Finish uses a separate, bounded write window even after the model deadline.
func (s *Store) Finish(ctx context.Context, tenant string, id int64, status, code string, runID int64) error {
	if s == nil || s.pool == nil {
		return contracts.Problem("unavailable")
	}
	write, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	n, err := dbgen.New(s.pool).AITriggerExecutionFinish(write, dbgen.AITriggerExecutionFinishParams{
		TenantID: tenant, ID: id, Status: status, ErrorCode: code, RunID: int8(runID),
	})
	if err == nil && n != 1 {
		return contracts.Problem("conflict")
	}
	return err
}

// Engine dispatches events to policies.
type Engine struct {
	policies *Store
	hub      *eventhub.Hub
	launcher Launcher
	identity *identity.Service
	timeout  time.Duration
}

// NewEngine builds the engine.
func NewEngine(policies *Store, hub *eventhub.Hub, launcher Launcher, iam *identity.Service) *Engine {
	return &Engine{policies: policies, hub: hub, launcher: launcher, identity: iam, timeout: 3 * time.Minute}
}

// Start subscribes to the event hub.
func (e *Engine) Start(ctx context.Context) {
	if e.hub != nil {
		e.hub.Subscribe(e.Handle)
	}
	if e.policies != nil && e.policies.pool != nil {
		go e.reconcile(ctx)
	}
}

// Recover a lost final status only when the exact linked run has finished.
// A queued claim alone never authorizes another model or tool invocation.
func (e *Engine) reconcile(ctx context.Context) {
	ticker := time.NewTicker(e.timeout)
	defer ticker.Stop()
	q := dbgen.New(e.policies.pool)
	for {
		if _, err := q.AITriggerReconcileRuns(ctx, int32(e.timeout.Seconds())); err != nil && ctx.Err() == nil {
			slog.Error("trigger status reconciliation failed", "code", governance.Code(err))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Handle evaluates every matching policy for an event.
func (e *Engine) Handle(ctx context.Context, event eventhub.Event) {
	if event.DeliveryProtocol == eventhub.DurableProtocol || e.policies == nil || event.TenantID == "" || event.AccountID == 0 {
		return
	}
	policies, err := e.policies.PoliciesForEvent(ctx, event.TenantID, event.Type)
	if err != nil {
		slog.Error("trigger policy lookup failed", "event", event.EventID, "code", governance.Code(err))
		return
	}
	for _, policy := range policies {
		policy := policy
		executionID, claimed, err := e.policies.Claim(ctx, event.TenantID, policy, event.EventID)
		if err != nil {
			slog.Error("trigger claim failed", "event", event.EventID, "policy", policy.ID, "code", governance.Code(err))
			continue
		}
		if !claimed {
			continue
		}
		if event.Depth >= policy.MaxDepth {
			e.finish(ctx, event, executionID, Skipped, "depth_exceeded", 0)
			continue
		}
		go e.run(event, policy, executionID)
	}
}

func (e *Engine) finish(ctx context.Context, event eventhub.Event, executionID int64, status, code string, runID int64) {
	if err := e.policies.Finish(ctx, event.TenantID, executionID, status, code, runID); err != nil {
		slog.Error("trigger finalization failed", "event", event.EventID, "execution", executionID, "run", runID, "code", governance.Code(err))
	}
}

func (e *Engine) run(event eventhub.Event, policy Policy, executionID int64) {
	ctx, cancel := context.WithTimeout(context.Background(), e.timeout)
	defer cancel()
	principal, err := e.identity.PrincipalForBoundTask(ctx, event.TenantID, event.AccountID, event.IdentityBindingID)
	if err != nil {
		if ctx.Err() != nil {
			e.finish(ctx, event, executionID, Failed, "timeout", 0)
		} else {
			e.finish(ctx, event, executionID, Skipped, "forbidden", 0)
		}
		return
	}
	ctx = identity.WithPrincipal(ctx, principal)
	run, err := e.launcher.RunTrigger(ctx, harness.TriggerInput{
		ExecutionID: executionID, PolicyID: policy.ID, PolicyVersion: policy.Version,
		Instruction: policy.Instruction, Event: event,
	})
	var runID int64
	if run != nil {
		runID = run.ID
	}
	if err != nil {
		code, status := governance.Code(err), Failed
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			code = "timeout"
		} else if runID == 0 && (code == "unavailable" || code == "forbidden" || code == "unauthenticated") {
			status = Skipped
		}
		e.finish(ctx, event, executionID, status, code, runID)
		return
	}
	if run == nil || run.ID == 0 {
		e.finish(ctx, event, executionID, Failed, "internal", 0)
		return
	}
	// A trigger can hand off to an approval. The event list presents the
	// linked task's awaiting_approval status until that decision is made.
	if run.Status != harness.StatusCompleted && run.Status != harness.StatusAwaitingApproval {
		e.finish(ctx, event, executionID, Failed, run.ErrorCode, run.ID)
		return
	}
	e.finish(ctx, event, executionID, Completed, run.ErrorCode, run.ID)
}

func int8(value int64) pgtype.Int8 {
	if value == 0 {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: value, Valid: true}
}
