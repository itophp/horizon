package harness

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"horizon/foundation/kernel/audit"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store owns the AI task record. Business calls live in the invocation audit; a
// task is joined to them by correlation id.
type Store struct{ pool *pgxpool.Pool }

// NewStore builds the store. A nil pool keeps the API bootable without a
// database while every agent operation reports unavailable.
func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// Available reports whether state can be written.
func (s *Store) Available() bool { return s != nil && s.pool != nil }

// Start writes the task header before the model is called.
func (s *Store) Start(ctx context.Context, run Run) (*Run, error) {
	if !s.Available() {
		return nil, contracts.Problem("unavailable")
	}
	return createRun(ctx, dbgen.New(s.pool), run)
}

// StartTrigger links the queued claim before any model or tool can run.
// A lost claim rolls back the task header as well.
func (s *Store) StartTrigger(ctx context.Context, executionID int64, run Run) (*Run, error) {
	if !s.Available() {
		return nil, contracts.Problem("unavailable")
	}
	var started *Run
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		var err error
		started, err = createRun(ctx, q, run)
		if err != nil {
			return err
		}
		n, err := q.AITriggerExecutionStart(ctx, dbgen.AITriggerExecutionStartParams{
			TenantID: run.TenantID, ID: executionID, PolicyID: run.TriggerPolicy, EventID: run.EventID,
			RunID: pgtype.Int8{Int64: started.ID, Valid: true},
		})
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

func createRun(ctx context.Context, queries *dbgen.Queries, run Run) (*Run, error) {
	contextDocument := run.Context
	if len(contextDocument) == 0 {
		contextDocument = json.RawMessage(`{}`)
	}
	row, err := queries.AICreateRun(ctx, dbgen.AICreateRunParams{
		TenantID: run.TenantID, AccountID: run.AccountID, DepartmentID: run.DepartmentID,
		SubjectID: run.taskSubject, OrganizationID: run.taskOrganization, Portal: run.taskPortal, RootRunID: run.taskRoot, ParentRunID: run.taskParent,
		IdentityBindingID: run.IdentityBindingID,
		SessionID:         run.SessionID, ConversationTitle: run.ConversationTitle, Agent: run.Agent, Model: run.Model,
		InstructionVersion: run.InstructionVersion, Question: run.Question,
		TraceID: run.TraceID, Context: contextDocument, Origin: run.Origin,
		CorrelationID: run.CorrelationID, CausationID: run.CausationID,
		TriggerDepth: int32(run.TriggerDepth), TriggerPolicy: run.TriggerPolicy, EventID: run.EventID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, contracts.Problem("not_found")
	}
	if err != nil {
		return nil, err
	}
	run.ID = row.ID
	run.CreatedAt = row.CreatedAt.Time
	run.Status = StatusRunning
	run.Context = contextDocument
	return &run, nil
}

func (s *Store) reserveApprovalContinuation(ctx context.Context, p *identity.Principal, plan *taskPlan, parent *Run, params dbgen.AIFindApprovalContinuationParams, next Run) (*Run, int64, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	q := dbgen.New(tx)
	if _, err = q.AILockApprovalParent(ctx, dbgen.AILockApprovalParentParams{
		TenantID: parent.TenantID, AccountID: parent.AccountID, ID: parent.ID,
	}); err != nil {
		return nil, 0, err
	}
	id, err := q.AIFindApprovalContinuation(ctx, params)
	if err == nil {
		return nil, id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, err
	}
	if err = s.bindTaskChild(ctx, q, p, parent, &next, plan); err != nil {
		return nil, 0, err
	}
	run, err := createRun(ctx, q, next)
	if err != nil {
		return nil, 0, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, 0, err
	}
	return run, 0, nil
}

func (s *Store) failStalledApprovalContinuation(ctx context.Context, run *Run, auditStore *audit.Store) (*Run, error) {
	err := s.finish(ctx, run.TenantID, run.ID, Result{
		Status: StatusFailed, ErrorCode: "unavailable", Duration: time.Since(run.CreatedAt),
	}, true)
	if err != nil {
		return nil, err
	}
	stored, err := s.Get(ctx, run.TenantID, run.AccountID, run.ID)
	if err != nil {
		return nil, err
	}
	AttachInvocations(ctx, auditStore, stored)
	return stored, nil
}

// Finish closes a task.
func (s *Store) Finish(ctx context.Context, tenant string, id int64, result Result) error {
	return s.finish(ctx, tenant, id, result, false)
}

func (s *Store) finish(ctx context.Context, tenant string, id int64, result Result, stalled bool) error {
	if !s.Available() {
		return contracts.Problem("unavailable")
	}
	params := dbgen.AIFinishRunParams{
		Stalled:  stalled,
		TenantID: tenant, ID: id, Status: result.Status, Answer: result.Answer,
		ErrorCode: result.ErrorCode, ToolCalls: int32(result.ToolCalls),
		PromptTokens: int32(result.PromptTokens), CompletionTokens: int32(result.CompletionTokens),
		DurationMs: int32(result.Duration.Milliseconds()),
	}
	if result.Issue == nil || (result.Status != StatusFailed && result.Status != StatusCancelled) {
		_, err := dbgen.New(s.pool).AIFinishRun(ctx, params)
		return err
	}
	raw, err := json.Marshal(result.Issue)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	q := dbgen.New(tx)
	updated, err := q.AIFinishRun(ctx, params)
	if err != nil {
		return err
	}
	if updated > 0 {
		n, err := q.AISetRunFailureIssue(ctx, dbgen.AISetRunFailureIssueParams{TenantID: tenant, RunID: id, Issue: raw})
		if err != nil {
			return err
		}
		if n != 1 {
			return errors.New("AI run failure event missing after terminal transition")
		}
	}
	return tx.Commit(ctx)
}

// List returns the caller's own tasks, newest first.
func (s *Store) List(ctx context.Context, tenant string, accountID int64, limit int) ([]Run, error) {
	if !s.Available() {
		return nil, contracts.Problem("unavailable")
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := dbgen.New(s.pool).AIListRuns(ctx, dbgen.AIListRunsParams{TenantID: tenant, AccountID: accountID, MaxRows: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]Run, 0, len(rows))
	for _, row := range rows {
		run := runFromListRow(row)
		if err := json.Unmarshal(row.Issue, &run.Issue); err != nil {
			return nil, err
		}
		run.TenantID = tenant
		out = append(out, run)
	}
	return out, nil
}

func conversationScope(p *identity.Principal, sessionID string, limit int) dbgen.AIListConversationsParams {
	return dbgen.AIListConversationsParams{
		TenantID: p.TenantID, AccountID: p.Account.ID, SessionID: sessionID, MaxRows: int32(limit),
		DepartmentID: p.Account.DepartmentID, BindingID: p.IdentityBindingID, SubjectID: p.SubjectID,
		OrganizationID: p.ActingOrganization.OrganizationID, Portal: p.ActingOrganization.Portal,
	}
}

// ListConversations groups visible runs by session, newest first.
func (s *Store) ListConversations(ctx context.Context, p *identity.Principal, limit int) ([]Conversation, error) {
	if !s.Available() {
		return nil, contracts.Problem("unavailable")
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := dbgen.New(s.pool).AIListConversations(ctx, conversationScope(p, "", limit))
	if err != nil {
		return nil, err
	}
	out := make([]Conversation, 0, len(rows))
	for _, row := range rows {
		out = append(out, conversationFromListRow(row))
	}
	return out, nil
}

// Session-wide changes cannot affect another binding's private handoffs.
func ownedConversation(ctx context.Context, q *dbgen.Queries, p *identity.Principal, sessionID string) (Conversation, error) {
	rows, err := q.AIListConversations(ctx, conversationScope(p, sessionID, 1))
	if err != nil {
		return Conversation{}, err
	}
	if len(rows) == 0 {
		return Conversation{}, contracts.Problem("not_found")
	}
	return conversationFromListRow(rows[0]), nil
}

func (s *Store) Conversation(ctx context.Context, p *identity.Principal, sessionID string) (Conversation, error) {
	if !s.Available() {
		return Conversation{}, contracts.Problem("unavailable")
	}
	return ownedConversation(ctx, dbgen.New(s.pool), p, sessionID)
}

// Rename stores the owner's title for a conversation. The first run keeps
// working when the row is absent: the title is derived again.
func (s *Store) Rename(ctx context.Context, tenant string, accountID int64, sessionID, title string) error {
	if !s.Available() {
		return contracts.Problem("unavailable")
	}
	return dbgen.New(s.pool).AIRenameConversation(ctx, dbgen.AIRenameConversationParams{
		TenantID: tenant, AccountID: accountID, SessionID: sessionID, Title: title,
	})
}

// SetArchived marks a conversation archived or restores it.
func (s *Store) SetArchived(ctx context.Context, tenant string, accountID int64, sessionID string, archived bool) error {
	if !s.Available() {
		return contracts.Problem("unavailable")
	}
	return dbgen.New(s.pool).AISetConversationArchived(ctx, dbgen.AISetConversationArchivedParams{
		TenantID: tenant, AccountID: accountID, SessionID: sessionID, Archived: archived,
	})
}

// ListSession returns the tasks of one conversation in the order they happened.
func (s *Store) ListSession(ctx context.Context, tenant string, accountID int64, sessionID string, throughID int64, limit int) ([]Run, error) {
	if !s.Available() {
		return nil, contracts.Problem("unavailable")
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := dbgen.New(s.pool).AIListSessionRuns(ctx, dbgen.AIListSessionRunsParams{
		TenantID: tenant, AccountID: accountID, SessionID: sessionID, ThroughID: throughID, MaxRows: int32(limit),
	})
	if err != nil {
		return nil, err
	}
	out := make([]Run, 0, len(rows))
	for _, row := range rows {
		run := runFromSessionRow(row)
		if err := json.Unmarshal(row.Issue, &run.Issue); err != nil {
			return nil, err
		}
		run.TenantID = tenant
		out = append(out, run)
	}
	slices.Reverse(out)
	return out, nil
}

// Get returns one task owned by the caller.
func (s *Store) Get(ctx context.Context, tenant string, accountID, id int64) (*Run, error) {
	if !s.Available() {
		return nil, contracts.Problem("unavailable")
	}
	row, err := dbgen.New(s.pool).AIGetRun(ctx, dbgen.AIGetRunParams{TenantID: tenant, AccountID: accountID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, contracts.Problem("not_found")
	}
	if err != nil {
		return nil, err
	}
	run := runFromGetRow(row)
	if err := json.Unmarshal(row.Issue, &run.Issue); err != nil {
		return nil, err
	}
	run.TenantID = tenant
	return &run, nil
}

// AttachInvocations joins the task with the business calls it caused.
func AttachInvocations(ctx context.Context, store *audit.Store, run *Run) {
	if store == nil || run == nil {
		return
	}
	correlation := run.CorrelationID
	if correlation == "" {
		correlation = run.TraceID
	}
	if correlation == "" {
		return
	}
	invocations, err := store.ListByCorrelation(ctx, run.TenantID, correlation)
	if err != nil {
		return
	}
	run.Invocations = invocations
	settleWaiting(run)
}

func invocationPending(status string) bool {
	return status == string(contracts.StatusAwaitingApproval) || status == string(contracts.StatusExecuting) || status == "running"
}

func settleWaiting(run *Run) {
	// Settled business calls release the waiting projection; business failures
	// stay on invocations and never rewrite a successfully completed AI reply.
	if run.Status == StatusAwaitingApproval && len(run.Invocations) > 0 {
		for _, invocation := range run.Invocations {
			if invocationPending(invocation.Status) {
				return
			}
		}
		run.Status = StatusCompleted
	}
}

// Summary returns the tenant level evaluation snapshot.
func (s *Store) Summary(ctx context.Context, tenant string) (dbgen.AIEvaluationRow, error) {
	if !s.Available() {
		return dbgen.AIEvaluationRow{}, contracts.Problem("unavailable")
	}
	return dbgen.New(s.pool).AIEvaluation(ctx, tenant)
}

func conversationFromListRow(row dbgen.AIListConversationsRow) Conversation {
	return Conversation{
		SessionID: row.SessionID, Title: row.Title, AutomationAt: row.AutomationAt.Time,
		MessageCount: int(row.MessageCount), UpdatedAt: row.UpdatedAt.Time, Archived: row.Archived,
	}
}

func runFromListRow(row dbgen.AIListRunsRow) Run {
	return Run{
		ID: row.ID, AccountID: row.AccountID, DepartmentID: row.DepartmentID, SessionID: row.SessionID,
		Agent: row.Agent, Model: row.Model, InstructionVersion: row.InstructionVersion,
		Question: row.Question, Answer: row.Answer, Status: row.Status, ErrorCode: row.ErrorCode,
		ToolCalls: int(row.ToolCalls), PromptTokens: int(row.PromptTokens), CompletionTokens: int(row.CompletionTokens),
		Duration: time.Duration(row.DurationMs) * time.Millisecond, TraceID: row.TraceID,
		Origin: row.Origin, CorrelationID: row.CorrelationID, CausationID: row.CausationID,
		TriggerDepth: int(row.TriggerDepth), TriggerPolicy: row.TriggerPolicy, EventID: row.EventID,
		Context: json.RawMessage(row.Context), CreatedAt: row.CreatedAt.Time, FinishedAt: row.FinishedAt.Time,
	}
}

func runFromSessionRow(row dbgen.AIListSessionRunsRow) Run {
	return Run{
		ID: row.ID, AccountID: row.AccountID, DepartmentID: row.DepartmentID, SessionID: row.SessionID,
		IdentityBindingID: row.IdentityBindingID,
		Agent:             row.Agent, Model: row.Model, InstructionVersion: row.InstructionVersion,
		Question: row.Question, HasAttachment: row.HasAttachment, Answer: row.Answer, Status: row.Status, ErrorCode: row.ErrorCode,
		ToolCalls: int(row.ToolCalls), PromptTokens: int(row.PromptTokens), CompletionTokens: int(row.CompletionTokens),
		Duration: time.Duration(row.DurationMs) * time.Millisecond, TraceID: row.TraceID,
		Origin: row.Origin, CorrelationID: row.CorrelationID, CausationID: row.CausationID,
		TriggerDepth: int(row.TriggerDepth), TriggerPolicy: row.TriggerPolicy, EventID: row.EventID,
		Context: json.RawMessage(row.Context), CreatedAt: row.CreatedAt.Time, FinishedAt: row.FinishedAt.Time,
	}
}

func runFromGetRow(row dbgen.AIGetRunRow) Run {
	return Run{
		ID: row.ID, AccountID: row.AccountID, DepartmentID: row.DepartmentID, SessionID: row.SessionID,
		IdentityBindingID: row.IdentityBindingID,
		Agent:             row.Agent, Model: row.Model, InstructionVersion: row.InstructionVersion,
		Question: row.Question, Answer: row.Answer, Status: row.Status, ErrorCode: row.ErrorCode,
		ToolCalls: int(row.ToolCalls), PromptTokens: int(row.PromptTokens), CompletionTokens: int(row.CompletionTokens),
		Duration: time.Duration(row.DurationMs) * time.Millisecond, TraceID: row.TraceID,
		Origin: row.Origin, CorrelationID: row.CorrelationID, CausationID: row.CausationID,
		TriggerDepth: int(row.TriggerDepth), TriggerPolicy: row.TriggerPolicy, EventID: row.EventID,
		Context: json.RawMessage(row.Context), CreatedAt: row.CreatedAt.Time, FinishedAt: row.FinishedAt.Time,
	}
}
