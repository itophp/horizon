//go:build integration && hrintegration

package tests

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"horizon/applications/digitalemployees"
	"horizon/deployment"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/outbox"
	"horizon/foundation/runtime/app"
	"horizon/foundation/runtime/transport"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	db "horizon/internal/repository/dbgen/digitalemployeedb"
)

// Requires the HR deployment and its isolated onboarding/approval fixture.
// Keep the real Gateway, outbox and employee worker, without starting external integrations.
func TestDigitalEmployeeHROnboarding(t *testing.T) {
	f := newHire(t)
	ctx := t.Context()
	iam := identity.New(f.pool, false)
	core := governance.New(f.pool, iam, governance.Options{
		EncryptionKey: []byte("01234567890123456789012345678901"), AITraceDir: t.TempDir(),
		StorageRoot: t.TempDir(), PublicWorkspace: "tenant-a",
	})
	plugins := deployment.BuiltinPlugins(core)
	if err := iam.ConfigurePluginPermissions(plugins.Catalog); err != nil {
		t.Fatal(err)
	}
	reg := deployment.WithPlugins(core, plugins)
	reg.Workers = nil
	for _, plugin := range plugins.Plugins() {
		if employee, ok := plugin.(digitalemployees.Plugin); ok {
			if err := employee.Start(ctx); err != nil {
				t.Fatal(err)
			}
			reg.Workers = employee.Workers()
		}
	}
	if len(reg.Workers) == 0 {
		t.Fatal("digital employee worker missing from HR deployment")
	}
	handler, start := transport.HandlerWithRegistration(app.System{}, core, reg, iam)
	owner := loginTenantIAM(t, handler, f.rootAccount.Username, "tenant-a")
	installDigitalEmployees(t, owner)

	const source = "hr.onboarding.list@1.0.0"
	const created, rescheduled = "hr.onboarding.created", "hr.onboarding.rescheduled"
	now := time.Now().UTC()
	name := fmt.Sprintf("Hire %x", now.UnixNano())
	day := func(n int) string { return now.AddDate(0, 0, n).Format(time.DateOnly) }
	profile := f.profile()
	profile["name"], profile["plannedDate"] = name, day(1)
	privateNote := "reschedule-" + name
	privateFields := []string{profile["mobile"].(string), profile["idNumber"].(string),
		profile["family"].([]any)[0].(hrObj)["name"].(string), privateNote}
	seen := make(chan string, 2)
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req taskTestChat
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
			t.Errorf("invalid model request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var input struct {
			Post  digitalemployees.PostConfig
			Facts string
		}
		var facts struct {
			Items []struct{ CaseNo, Name, ArrivalDate, Status, EmployeeNo string }
		}
		message := req.Messages[len(req.Messages)-1]
		if message.Role != "user" || json.Unmarshal([]byte(message.Content), &input) != nil ||
			json.Unmarshal([]byte(input.Facts), &facts) != nil || len(facts.Items) != 1 {
			t.Error("expected one onboarding case from the event-bound query")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		item := facts.Items[0]
		if item.CaseNo == "" || input.Post.Parameters["id"] != item.CaseNo || item.Name != name ||
			item.Status != "ready" || input.Post.Source != source {
			t.Error("incorrect onboarding projection for delegated agent")
		}
		for _, private := range privateFields {
			if strings.Contains(message.Content, private) {
				t.Error("fields outside the onboarding list reached the model")
			}
		}
		select {
		case seen <- input.Facts:
		default:
			t.Error("unexpected extra onboarding query")
		}
		calls.Add(1)
		taskTestReply(t, w, req, "", nil, "预计到岗 "+item.ArrivalDate)
	}))
	defer model.Close()
	saveAIConfig(t, owner, 0, hrObj{"agent.enabled": true, "aiModels.deepseek.baseUrl": model.URL + "/v1", "aiModels.deepseek.token": "fixture-only"})
	const detail = "hr.onboarding.get@1.0.0"
	queries := []string{source, detail, "hr.employee.list@1.0.0", "hr.probation.list@1.0.0", "hr.agreement.list@1.0.0", "hr.reminder.list@1.0.0", "hr.report.monthly@1.0.0", "hr.service.list@1.0.0"}
	publishTeamTestAgent(t, owner, 1, "hr-observer", hrObj{"tools": queries})
	agents := []string{"hr-observer@1"}
	sources := decodeData[struct {
		Items []struct {
			Ref      string
			ReadOnly bool
			Events   []string
		}
	}](t, owner.invoke(t, "digitalEmployee.source.list", hrObj{"agents": agents}, true))
	available := make(map[string][]string)
	for _, item := range sources.Items {
		if !item.ReadOnly || !slices.Contains(queries, item.Ref) {
			t.Fatalf("unexpected source %s", item.Ref)
		}
		available[item.Ref] = item.Events
	}
	if len(available) != len(queries) || !slices.Contains(available[source], created) || !slices.Contains(available[source], rescheduled) {
		t.Fatalf("missing HR sources or onboarding event bindings: %v", available)
	}
	// hr.template.create also touches onboarding but its event identifies an
	// approval template. Verify the emitted record, not just the catalog.
	const templateEvent = "hr.template.prepared"
	for _, ref := range []string{source, detail} {
		if !slices.Contains(available[ref], created) || slices.Contains(available[ref], templateEvent) ||
			slices.Contains(available[ref], "hr.provisioning.accountCreated") || slices.Contains(available[ref], "hr.provisioning.assigned") {
			t.Fatalf("incorrect onboarding subscriptions for %s: %v", ref, available[ref])
		}
	}
	cfg := hrObj{
		"name": t.Name(), "role": "入职专员", "scope": "新建或改期的入职单", "goal": "核对预计到岗日期",
		"criteria": "以最新安排为准", "limits": "只读", "mode": "main", "agents": agents,
		"source": source, "allow": []string{source}, "deny": []string{}, "triggers": []string{"event"},
		"events": []string{"project.created"},
	}
	trialReject(t, owner.invoke(t, "digitalEmployee.post.save", cfg, true), "invalid")
	for _, ref := range []string{detail, source} {
		cfg["source"], cfg["allow"], cfg["events"] = ref, []string{ref}, []string{templateEvent}
		trialReject(t, owner.invoke(t, "digitalEmployee.post.save", cfg, true), "invalid")
	}
	cfg["events"] = []string{created, rescheduled}
	post := trialWrite(t, owner, "post.save", cfg)

	// Publish an older unrelated case before enabling. A full-list lookup or
	// replay of that event would send the wrong case to the model.
	f.run(t, "hr.onboarding.create", hrObj{"profile": hrObj{}})
	relay := outbox.NewRelay(f.pool, nil)
	for {
		n, err := relay.Once(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			break
		}
	}
	trialWrite(t, owner, "post.enable", hrObj{"id": post, "revision": 1})
	ready := f.approveProfile(t, profile)
	var aggregate string
	if err := f.pool.QueryRow(ctx, `SELECT aggregate_type FROM cap_outbox
		WHERE tenant_id='tenant-a' AND event_type=$1 LIMIT 1`, templateEvent).Scan(&aggregate); err != nil || aggregate != "approval_template" {
		t.Fatalf("template event aggregate=%q err=%v", aggregate, err)
	}
	id := ready["id"].(string)
	// Start after approval so the created event must read the newer ready state.
	runCtx, cancel := context.WithTimeout(ctx, 50*time.Second)
	defer cancel()
	start(runCtx)
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	wait := func(event string) {
		t.Helper()
		select {
		case <-runCtx.Done():
			t.Fatalf("waiting for %s: %v", event, runCtx.Err())
		case <-tick.C:
		}
	}
	checkDraft := func(event, expectedDate, review string) {
		t.Helper()
		var run int64
		for {
			var state, failure string
			err := f.pool.QueryRow(ctx, `SELECT r.id,r.state,r.failure FROM digital_employee_runs r
				JOIN cap_events e ON e.tenant_id=r.tenant_id AND e.event_id=r.event_key AND e.aggregate_id=r.object_ref
				WHERE r.tenant_id='tenant-a' AND r.post_id=$1 AND r.trigger_kind='event' AND r.object_ref=$2 AND e.event_type=$3`,
				post, id, event).Scan(&run, &state, &failure)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				t.Fatal(err)
			}
			if err == nil && state == "succeeded" {
				break
			}
			if err == nil && state != "queued" && state != "running" {
				t.Fatalf("%s ended in %s: %s", event, state, failure)
			}
			wait(event)
		}
		// The source must match the human projection at the same stage. A
		// planned number need not yet be the assigned employee number.
		human := f.run(t, "hr.onboarding.list", hrObj{"id": id})
		var actual hrObj
		select {
		case payload := <-seen:
			if err := json.Unmarshal([]byte(payload), &actual); err != nil || !reflect.DeepEqual(actual["items"], human["items"]) {
				t.Fatalf("%s delegated records differ from the human query", event)
			}
		default:
			t.Fatal("draft completed without an authorized source read")
		}
		// HR keeps query inputs private and results transient. Match the exact
		// case lookup by its Gateway digest without requiring a plaintext audit.
		digest := contracts.Digest(contracts.Input{"id": id})
		var reads int
		if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM cap_invocations WHERE tenant_id='tenant-a' AND account_id=$1
			AND origin='agent' AND capability='hr.onboarding.list' AND capability_version='1.0.0' AND status='succeeded'
			AND correlation_id=$2 AND input_digest=$3 AND result->>'data' IS NULL`, f.rootAccount.ID, fmt.Sprintf("digitalEmployee:%d", run), digest).Scan(&reads); err != nil || reads != 1 {
			t.Fatalf("expected delegated Gateway lookup for %s, got %d: %v", event, reads, err)
		}
		draft := func() hrObj {
			return decodeData[hrObj](t, owner.invoke(t, "digitalEmployee.draft.get", hrObj{"id": run}, true))
		}
		if d := draft(); d["review"] != "pending" || d["content"] != "预计到岗 "+expectedDate {
			t.Fatalf("draft does not reflect %s", event)
		}
		trialWrite(t, owner, "draft.review", hrObj{"id": run, "review": review})
		if draft()["review"] != review {
			t.Fatalf("review missing for %s", event)
		}
	}
	checkDraft(created, day(1), "approved")
	move := func(record hrObj, date string) hrObj {
		return f.run(t, "hr.onboarding.reschedule", hrObj{"id": id, "revision": record["revision"], "arrivalDate": date, "reason": privateNote})
	}
	moved := move(ready, day(2))
	checkDraft(rescheduled, day(2), "returned")
	trialWrite(t, owner, "post.pause", hrObj{"id": post, "revision": 2})
	move(moved, day(3))
	for {
		var published int
		if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM cap_events WHERE tenant_id='tenant-a'
			AND aggregate_id=$1 AND event_type=$2`, id, rescheduled).Scan(&published); err != nil {
			t.Fatal(err)
		}
		if published == 2 {
			break
		}
		wait("reschedule after pause")
	}
	if incoming, err := db.New(f.pool).ListIncoming(ctx); err != nil || len(incoming) != 0 {
		t.Fatalf("paused post has %d eligible events: %v", len(incoming), err)
	}
	runs := decodeData[hrObj](t, owner.invoke(t, "digitalEmployee.run.list", hrObj{}, true))
	if runs["total"] != float64(2) || calls.Load() != 2 || f.writer.creates != 0 {
		t.Fatalf("unexpected runs=%v calls=%d directory writes=%d", runs["total"], calls.Load(), f.writer.creates)
	}
}
