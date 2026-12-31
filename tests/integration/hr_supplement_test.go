//go:build integration

package tests

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	ar "horizon/foundation/kernel/applicationruntime"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/identity"
)

const (
	hrSupplementRead = "hr.onboarding.supplementFields"
	hrSupplementSave = "hr.onboarding.supplement"
	hrSupplementLink = "hr.onboarding.issueSupplement"
)

func newSupplementToken() string {
	var secret [32]byte
	rand.Read(secret[:])
	return hex.EncodeToString(secret[:])
}

func TestHROnboardingSupplement(t *testing.T) {
	f := newHire(t)
	f.root.ctx = identity.WithInteractiveTenant(f.root.ctx, "tenant-a")
	ctx := identity.WithInteractiveTenant(t.Context(), "tenant-a")
	token := newSupplementToken()
	profile := f.profile()
	input := hrObj{"profile": profile, "supplementToken": token}
	created := f.run(t, "hr.onboarding.create", input)
	id := created["id"]
	expiry, err := time.Parse(time.RFC3339Nano, fmt.Sprint(created["supplementExpiresAt"]))
	if err != nil || time.Until(expiry) < 23*time.Hour+59*time.Minute || time.Until(expiry) > 24*time.Hour+time.Minute {
		t.Fatal("missing 24-hour expiry", err)
	}
	res, err := f.call(t, f.root, "hr.onboarding.create", input)
	rejected(t, res, err, "conflict")
	var cases int
	if err = f.pool.QueryRow(ctx, "SELECT count(*) FROM hr_onboardings WHERE tenant_id='tenant-a'").Scan(&cases); err != nil || cases != 1 {
		t.Fatal("token collision must roll back the attempted case", err)
	}
	read := c.Input{"token": token}
	res, err = f.call(t, f.root, hrSupplementRead, read)
	rejected(t, res, err, "forbidden")
	f.foreignHR(t)
	res, err = f.gw.InvokeAnonymous(identity.WithInteractiveTenant(ctx, "tenant-b"), hrSupplementRead, "1.0.0", read, "", "")
	rejected(t, res, err, "not_found")
	res, err = f.gw.InvokeAnonymous(ctx, hrSupplementRead, "1.0.0", read, "", "")
	succeeded(t, res, err)
	schema := decodePayload[struct {
		Groups []struct {
			Key    string
			Fields []string
		}
	}](t, res.Data)
	available := map[string][]string{}
	for _, g := range schema.Groups {
		available[g.Key] = g.Fields
	}
	if !slices.Contains(available["personal"], "email") || slices.Contains(available["personal"], "mobile") ||
		available["family"] != nil || available["appointment"] != nil || available["arrival"] != nil ||
		slices.Contains(available["identity"], "idNumber") || slices.Contains(available["identity"], "identityChecked") {
		t.Fatal("invalid projection of missing employee fields")
	}
	body, err := json.Marshal(res.Data)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{token, id.(string), "New Hire", "private-id", "13800000000", "Private Family"} {
		if strings.Contains(string(body), private) {
			t.Fatal("private data disclosed on scan")
		}
	}

	profile["email"] = "saved-by-hr@example.org"
	saved := f.run(t, "hr.onboarding.save", hrObj{"id": id, "revision": created["revision"], "profile": profile})
	for i, test := range []struct {
		patch hrObj
		code  string
	}{
		{hrObj{"departmentId": f.hrDept}, "invalid"},
		{hrObj{"identityChecked": true}, "invalid"},
		{hrObj{"employeeNo": "EMP-999"}, "invalid"},
		{hrObj{"email": "conflict@example.org"}, "conflict"},
		{hrObj{"family": []any{hrObj{"name": "Replacement"}}}, "conflict"},
		{hrObj{"birthDate": "2025-02-29"}, "invalid"},
	} {
		key := fmt.Sprintf("71ac4c9f-0cfb-42b9-9113-%012d", i)
		res, err = f.gw.InvokeAnonymous(ctx, hrSupplementSave, "1.0.0", c.Input{"token": token, "profile": test.patch}, key, "")
		rejected(t, res, err, test.code)
	}

	patch := c.Input{"token": token, "profile": hrObj{
		"birthDate": "2000-01-01", "address": "Private address", "contacts": []any{hrObj{"name": "Private contact", "phone": "13800000003"}},
	}}
	type receipt struct {
		key    string
		result *c.Result
		err    error
	}
	done := make(chan receipt, 2)
	for i := range 2 {
		go func() {
			key := fmt.Sprintf("72ac4c9f-0cfb-42b9-9113-%012d", i)
			result, failure := f.gw.InvokeAnonymous(ctx, hrSupplementSave, "1.0.0", patch, key, "")
			done <- receipt{key, result, failure}
		}()
	}
	a, b := <-done, <-done
	if a.err != nil || a.result.Status != c.StatusSucceeded {
		a, b = b, a
	}
	succeeded(t, a.result, a.err)
	rejected(t, b.result, b.err, "not_found")
	if data := decodePayload[hrObj](t, a.result.Data); len(data) != 1 || data["submitted"] != true {
		t.Fatal("the anonymous receipt must not contain the record")
	}
	res, err = f.gw.InvokeAnonymous(ctx, hrSupplementSave, "1.0.0", patch, a.key, "")
	if err != nil || !res.Replayed || res.Status != c.StatusSucceeded || res.InvocationID != a.result.InvocationID || res.Data != nil {
		t.Fatal("could not replay the original submission safely", err)
	}
	res, err = f.gw.InvokeAnonymous(ctx, hrSupplementRead, "1.0.0", read, "", "")
	rejected(t, res, err, "not_found")
	dossier := f.run(t, "hr.onboarding.get", hrObj{"id": id})
	got := dossier["profile"].(hrObj)
	history := dossier["history"].([]any)
	if got["email"] != profile["email"] || got["address"] != "Private address" || got["idNumber"] != profile["idNumber"] ||
		got["departmentId"] != float64(f.production) || history[len(history)-1].(hrObj)["event"] != "hr.onboarding.supplemented" ||
		dossier["revision"] != saved["revision"].(float64)+1 || dossier["stage"] != "draft" || f.writer.creates != 0 {
		t.Fatal("HR dossier did not show the merged profile and a single submission")
	}
	var consumed, privateAudit, receiptLeak bool
	var outbox int
	err = f.pool.QueryRow(ctx, `SELECT
		(SELECT supplement_token_hash IS NULL AND supplement_expires_at IS NULL FROM hr_onboardings WHERE tenant_id='tenant-a' AND id=$1),
		EXISTS (SELECT 1 FROM cap_invocations WHERE tenant_id='tenant-a' AND origin='anonymous' AND (input<>'{}'::jsonb OR result->'data'<>'null'::jsonb)),
		EXISTS (SELECT 1 FROM cap_invocations WHERE tenant_id='tenant-a' AND (strpos(input::text,$2)>0 OR strpos(result::text,$2)>0)),
		(SELECT count(*) FROM cap_outbox WHERE tenant_id='tenant-a' AND event_type='hr.onboarding.supplemented'
			AND aggregate_id=$1 AND invocation_id=$3 AND account_id=0 AND payload=jsonb_build_object('id',$1::text,'revision',$4::bigint))`,
		id, token, a.result.InvocationID, int64(dossier["revision"].(float64))).Scan(&consumed, &privateAudit, &receiptLeak, &outbox)
	if err != nil || !consumed || privateAudit || receiptLeak || outbox != 1 {
		t.Fatalf("receipt isolation or atomicity failed: %v %v %v %d %v", consumed, privateAudit, receiptLeak, outbox, err)
	}
}

func TestHROnboardingSupplementLifecycle(t *testing.T) {
	f := newHire(t)
	f.root.ctx = identity.WithInteractiveTenant(f.root.ctx, "tenant-a")
	ctx := identity.WithInteractiveTenant(t.Context(), "tenant-a")
	expired, old, current := newSupplementToken(), newSupplementToken(), newSupplementToken()
	created := f.run(t, "hr.onboarding.create", hrObj{"profile": f.profile(), "supplementToken": expired})
	id := created["id"]
	issue := hrObj{"id": id, "revision": created["revision"], "supplementToken": old}
	outsider := f.account(t, "supplement-outsider", "hr.onboarding.list")
	// A one-use guest credential must never come from a model.
	res, err := f.callWith(t, f.root, hrSupplementLink, issue, "model-supplement-token", c.OriginAgent)
	rejected(t, res, err, "secure_exchange_required")
	res, err = f.callWith(t, f.root, "hr.onboarding.create", hrObj{"profile": f.profile(), "supplementToken": old}, "model-intake-token", c.OriginAgent)
	rejected(t, res, err, "secure_exchange_required")
	res, err = f.call(t, outsider, hrSupplementLink, issue)
	rejected(t, res, err, "forbidden")
	mismatch := f.root
	mismatch.ctx = identity.WithInteractiveTenant(mismatch.ctx, "tenant-b")
	res, err = f.call(t, mismatch, hrSupplementLink, issue)
	rejected(t, res, err, "forbidden")
	if _, err = f.pool.Exec(ctx, `UPDATE hr_onboardings SET supplement_expires_at=now()-interval '1 second' WHERE tenant_id='tenant-a' AND id=$1`, id); err != nil {
		t.Fatal(err)
	}
	blocked := func(token string) {
		t.Helper()
		res, err := f.gw.InvokeAnonymous(ctx, hrSupplementRead, "1.0.0", c.Input{"token": token}, "", "")
		rejected(t, res, err, "not_found")
	}
	blocked(expired)
	issued := f.run(t, hrSupplementLink, issue)
	issue["supplementToken"] = current
	res, err = f.call(t, f.root, hrSupplementLink, issue)
	rejected(t, res, err, "conflict")
	issue["revision"] = issued["revision"]
	issued = f.run(t, hrSupplementLink, issue)
	blocked(old)
	res, err = f.gw.InvokeAnonymous(ctx, hrSupplementRead, "1.0.0", c.Input{"token": current}, "", "")
	succeeded(t, res, err)

	// Editing a preview returns the case to draft. The old QR must not
	// become valid again as a side effect of that transition.
	template := f.run(t, "hr.template.create", hrObj{"hrManagerId": f.hrManager})
	draft := f.run(t, "approval.template.get", hrObj{"templateCode": template["templateCode"]})
	res, err = f.callWith(t, f.root, "approval.template.publish", hrObj{"design": draft["design"], "expectedRevision": draft["revision"], "requestId": "publish-hr"}, "publish-hr", c.OriginHumanUI)
	succeeded(t, res, err)
	preview := f.run(t, "hr.onboarding.preview", hrObj{"id": id, "revision": issued["revision"], "applicantDepartmentId": f.hrDept})
	blocked(current)
	saved := f.run(t, "hr.onboarding.save", hrObj{"id": id, "revision": preview["revision"], "profile": f.profile()})
	blocked(current)
	current = newSupplementToken()
	issue["revision"] = saved["revision"]
	issue["supplementToken"] = current
	issued = f.run(t, hrSupplementLink, issue)
	for range 2 {
		res, err = f.gw.InvokeAnonymous(ctx, hrSupplementRead, "1.0.0", c.Input{"token": current}, "", "")
		succeeded(t, res, err)
	}
	operator := f.account(t, "workspace-operator", "hr.onboarding.list", "hr.onboarding.cancel")
	app := decodePayload[ar.ApplicationV2](t, f.ok(t, operator, "application.runtime.resolve", hrObj{"applicationId": "hr"}).Data)
	ref := &c.RuntimeReference{ApplicationID: app.ID, PageID: "hr.workspace", MetadataVersion: app.MetadataVersion,
		ApplicationVersion: app.ApplicationVersion, DefinitionDigest: app.DefinitionDigest,
		InstallationRevision: app.InstallationRevision, CatalogRevision: app.CatalogRevision}
	var version string
	for _, provider := range app.Protocol.Providers {
		if provider.ID == ref.PageID && provider.Capability.Name == "hr.onboarding.list" {
			version = provider.Capability.Version
		}
	}
	if version != "1.0.1" {
		t.Fatalf("workspace list version = %q", version)
	}
	request := gateway.Request{Name: "hr.onboarding.list", Version: version, Origin: c.OriginAgent, Input: c.Input{"view": "all", "id": id}}
	res, err = f.gw.Invoke(operator.ctx, request)
	succeeded(t, res, err)
	if decodePayload[hrObj](t, res.Data)["items"].([]any)[0].(hrObj)["revision"] != nil {
		t.Fatal("the assistant received the workspace-only revision")
	}
	// The web provider pins its read version. The action also carries the page reference.
	request.Origin = c.OriginHumanUI
	res, err = f.gw.Invoke(operator.ctx, request)
	succeeded(t, res, err)
	list := decodePayload[hrObj](t, res.Data)
	row := list["items"].([]any)[0].(hrObj)
	if row["caseNo"] != id || row["revision"] != issued["revision"] || row["supplement"] != "waiting" {
		t.Fatal("workspace did not return the current draft and its revision")
	}
	cancel := hrObj{"id": row["caseNo"], "revision": row["revision"], "reason": "Cancelled"}
	res, err = f.call(t, outsider, "hr.onboarding.cancel", cancel)
	rejected(t, res, err, "forbidden")
	res, err = f.call(t, f.root, "hr.onboarding.cancel", hrObj{"id": id, "revision": saved["revision"], "reason": "Outdated"})
	rejected(t, res, err, "conflict")
	res, err = f.gw.Invoke(operator.ctx, gateway.Request{Name: "hr.onboarding.cancel", Version: "1.0.0",
		Origin: c.OriginHumanUI, Runtime: ref, IdempotencyKey: "workspace-cancel", Input: cancel})
	succeeded(t, res, err)
	cancelled := decodePayload[hrObj](t, res.Data)
	blocked(current)
	list = f.run(t, "hr.onboarding.list", hrObj{"view": "cancelled", "id": id})
	if list["draft"] != float64(0) || list["cancelled"] != float64(1) || list["items"].([]any)[0].(hrObj)["status"] != "cancelled" {
		t.Fatal("cancelled case was not moved out of drafts")
	}
	issue["revision"] = cancelled["revision"]
	issue["supplementToken"] = newSupplementToken()
	res, err = f.call(t, f.root, hrSupplementLink, issue)
	rejected(t, res, err, "conflict")
}
