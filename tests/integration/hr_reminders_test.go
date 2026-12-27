//go:build integration

package tests

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"horizon/applications/hr"
	hrport "horizon/applications/hr/port"
	genidentity "horizon/foundation/gen/identity"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
)

type hrReminderSink struct {
	calls       int
	tenant, day string
	recipient   int64
	err         error
}

func (s *hrReminderSink) SendReminder(_ context.Context, tenant string, recipient int64, day string) error {
	s.calls++
	s.tenant, s.recipient, s.day = tenant, recipient, day
	return s.err
}

func TestHRReminders(t *testing.T) {
	sink := &hrReminderSink{}
	f := newHire(t, func(p *hr.Plugin) { p.ReminderMessenger = sink })
	list := func() hrObj { return f.run(t, "hr.reminder.list", hrObj{}) }
	start := list()
	today, err := time.Parse(time.DateOnly, start["today"].(string))
	if err != nil {
		t.Fatal(err)
	}
	day := func(n int) string { return today.AddDate(0, 0, n).Format(time.DateOnly) }
	execute := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}

	// An approved hire uses its revised arrival date. The simulated approval
	// also supplies a real template version for the separately bound transfer.
	ready := f.approve(t)
	execute(`UPDATE hr_onboardings SET appointments=jsonb_build_array(jsonb_build_object('arrivalDate',$2::text))
 WHERE tenant_id='tenant-a' AND id=$1`, ready["id"], day(1))

	id := insertHRStaff(t, f)
	check := f.run(t, "hr.reminder.getExpiry", hrObj{"id": id})
	if check["idExpiry"] != "" {
		t.Fatal("an imported employee unexpectedly has an ID expiry date")
	}
	date := hrObj{"id": id, "revision": check["revision"], "idExpiry": day(30)}
	added := f.run(t, "hr.reminder.setExpiry", date)
	date["revision"] = added["revision"]
	date["idExpiry"] = day(31)
	if _, err = f.call(t, f.root, "hr.reminder.setExpiry", date); err == nil {
		t.Fatal("overwrote a recorded date")
	}
	if check = f.run(t, "hr.reminder.getExpiry", hrObj{"id": id}); check["idExpiry"] != day(30) {
		t.Fatal(check)
	}
	execute(`WITH source AS (
 INSERT INTO hr_onboardings(tenant_id,organization_id,owner_id,stage,profile)
 SELECT tenant_id,organization_id,owner_id,'confirmed',jsonb_build_object('birthDate',$2::text,'idNumber','not-public',
 'certificates',jsonb_build_array(jsonb_build_object('expires',$3::text),jsonb_build_object('expires','legacy')))
 FROM hr_employees WHERE id::text=$1 RETURNING id)
 UPDATE hr_employees SET onboarding_id=source.id,status='probation',probation_due=$4::text::date,actual_date=$5::text::date
 FROM source WHERE hr_employees.id::text=$1`, id, "2000"+day(3)[4:], day(30), day(7), "2000"+day(7)[4:])
	execute(`INSERT INTO hr_agreements(tenant_id,employee_id,owner_id,assignment_revision,kind,stage,agreement_no,category,
 employer,start_date,end_date,effective_date,signed_date,note,assignment)
 SELECT tenant_id,id,owner_id,assignment_revision,'sign','applied','secret-contract','fixed','Employer',actual_date,$2::text::date,actual_date,actual_date,'',assignment
 FROM hr_employees WHERE id::text=$1`, id, day(90))
	execute(`INSERT INTO hr_changes(tenant_id,employee_id,owner_id,employee_revision,kind,effective_date,stage,previous_assignment,proposed_assignment,details,tasks)
 SELECT tenant_id,id,owner_id,assignment_revision,'departure',$2::text::date,'applied',assignment,assignment,'{}','{"assets":{}}'
 FROM hr_employees WHERE id::text=$1`, id, day(-1))
	execute(`WITH approval AS (
 INSERT INTO approval_instances(id,tenant_id,applicant_id,version_id,connection_key,snapshot)
 SELECT 'transfer-instance',tenant_id,applicant_id,version_id,connection_key,
   jsonb_set(snapshot,'{templateCode}','"HR_TRANSFER"') FROM approval_instances WHERE tenant_id='tenant-a' LIMIT 1
 RETURNING id,tenant_id,applicant_id,snapshot),
 submission AS (
 INSERT INTO approval_submissions(tenant_id,instance_id,request_id,receipt)
 SELECT tenant_id,id,'transfer-request','{}' FROM approval)
 INSERT INTO hr_changes(tenant_id,employee_id,owner_id,employee_revision,kind,effective_date,stage,previous_assignment,proposed_assignment,details,tasks,approval)
 SELECT e.tenant_id,e.id,e.owner_id,e.assignment_revision,'transfer',$2::text::date,'submitted',e.assignment,e.assignment,'{}','{}',
 a.snapshot || jsonb_build_object('applicantId',a.applicant_id,'submissionKey','transfer-request')
 FROM hr_employees e JOIN approval a ON a.tenant_id=e.tenant_id WHERE e.id::text=$1`, id, day(1))

	due := list()
	for key, count := range map[string]int{"arrival": 1, "probation": 1, "agreement": 1, "document": 2, "anniversary": 1, "birthday": 1, "transfer": 1, "departure": 1, "total": 9} {
		if due[key] != float64(count) {
			t.Fatalf("wrong %s count: %v", key, due)
		}
	}
	raw, err := json.Marshal(due)
	if err != nil || strings.Contains(string(raw), "not-public") || strings.Contains(string(raw), "secret-contract") || strings.Contains(string(raw), "2000-") {
		t.Fatal("private data in reminder list", err)
	}
	stats := f.run(t, "hr.reminder.list", hrObj{"summaryOnly": true})
	if stats["total"] != due["total"] || len(stats["items"].([]any)) != 0 || len(stats["recipients"].([]any)) != 0 {
		t.Fatal("dashboard projection", stats)
	}

	actor := f.account(t, "reminder-list", "hr.reminder.list")
	for name, input := range map[string]hrObj{
		"hr.reminder.getExpiry": {"id": id}, "hr.reminder.setExpiry": date,
		"hr.reminder.send":  {"recipient": f.root.id, "day": day(0), "channel": "wecom"},
		"hr.reminder.claim": {"recipient": f.root.id, "day": day(0), "channel": "wecom"},
	} {
		if _, err = f.call(t, actor, name, input); err == nil {
			t.Fatal("list grant included", name)
		}
	}
	notify := func(recipient int64, channel string) hrObj {
		return hrObj{"recipient": recipient, "channel": channel, "day": day(0)}
	}
	if _, err = f.call(t, f.root, "hr.reminder.send", notify(f.manager, "wecom")); err == nil || sink.calls != 0 {
		t.Fatal("arbitrary recipient accepted")
	}
	wrongDay := notify(f.root.id, "wecom")
	wrongDay["day"] = day(-1)
	if _, err = f.call(t, f.root, "hr.reminder.send", wrongDay); err == nil || sink.calls != 0 {
		t.Fatal("stale day accepted")
	}
	for _, channel := range []string{"inbox", "wecom"} {
		in := notify(f.root.id, channel)
		for index := range 2 {
			result, err := f.callWith(t, f.root, "hr.reminder.send", in, "daily-"+channel, c.OriginHumanUI)
			if err != nil || result.Replayed != (index == 1) {
				t.Fatalf("daily %s: %v %+v", channel, err, result)
			}
		}
		if _, err = f.call(t, f.root, "hr.reminder.send", in); err == nil {
			t.Fatal("duplicate daily submission", channel)
		}
	}
	if sink.calls != 1 || sink.tenant != "tenant-a" || sink.day != day(0) || sink.recipient != f.root.id {
		t.Fatal(sink)
	}
	waiting := list()["recipients"].([]any)[0].(hrObj)
	if waiting["inbox"] != "awaiting" || waiting["approvalId"] == nil {
		t.Fatal("missing confirmation", waiting)
	}
	if len(decodePayload[[]hrObj](t, f.ok(t, f.root, "notification.sent.read", hrObj{}).Data)) != 0 {
		t.Fatal("inbox notification sent without confirmation")
	}
	approvalID := int64(waiting["approvalId"].(float64))
	reply, err := f.gw.Decide(f.root.ctx, approvalID, true, "")
	succeeded(t, reply, err)
	if _, err = f.gw.Decide(f.root.ctx, approvalID, true, ""); err == nil {
		t.Fatal("approved twice")
	}
	out := list()["recipients"].([]any)
	if len(out) != 1 || out[0].(hrObj)["inbox"] != "submitted" || out[0].(hrObj)["wecom"] != "submitted" {
		t.Fatal(out)
	}
	sent := decodePayload[[]hrObj](t, f.ok(t, f.root, "notification.sent.read", hrObj{}).Data)
	if len(sent) != 1 || strings.Contains(fmt.Sprint(sent), "New Hire") || strings.Contains(fmt.Sprint(sent), "EMP-100") {
		t.Fatal("non-generic message", sent)
	}

	// A definite refusal is retryable. An uncertain write is never retried.
	execute(`UPDATE hr_employees SET owner_id=$1 WHERE id::text=$2`, f.manager, id)
	sink.err = errors.New("delivery rejected")
	if _, err = f.call(t, f.root, "hr.reminder.send", notify(f.manager, "wecom")); err == nil {
		t.Fatal("failure reported as success")
	}
	sink.err = hrport.ErrReminderUncertain
	for range 2 {
		if _, err = f.call(t, f.root, "hr.reminder.send", notify(f.manager, "wecom")); err == nil {
			t.Fatal("ambiguous delivery reported as success")
		}
	}
	if sink.calls != 3 {
		t.Fatalf("uncertain delivery was repeated, calls=%d", sink.calls)
	}
	f.run(t, "hr.reminder.send", notify(f.manager, "inbox"))
	delivery := func(actor projectActor, owner int64) hrObj {
		t.Helper()
		all := decodePayload[hrObj](t, f.ok(t, actor, "hr.reminder.list", hrObj{}).Data)
		for _, raw := range all["recipients"].([]any) {
			r := raw.(hrObj)
			if r["recipient"] == float64(owner) {
				return r
			}
		}
		t.Fatal("manager not found")
		return nil
	}
	m := delivery(f.root, f.manager)
	if m["wecom"] != "unknown" || m["inbox"] != "awaiting" {
		t.Fatal(m)
	}
	rejectedResult, err := f.gw.Decide(f.root.ctx, int64(m["approvalId"].(float64)), false, "")
	if err != nil || rejectedResult.Status != c.StatusCancelled || delivery(f.root, f.manager)["inbox"] != "cancelled" {
		t.Fatal("rejection status", err, rejectedResult)
	}

	// Expiration is tracked by the platform card, independently of its
	// invocation trace. An expired confirmation must never become actionable.
	execute(`UPDATE hr_employees SET owner_id=$1 WHERE id::text=$2`, f.hrManager, id)
	f.run(t, "hr.reminder.send", notify(f.hrManager, "inbox"))
	expired := int64(delivery(f.root, f.hrManager)["approvalId"].(float64))
	execute(`UPDATE cap_approvals SET expires_at=now()-interval '1 minute' WHERE tenant_id='tenant-a' AND id=$1`, expired)
	if closed := delivery(f.root, f.hrManager); closed["inbox"] != "closed" || closed["approvalId"] != nil {
		t.Fatal("actionable expired card", closed)
	}
	if _, err = f.gw.Decide(f.root.ctx, expired, true, ""); err == nil {
		t.Fatal("approval after expiry")
	}

	sender := f.account(t, "hr-notifier", "hr.reminder.send", "hr.reminder.list", "notification.send")
	execute(`UPDATE hr_employees SET owner_id=$1 WHERE id::text=$2`, actor.id, id)
	f.ok(t, sender, "hr.reminder.send", notify(actor.id, "inbox"))
	pending := int64(delivery(sender, actor.id)["approvalId"].(float64))
	if delivery(f.root, actor.id)["approvalId"] != nil {
		t.Fatal("exposed another sender's approval")
	}
	execute(`UPDATE iam_roles SET grants='[]'::jsonb WHERE tenant_id='tenant-a' AND code=$1`, sender.name)
	if _, err = f.gw.Decide(sender.ctx, pending, true, ""); err == nil {
		t.Fatal("revoked sender approved notification")
	}

	execute(`UPDATE hr_changes SET effective_date=$1::text::date WHERE tenant_id='tenant-a' AND kind='departure'`, day(2))
	if list()["departure"] != float64(0) {
		t.Fatal("default handover rule included a later departure")
	}
	workspace := f.run(t, "settings.workspace.read", hrObj{"applicationId": "hr"})
	if len(workspace["definitions"].([]any)) != 12 {
		t.Fatal("expected 12 HR settings")
	}
	draft := f.run(t, "settings.draft.create", hrObj{"applicationId": "hr", "target": hrObj{"kind": "workspace", "id": 0},
		"changes": []any{hrObj{"key": "hr.reminderProbation2", "operation": "set", "value": "8"}, hrObj{"key": "hr.reminderDeparture", "operation": "set", "value": "2"}}, "baseRevision": workspace["revision"], "reason": "adjust reminder threshold"})
	if list()["probation"] != float64(1) {
		t.Fatal("unpublished change became active")
	}
	f.run(t, "settings.draft.publish", hrObj{"applicationId": "hr", "id": draft["id"], "baseRevision": workspace["revision"], "proof": ""})
	if active := list(); active["probation"] != float64(0) || active["departure"] != float64(1) {
		t.Fatal("the published threshold did not take effect")
	}

	own := f.account(t, "hr-reminders-own")
	grants := []*genidentity.PermissionGrant{}
	for _, name := range []string{"hr.reminder.list", "hr.reminder.send", "hr.reminder.getExpiry", "hr.reminder.setExpiry"} {
		grants = append(grants, &genidentity.PermissionGrant{Permission: name, Effect: "allow", Scope: "OWN"})
	}
	seedTenantRole(t, f.pool, "tenant-a", "hr-only-my-reminders", f.root.id, own.id, grants)
	principal, err := f.iam.PrincipalForTask(t.Context(), "tenant-a", own.id)
	if err != nil {
		t.Fatal(err)
	}
	own.ctx = identity.WithPrincipal(t.Context(), principal)
	isolated := func(actor projectActor) {
		t.Helper()
		if report := decodePayload[hrObj](t, f.ok(t, actor, "hr.reminder.list", hrObj{}).Data); report["total"] != float64(0) {
			t.Fatal("out-of-scope reminders", report)
		}
		for name, in := range map[string]hrObj{"hr.reminder.send": notify(f.root.id, "wecom"), "hr.reminder.getExpiry": {"id": id}, "hr.reminder.setExpiry": date} {
			if _, err := f.call(t, actor, name, in); err == nil {
				t.Fatal("out-of-scope action", name)
			}
		}
	}
	isolated(own)
	isolated(f.foreignHR(t))
}
