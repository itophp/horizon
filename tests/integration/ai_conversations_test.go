//go:build integration

package tests

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"horizon/foundation/ai/harness"
	genai "horizon/foundation/gen/ai"
	gencapability "horizon/foundation/gen/capability"
	"horizon/foundation/kernel/approval"
	"horizon/foundation/kernel/audit"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/eventhub"
	"horizon/foundation/system/identity"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestAIRunPersistsPublicFailureIssue(t *testing.T) {
	handler, pool, owner := iamFixture(t)
	client := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	store := harness.NewStore(pool)
	ctx := t.Context()
	const session = "failed-run-issue"
	run, err := store.Start(ctx, harness.Run{TenantID: "tenant-a", AccountID: owner.ID, SessionID: session, Question: "Test failure history", TraceID: session, CorrelationID: session, Origin: "human-ui"})
	if err != nil {
		t.Fatal(err)
	}
	issue := contracts.ValidationIssue{Reason: "minLength", Field: "input.name", Constraint: "2"}
	if err := store.Finish(ctx, "tenant-a", run.ID, harness.Result{Status: harness.StatusFailed, ErrorCode: "invalid", Issue: &issue}); err != nil {
		t.Fatal(err)
	}
	// A late completion must not replace the cause of the first terminal transition.
	if err := store.Finish(ctx, "tenant-a", run.ID, harness.Result{Status: harness.StatusCancelled, ErrorCode: "unavailable", Issue: &contracts.ValidationIssue{Reason: "modelUnavailable"}}); err != nil {
		t.Fatal(err)
	}
	check := func(got *contracts.ValidationIssue) {
		t.Helper()
		if got == nil || *got != issue {
			t.Fatalf("unexpected saved failure: %+v", got)
		}
	}
	history, err := store.List(ctx, "tenant-a", owner.ID, 10)
	if err != nil || len(history) != 1 {
		t.Fatalf("run list: %v %v", history, err)
	}
	check(history[0].Issue)
	turns, err := store.ListSession(ctx, "tenant-a", owner.ID, session, 0, 10)
	if err != nil || len(turns) != 1 {
		t.Fatalf("session history: %v %v", turns, err)
	}
	check(turns[0].Issue)
	if _, err = store.Get(ctx, "tenant-a", owner.ID+1, run.ID); contracts.Code(err) != "not_found" {
		t.Fatalf("foreign account read: %v", err)
	}
	if _, err = store.Get(ctx, "other-tenant", owner.ID, run.ID); contracts.Code(err) != "not_found" {
		t.Fatalf("foreign tenant read: %v", err)
	}
	response := client.request(t, "GET", fmt.Sprintf("/api/ai/runs/%d", run.ID), nil, false)
	checkStatus(t, response, 200)
	api := decodeBody[genai.AIRun](t, response)
	if api.Issue == nil || api.Issue.Reason != issue.Reason || api.Issue.Field == nil || *api.Issue.Field != issue.Field || api.Issue.Constraint == nil || *api.Issue.Constraint != issue.Constraint {
		t.Fatalf("run detail lost failure: %+v", api.Issue)
	}

	// Older terminal events contain the error code alone.
	legacy, err := store.Start(ctx, harness.Run{TenantID: "tenant-a", AccountID: owner.ID, SessionID: session, Question: "Test legacy history", TraceID: "legacy-failure", Origin: "human-ui"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Finish(ctx, "tenant-a", legacy.ID, harness.Result{Status: harness.StatusFailed, ErrorCode: "unavailable"}); err != nil {
		t.Fatal(err)
	}
	old, err := store.Get(ctx, "tenant-a", owner.ID, legacy.ID)
	if err != nil || old.ErrorCode != "unavailable" || old.Issue != nil {
		t.Fatalf("unexpected legacy run: %+v, %v", old, err)
	}
}

// seedRun records one task so a conversation exists. The workbench derives its
// list from the runs, so the storage of a title only matters once a run is
// there.
func seedRun(t *testing.T, pool *pgxpool.Pool, tenant string, accountID int64, session, question string) {
	t.Helper()
	_, err := pool.Exec(context.Background(), `
		INSERT INTO ai_runs (tenant_id, account_id, session_id, agent, model, instruction_version, question, trace_id)
		VALUES ($1, $2, $3, 'workspace_agent', 'glm-test', 'test', $4, 'trace-test')`,
		tenant, accountID, session, question)
	if err != nil {
		t.Fatal(err)
	}
}

func conversationOf(t *testing.T, list []*genai.AIConversation, session string) *genai.AIConversation {
	t.Helper()
	for _, item := range list {
		if item.SessionID == session {
			return item
		}
	}
	t.Fatalf("conversation %s missing from %d entries", session, len(list))
	return nil
}

func TestAIConversationRenameAndArchive(t *testing.T) {
	handler, pool, root := iamFixture(t)
	owner := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	ctx := context.Background()
	const session = "conv-rename-archive"

	seedRun(t, pool, "tenant-a", root.ID, session, "first question")
	seedRun(t, pool, "tenant-a", root.ID, session, "second question")

	list := decodeBody[[]*genai.AIConversation](t, owner.request(t, "GET", "/api/ai/conversations", nil, false))
	initial := conversationOf(t, list, session)
	if initial.Title != "first question" || initial.Archived || initial.MessageCount != 2 {
		t.Fatalf("unexpected derived conversation: %+v", initial)
	}

	renamed := decodeBody[*genai.AIConversation](t, owner.request(t, "PATCH", "/api/ai/conversations/"+session,
		map[string]any{"title": "Line 3 changeover"}, true))
	if renamed.Title != "Line 3 changeover" || renamed.Archived {
		t.Fatalf("rename not reflected: %+v", renamed)
	}

	archived := decodeBody[*genai.AIConversation](t, owner.request(t, "PATCH", "/api/ai/conversations/"+session,
		map[string]any{"archived": true}, true))
	if !archived.Archived || archived.Title != "Line 3 changeover" {
		t.Fatalf("archive must keep the renamed title: %+v", archived)
	}
	// An archived conversation stays readable: the turns are not deleted.
	list = decodeBody[[]*genai.AIConversation](t, owner.request(t, "GET", "/api/ai/conversations", nil, false))
	if !conversationOf(t, list, session).Archived {
		t.Fatal("archived conversation must stay in the owner's list")
	}
	runs := decodeBody[[]*genai.AIRun](t, owner.request(t, "GET", "/api/ai/runs?sessionId="+session, nil, false))
	if len(runs) != 2 {
		t.Fatalf("archive must not delete turns: %d", len(runs))
	}

	restored := decodeBody[*genai.AIConversation](t, owner.request(t, "PATCH", "/api/ai/conversations/"+session,
		map[string]any{"archived": false}, true))
	if restored.Archived {
		t.Fatalf("restore not reflected: %+v", restored)
	}

	// Rename and archive share one row per session: a second write must update
	// it instead of forking a second title that disagrees with the first.
	var rows int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ai_conversations WHERE tenant_id = $1 AND account_id = $2 AND session_id = $3`,
		"tenant-a", root.ID, session).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("conversation row count = %d (%v)", rows, err)
	}
}

func TestAIConversationWriteBoundaries(t *testing.T) {
	handler, pool, root := iamFixture(t)
	owner := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	ctx := context.Background()
	const session = "conv-owned-by-someone-else"

	// A session of another account in the same tenant must be invisible, not
	// writable: the owner predicate lives in the query, not in the browser.
	seedRun(t, pool, "tenant-a", root.ID+9000, session, "foreign question")

	foreign := owner.request(t, "PATCH", "/api/ai/conversations/"+session, map[string]any{"title": "hijacked"}, true)
	checkStatus(t, foreign, 404)
	if code := decodeBody[genai.IAMProblem](t, foreign).Code; code != "not_found" {
		t.Fatalf("foreign conversation code = %q", code)
	}

	missing := owner.request(t, "PATCH", "/api/ai/conversations/no-such-session", map[string]any{"archived": true}, true)
	checkStatus(t, missing, 404)

	const own = "conv-own"
	seedRun(t, pool, "tenant-a", root.ID, own, "own question")

	// A blank title and an empty update are both refused by the contract, not
	// silently turned into a no-op.
	checkStatus(t, owner.request(t, "PATCH", "/api/ai/conversations/"+own, map[string]any{"title": "  "}, true), 400)
	checkStatus(t, owner.request(t, "PATCH", "/api/ai/conversations/"+own, map[string]any{}, true), 400)

	anonymous := iamClient{handler: handler}
	checkStatus(t, anonymous.request(t, "PATCH", "/api/ai/conversations/"+own, map[string]any{"archived": true}, true), 401)

	// A refused write leaves no row behind.
	var rows int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ai_conversations WHERE tenant_id = $1`, "tenant-a").Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("refused writes must not create rows: %d (%v)", rows, err)
	}
}

func TestAIConversationDelete(t *testing.T) {
	handler, pool, root := iamFixture(t)
	owner := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	ctx := t.Context()
	const session = "conv-delete"
	const capability = "ai.conversation.delete"
	const path = "/api/capabilities/" + capability
	const conversationPath = "/api/ai/conversations/" + session
	input := map[string]any{"sessionId": session}
	store := harness.NewStore(pool)
	turn := harness.Run{TenantID: "tenant-a", AccountID: root.ID, SessionID: session,
		Agent: "workspace_agent", Model: "test", InstructionVersion: "test", Question: "Delete this chat", TraceID: session, CorrelationID: session}
	run, err := store.Start(ctx, turn)
	if err != nil {
		t.Fatal(err)
	}
	checkResult := func(result *gencapability.CapabilityResult, status, code string) {
		t.Helper()
		if result.Status != status || result.ErrorCode != code {
			t.Fatalf("expected %s/%s, got %+v", status, code, result)
		}
	}
	deleteRequest := func(t *testing.T, sessionID string) *gencapability.CapabilityResult {
		t.Helper()
		response := owner.invoke(t, capability, map[string]any{"sessionId": sessionID}, true)
		checkStatus(t, response, 200)
		return decodeBody[*gencapability.CapabilityResult](t, response)
	}
	checkStatus(t, (iamClient{handler: handler}).invoke(t, capability, input, false), 401)
	checkStatus(t, owner.invoke(t, capability, input, false), 403)
	checkResult(deleteRequest(t, session), "failed", "not_found")
	checkStatus(t, owner.request(t, "PATCH", conversationPath, map[string]any{"archived": true}, true), 200)
	checkResult(deleteRequest(t, session), "failed", "conflict")

	if err := store.Finish(ctx, turn.TenantID, run.ID, harness.Result{Status: harness.StatusAwaitingApproval}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `WITH approval AS (
		INSERT INTO cap_approvals (tenant_id, account_id, capability, capability_version, invocation_id,
			risk, approval, arguments, arguments_digest, expires_at)
		VALUES ($1, $2, 'test.action', '1.0.0', 'delete-test-pending', 'high', 'confirm', '{}', 'digest', now() + interval '1 hour')
		RETURNING id
	) INSERT INTO cap_invocations (tenant_id, account_id, invocation_id, capability, capability_version,
		origin, status, input_digest, correlation_id, trace_id, approval_id)
	SELECT $1, $2, 'delete-test-pending', 'test.action', '1.0.0', 'agent', 'awaiting_approval', 'digest', $3, $3, id FROM approval`,
		turn.TenantID, turn.AccountID, turn.CorrelationID); err != nil {
		t.Fatal(err)
	}
	checkResult(deleteRequest(t, session), "failed", "conflict")
	if _, err := pool.Exec(ctx, "UPDATE cap_approvals SET expires_at = now() WHERE invocation_id = 'delete-test-pending'"); err != nil {
		t.Fatal(err)
	}
	for _, foreign := range []struct {
		tenant  string
		account int64
		session string
	}{{"tenant-a", root.ID + 9000, "foreign-account"}, {"tenant-b", root.ID, "foreign-tenant"}} {
		if _, err := pool.Exec(ctx, `INSERT INTO ai_conversations (tenant_id, account_id, session_id, archived_at) VALUES ($1, $2, $3, now())`,
			foreign.tenant, foreign.account, foreign.session); err != nil {
			t.Fatal(err)
		}
		checkResult(deleteRequest(t, foreign.session), "failed", "not_found")
	}
	request := map[string]any{"input": input, "idempotencyKey": "delete-conversation-once"}
	first := decodeBody[*gencapability.CapabilityResult](t, owner.request(t, "POST", path, request, true))
	checkResult(first, "succeeded", "")
	replayed := decodeBody[*gencapability.CapabilityResult](t, owner.request(t, "POST", path, request, true))
	if !replayed.Replayed || replayed.InvocationID != first.InvocationID || len(first.EventIds) != 1 {
		t.Fatalf("delete replay or event mismatch: first=%+v replay=%+v", first, replayed)
	}
	for _, path := range []string{"/api/ai/conversations", "/api/ai/runs?sessionId=" + session, "/api/ai/runs"} {
		response := owner.request(t, "GET", path, nil, false)
		checkStatus(t, response, 200)
		if strings.Contains(response.Body.String(), session) {
			t.Fatalf("deleted session still visible at %s", path)
		}
	}
	checkStatus(t, owner.request(t, "GET", fmt.Sprintf("/api/ai/runs/%d", run.ID), nil, false), 404)
	checkStatus(t, owner.request(t, "PATCH", conversationPath, map[string]any{"archived": false}, true), 404)
	if _, err := store.Start(ctx, turn); contracts.Code(err) != "not_found" {
		t.Fatalf("starting a deleted session: %v", err)
	}
	var retained bool
	if err := pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM ai_runs WHERE tenant_id = $1 AND id = $2)", turn.TenantID, run.ID).Scan(&retained); err != nil || !retained {
		t.Fatalf("run audit record was not retained: %v", err)
	}

	t.Run("serializes against a new turn", func(t *testing.T) {
		turn.SessionID = "concurrent-delete"
		initial, err := store.Start(ctx, turn)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Finish(ctx, turn.TenantID, initial.ID, harness.Result{Status: harness.StatusCompleted}); err != nil {
			t.Fatal(err)
		}
		checkStatus(t, owner.request(t, "PATCH", "/api/ai/conversations/"+turn.SessionID, map[string]any{"archived": true}, true), 200)
		started := make(chan error, 1)
		go func() {
			_, err := store.Start(ctx, turn)
			started <- err
		}()
		result := deleteRequest(t, turn.SessionID)
		startErr := <-started
		deletedFirst := result.Status == "succeeded" && contracts.Code(startErr) == "not_found"
		startedFirst := result.Status == "failed" && result.ErrorCode == "conflict" && startErr == nil
		if !deletedFirst && !startedFirst {
			t.Fatalf("inconsistent delete/send result: %+v, start error: %v", result, startErr)
		}
	})
}

func TestAIConversationAgentDeleteRequiresSettledOwnedArchive(t *testing.T) {
	_, pool, root := iamFixture(t)
	ctx := t.Context()
	const session = "agent-delete-archive"
	if _, err := pool.Exec(ctx, `INSERT INTO ai_conversations (tenant_id, account_id, session_id, archived_at)
		VALUES ('tenant-a', $1, $2, now()), ('tenant-a', $1, 'active', NULL),
		       ('tenant-a', $1 + 9000, 'foreign-account', now()), ('tenant-b', $1, 'foreign-tenant', now())`, root.ID, session); err != nil {
		t.Fatal(err)
	}
	store := harness.NewStore(pool)
	run, err := store.Start(ctx, harness.Run{TenantID: "tenant-a", AccountID: root.ID, SessionID: session,
		Agent: "workspace_agent", Model: "test", InstructionVersion: "test", Question: "Follow up", TraceID: session, CorrelationID: session})
	if err != nil {
		t.Fatal(err)
	}
	iam := identity.New(pool, false)
	catalog := registry.New(harness.Entries())
	iam.BindAuthorizationCatalog(catalog)
	principal, err := iam.PrincipalForTask(ctx, "tenant-a", root.ID)
	if err != nil {
		t.Fatal(err)
	}
	gw := gateway.New(gateway.Options{
		Registry: catalog, Identity: iam, Pool: pool,
		Approvals: approval.NewStore(pool), Audit: audit.NewStore(pool), Events: eventhub.NewStore(pool),
	})
	remove := func(id, key string) *contracts.Result {
		t.Helper()
		result, err := gw.Invoke(identity.WithPrincipal(ctx, principal), gateway.Request{
			Name: "ai.conversation.delete", Version: "1.0.0", Origin: contracts.OriginAgent,
			Input: contracts.Input{"sessionId": id}, IdempotencyKey: key,
		})
		if err != nil || result == nil || result.ApprovalID != 0 {
			t.Fatalf("unexpected conversation receipt: %+v err=%v", result, err)
		}
		return result
	}
	for id, code := range map[string]string{session: "conflict", "active": "not_found", "foreign-account": "not_found", "foreign-tenant": "not_found"} {
		if denied := remove(id, "denied-"+id); denied.Status != contracts.StatusFailed || denied.ErrorCode != code {
			t.Fatalf("unavailable conversation %q was not protected: %+v", id, denied)
		}
	}
	if err := store.Finish(ctx, "tenant-a", run.ID, harness.Result{Status: harness.StatusCompleted}); err != nil {
		t.Fatal(err)
	}
	result := remove(session, "agent-delete")
	replayed := remove(session, "agent-delete")
	if result.Status != contracts.StatusSucceeded || len(result.EventIDs) != 1 || !replayed.Replayed || replayed.InvocationID != result.InvocationID {
		t.Fatalf("expected a single deletion and event: %+v %+v", result, replayed)
	}
	var deleted int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ai_conversations WHERE deleted_at IS NOT NULL`).Scan(&deleted); err != nil || deleted != 1 {
		t.Fatalf("expected only the owner's settled archive to be removed: %d err=%v", deleted, err)
	}
}

func TestAutomationConversationUsesExistingWorkbenchHistory(t *testing.T) {
	handler, pool, root := iamFixture(t)
	owner := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	ctx := t.Context()
	const session = "automation:11"
	store := harness.NewStore(pool)
	run, err := store.Start(ctx, harness.Run{
		TenantID: "tenant-a", AccountID: root.ID, DepartmentID: root.DepartmentID,
		SessionID: session, ConversationTitle: "Daily brief", Origin: "automation",
		Agent: "workspace_agent", Model: "test", InstructionVersion: "test", Question: "Report on orders", TraceID: session,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Finish(ctx, "tenant-a", run.ID, harness.Result{Status: harness.StatusCompleted, Answer: "Orders increased."}); err != nil {
		t.Fatal(err)
	}
	seedRun(t, pool, "tenant-a", root.ID, session, "What changed?")
	list := decodeBody[[]*genai.AIConversation](t, owner.request(t, "GET", "/api/ai/conversations", nil, false))
	result := conversationOf(t, list, session)
	if result.Title != "Daily brief" || result.AutomationAt == nil || result.MessageCount != 2 {
		t.Fatalf("unexpected automation conversation: %+v", result)
	}
	runs := decodeBody[[]*genai.AIRun](t, owner.request(t, "GET", "/api/ai/runs?sessionId="+session, nil, false))
	if len(runs) != 2 || runs[0].Answer != "Orders increased." || runs[1].Question != "What changed?" {
		t.Fatalf("unexpected conversation turns: %+v", runs)
	}

	const foreign = "automation:12"
	seedRun(t, pool, "tenant-a", root.ID+9000, foreign, "private briefing")
	foreignRuns := decodeBody[[]*genai.AIRun](t, owner.request(t, "GET", "/api/ai/runs?sessionId="+foreign, nil, false))
	if len(foreignRuns) != 0 {
		t.Fatal("foreign automation was exposed")
	}
	continued := owner.request(t, "POST", "/api/ai/runs", map[string]any{"question": "Tell me more", "sessionId": foreign}, true)
	checkStatus(t, continued, 404)
}
