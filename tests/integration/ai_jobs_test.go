//go:build integration

package tests

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"horizon/deployment/database"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
)

type jobReceipt struct {
	JobID, RunID, Revision                                              int64
	Attempts                                                            int
	Status, AgentRef, AgentName, Question, Answer, SessionID, ErrorCode string
}

func (r jobReceipt) change() map[string]any {
	return map[string]any{"jobId": r.JobID, "revision": r.Revision}
}

func jobTestFixture(t *testing.T, serve func(http.ResponseWriter, *http.Request, taskTestChat)) (iamClient, *pgxpool.Pool, http.Handler, int64) {
	t.Helper()
	handler, pool, root := iamFixture(t)
	owner := loginTenantIAM(t, handler, root.Username, "tenant-a")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req taskTestChat
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		for _, tool := range req.Tools {
			switch tool.Function.Name {
			case "identity_account_create", "ai_job_start", "ai_job_retry", "ai_task_cancel", "project_create":
				t.Errorf("background model was given write tool %s", tool.Function.Name)
			}
		}
		serve(w, r, req)
	}))
	t.Cleanup(upstream.Close)
	saveAIConfig(t, owner, 0, map[string]any{"agent.enabled": true, "aiModels.deepseek.baseUrl": upstream.URL + "/v1", "aiModels.deepseek.token": "test-only-token"})
	tools := []string{"example.record.list@1.0.0", "identity.account.create@1.0.0", "project.create@1.0.0",
		"ai.job.start@1.0.0", "ai.job.retry@1.0.0", "ai.task.cancel@1.0.0"}
	checkSucceeded(t, owner.invoke(t, "ai.config.agent.publish", map[string]any{
		"baseRevision": 1, "id": "job-specialist", "instruction": "Check the evidence.", "modelProfile": "", "tools": tools, "maxIterations": 3,
	}, true))
	checkSucceeded(t, owner.invoke(t, "ai.config.agent.publish", map[string]any{
		"baseRevision": 2, "id": "job-lead", "instruction": "Summarize the specialists.", "modelProfile": "", "tools": tools, "maxIterations": 3,
		"collaboration": "workflow", "subAgents": []map[string]any{{"ref": "job-specialist@1", "description": "Validate a single record.", "allowWrites": true}},
	}, true))
	return owner, pool, handler, root.ID
}

func getTestJob(t *testing.T, owner iamClient, id int64) jobReceipt {
	t.Helper()
	res := owner.invoke(t, "ai.job.get", map[string]any{"jobId": id}, true)
	checkSucceeded(t, res)
	return decodeData[jobReceipt](t, res)
}

func queueTestJob(t *testing.T, owner iamClient, session string) jobReceipt {
	t.Helper()
	input := map[string]any{"question": "private workbench question", "sessionId": session, "agentRef": "job-lead@1"}
	var id int64
	for range 2 {
		res := owner.request(t, "POST", "/api/capabilities/ai.job.start", map[string]any{"input": input, "idempotencyKey": "job-test-" + session}, true)
		checkSucceeded(t, res)
		job := decodeData[jobReceipt](t, res)
		if job.JobID <= 0 || job.Status != "queued" || job.Revision != 1 || (id != 0 && id != job.JobID) {
			t.Fatalf("job was not idempotently queued: %+v", job)
		}
		id = job.JobID
	}
	return getTestJob(t, owner, id)
}

func awaitTestJob(t *testing.T, owner iamClient, id int64, want string) jobReceipt {
	t.Helper()
	deadline := time.NewTimer(15 * time.Second)
	ticker := time.NewTicker(100 * time.Millisecond)
	defer deadline.Stop()
	defer ticker.Stop()
	for {
		got := getTestJob(t, owner, id)
		if got.Status == want {
			return got
		}
		if got.Status != "queued" && got.Status != "running" {
			t.Fatalf("expected %s, got %+v", want, got)
		}
		select {
		case <-deadline.C:
			t.Fatalf("waiting for %s: %+v", want, got)
		case <-ticker.C:
		}
	}
}

func TestAITeamJobScopeCancellationAndUpgrade(t *testing.T) {
	owner, pool, handler, _ := jobTestFixture(t, func(http.ResponseWriter, *http.Request, taskTestChat) { t.Error("job executed during enqueue") })
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `DROP VIEW ai_workbench_scopes,ai_team_scopes,ai_job_scopes; DROP TABLE ai_jobs`); err != nil {
		t.Fatal(err)
	}
	upgrade := func() {
		t.Helper()
		if created, err := database.Initialize(ctx, pool.Config().ConnString(), database.Options{SkipAdministrator: true}); err != nil || created {
			t.Fatalf("upgrade created=%v err=%v", created, err)
		}
	}
	upgrade()
	failedTaskAction(t, owner.invoke(t, "ai.job.start", map[string]any{"question": "check", "sessionId": "job-scope", "agentRef": "job-specialist@1"}, true), "invalid")
	checkSucceeded(t, owner.invoke(t, "ai.config.agent.publish", map[string]any{
		"baseRevision": 3, "id": "scene-lead", "sceneOnly": true, "instruction": "Review a page.", "modelProfile": "", "tools": []string{}, "maxIterations": 3,
		"collaboration": "workflow", "subAgents": []map[string]any{{"ref": "job-specialist@1", "description": "Review."}},
	}, true))
	denied := owner.invoke(t, "ai.job.start", map[string]any{"question": "check", "sessionId": "job-scope", "agentRef": "scene-lead@1"}, true)
	checkStatus(t, denied, http.StatusForbidden)
	if decodeBody[struct{ Code string }](t, denied).Code != "forbidden" {
		t.Fatal("scene-only team was not denied")
	}
	job := queueTestJob(t, owner, "job-scope")
	upgrade()
	if job != getTestJob(t, owner, job.JobID) || job.AgentName != "job-lead" || job.RunID <= 0 || job.SessionID != "job-scope" {
		t.Fatalf("changed on migration: %+v", job)
	}
	list := owner.invoke(t, "ai.job.list", map[string]any{}, true)
	checkSucceeded(t, list)
	if len(decodeData[struct{ Items []jobReceipt }](t, list).Items) != 1 || strings.Contains(list.Body.String(), job.Question) {
		t.Fatal("duplicate or sensitive list result")
	}
	if _, err := identity.Bootstrap(ctx, pool, "tenant-b", "other-admin", "TestOnly!2026Secure"); err != nil {
		t.Fatal(err)
	}
	other := loginTenantIAM(t, handler, "other-admin", "tenant-b")
	failedTaskAction(t, other.invoke(t, "ai.job.get", map[string]any{"jobId": job.JobID}, true), "not_found")
	failedTaskAction(t, other.invoke(t, "ai.job.cancel", job.change(), true), "not_found")
	failedTaskAction(t, owner.invoke(t, "ai.job.retry", job.change(), true), "conflict")
	checkSucceeded(t, owner.invoke(t, "ai.job.cancel", job.change(), true))
	failedTaskAction(t, owner.invoke(t, "ai.job.cancel", job.change(), true), "conflict")
	if got := getTestJob(t, owner, job.JobID); got.Status != "cancelled" || got.Revision != 2 || got.Attempts != 0 {
		t.Fatal(got)
	}
	if _, err := pool.Exec(ctx, "UPDATE ai_jobs SET portal='wrong-context' WHERE id=$1", job.JobID); err != nil {
		t.Fatal(err)
	}
	failedTaskAction(t, owner.invoke(t, "ai.job.get", map[string]any{"jobId": job.JobID}, true), "not_found")
	failedTaskAction(t, owner.invoke(t, "ai.team.get", map[string]any{"runId": job.RunID}, true), "not_found")
	checkStatus(t, owner.request(t, "GET", "/api/ai/runs/"+itoa(job.RunID), nil, false), 404)
	for _, path := range []string{"/api/ai/conversations", "/api/ai/runs?sessionId=job-scope"} {
		response := owner.request(t, "GET", path, nil, false)
		checkStatus(t, response, 200)
		if strings.Contains(response.Body.String(), "job-scope") || strings.Contains(response.Body.String(), job.Question) {
			t.Fatal("job visible in different work context")
		}
	}
}

func TestAITeamJobAgentCanStartAndRetryOnlyForItsInteractiveOwner(t *testing.T) {
	owner, pool, handler, id := jobTestFixture(t, func(w http.ResponseWriter, _ *http.Request, _ taskTestChat) {
		t.Error("unexpected model call")
		w.WriteHeader(http.StatusBadRequest)
	})
	h := projectHarnessForPool(t, pool, &genidentity.AccountRecord{ID: id})
	actor := func(client iamClient) projectActor {
		t.Helper()
		p, err := h.iam.Authenticate(t.Context(), client.cookie.Value)
		if err != nil {
			t.Fatal(err)
		}
		return projectActor{ctx: identity.WithPrincipal(t.Context(), p)}
	}
	session := actor(owner)
	input := map[string]any{"question": "Read the records", "sessionId": "agent-queued", "agentRef": "job-lead@1"}
	if _, err := h.callWith(t, h.root, "ai.job.start", input, "job-no-session", contracts.OriginAgent); err == nil {
		t.Fatal("an unattended task was able to recursively start a job")
	}
	queued, err := h.callWith(t, session, "ai.job.start", input, "agent-start", contracts.OriginAgent)
	if err != nil || queued.ApprovalID != 0 {
		t.Fatalf("interactive agent could not queue a job: %v", err)
	}
	var receipt jobReceipt
	if err := contracts.Bind(queued.Data.(map[string]any), &receipt); err != nil || receipt.JobID <= 0 || receipt.Status != "queued" {
		t.Fatalf("missing queued job receipt: %v", err)
	}
	replay, err := h.callWith(t, session, "ai.job.start", input, "agent-start", contracts.OriginAgent)
	if err != nil || !replay.Replayed || replay.InvocationID != queued.InvocationID {
		t.Fatalf("job launch did not replay the original receipt: %v", err)
	}
	saveAIConfig(t, owner, 3, map[string]any{"agent.enabled": false})
	stop := taskTestWorker(t, pool)
	failed := awaitTestJob(t, owner, receipt.JobID, "failed")
	stop()
	saveAIConfig(t, owner, 4, map[string]any{"agent.enabled": true})
	other, err := identity.Bootstrap(t.Context(), pool, "tenant-b", "other-admin", "TestOnly!2026Secure")
	if err != nil {
		t.Fatal(err)
	}
	foreign := actor(loginTenantIAM(t, handler, other.Username, "tenant-b"))
	if _, err := h.callWith(t, foreign, "ai.job.retry", failed.change(), "foreign-retry", contracts.OriginAgent); contracts.Code(err) != "not_found" {
		t.Fatalf("cross-tenant retry was not denied: %v", err)
	}
	if _, err := h.callWith(t, h.root, "ai.job.retry", failed.change(), "job-retry-no-session", contracts.OriginAgent); err == nil {
		t.Fatal("an unattended task was able to retry a job")
	}
	if _, err := h.callWith(t, session, "ai.job.retry", failed.change(), "agent-retry", contracts.OriginAgent); err != nil {
		t.Fatal(err)
	}
	next := getTestJob(t, owner, failed.JobID)
	if next.Status != "queued" || next.RunID == failed.RunID || next.AgentRef != failed.AgentRef || next.Revision != failed.Revision+1 {
		t.Fatal("retry failed to preserve the pinned team and advance exactly once")
	}
	failedTaskAction(t, owner.invoke(t, "ai.job.retry", failed.change(), true), "conflict")
}

func TestAITeamJobRecoveryAndRetry(t *testing.T) {
	var calls atomic.Int32
	owner, pool, _, _ := jobTestFixture(t, func(w http.ResponseWriter, r *http.Request, req taskTestChat) {
		calls.Add(1)
		answer := "verified result"
		for _, msg := range req.Messages {
			if msg.Role == "system" && strings.Contains(msg.Content, "Check the evidence.") {
				answer = `{"summary":"branch result","evidenceRefs":[],"limitations":[]}`
			}
		}
		taskTestReply(t, w, req, "", nil, answer)
	})
	ctx := t.Context()
	job := queueTestJob(t, owner, "job-retry")
	// A stale worker lost its lease after reserving a run. Its old branch
	// must be stopped; the next attempt must never inherit its messages.
	if _, err := pool.Exec(ctx, `UPDATE ai_jobs SET attempts=1,revision=2,status='running',lease_until=now()-interval '1 minute' WHERE id=$1`, job.JobID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO ai_agent_branches(tenant_id,run_id,agent_ref,model,status)
		VALUES ('tenant-a',$1,'job-specialist@1','test','running')`, job.RunID); err != nil {
		t.Fatal(err)
	}
	saveAIConfig(t, owner, 3, map[string]any{"agent.enabled": false})
	stop := taskTestWorker(t, pool)
	defer stop()
	failed := awaitTestJob(t, owner, job.JobID, "failed")
	if failed.RunID == job.RunID || failed.Attempts != 2 || calls.Load() != 0 || failed.ErrorCode != "unavailable" {
		t.Fatalf("unexpected preflight %+v calls=%d", failed, calls.Load())
	}
	var cancelled bool
	if err := pool.QueryRow(ctx, `SELECT r.status='cancelled' AND b.status='cancelled'
		FROM ai_runs r JOIN ai_agent_branches b ON b.tenant_id=r.tenant_id AND b.run_id=r.id WHERE r.id=$1`, job.RunID).Scan(&cancelled); err != nil || !cancelled {
		t.Fatal("stale attempt not closed", err)
	}
	saveAIConfig(t, owner, 4, map[string]any{"agent.enabled": true})
	checkSucceeded(t, owner.invoke(t, "ai.job.retry", failed.change(), true))
	failedTaskAction(t, owner.invoke(t, "ai.job.retry", failed.change(), true), "conflict")
	done := awaitTestJob(t, owner, job.JobID, "completed")
	if done.RunID == failed.RunID || done.AgentRef != job.AgentRef || done.Attempts != 3 || calls.Load() != 2 || done.Answer != "verified result" {
		t.Fatalf("unexpected job result %+v calls=%d", done, calls.Load())
	}
	tree := owner.invoke(t, "ai.team.get", map[string]any{"runId": done.RunID}, true)
	checkSucceeded(t, tree)
	if !strings.Contains(tree.Body.String(), "branch result") {
		t.Fatal(tree.Body.String())
	}
	checkStatus(t, owner.request(t, "PATCH", "/api/ai/conversations/job-retry", map[string]any{"archived": true}, true), 200)
	checkSucceeded(t, owner.invoke(t, "ai.conversation.delete", map[string]any{"sessionId": "job-retry"}, true))
	failedTaskAction(t, owner.invoke(t, "ai.job.get", map[string]any{"jobId": job.JobID}, true), "not_found")
	failedTaskAction(t, owner.invoke(t, "ai.team.get", map[string]any{"runId": done.RunID}, true), "not_found")
}

func TestAITeamJobRechecksOwnerAndStopsInFlight(t *testing.T) {
	ctx := t.Context()
	started, stopped := make(chan struct{}, 1), make(chan struct{}, 1)
	var calls atomic.Int32
	root, pool, handler, rootID := jobTestFixture(t, func(w http.ResponseWriter, r *http.Request, req taskTestChat) {
		if calls.Add(1) != 1 {
			t.Error("unexpected second model call")
			http.Error(w, "unexpected", http.StatusBadRequest)
			return
		}
		started <- struct{}{}
		select {
		case <-r.Context().Done():
			stopped <- struct{}{}
		case <-ctx.Done():
		}
	})
	actor := taskAccount(t, root, "job-owner")
	seedTenantRole(t, pool, "tenant-a", "job-authorized", rootID, actor, []*genidentity.PermissionGrant{{Permission: "assistant:use", Effect: "allow", Scope: "ALL"}})
	owner := loginTenantIAM(t, handler, "job-owner", "tenant-a")
	revoked := queueTestJob(t, owner, "preflight")
	failedTaskAction(t, root.invoke(t, "ai.job.get", map[string]any{"jobId": revoked.JobID}, true), "not_found")
	tag, err := pool.Exec(ctx, `UPDATE iam_context_role_grants g SET revoked_at=now() FROM iam_roles r
		WHERE g.tenant_id=r.tenant_id AND g.role_id=r.id AND r.tenant_id='tenant-a' AND r.code='job-authorized' AND g.revoked_at IS NULL`)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatal("revoke", tag, err)
	}
	active := queueTestJob(t, root, "active-team")
	stop := taskTestWorker(t, pool)
	defer stop()
	select {
	case <-started:
	case <-time.After(15 * time.Second):
		t.Fatal("worker did not start an authorized branch")
	}
	var status, code string
	if err = pool.QueryRow(ctx, `SELECT j.status,r.error_code FROM ai_jobs j JOIN ai_runs r ON j.tenant_id=r.tenant_id AND j.run_id=r.id WHERE j.id=$1`, revoked.JobID).Scan(&status, &code); err != nil || status != "failed" || code != "forbidden" {
		t.Fatalf("revoked job status=%s code=%s err=%v", status, code, err)
	}
	running := getTestJob(t, root, active.JobID)
	if running.Status != "running" {
		t.Fatal(running)
	}
	checkSucceeded(t, root.invoke(t, "ai.job.cancel", running.change(), true))
	select {
	case <-stopped:
	case <-time.After(8 * time.Second):
		t.Fatal("active specialist request was not interrupted")
	}
	done := getTestJob(t, root, active.JobID)
	tree := inspectTeam(t, root, active.RunID)
	if done.Status != "cancelled" || tree.Status != "cancelled" || len(tree.Items) != 1 || tree.Items[0].Status != "cancelled" || calls.Load() != 1 {
		t.Fatalf("job=%+v tree=%+v calls=%d", done, tree, calls.Load())
	}
}

func TestAITeamJobMembershipCancellationSurvivesReactivation(t *testing.T) {
	ctx := t.Context()
	var calls atomic.Int32
	synthesizing, stopped := make(chan struct{}), make(chan struct{})
	root, pool, handler, rootID := jobTestFixture(t, func(w http.ResponseWriter, r *http.Request, req taskTestChat) {
		switch calls.Add(1) {
		case 1:
			taskTestReply(t, w, req, "", nil, `{"summary":"checked","evidenceRefs":[],"limitations":[]}`)
		case 2:
			close(synthesizing)
			select {
			case <-r.Context().Done():
				close(stopped)
			case <-ctx.Done():
			}
		default:
			t.Error("revoked attempt must not run")
			http.Error(w, "unexpected", http.StatusBadRequest)
		}
	})
	const username = "job-member"
	actor := taskAccount(t, root, username)
	seedTenantRole(t, pool, "tenant-a", "job-member-role", rootID, actor, []*genidentity.PermissionGrant{{Permission: "assistant:use", Effect: "allow", Scope: "ALL"}})
	owner := loginTenantIAM(t, handler, username, "tenant-a")
	queued := queueTestJob(t, owner, "member-queued")
	lost := queueTestJob(t, owner, "member-lost")
	if _, err := pool.Exec(ctx, `UPDATE ai_jobs SET attempts=1,revision=2,status='running',lease_until=now()-interval '1 minute' WHERE id=$1`, lost.JobID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO ai_agent_branches(tenant_id,run_id,agent_ref,model,status)
		VALUES ('tenant-a',$1,'job-specialist@1','test','running')`, lost.RunID); err != nil {
		t.Fatal(err)
	}
	revokeAndRestore := func() {
		t.Helper()
		for _, status := range []string{"suspended", "active"} {
			tag, err := pool.Exec(ctx, `UPDATE iam_tenant_memberships SET status=$1 WHERE tenant_id='tenant-a'
				AND principal_id=(SELECT principal_id FROM iam_login_accounts WHERE username=$2)`, status, username)
			if err != nil || tag.RowsAffected() != 1 {
				t.Fatal("change membership", status, tag, err)
			}
		}
		owner = loginTenantIAM(t, handler, username, "tenant-a")
	}
	cancelled := func(job jobReceipt, attempts int) {
		t.Helper()
		got := awaitTestJob(t, owner, job.JobID, "cancelled")
		if got.RunID != job.RunID || got.Attempts != attempts || got.ErrorCode != "membership_inactive" {
			t.Fatalf("revoked attempt was replaced: %+v", got)
		}
		failedTaskAction(t, owner.invoke(t, "ai.job.retry", got.change(), true), "conflict")
	}
	revokeAndRestore()
	stop := taskTestWorker(t, pool)
	defer stop()
	cancelled(queued, 0)
	cancelled(lost, 1)
	tree := inspectTeam(t, owner, lost.RunID)
	if len(tree.Items) != 1 || tree.Items[0].Status != "cancelled" || calls.Load() != 0 {
		t.Fatalf("revoked branch tree=%+v calls=%d", tree, calls.Load())
	}

	// This time the manager already has an in-flight request and a live lease.
	active := queueTestJob(t, owner, "member-active")
	select {
	case <-synthesizing:
	case <-time.After(15 * time.Second):
		t.Fatal("manager did not start")
	}
	revokeAndRestore()
	select {
	case <-stopped:
	case <-time.After(8 * time.Second):
		t.Fatal("root cancellation did not interrupt the manager request")
	}
	cancelled(active, 1)
}

func TestAITeamJobCancelBeforeSynthesis(t *testing.T) {
	var calls atomic.Int32
	branch, release := make(chan struct{}), make(chan struct{})
	owner, pool, _, _ := jobTestFixture(t, func(w http.ResponseWriter, r *http.Request, req taskTestChat) {
		if calls.Add(1) == 1 {
			close(branch)
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		answer := "finished"
		for _, msg := range req.Messages {
			if msg.Role == "system" && strings.Contains(msg.Content, "Check the evidence.") {
				answer = `{"summary":"checked","evidenceRefs":[],"limitations":[]}`
			}
		}
		taskTestReply(t, w, req, "", nil, answer)
	})
	cancelled := queueTestJob(t, owner, "stop-before-synthesis")
	next := queueTestJob(t, owner, "after-cancellation")
	stop := taskTestWorker(t, pool)
	defer stop()
	select {
	case <-branch:
	case <-time.After(15 * time.Second):
		t.Fatal("specialist did not start")
	}
	running := getTestJob(t, owner, cancelled.JobID)
	checkSucceeded(t, owner.invoke(t, "ai.job.cancel", running.change(), true))
	// Return the specialist response before the next heartbeat. The model
	// middleware must check the durable root before submitting a synthesis.
	close(release)
	done := awaitTestJob(t, owner, next.JobID, "completed")
	if done.Answer != "finished" || calls.Load() != 3 {
		t.Fatalf("cancelled job reached synthesis: next=%+v calls=%d", done, calls.Load())
	}
}
