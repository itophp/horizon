//go:build integration

package tests

import (
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"horizon/internal/repository/dbgen/identitydb"
	"reflect"
	"strings"
	"testing"

	"horizon/applications/identity/port"
	c "horizon/foundation/kernel/capability/contracts"
)

func TestWecomSnapshot(t *testing.T) {
	type obj = map[string]any
	const read = "identity.wecomSync.read"
	const pull = "identity.wecomSync.pull"
	d := &fixtureDirectory{tree: []port.Department{{ID: 1, Name: "Root"}, {ID: 2, Name: "Sales", ParentID: 1}}, members: map[int64][]port.Member{
		1: {{UserID: "CaseSensitive", Name: "Lee", Departments: []int64{1}, MainDepartment: 2}},
		2: {{UserID: "casesensitive", Name: "Lee", Departments: []int64{2}, MainDepartment: 2}},
	}}
	h := directoryHarness(t, d)
	viewer := h.account(t, "snapshot-reader", read, "identity.accounts.admin.read", "identity.departments.read")
	restricted := h.account(t, "snapshot-limited", read, pull, "identity.departments.read")
	for _, test := range []struct {
		actor projectActor
		name  string
	}{{viewer, pull}, {restricted, read}, {restricted, pull}, {h.root, "identity.wecomSync.save"}} {
		if _, err := h.call(t, test.actor, test.name, obj{}); err == nil {
			t.Fatalf("allowed %s", test.name)
		}
	}
	if d.reads != 0 {
		t.Fatal("read remote without authority")
	}
	get := func() obj { t.Helper(); return decodePayload[obj](t, h.ok(t, viewer, read, obj{}).Data) }
	if get()["revision"] != float64(0) {
		t.Fatal("unexpected snapshot")
	}
	counts := func() [3]int {
		var a [3]int
		if err := h.pool.QueryRow(t.Context(), "SELECT (SELECT count(*) FROM iam_accounts),(SELECT count(*) FROM identity_departments),(SELECT count(*) FROM identity_wecom_accounts)").Scan(&a[0], &a[1], &a[2]); err != nil {
			t.Fatal(err)
		}
		return a
	}
	before := counts()
	for range 2 {
		result, err := h.callWith(t, h.root, pull, obj{}, "snapshot-key", c.OriginHumanUI)
		if err != nil {
			t.Fatal(err)
		}
		got := decodePayload[obj](t, result.Data)
		if got["memberCount"] != float64(1) || got["departmentCount"] != float64(2) || got["revision"] != float64(1) {
			t.Fatal(got)
		}
	}
	if d.reads != 2 {
		t.Fatal("idempotency failed", d.reads)
	}
	human := decodePayload[obj](t, h.ok(t, viewer, read, obj{}).Data)
	summary, err := h.callWith(t, viewer, read, obj{}, "tool-read", c.OriginAPI)
	succeeded(t, summary, err)
	aggregate := decodePayload[obj](t, summary.Data)
	if aggregate["memberCount"] != float64(1) || len(aggregate["members"].([]any)) != 0 || len(aggregate["departments"].([]any)) != 0 {
		t.Fatal("external API read included directory rows")
	}
	result, err := h.callWith(t, viewer, read, obj{}, "agent-read", c.OriginAgent)
	succeeded(t, result, err)
	projected := decodePayload[obj](t, result.Data)
	if projected["memberCount"] != float64(1) || len(projected["members"].([]any)) != 1 || len(projected["departments"].([]any)) != 2 || !reflect.DeepEqual(projected, human) {
		t.Fatal("agent read a different directory, plan or digest")
	}
	q := identitydb.New(h.pool)
	stored, err := q.WecomSnapshot(t.Context(), identitydb.WecomSnapshotParams{TenantID: "tenant-a", CorpKey: "corp", ConnectionKey: "app"})
	if err != nil || !strings.Contains(string(stored.Directory), "CaseSensitive") {
		t.Fatal("missing original UserID", err)
	}
	if _, err = q.WecomSnapshot(t.Context(), identitydb.WecomSnapshotParams{TenantID: "tenant-b", CorpKey: "corp", ConnectionKey: "app"}); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("tenant isolation failed", err)
	}
	if _, err = q.SaveWecomSnapshot(t.Context(), identitydb.SaveWecomSnapshotParams{TenantID: "tenant-a", CorpKey: "corp", ConnectionKey: "app", Previous: 0, Directory: []byte("{}")}); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("concurrent writer replaced a newer snapshot", err)
	}
	first := get()
	raw, _ := json.Marshal(first)
	if strings.Contains(strings.ToLower(string(raw)), "casesensitive") || first["syncedAt"] == nil {
		t.Fatal("invalid snapshot projection")
	}
	members := first["members"].([]any)
	if len(members) != 1 || members[0].(obj)["departments"] != "Root, Sales" || members[0].(obj)["main"] != "Sales" || members[0].(obj)["linked"] != false {
		t.Fatal(first)
	}
	if first["departments"].([]any)[1].(obj)["action"] != "create" {
		t.Fatal(first)
	}
	d.corp = "different"
	if get()["revision"] != float64(0) {
		t.Fatal("enterprise leak")
	}
	d.corp = "corp"
	d.fail = 2
	d.tree[0].Name = "New root"
	if _, err := h.call(t, h.root, pull, obj{}); err == nil {
		t.Fatal("accepted incomplete fetch")
	}
	if got := get(); got["revision"] != float64(1) || got["departments"].([]any)[0].(obj)["name"] != "Root" {
		t.Fatal("lost previous snapshot", got)
	}
	d.fail = 0
	d.members = nil
	h.ok(t, h.root, pull, obj{})
	if got := get(); got["revision"] != float64(2) || len(got["members"].([]any)) != 0 {
		t.Fatal("did not replace snapshot", got)
	}
	if counts() != before {
		t.Fatal("review created local records")
	}
	var records int
	if err := h.pool.QueryRow(t.Context(), "SELECT count(*) FROM identity_wecom_snapshots WHERE tenant_id='tenant-a'").Scan(&records); err != nil || records != 1 {
		t.Fatal(records, err)
	}
}
