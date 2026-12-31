package harness

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"horizon/foundation/ai/configuration"
	aicontext "horizon/foundation/ai/context"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

func moveJob(ctx context.Context, q *dbgen.Queries, change dbgen.AIJobTransitionParams) (dbgen.AIJobTransitionRow, error) {
	job, err := q.AIJobTransition(ctx, change)
	if errors.Is(err, pgx.ErrNoRows) {
		return job, contracts.Problem("conflict")
	}
	return job, err
}

func jobRun(ctx context.Context, q *dbgen.Queries, tenant string, accountID, id int64) (Run, error) {
	row, err := q.AIGetRun(ctx, dbgen.AIGetRunParams{TenantID: tenant, AccountID: accountID, ID: id})
	if err != nil {
		return Run{}, taskError(err)
	}
	run := runFromGetRow(row)
	run.TenantID = tenant
	return run, nil
}

// A new attempt has its own audit correlation. Keep only the immutable
// question, binding, model snapshot and job link, never a previous answer.
func newJobAttempt(ctx context.Context, q *dbgen.Queries, prior Run) (*Run, error) {
	trace := traceID()
	return createRun(ctx, q, Run{
		TenantID: prior.TenantID, AccountID: prior.AccountID, DepartmentID: prior.DepartmentID,
		IdentityBindingID: prior.IdentityBindingID, SessionID: prior.SessionID, Agent: prior.Agent, Model: prior.Model,
		InstructionVersion: prior.InstructionVersion, Question: prior.Question, Context: prior.Context,
		TraceID: trace, CorrelationID: trace, CausationID: prior.CausationID, Origin: prior.Origin,
	})
}

func stopJobRun(ctx context.Context, q *dbgen.Queries, tenant string, id int64) error {
	n, err := q.AIFinishRun(ctx, dbgen.AIFinishRunParams{TenantID: tenant, ID: id, Status: StatusCancelled, ErrorCode: "cancelled"})
	if err != nil {
		return err
	}
	if n != 1 {
		return contracts.Problem("conflict")
	}
	return q.AICancelTeam(ctx, dbgen.AICancelTeamParams{TenantID: tenant, RunID: id})
}

type teamJob struct {
	dbgen.AIJobClaimRow
	run Run
}

func (j teamJob) change(status string, runID int64) dbgen.AIJobTransitionParams {
	return dbgen.AIJobTransitionParams{ID: j.ID, TenantID: j.TenantID, RunID: j.RunID, Revision: j.Revision, PriorStatus: j.Status, NextStatus: status, NextRunID: runID}
}

func (j teamJob) finish(ctx context.Context, q *dbgen.Queries, status string) error {
	if _, err := moveJob(ctx, q, j.change(status, j.RunID)); err != nil {
		return err
	}
	if status == StatusCompleted {
		return nil
	}
	return q.AICancelTeam(ctx, dbgen.AICancelTeamParams{TenantID: j.TenantID, RunID: j.RunID})
}

// The row lock covers only the durable handoff. Recovery reconciles an
// already committed terminal run before considering a replacement attempt.
func (s *Service) claimJob(ctx context.Context) (teamJob, error) {
	var j teamJob
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		row, err := q.AIJobClaim(ctx)
		if err != nil {
			return err
		}
		j.AIJobClaimRow = row
		run, err := jobRun(ctx, q, row.TenantID, row.AccountID, row.RunID)
		if err != nil {
			return err
		}
		// IAM cancels the root even before first claim. Restoring membership
		// must never revive that attempt, including after a worker restart.
		if run.Status == StatusCancelled && (row.Status == jobQueued || run.ErrorCode == "membership_inactive") {
			return j.finish(ctx, q, StatusCancelled)
		}
		if row.Status == StatusRunning {
			switch run.Status {
			case StatusCompleted, StatusFailed:
				return j.finish(ctx, q, run.Status)
			case StatusRunning:
				if err = stopJobRun(ctx, q, row.TenantID, row.RunID); err != nil {
					return err
				}
			case StatusCancelled:
				if err = q.AICancelTeam(ctx, dbgen.AICancelTeamParams{TenantID: row.TenantID, RunID: row.RunID}); err != nil {
					return err
				}
			default:
				return contracts.Problem("conflict")
			}
			next, err := newJobAttempt(ctx, q, run)
			if err != nil {
				return err
			}
			run = *next
		}
		active, err := moveJob(ctx, q, j.change(StatusRunning, run.ID))
		if err != nil {
			return err
		}
		j.run, j.Revision, j.Status, j.RunID = run, active.Revision, active.Status, run.ID
		return nil
	})
	return j, err
}

// RunTeamJobs processes only workbench jobs. A lease is renewed while the
// read-only team is active and fenced by revision across processes.
func (s *Service) RunTeamJobs(ctx context.Context) {
	if s.Core == nil || s.Pool == nil {
		return
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		job, err := s.claimJob(ctx)
		if err == nil {
			if job.run.ID != 0 {
				s.workJob(ctx, job)
			}
			continue
		}
		if !errors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil {
			slog.ErrorContext(ctx, "Claim AI team job", "code", governance.Code(err))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) workJob(ctx context.Context, j teamJob) {
	work, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.executeJob(work, j) }()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case err := <-done:
			write, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer stop()
			if ctx.Err() != nil {
				err = s.Q.AIJobRelease(write, dbgen.AIJobReleaseParams{TenantID: j.TenantID, ID: j.ID, Revision: j.Revision})
			} else {
				err = s.settleJob(write, j, err)
			}
			if err != nil && governance.Code(err) != "conflict" {
				slog.ErrorContext(write, "Settle AI team job", "code", governance.Code(err))
			}
			return
		case <-ticker.C:
			if ctx.Err() != nil {
				continue
			}
			active, err := s.Q.AIJobHeartbeat(ctx, dbgen.AIJobHeartbeatParams{TenantID: j.TenantID, ID: j.ID, Revision: j.Revision})
			if !active || err != nil {
				cancel()
			}
			if err != nil {
				if !errors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil {
					slog.ErrorContext(ctx, "Renew AI job lease", "code", governance.Code(err))
				}
				<-done
				return
			}
		}
	}
}

type jobActiveKey struct{}

func teamJobTool(d contracts.Definition) bool {
	return d.ReadOnly && d.Kind != contracts.KindExternal
}

func checkJobActive(ctx context.Context) error {
	if check, ok := ctx.Value(jobActiveKey{}).(func(context.Context) error); ok {
		return check(ctx)
	}
	return nil
}

func (s *Service) executeJob(ctx context.Context, j teamJob) error {
	p, err := s.Identity.PrincipalForBoundTask(ctx, j.TenantID, j.AccountID, j.BindingID)
	if err != nil {
		return err
	}
	if p.SubjectID != j.SubjectID || p.Account.DepartmentID != j.DepartmentID || p.ActingOrganization.OrganizationID != j.OrganizationID ||
		p.ActingOrganization.Portal != j.Portal || p.IdentityBindingID != j.BindingID || !p.Can("assistant:use") {
		return contracts.Problem("forbidden")
	}
	ctx = identity.WithPrincipal(ctx, p)
	var pin aicontext.Context
	if json.Unmarshal(j.run.Context, &pin) != nil || pin.AgentRef != j.run.Agent+"@"+j.run.InstructionVersion {
		return contracts.Problem("context_changed")
	}
	profile, ok, err := configuration.ResolveAgent(ctx, s.Core, j.TenantID, "", pin.AgentRef)
	if err != nil {
		return err
	}
	if !ok || len(profile.SubAgents) == 0 || len(profile.SubAgents) != len(pin.TeamModels) || pin.Collaboration != profile.Collaboration {
		return contracts.Problem("context_changed")
	}
	cfg, err := s.ResolveAgentModel(ctx, p, governance.ModelWorkspace, profile.ModelProfile)
	if err != nil {
		return err
	}
	if !cfg.Enabled || !cfg.Configured() {
		return contracts.Problem("unavailable")
	}
	if modelConfiguration(cfg) != pin.ModelConfiguration {
		return contracts.Problem("context_changed")
	}
	block, err := s.managedContext(ctx, s.contextOf(ctx, p, aicontext.Page{}, nil), profile, true)
	if err != nil {
		return err
	}
	block.AgentRef, block.Collaboration, block.TeamModels = pin.AgentRef, pin.Collaboration, pin.TeamModels
	ctx = context.WithValue(ctx, jobActiveKey{}, func(ctx context.Context) error {
		active, err := s.Q.AIJobActive(ctx, dbgen.AIJobActiveParams{TenantID: j.TenantID, ID: j.ID, Revision: j.Revision, RunID: j.RunID})
		if err != nil {
			return err
		}
		if !active {
			return context.Canceled
		}
		return nil
	})
	_, err = s.runTeamJob(ctx, p, cfg, &j.run, block, &profile)
	return err
}

func (s *Service) settleJob(ctx context.Context, j teamJob, cause error) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		run, err := q.AIJobLockResult(ctx, dbgen.AIJobLockResultParams{TenantID: j.TenantID, ID: j.ID, Revision: j.Revision, RunID: j.RunID})
		if errors.Is(err, pgx.ErrNoRows) {
			return contracts.Problem("conflict")
		}
		if err != nil {
			return err
		}
		switch run.Status {
		case StatusCompleted, StatusFailed:
			return j.finish(ctx, q, run.Status)
		case StatusCancelled:
			if run.ErrorCode == "membership_inactive" {
				return j.finish(ctx, q, StatusCancelled)
			}
			// A worker deadline remains a retryable failure.
		case StatusRunning:
			if cause == nil {
				return contracts.Problem("conflict")
			}
			// A preflight failure did not reach the harness.
			if _, err = q.AIFinishRun(ctx, dbgen.AIFinishRunParams{TenantID: j.TenantID, ID: j.RunID, Status: StatusFailed, ErrorCode: governance.Code(cause)}); err != nil {
				return err
			}
		default:
			return contracts.Problem("conflict")
		}
		return j.finish(ctx, q, StatusFailed)
	})
}
