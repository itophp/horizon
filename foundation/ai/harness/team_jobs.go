package harness

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"horizon/foundation/ai/configuration"
	aicontext "horizon/foundation/ai/context"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

const (
	jobName   = "ai_job"
	jobStart  = "ai.job.start"
	jobCancel = "ai.job.cancel"
	jobRetry  = "ai.job.retry"
	jobQueued = "queued"
)

func jobSchema(detail bool) *contracts.Schema {
	fields := map[string]*contracts.Schema{
		"jobId": taskID(), "runId": taskID(), "revision": taskID(), "attempts": contracts.Int(0, 1<<31-1),
		"sessionId": contracts.Text(), "agentRef": contracts.Text(), "agentName": contracts.Text(),
		"status": contracts.Text(), "createdAt": contracts.Text(), "updatedAt": contracts.Text(), "errorCode": contracts.Text(),
	}
	required := []string{"jobId", "runId", "revision", "attempts", "sessionId", "agentRef", "agentName", "status", "createdAt", "updatedAt"}
	if detail {
		fields["question"], fields["answer"] = contracts.Text(), contracts.Text()
		required = append(required, "question")
	}
	return contracts.Object(fields, required...)
}

func (m *TaskModule) jobEntries() []registry.Entry {
	base := func(name, title, desc string, input *contracts.Schema) contracts.Definition {
		return contracts.Definition{
			Name: name, Version: taskVersion, Title: title, Description: desc, Domain: "ai", Entity: jobName, Authorization: contracts.AuthorizationAuthenticated,
			Layer: contracts.LayerAtomic, Executor: "go:" + name, Input: input, Approval: contracts.ApprovalAuto,
			AllowedOrigins: []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent},
			Tags:           []string{contracts.TagSessionRequired, contracts.OrganizationScopedTag, contracts.TagAssistantRequired},
		}
	}
	read := func(d contracts.Definition, output *contracts.Schema) registry.Entry {
		d.ReadOnly, d.TransientResult, d.Risk, d.Output = true, true, contracts.RiskLow, output
		return registry.Entry{Definition: d, Handler: contracts.Handler{Execute: m.readJobs}}
	}
	write := func(d contracts.Definition, event string, handler contracts.Handler) registry.Entry {
		if d.Name == jobStart || d.Name == jobRetry {
			// Launching a new model run requires an explicit user submission.
			d.AllowedOrigins = []contracts.Origin{contracts.OriginHumanUI}
		}
		d.Risk, d.Effect = contracts.RiskMedium, contracts.EffectIrreversible
		d.Idempotency = contracts.Idempotency{Required: true, Scope: "tenant+account+key"}
		d.SuccessEvents = []string{event}
		d.Output = contracts.Object(map[string]*contracts.Schema{"jobId": taskID(), "revision": taskID(), "status": contracts.Text()}, "jobId", "revision", "status")
		return registry.Entry{Definition: d, Handler: handler}
	}
	change := contracts.Object(map[string]*contracts.Schema{"jobId": taskID(), "revision": taskID()}, "jobId", "revision")
	return []registry.Entry{
		write(base(jobStart, "Queue a team job", "Run a published team in read-only mode in my workbench conversation.", contracts.Object(map[string]*contracts.Schema{
			"agentRef": contracts.Str(1, 75), "question": contracts.Str(1, maxQuestionRunes), "sessionId": contracts.Str(1, maxSessionRunes),
		}, "agentRef", "question", "sessionId")), "ai.job.queued", contracts.Handler{ExecuteTx: m.startJob}),
		read(base("ai.job.list", "List my team jobs", "List background team jobs visible to my current identity.", contracts.Object(map[string]*contracts.Schema{
			"limit": contracts.Int(1, 50), "beforeId": taskID(),
		})), contracts.Object(map[string]*contracts.Schema{"items": {Type: "array", Items: jobSchema(false)}, "nextBeforeId": taskID()}, "items")),
		read(base("ai.job.get", "Get my team job", "Read the status and result of one job in my current identity.", contracts.Object(map[string]*contracts.Schema{"jobId": taskID()}, "jobId")), jobSchema(true)),
		write(base(jobCancel, "Cancel my team job", "Stop a queued or running job and its active branches.", change), "ai.job.cancelled", contracts.Handler{ExecuteTx: m.cancelJob}),
		write(base(jobRetry, "Retry my team job", "Queue a new read-only attempt for a failed job with its pinned team.", change), "ai.job.retried", contracts.Handler{ExecuteTx: m.retryJob}),
	}
}

func teamOwner(ctx context.Context) (*identity.Principal, error) {
	p, err := taskOwner(ctx)
	if err != nil {
		return nil, err
	}
	if p.TokenHash == "" {
		return nil, contracts.Problem("forbidden")
	}
	return p, nil
}

func jobResult(id, revision int64, status, event string) contracts.Output {
	return contracts.Output{Data: map[string]any{"jobId": id, "revision": revision, "status": status},
		Events: []contracts.Event{{Type: event, AggregateType: jobName, AggregateID: strconv.FormatInt(id, 10)}}}
}

// Queue and create the visible root in one transaction. No model, Gateway or
// external tool is invoked while the job and conversation are being locked.
func (m *TaskModule) startJob(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	p, err := teamOwner(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	var arg struct{ Question, SessionID, AgentRef string }
	if err = contracts.Bind(in, &arg); err != nil {
		return contracts.Output{}, err
	}
	arg.Question, arg.SessionID = strings.TrimSpace(arg.Question), strings.TrimSpace(arg.SessionID)
	if arg.Question == "" {
		return contracts.Output{}, contracts.Invalid("required", "question", "")
	}
	if arg.SessionID == "" {
		return contracts.Output{}, contracts.Invalid("required", "sessionId", "")
	}
	q := dbgen.New(tx)
	if strings.HasPrefix(arg.SessionID, automationSessionPrefix) {
		if _, err = ownedConversation(ctx, q, p, arg.SessionID); err != nil {
			return contracts.Output{}, err
		}
	}
	profile, _, err := configuration.ResolveAgentTx(ctx, q, p.TenantID, "", arg.AgentRef)
	if err != nil {
		return contracts.Output{}, err
	}
	if profile.SceneOnly {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	if len(profile.SubAgents) == 0 {
		return contracts.Output{}, contracts.Invalid("agent_team_required", "agentRef", "")
	}
	cfg, pins, err := pinTeam(ctx, m.Core, q, p.TenantID, profile)
	if err != nil {
		return contracts.Output{}, err
	}
	block := aicontext.Context{AgentRef: profile.Ref(), Collaboration: profile.Collaboration, TeamModels: pins}
	run, err := createRun(ctx, q, newRun(p, cfg, StartInput{
		Agent: &profile, Question: arg.Question, SessionID: arg.SessionID, Origin: contracts.OriginAutomation,
		Block: block, TraceID: traceID(), CausationID: "job:" + traceID(),
	}))
	if err != nil {
		return contracts.Output{}, err
	}
	name := profile.Name
	if name == "" {
		name = profile.ID
	}
	job, err := q.AIJobStart(ctx, dbgen.AIJobStartParams{
		TenantID: p.TenantID, AccountID: p.Account.ID, SubjectID: p.SubjectID, DepartmentID: p.Account.DepartmentID,
		BindingID: p.IdentityBindingID, OrganizationID: p.ActingOrganization.OrganizationID, Portal: p.ActingOrganization.Portal,
		CausationID: run.CausationID, AgentName: name, RunID: run.ID,
	})
	if err != nil {
		return contracts.Output{}, err
	}
	return jobResult(job.ID, job.Revision, job.Status, "ai.job.queued"), nil
}

type jobQuery struct {
	JobID, Revision, BeforeID int64
	Limit                     int32
}

func jobScope(p *identity.Principal, arg jobQuery) dbgen.AIJobListParams {
	return dbgen.AIJobListParams{
		TenantID: p.TenantID, AccountID: p.Account.ID, SubjectID: p.SubjectID, DepartmentID: p.Account.DepartmentID,
		BindingID: p.IdentityBindingID, OrganizationID: p.ActingOrganization.OrganizationID, Portal: p.ActingOrganization.Portal,
		JobID: arg.JobID, BeforeID: arg.BeforeID, MaxRows: arg.Limit + 1,
	}
}

func (m *TaskModule) readJobs(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, err := teamOwner(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	arg := jobQuery{Limit: 20}
	if err = contracts.Bind(in, &arg); err != nil {
		return contracts.Output{}, err
	}
	rows, err := m.Core.Q.AIJobList(ctx, jobScope(p, arg))
	if err != nil {
		return contracts.Output{}, err
	}
	items := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		item := map[string]any{
			"jobId": r.ID, "runId": r.RunID, "revision": r.Revision, "attempts": r.Attempts, "status": r.Status,
			"agentRef": r.AgentRef, "agentName": r.AgentName, "sessionId": r.SessionID,
			"createdAt": r.CreatedAt.Time.UTC().Format(time.RFC3339), "updatedAt": r.UpdatedAt.Time.UTC().Format(time.RFC3339),
		}
		if r.ErrorCode != "" {
			item["errorCode"] = r.ErrorCode
		}
		if arg.JobID > 0 {
			item["question"] = r.Question
			if r.Status == StatusCompleted {
				item["answer"] = r.Answer
			}
			return contracts.Output{Data: item}, nil
		}
		items = append(items, item)
	}
	if arg.JobID > 0 {
		return contracts.Output{}, contracts.Problem("not_found")
	}
	data := map[string]any{"items": items}
	if len(items) > int(arg.Limit) {
		data["items"] = items[:arg.Limit]
		data["nextBeforeId"] = rows[arg.Limit-1].ID
	}
	return contracts.Output{Data: data}, nil
}

func jobChange(ctx context.Context, q *dbgen.Queries, in contracts.Input) (dbgen.AIJobTransitionParams, error) {
	p, err := teamOwner(ctx)
	if err != nil {
		return dbgen.AIJobTransitionParams{}, err
	}
	var arg jobQuery
	if err = contracts.Bind(in, &arg); err != nil {
		return dbgen.AIJobTransitionParams{}, err
	}
	rows, err := q.AIJobList(ctx, jobScope(p, arg))
	if err != nil {
		return dbgen.AIJobTransitionParams{}, err
	}
	if len(rows) == 0 {
		return dbgen.AIJobTransitionParams{}, contracts.Problem("not_found")
	}
	r := rows[0]
	if r.Revision != arg.Revision {
		return dbgen.AIJobTransitionParams{}, contracts.Problem("conflict")
	}
	return dbgen.AIJobTransitionParams{ID: r.ID, Revision: r.Revision, TenantID: p.TenantID, RunID: r.RunID, NextRunID: r.RunID, PriorStatus: r.Status}, nil
}

func (m *TaskModule) cancelJob(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	q := dbgen.New(tx)
	change, err := jobChange(ctx, q, in)
	if err != nil {
		return contracts.Output{}, err
	}
	if change.PriorStatus != jobQueued && change.PriorStatus != StatusRunning {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	change.NextStatus = StatusCancelled
	job, err := moveJob(ctx, q, change)
	if err != nil {
		return contracts.Output{}, err
	}
	if err = stopJobRun(ctx, q, change.TenantID, change.RunID); err != nil {
		return contracts.Output{}, err
	}
	return jobResult(job.ID, job.Revision, job.Status, "ai.job.cancelled"), nil
}

func (m *TaskModule) retryJob(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	q := dbgen.New(tx)
	change, err := jobChange(ctx, q, in)
	if err != nil {
		return contracts.Output{}, err
	}
	if change.PriorStatus != StatusFailed {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	p, err := identity.Current(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	prior, err := jobRun(ctx, q, change.TenantID, p.Account.ID, change.RunID)
	if err != nil {
		return contracts.Output{}, err
	}
	next, err := newJobAttempt(ctx, q, prior)
	if err != nil {
		return contracts.Output{}, err
	}
	change.NextRunID, change.NextStatus = next.ID, jobQueued
	job, err := moveJob(ctx, q, change)
	if err != nil {
		return contracts.Output{}, err
	}
	return jobResult(job.ID, job.Revision, job.Status, "ai.job.retried"), nil
}
