package triggers

import (
	"context"
	"errors"
	"time"

	"horizon/foundation/ai/harness"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

func (w *Queue) renew(ctx context.Context, q *dbgen.Queries, job *delivery) error {
	if job.execution == 0 {
		return one(q.CapDeliveryRenew(ctx, dbgen.CapDeliveryRenewParams{TenantID: job.event.TenantID, EventID: job.event.EventID,
			ConsumerKey: cleanupKey, LeaseEpoch: job.epoch, LeaseMs: w.settings.Lease.Milliseconds()}))
	}
	return one(q.AITriggerRenew(ctx, dbgen.AITriggerRenewParams{TenantID: job.event.TenantID, ID: job.execution, LeaseEpoch: job.epoch,
		DispositionRevision: job.revision, LeaseMs: w.settings.Lease.Milliseconds()}))
}

func (w *Queue) execute(parent context.Context, job *delivery) error {
	ctx, cancel := context.WithTimeout(parent, w.settings.Timeout)
	defer cancel()
	q := dbgen.New(w.pool)
	event := job.event
	var run *harness.Run
	var err error
	if job.execution == 0 {
		if err = w.renew(ctx, q, job); err != nil {
			return err
		}
		err = w.cleaner.CleanupPreviousVersion(ctx, event)
	} else {
		var p *identity.Principal
		p, err = w.identity.PrincipalForBoundTask(ctx, event.TenantID, event.AccountID, event.IdentityBindingID)
		if err == nil {
			if err = w.renew(ctx, q, job); err != nil {
				return err
			}
			policy := job.lease.Policy
			run, err = w.launcher.RunTrigger(identity.WithPrincipal(ctx, p), harness.TriggerInput{
				Lease: &job.lease, ExecutionID: job.execution, PolicyID: policy.ID, PolicyVersion: policy.Version, Instruction: policy.Instruction, Event: event,
			})
		}
	}
	// The launcher may have returned after its deadline, or lost the response.
	// Settlement is conditional even with a fresh local database timeout.
	write, stop := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
	defer stop()
	if run != nil && run.ID != 0 {
		if job.execution == 0 || run.TenantID != event.TenantID || run.EventID != event.EventID || run.TriggerPolicy != job.lease.Policy.ID {
			return contracts.Problem("conflict")
		}
		_, reconcileErr := q.AITriggerReconcileLeased(write, dbgen.AITriggerReconcileLeasedParams{TenantID: event.TenantID, OnlyRun: run.ID})
		return errors.Join(err, reconcileErr)
	}
	if err == nil && job.execution == 0 {
		return w.settle(write, q, job, "", false)
	}
	if err == nil {
		return w.settle(write, q, job, "run_missing", false)
	}
	if parent.Err() != nil {
		return parent.Err()
	}
	if errors.Is(err, context.Canceled) {
		return w.settle(write, q, job, "cancelled", true)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return w.settle(write, q, job, "timeout", true)
	}
	switch governance.Code(err) {
	case "forbidden", "unauthenticated":
		return w.settle(write, q, job, "forbidden", false)
	case "invalid":
		return w.settle(write, q, job, "invalid", false)
	case "conflict", "not_found":
		return w.settle(write, q, job, "source_changed", false)
	case "unavailable":
		return w.settle(write, q, job, "unavailable", true)
	}
	// Unknown vector-client errors can only repeat the exact old generation.
	// Unknown AI outcomes must not be reissued.
	if job.execution == 0 {
		return w.settle(write, q, job, "cleanup_failed", true)
	}
	return w.settle(write, q, job, "unconfirmed", false)
}

// settle never accepts a running AI task. Once a task has been bound, only
// reconciliation against that task can report a terminal outcome.
func (w *Queue) settle(ctx context.Context, q *dbgen.Queries, job *delivery, reason string, retry bool) error {
	retry = retry && job.attempt < w.settings.MaxAttempts
	var delay int64
	if retry {
		delay = w.settings.delay(job.attempt)
	}
	if job.execution == 0 {
		status := "completed"
		if retry {
			status = "retry"
		} else if reason != "" {
			status = "quarantined"
		}
		return one(q.CapDeliverySettle(ctx, dbgen.CapDeliverySettleParams{TenantID: job.event.TenantID, EventID: job.event.EventID,
			ConsumerKey: cleanupKey, LeaseEpoch: job.epoch, Status: status, LastErrorCode: reason, DelayMs: delay}))
	}
	status, review := Failed, reason
	if retry {
		status, review = Queued, ""
	} else if reason == "forbidden" || reason == "policy_disabled" {
		status = Skipped
	}
	return one(q.AITriggerSettleClaim(ctx, dbgen.AITriggerSettleClaimParams{TenantID: job.event.TenantID, ID: job.execution,
		LeaseEpoch: job.epoch, DispositionRevision: job.revision, Status: status, ErrorCode: reason, Reason: review, DelayMs: delay}))
}
