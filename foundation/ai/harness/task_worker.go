package harness

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

// RunTaskResumptions reconciles source records independently of notifications.
// Expiry never depends on rollout. Only opted-in tenants can start new work.
func (s *Service) RunTaskResumptions(ctx context.Context) {
	if s.Core == nil || s.Core.Q == nil {
		return
	}
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := s.reconcileTasks(ctx); err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "AI task reconciliation failed", "code", governance.Code(err))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) reconcileTasks(ctx context.Context) error {
	if err := s.expireTaskWaits(ctx); err != nil {
		return err
	}
	tenants := s.Core.Options.TaskResumeTenants
	if len(tenants) == 0 {
		return nil
	}
	all := slices.Contains(tenants, "*")
	stalled, err := s.Core.Q.AIStalledTaskChildren(ctx, dbgen.AIStalledTaskChildrenParams{Tenants: tenants, AllTenants: all})
	if err != nil {
		return err
	}
	for _, row := range stalled {
		run, err := s.runs.Get(ctx, row.TenantID, row.AccountID, row.RunID)
		if err != nil {
			return err
		}
		if run.Status == StatusRunning {
			// An already reserved child is never re-run, even after a crash.
			if _, err = s.runs.failStalledApprovalContinuation(ctx, run, s.audit); err != nil {
				return err
			}
		}
	}
	for ctx.Err() == nil {
		claim, err := s.Core.Q.AIClaimReadyTask(ctx, dbgen.AIClaimReadyTaskParams{Tenants: tenants, AllTenants: all})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err = s.resumeClaim(ctx, claim); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func (s *Service) resumeClaim(ctx context.Context, claim dbgen.AIClaimReadyTaskRow) error {
	// Never restore or synthesize a login session, delegated token or
	// temporary grant. The same original subject and placement must exist.
	p, err := s.Core.Identity.PrincipalForBoundTask(ctx, claim.TenantID, claim.AccountID, claim.BindingID)
	if err == nil && (p.SubjectID != claim.SubjectID || p.Account.DepartmentID != claim.DepartmentID ||
		p.ActingOrganization.OrganizationID != claim.OrganizationID || p.ActingOrganization.Portal != claim.Portal) {
		err = contracts.Problem("context_changed")
	}
	if err == nil {
		var child *Run
		child, err = s.continueTask(identity.WithPrincipal(ctx, p), claim.RunID, claim.Attempts)
		if err == nil && child != nil {
			return nil
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	status, code := "needs_review", "context_changed"
	if err != nil {
		code = governance.Code(err)
		switch code {
		case "forbidden", "unauthenticated", "context_changed", "not_found":
			status = "blocked"
		}
	}
	// A racing foreground reservation, cancellation or newer lease wins.
	_, err = s.Core.Q.AIBlockClaimedTask(ctx, dbgen.AIBlockClaimedTaskParams{TenantID: claim.TenantID, RunID: claim.RunID, Attempts: claim.Attempts, Status: status, ErrorCode: code})
	return err
}
