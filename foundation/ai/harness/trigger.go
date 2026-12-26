package harness

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"horizon/foundation/ai/configuration"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

// TriggerLease is carried by the trusted worker only. This is not a tool input.
type TriggerLease struct {
	Epoch, Revision int64
	Agent           configuration.EventAgentPin
	Policy          configuration.TriggerPolicy
}

// StartLeasedTrigger is the handoff from an expiring pre-start lease to one
// durable run. A stale attempt can neither create an orphan nor reach a model.
func (s *Store) StartLeasedTrigger(ctx context.Context, executionID int64, run Run, lease TriggerLease) (*Run, error) {
	if !s.Available() {
		return nil, contracts.Problem("unavailable")
	}
	if run.Origin != string(contracts.OriginEvent) || run.TriggerPolicy != lease.Policy.ID || run.CausationID != run.EventID || lease.Epoch < 1 {
		return nil, contracts.Problem("forbidden")
	}
	var started *Run
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		row, err := q.AITriggerFence(ctx, dbgen.AITriggerFenceParams{
			TenantID: run.TenantID, ID: executionID, PolicyID: run.TriggerPolicy, EventID: run.EventID,
			LeaseEpoch: lease.Epoch, DispositionRevision: lease.Revision, AccountID: run.AccountID, Binding: run.IdentityBindingID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return contracts.Problem("conflict")
		}
		if err != nil {
			return err
		}
		policy, err := configuration.PublishedPolicy(ctx, q, run.TenantID, row.PolicyTenant, run.TriggerPolicy, row.PolicyVersion, row.EventType, row.PolicyDigest)
		if err != nil {
			return err
		}
		pin, err := configuration.CurrentEventAgent(ctx, q, run.TenantID, run.TriggerPolicy)
		if err != nil {
			return err
		}
		if policy != lease.Policy || pin != lease.Agent || pin.Mode != row.AgentMode || pin.Ref != row.AgentRef || pin.Digest != row.AgentDigest {
			return contracts.Problem("conflict")
		}
		started, err = createRun(ctx, q, run)
		if err != nil {
			return err
		}
		n, err := q.AITriggerStartLeased(ctx, dbgen.AITriggerStartLeasedParams{TenantID: run.TenantID, ID: executionID, LeaseEpoch: lease.Epoch, DispositionRevision: lease.Revision, RunID: pgtype.Int8{Int64: started.ID, Valid: true}})
		if err == nil && n != 1 {
			return contracts.Problem("conflict")
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return started, nil
}
