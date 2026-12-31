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
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/outbox"
	"horizon/foundation/runtime/app"
	"horizon/foundation/runtime/transport"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	db "horizon/internal/repository/dbgen/digitalemployeedb"
)

// Requires the HR deployment and its isolated onboarding/approval fixture.
// Keep the real Gateway, outbox and employee worker, without starting external integrations.
func newEmployeeHRFixture(t *testing.T) (*hireFixture, iamClient, func(context.Context), *gateway.Gateway) {
	t.Helper()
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
	var gw *gateway.Gateway
	reg.AttachGateway = append(reg.AttachGateway, func(g *gateway.Gateway) { gw = g })
	handler, start := transport.HandlerWithRegistration(app.System{}, core, reg, iam)
	owner := loginTenantIAM(t, handler, f.rootAccount.Username, "tenant-a")
	installDigitalEmployees(t, owner)
	return f, owner, start, gw
}

func employeeHRIncoming(t *testing.T, f *hireFixture, gw *gateway.Gateway) []db.ListIncomingRow {
	t.Helper()
	routes, err := json.Marshal(gw.ObjectEventBindings())
	if err != nil {
		t.Fatal(err)
	}
	incoming, err := db.New(f.pool).ListIncoming(t.Context(), routes)
	if err != nil {
		t.Fatal(err)
	}
	return incoming
}

func relayEmployeeHREvents(t *testing.T, f *hireFixture) {
	t.Helper()
	relay := outbox.NewRelay(f.pool, nil)
	for {
		n, err := relay.Once(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			return
		}
	}
}

func TestDigitalEmployeeHROnboarding(t *testing.T) {
	f, owner, start, gw := newEmployeeHRFixture(t)
	ctx := t.Context()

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
		"events": []string{"project.created"}, "parameters": hrObj{"until": day(2)},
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
	relayEmployeeHREvents(t, f)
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
	checkDraft := func(event, expectedDate, review string) int64 {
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
		digest := contracts.Digest(contracts.Input{"id": id, "until": day(2)})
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
		return run
	}
	checkDraft(created, day(1), "approved")
	move := func(record hrObj, date string) hrObj {
		return f.run(t, "hr.onboarding.reschedule", hrObj{"id": id, "revision": record["revision"], "arrivalDate": date, "reason": privateNote})
	}
	moved := move(ready, day(2))
	lastDraft := checkDraft(rescheduled, day(2), "returned")
	trialWrite(t, owner, "post.pause", hrObj{"id": post, "revision": 2})
	move(moved, day(3))
	// The page still has counts and registration metadata, but the case
	// is no longer in the subscribed range. The old draft must stay private.
	filtered := f.run(t, "hr.onboarding.list", hrObj{"id": id, "until": day(2)})
	if filtered["total"] != float64(0) || filtered["all"] == nil {
		t.Fatal("expected empty onboarding page with counters")
	}
	trialReject(t, owner.invoke(t, "digitalEmployee.draft.get", hrObj{"id": lastDraft}, true), "forbidden")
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
	if incoming := employeeHRIncoming(t, f, gw); len(incoming) != 0 {
		t.Fatalf("paused post has %d eligible events", len(incoming))
	}
	runs := decodeData[hrObj](t, owner.invoke(t, "digitalEmployee.run.list", hrObj{}, true))
	if runs["total"] != float64(2) || calls.Load() != 2 || f.writer.creates != 0 {
		t.Fatalf("unexpected runs=%v calls=%d directory writes=%d", runs["total"], calls.Load(), f.writer.creates)
	}
}

// Performance indicators and templates share an entity. Jobs and grades even
// share the same event name. A post must only react to its own kind of record.
func TestDigitalEmployeeHRObjectEvents(t *testing.T) {
	f, owner, start, gw := newEmployeeHRFixture(t)
	const indicator = "hr.indicator.get@1.0.0"
	const template = "hr.performanceTemplate.get@1.0.0"
	const job, grade = "hr.job.get@1.0.0", "hr.grade.get@1.0.0"
	queries := []string{indicator, template, job, grade}
	indirect := []string{"hr.agreement.get@1.0.0", "hr.payType.get@1.0.0", "hr.salary.get@1.0.0", "hr.salary.context@1.0.0"}
	type observation struct {
		Post  digitalemployees.PostConfig
		Facts string
	}
	seen := make(chan observation, len(queries))
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req taskTestChat
		var input observation
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) == 0 ||
			json.Unmarshal([]byte(req.Messages[len(req.Messages)-1].Content), &input) != nil {
			t.Error("missing event observation in model request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		select {
		case seen <- input:
		default:
			t.Error("unexpected extra event observation")
		}
		taskTestReply(t, w, req, "", nil, "已核对记录")
	}))
	defer model.Close()
	saveAIConfig(t, owner, 0, hrObj{"agent.enabled": true, "aiModels.deepseek.baseUrl": model.URL + "/v1", "aiModels.deepseek.token": "fixture-only"})
	publishTeamTestAgent(t, owner, 1, "hr-record-observer", hrObj{"tools": slices.Concat(queries, indirect)})
	agents := []string{"hr-record-observer@1"}
	sources := decodeData[struct {
		Items []struct {
			Ref    string
			Events []string
		}
	}](t, owner.invoke(t, "digitalEmployee.source.list", hrObj{"agents": agents}, true))
	available := map[string][]string{}
	for _, item := range sources.Items {
		available[item.Ref] = item.Events
	}
	for _, ref := range indirect {
		if events, ok := available[ref]; !ok || len(events) != 0 {
			t.Fatalf("%s remains a query but cannot use an unrelated aggregate ID: offered=%v events=%v", ref, ok, events)
		}
	}
	subscribe := func(ref, event, wrong string) int64 {
		t.Helper()
		if !slices.Contains(available[ref], event) || (wrong != "" && slices.Contains(available[ref], wrong)) {
			t.Fatalf("unexpected subscriptions for %s: %v", ref, available[ref])
		}
		cfg := hrObj{
			"name": "核查 " + ref, "role": "人事专员", "scope": "新增记录", "goal": "核对新增记录",
			"criteria": "以最新资料为准", "limits": "只读", "mode": "main", "agents": agents,
			"source": ref, "allow": []string{ref}, "deny": []string{}, "triggers": []string{"event"},
		}
		if wrong != "" {
			cfg["events"] = []string{wrong}
			trialReject(t, owner.invoke(t, "digitalEmployee.post.save", cfg, true), "invalid")
		}
		cfg["events"] = []string{event}
		id := trialWrite(t, owner, "post.save", cfg)
		trialWrite(t, owner, "post.enable", hrObj{"id": id, "revision": 1})
		return id
	}
	const newIndicator, newTemplate = "hr.indicator.created", "hr.performanceTemplate.created"
	posts := map[string]int64{
		indicator: subscribe(indicator, newIndicator, newTemplate),
		template:  subscribe(template, newTemplate, newIndicator),
		job:       subscribe(job, "hr.catalog.created", ""),
		grade:     subscribe(grade, "hr.catalog.created", ""),
	}
	human := map[string]hrObj{}
	create := func(ref string, input hrObj) {
		t.Helper()
		read := strings.TrimSuffix(ref, "@1.0.0")
		record := f.run(t, strings.TrimSuffix(read, ".get")+".create", input)
		human[ref] = f.run(t, read, hrObj{"id": record["id"]})
	}
	create(grade, hrObj{"code": "G1", "name": "初级"})
	create(job, hrObj{"code": "OP", "name": "操作员"})
	create(indicator, hrObj{"definition": hrObj{
		"name": "Quality", "scope": "Assembly", "ownerId": f.manager, "source": "Quality register",
		"window": "Current review period", "unit": "%", "direction": "lower", "target": "0",
		"scoring": "Check the approved bands", "lowerLimit": "0", "upperLimit": "100", "weightBps": 10000, "evidence": "Signed report",
	}})
	create(template, hrObj{"definition": hrObj{
		"name": "Review", "scope": "Operators", "cycle": "monthly",
		"indicators": []any{hrObj{"versionId": human[indicator]["versionId"], "weightBps": 10000}},
	}})

	// Publish the whole batch before starting the consumer so both kinds
	// are available on its first scan, in either order.
	relayEmployeeHREvents(t, f)
	incoming := employeeHRIncoming(t, f, gw)
	if len(incoming) != len(posts) {
		t.Fatalf("expected one delivery per post, got %d deliveries for %d posts", len(incoming), len(posts))
	}
	for ref, id := range posts {
		if !slices.ContainsFunc(incoming, func(e db.ListIncomingRow) bool {
			return e.ID == id && e.AggregateID == human[ref]["id"]
		}) {
			t.Fatalf("wrong event selected for %s", ref)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 75*time.Second)
	defer cancel()
	start(ctx)
	for {
		var total, succeeded, failed int
		if err := f.pool.QueryRow(ctx, `SELECT count(*),count(*) FILTER (WHERE state='succeeded'),
			count(*) FILTER (WHERE state NOT IN ('queued','running','succeeded'))
			FROM digital_employee_runs WHERE tenant_id='tenant-a' AND trigger_kind='event'`).Scan(&total, &succeeded, &failed); err != nil {
			t.Fatal(err)
		}
		if total > len(queries) || failed > 0 {
			t.Fatalf("cross-kind or failed event runs: total=%d succeeded=%d failed=%d", total, succeeded, failed)
		}
		if succeeded == len(queries) {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("waiting for four records: total=%d succeeded=%d", total, succeeded)
		case <-time.After(150 * time.Millisecond):
		}
	}
	for range queries {
		select {
		case input := <-seen:
			ref := input.Post.Source
			want, ok := human[ref]
			var got hrObj
			if !ok || input.Post.Parameters["id"] != want["id"] || json.Unmarshal([]byte(input.Facts), &got) != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("unexpected event query or different delegated projection for %s", ref)
			}
			delete(human, ref)
		default:
			t.Fatal("event completed without forwarding a record to the model")
		}
	}
}
