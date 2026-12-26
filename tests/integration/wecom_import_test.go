//go:build integration

package tests

import (
	identityschema "horizon/applications/identity/migrations"
	"horizon/applications/identity/port"
	"horizon/deployment/database"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen/identitydb"
	"strings"
	"testing"
)

func TestWecomImport(t *testing.T) {
	type obj = map[string]any
	const read = "identity.wecomSync.read"
	const importName = "identity.wecomSync.import"
	d := &fixtureDirectory{tree: []port.Department{{ID: 11, Name: "Workshop", ParentID: 10}, {ID: 10, Name: "HQ"}, {ID: 12, Name: "Manual group", ParentID: 10}},
		members: map[int64][]port.Member{10: {{UserID: "User.A", Name: "Alice", Departments: []int64{10, 11}, MainDepartment: 11}, {UserID: "User.B", Name: "Bob", Departments: []int64{10}, MainDepartment: 10}}}}
	h := directoryHarness(t, d)
	ctx := t.Context()
	review := func(actor projectActor) obj {
		t.Helper()
		return decodePayload[obj](t, h.ok(t, actor, read, obj{}).Data)
	}
	pull := func() obj { t.Helper(); h.ok(t, h.root, "identity.wecomSync.pull", obj{}); return review(h.root) }
	input := func(r obj) obj { return obj{"digest": r["importDigest"]} }
	run := func(r obj) obj { t.Helper(); return decodePayload[obj](t, h.ok(t, h.root, importName, input(r)).Data) }
	check := func(sql string, args ...any) {
		t.Helper()
		var ok bool
		if err := h.pool.QueryRow(ctx, sql, args...).Scan(&ok); err != nil || !ok {
			t.Fatal("failed database assertion", sql, err)
		}
	}
	first := pull()
	limited := h.account(t, "limited-import", read, importName, "identity.accounts.admin.read", "identity.departments.read", "identity.department.create", "identity.account.create")
	if _, err := h.call(t, limited, importName, input(review(limited))); c.Code(err) != "forbidden" {
		t.Fatal("missing assignment permission", err)
	}
	preview := pull()
	if _, err := h.call(t, h.root, importName, input(first)); err == nil {
		t.Fatal("accepted stale preview")
	}
	check("SELECT NOT EXISTS (SELECT 1 FROM identity_departments WHERE wecom_department_id=10)")
	// Rebuild just the 2.3.8 layout, then apply the actual existing-database upgrade.
	if _, err := h.pool.Exec(ctx, `ALTER TABLE identity_wecom_accounts DROP COLUMN main_department_id;
 ALTER TABLE identity_department_memberships DROP COLUMN wecom_corp_key;
 UPDATE runtime_installation_templates SET version='2.3.8' WHERE plugin_id='system.identity'`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if created, err := database.Initialize(ctx, h.pool.Config().ConnString(), database.Options{ApplyApplicationSchema: identityschema.Apply}); created || err != nil {
			t.Fatal("failed existing DB upgrade", err)
		}
	}
	check("SELECT EXISTS(SELECT 1 FROM pg_constraint WHERE conrelid='identity_wecom_accounts'::regclass AND conname='identity_wecom_main_department')")
	if review(h.root)["importDigest"] != preview["importDigest"] {
		t.Fatal("changed snapshot while upgrading")
	}
	// Reject the second account after the departments, first account and assignments were written.
	if _, err := h.pool.Exec(ctx, "ALTER TABLE identity_wecom_accounts ADD CONSTRAINT reject_second CHECK (wecom_userid <> 'User.B')"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.call(t, h.root, importName, input(preview)); err == nil {
		t.Fatal("accepted partial import")
	}
	check("SELECT NOT EXISTS (SELECT 1 FROM identity_departments WHERE wecom_department_id=10) AND NOT EXISTS (SELECT 1 FROM iam_login_accounts WHERE username IN ('user.a','user.b')) AND NOT EXISTS (SELECT 1 FROM identity_wecom_accounts)")
	if _, err := h.pool.Exec(ctx, "ALTER TABLE identity_wecom_accounts DROP CONSTRAINT reject_second"); err != nil {
		t.Fatal(err)
	}
	reads := d.reads
	got := run(preview)
	if d.reads != reads || got["accountsCreated"] != float64(2) || got["departmentsCreated"] != float64(3) || got["assignmentsAdded"] != float64(3) {
		t.Fatal("unexpected initial import", got)
	}
	var account, dept, manual int64
	var hash string
	if err := h.pool.QueryRow(ctx, `SELECT a.id,w.main_department_id,d.id,p.password_hash
 FROM iam_accounts a JOIN identity_wecom_accounts w ON w.account_id=a.id AND w.tenant_id=a.tenant_id
 JOIN iam_password_credentials p ON p.login_account_id=a.login_account_id
 JOIN identity_departments d ON d.tenant_id=a.tenant_id AND d.wecom_department_id=12
 WHERE a.tenant_id='tenant-a' AND a.username='user.a' AND w.wecom_userid='User.A' AND w.corp_key='corp'`).Scan(&account, &dept, &manual, &hash); err != nil || !strings.HasPrefix(hash, "$argon2") {
		t.Fatal("invalid login or primary assignment", err)
	}
	check(`SELECT count(*)=2 AND count(distinct p.password_hash)=2 FROM identity_wecom_accounts w
 JOIN iam_active_account_subjects s USING(tenant_id,account_id)
 JOIN iam_password_credentials p USING(login_account_id)
 WHERE w.tenant_id='tenant-a' AND NOT EXISTS(SELECT 1 FROM iam_account_roles r WHERE r.account_id=w.account_id)`)
	check("SELECT EXISTS (SELECT 1 FROM identity_departments WHERE id=$1 AND wecom_department_id=11)", dept)
	check("SELECT count(*)=2 FROM identity_department_memberships WHERE account_id=$1 AND wecom_corp_key='corp'", account)
	members, err := identitydb.New(h.pool).WecomApprovalMembers(ctx, identitydb.WecomApprovalMembersParams{
		TenantID: "tenant-a", CorpKey: d.CorpKey(), DepartmentID: 11, AccountIds: []int64{account},
	})
	if err != nil || len(members) != 1 || members[0].WecomUserid != "User.A" || !members[0].Assigned {
		t.Fatal("approval cannot use imported mapping", err)
	}
	after := review(h.root)
	if after["pending"] != float64(0) || after["members"].([]any)[0].(obj)["linked"] != true {
		t.Fatal("unchanged preview", after)
	}
	if got := run(after); got["accountsCreated"] != float64(0) || got["assignmentsAdded"] != float64(0) {
		t.Fatal("duplicate import", got)
	}
	directory := decodePayload[obj](t, h.ok(t, h.root, "identity.accounts.admin.read", obj{}).Data)
	found := false
	for _, item := range directory["items"].([]any) {
		a := item.(obj)
		if a["username"] == "user.a" {
			found = a["departmentId"] == float64(dept) && a["fullName"] == "Alice" && len(a["memberships"].([]any)) == 2
		}
	}
	if !found {
		t.Fatal("new account absent from management directory")
	}
	h.ok(t, h.root, "identity.departmentMembership.add", obj{"accountId": account, "departmentId": manual})
	d.members[10] = []port.Member{{UserID: "User.A", Name: "Updated", Departments: []int64{10}, MainDepartment: 10}}
	if _, err := h.pool.Exec(ctx, "INSERT INTO identity_assignment_supervisors(tenant_id,account_id,department_id,supervisor_account_id) VALUES ('tenant-a',$1,$2,$3)", account, dept, h.root.id); err != nil {
		t.Fatal(err)
	}
	blocked := pull()
	if blocked["blocked"] != true || blocked["members"].([]any)[0].(obj)["action"] != "wecomAssignmentConflict" {
		t.Fatal("missing conflict", blocked)
	}
	if _, err := h.call(t, h.root, importName, input(blocked)); err == nil {
		t.Fatal("removed supervised assignment")
	}
	check("SELECT display_name='Alice' FROM identity_account_profiles WHERE account_id=$1", account)
	if _, err := h.pool.Exec(ctx, "DELETE FROM identity_assignment_supervisors WHERE account_id=$1", account); err != nil {
		t.Fatal(err)
	}
	unprotected := review(h.root)
	if _, err := h.pool.Exec(ctx, `UPDATE identity_department_memberships SET overrides='[{"effect":"allow","permission":"identity.departments.read","scope":"ALL"}]' WHERE account_id=$1 AND department_id=$2`, account, dept); err != nil {
		t.Fatal(err)
	}
	if _, err := h.call(t, h.root, importName, input(unprotected)); err == nil {
		t.Fatal("accepted outdated local permissions")
	}
	if review(h.root)["blocked"] != true {
		t.Fatal("lost assignment override without warning")
	}
	if _, err := h.pool.Exec(ctx, `UPDATE identity_department_memberships SET overrides='[]' WHERE account_id=$1 AND department_id=$2`, account, dept); err != nil {
		t.Fatal(err)
	}
	if got := run(review(h.root)); got["assignmentsRemoved"] != float64(1) || got["accountsUpdated"] != float64(1) {
		t.Fatal(got)
	}
	check(`SELECT count(*)=2 AND bool_or(department_id=$2 AND wecom_corp_key IS NULL) AND NOT bool_or(department_id=$3) FROM identity_department_memberships WHERE account_id=$1`, account, manual, dept)
	check(`SELECT w.department_ids='[10]' AND d.wecom_department_id=10 AND p.display_name='Updated' AND cr.password_hash=$2 FROM identity_wecom_accounts w
 JOIN identity_departments d ON d.id=w.main_department_id JOIN identity_account_profiles p ON p.account_id=w.account_id
 JOIN iam_accounts a ON a.id=w.account_id JOIN iam_password_credentials cr ON cr.login_account_id=a.login_account_id WHERE w.account_id=$1`, account, hash)
	check("SELECT count(*)=2 FROM identity_wecom_accounts WHERE tenant_id='tenant-a'")
	d.members[10] = append(d.members[10], port.Member{UserID: "Limited-Import", Name: "Collision", Departments: []int64{10}})
	d.tree[0].Name = "Do not rename"
	collision := pull()
	if collision["members"].([]any)[1].(obj)["action"] != "wecomLoginConflict" {
		t.Fatal("missing login conflict")
	}
	if _, err := h.call(t, h.root, importName, input(collision)); err == nil {
		t.Fatal("merged unrelated user")
	}
	check("SELECT name='Workshop' FROM identity_departments WHERE id=$1", dept)
	check("SELECT NOT EXISTS(SELECT 1 FROM identity_wecom_accounts WHERE account_id=$1)", limited.id)
}
