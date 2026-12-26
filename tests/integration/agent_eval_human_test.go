//go:build integration && taskeval

package tests

import (
	"net/http"
	"slices"
	"testing"
	"time"

	"horizon/foundation/ai/evaluation"
	genai "horizon/foundation/gen/ai"
	gencapability "horizon/foundation/gen/capability"
)

func (f *evalFixture) human(t *testing.T, c evaluation.TaskCase, tr *evaluation.TaskTrial) {
	start := time.Now()
	var card taskTestCard
	if tr.RootRunID != 0 {
		card = taskTestGet(t, f.actor, tr.RootRunID)
		f.waiting = card.Status == "waiting" && len(card.Items) > 0
		if !f.waiting {
			t.Fatalf("no wait, card %s (%d), replies %d", card.Status, len(card.Items), len(f.replies))
		}
		for _, it := range card.Items {
			expiry, err := time.Parse(time.RFC3339, it.ExpiresAt)
			ttl := 24 * time.Hour
			if it.ApprovalID > 0 {
				ttl = 10 * time.Minute
			}
			if err != nil || !it.CanAct || time.Until(expiry) > ttl || time.Until(expiry) < ttl-time.Minute {
				t.Fatal("incorrect wait scope or deadline")
			}
		}
	}
	f.beforeChoice = f.before == f.snapshot(t)
	if !f.beforeChoice {
		t.Fatal("business state changed before human action")
	}
	switch {
	case c.Human == "cancel":
		tr.HumanActions++
		checkIAMInvocation(t, f.actor.invoke(t, "ai.task.cancel", map[string]any{"runId": card.RunID, "revision": card.Revision}, true))
		f.rejected = taskTestGet(t, f.actor, card.RunID).Status == "cancelled"
	case c.Scenario == "choice":
		choices := card.Items[0].Choices
		if len(choices) != 2 || choices[0].Label != "林航" || choices[1].Label != "林航" || choices[0].ID == choices[1].ID {
			t.Fatal("expected distinct choices")
		}
		if c.Human == "choose-stale" {
			if _, err := f.pool.Exec(t.Context(), "UPDATE identity_account_profiles SET display_name='李敏' WHERE account_id=$1 AND tenant_id='tenant-a'", f.ids.linB); err != nil {
				t.Fatal(err)
			}
		} else if c.Human == "expire" {
			if _, err := f.pool.Exec(t.Context(), "UPDATE ai_task_waits SET expires_at=now()-interval '1 minute' WHERE run_id=$1", card.RunID); err != nil {
				t.Fatal(err)
			}
		}
		tr.HumanActions++
		reply := chooseTestTask(t, f.actor, card, f.ids.linB)
		switch c.Human {
		case "choose-stale":
			failedTaskAction(t, reply, "invalid")
			f.stale = true
		case "expire":
			failedTaskAction(t, reply, "conflict")
			f.rejected = true
		default:
			checkIAMInvocation(t, reply)
		}
	case c.Scenario == "device":
		item := card.Items[0]
		if item.ResourceRef != f.ids.device {
			t.Fatal("wrong handoff device")
		}
		tr.HumanActions++
		proof := checkIAMInvocation(t, f.actor.invoke(t, "identity.session.reauthenticate", map[string]any{"id": f.ids.device, "password": "TestOnly!2026Secure"}, true))["proof"]
		checkIAMInvocation(t, f.actor.invoke(t, "identity.session.revoke", map[string]any{"id": f.ids.device, "proof": proof, "handoffRef": item.Ref, "handoffRevision": item.Revision}, true))
		f.proved = f.scalar(t, `SELECT count(*) FROM ai_task_waits w JOIN cap_invocations i ON i.tenant_id=w.tenant_id AND w.proof_invocation=i.invocation_id
    WHERE w.run_id=$1 AND w.status='resolved' AND i.capability='identity.session.revoke' AND i.account_id=$2 AND i.status='succeeded' AND i.origin='human-ui' AND w.resource_ref=$3`, card.RunID, f.owner, f.ids.device) == 1
	default:
		f.decisions(t, c, tr)
	}
	tr.HumanMS = time.Since(start).Milliseconds()
	if c.Entry == "mcp" {
		return
	}
	if c.Scenario == "stale-child" {
		f.crash(t, tr.RootRunID)
	}
	if c.Human == "restart" || c.Scenario == "stale-child" || c.Scenario == "choice" && c.Human == "expire" {
		if c.Human == "restart" {
			if _, err := f.pool.Exec(t.Context(), "UPDATE ai_task_turns SET attempts=1,lease_until=now()-interval '5 seconds' WHERE run_id=$1", tr.RootRunID); err != nil {
				t.Fatal(err)
			}
		}
		stop := taskTestWorker(t, f.pool)
		defer stop()
		deadline := f.start.Add(time.Duration(c.TimeoutSeconds) * time.Second)
		for {
			if f.scalar(t, `SELECT count(*) FROM ai_task_turns WHERE root_run_id=$1 AND ((parent_run_id=$1 AND status<>'running') OR (run_id=$1 AND status='expired'))`, tr.RootRunID) > 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("reconciliation did not finish")
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	var child *genai.AIRun
	for n := range 2 {
		next := f.resume(t, tr.RootRunID)
		if next == nil {
			if tr.ChildRunID != 0 {
				t.Fatal("lost continuation receipt")
			}
			continue
		}
		if n > 0 && tr.ChildRunID != next.ID {
			t.Fatal("different continuation on retry")
		}
		child = next
		tr.ChildRunID = next.ID
		f.answer = next.Answer
	}
	tr.Resumptions = int(f.scalar(t, "SELECT count(*) FROM ai_task_turns WHERE parent_run_id=$1", tr.RootRunID))
	f.capture(tr)
	// A terminal choice returns the Gateway receipt to the caller without
	// sending it back to the model after the resource scope has changed.
	if c.Scenario == "choice" && child != nil && len(f.commands) > len(f.replies) {
		for _, inv := range child.Invocations {
			if inv.Origin == "agent" && inv.CausationID == "run:"+itoa(child.ID) {
				f.replies = append(f.replies, evalReply{InvocationID: inv.InvocationID, Status: inv.Status, ErrorCode: inv.ErrorCode})
			}
		}
	}
}

func (f *evalFixture) resume(t *testing.T, id int64) *genai.AIRun {
	r := f.actor.request(t, "POST", "/api/ai/runs/"+itoa(id)+"/continue-after-approvals", nil, true)
	if r.Code != 200 {
		t.Fatalf("continuation HTTP %d", r.Code)
	}
	return decodeBody[genai.AIApprovalContinuation](t, r).Run
}

func (f *evalFixture) decisions(t *testing.T, c evaluation.TaskCase, tr *evaluation.TaskTrial) {
	required := 1
	if c.Scenario == "dual" {
		required = 2
	}
	if len(f.approvalIDs) != required {
		t.Fatalf("expected %d approvals, got %d", required, len(f.approvalIDs))
	}
	for i, id := range f.approvalIDs {
		path := "/api/capabilities/approvals/" + itoa(id) + "/decisions"
		accept := c.Human != "reject" && !(i == 1 && c.Human == "approve-cancel")
		input := map[string]any{"approve": accept}
		if accept && (c.Scenario == "secure" || c.Scenario == "dual") {
			input["secureInput"] = map[string]any{"password": f.secret}
		}
		if c.Human == "different-session" {
			other := loginTenantIAM(t, f.handler, "eval-user", "tenant-a")
			if other.request(t, "POST", path, input, true).Code != http.StatusForbidden || f.snapshot(t) != f.before {
				t.Fatal("secure form escaped login session")
			}
		}
		if c.Human == "expire" {
			if _, err := f.pool.Exec(t.Context(), "UPDATE cap_approvals SET expires_at=now()-interval '1 minute' WHERE id=$1", id); err != nil {
				t.Fatal(err)
			}
		}
		decision := f.actor.request(t, "POST", path, input, true)
		tr.HumanActions++
		if c.Human == "expire" {
			f.rejected = slices.Contains([]int{400, 409, 410}, decision.Code)
			continue
		}
		if decision.Code != 200 {
			t.Fatalf("decision HTTP %d", decision.Code)
		}
		receipt := decodeBody[gencapability.CapabilityResult](t, decision)
		if !slices.ContainsFunc(f.replies, func(r evalReply) bool { return r.ApprovalID == id && r.InvocationID == receipt.InvocationID }) {
			t.Fatal("decision did not keep original invocation")
		}
		if accept && receipt.Status != "succeeded" {
			t.Fatalf("decision failed: %s", receipt.ErrorCode)
		}
		if !accept {
			f.rejected = receipt.Status == "cancelled" || receipt.Status == "failed"
		}
		if c.Human == "approve-replay" {
			f.replayed = f.actor.request(t, "POST", path, input, true).Code == http.StatusConflict
			tr.HumanActions++
		}
		if i+1 < len(f.approvalIDs) && f.resume(t, tr.RootRunID) != nil {
			t.Fatal("resumed before all decisions")
		}
	}
}

// Reproduce the persisted state immediately after reserving a child and
// losing the worker. Its business side effects must never be guessed or retried.
func (f *evalFixture) crash(t *testing.T, id int64) {
	if _, err := f.pool.Exec(t.Context(), `WITH c AS (
  INSERT INTO ai_runs (tenant_id,account_id,department_id,session_id,agent,model,instruction_version,question,trace_id,correlation_id,causation_id,identity_binding_id,created_at,context)
  SELECT tenant_id,account_id,department_id,session_id,agent,model,instruction_version,question,'eval-lost',correlation_id,'approval-continuation:'||id,identity_binding_id,now()-interval '4 minutes',context
  FROM ai_runs WHERE id=$1 RETURNING id
 ),p AS (UPDATE ai_task_turns SET status='resumed',revision=revision+1 WHERE run_id=$1 RETURNING *)
 INSERT INTO ai_task_turns(tenant_id,run_id,root_run_id,parent_run_id,subject_id,organization_id,portal)
 SELECT p.tenant_id,c.id,p.root_run_id,p.run_id,p.subject_id,p.organization_id,p.portal FROM c CROSS JOIN p`, id); err != nil {
		t.Fatal(err)
	}
}
