//go:build integration

package tests

import (
	"context"
	"testing"

	identityapp "horizon/applications/identity"
	"horizon/applications/identity/port"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/plugin"
	"horizon/foundation/system/governance"
	"horizon/internal/repository/dbgen"
)

type fixtureDirectory struct {
	tree    []port.Department
	members map[int64][]port.Member
	fail    int64
	reads   int
	corp    string
}

func (d *fixtureDirectory) DepartmentMembers(_ context.Context, id int64) ([]port.Member, error) {
	d.reads++
	if d.fail == id {
		return nil, c.Problem("unavailable")
	}
	return d.members[id], nil
}

func (d *fixtureDirectory) DirectoryForTenant(_ context.Context, _ dbgen.DBTX, tenant string) (port.Directory, error) {
	if tenant != "tenant-a" {
		return nil, c.Problem("forbidden")
	}
	return d, nil
}
func (d *fixtureDirectory) Key() string { return "app" }
func (d *fixtureDirectory) CorpKey() string {
	if d.corp != "" {
		return d.corp
	}
	return "corp"
}
func (d *fixtureDirectory) Departments(context.Context) ([]port.Department, error) {
	return d.tree, nil
}

func directoryHarness(t *testing.T, d *fixtureDirectory) *projectHarness {
	t.Helper()
	h := newProjectHarness(t)
	return buildProjectHarness(t, h.pool, h.iam, h.rootAccount, func(core *governance.Core, m *plugin.Manager) *plugin.Manager {
		plugins := m.Plugins()
		for i, p := range plugins {
			if original, ok := p.(identityapp.Plugin); ok {
				accounts := identityapp.NewDirectoryPlugin(core.Identity, core.Pool, d)
				accounts.Employees = original.Employees
				plugins[i] = accounts
			}
		}
		manager := plugin.New(plugins...)
		if err := manager.Register(t.Context()); err != nil {
			t.Fatal(err)
		}
		return manager
	})
}

func TestWecomDepartmentSync(t *testing.T) {
	type obj = map[string]any
	const preview = "identity.wecomSync.preview"
	const apply = "identity.wecomSync.apply"
	d := &fixtureDirectory{tree: []port.Department{{ID: 7, Name: "Machine", ParentID: 4}, {ID: 4, Name: "Production", ParentID: 1}, {ID: 1, Name: "Enterprise"}}}
	h := directoryHarness(t, d)
	user := h.account(t, "ordinary-reader", "identity.departments.read")

	if _, err := h.call(t, user, preview, obj{}); c.Code(err) != "forbidden" {
		t.Fatal("preview allowed", err)
	}
	if _, err := h.call(t, h.root, "identity.wecomSync.commit", obj{"digest": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}); err == nil {
		t.Fatal("direct commit")
	}
	if _, err := h.callWith(t, user, preview, obj{}, "agent-directory", c.OriginAgent); c.Code(err) != "forbidden" {
		t.Fatal("agent enumerated directory")
	}
	plan := func() obj {
		t.Helper()
		result := decodePayload[obj](t, h.ok(t, h.root, preview, obj{}).Data)
		return obj{"digest": result["digest"]}
	}
	run := func(in obj) obj { t.Helper(); return decodePayload[obj](t, h.ok(t, h.root, apply, in).Data) }
	before := plan()
	agentPreview, err := h.callWith(t, h.root, preview, obj{}, "", c.OriginAgent)
	succeeded(t, agentPreview, err)
	if decodePayload[obj](t, agentPreview.Data)["digest"] != before["digest"] {
		t.Fatal("same directory and administrator produced a different preview digest")
	}
	d.tree[0].Name = "Machining"
	if _, err := h.call(t, h.root, apply, before); c.Code(err) != "conflict" {
		t.Fatalf("stale plan: %v", err)
	}
	if got := run(plan()); got["created"] != float64(3) {
		t.Fatal(got)
	}
	if got := run(plan()); got["unchanged"] != float64(3) {
		t.Fatal(got)
	}
	var id, parent int64
	lookup := func(name string, expectedParent int64) {
		t.Helper()
		var got int64
		err := h.pool.QueryRow(t.Context(), `SELECT child.id,p.wecom_department_id FROM identity_departments child
 JOIN identity_departments p ON p.tenant_id=child.tenant_id AND p.id=child.parent_id
 WHERE child.tenant_id='tenant-a' AND child.name=$1 AND child.wecom_department_id=7 AND child.wecom_corp_key='corp'`, name).Scan(&got, &parent)
		if err != nil || parent != expectedParent || (id != 0 && id != got) {
			t.Fatalf("lookup: %v %v %v", got, parent, err)
		}
		id = got
	}
	lookup("Machining", 4)
	d.tree[0].ParentID = 1
	d.tree[0].Name = "Engineering"
	d.tree = append(d.tree[:1], d.tree[2])
	if got := run(plan()); got["updated"] != float64(1) || got["missing"] != float64(1) {
		t.Fatal(got)
	}
	lookup("Engineering", 1)
	data := decodePayload[struct{ Items []obj }](t, h.ok(t, h.root, "identity.departments.read", obj{}).Data)
	if len(data.Items) < 3 {
		t.Fatal("missing department was removed")
	}
	// Confirm an existing manually entered number without replacing local attributes.
	h.ok(t, h.root, "identity.department.create", obj{"name": "Workshop", "code": "legacy", "status": "active", "parentId": 0, "wecomDepartmentId": "11", "description": "keep"})
	d.tree = append(d.tree, port.Department{ID: 11, Name: "Workshop"})
	if got := run(plan()); got["verified"] != float64(1) {
		t.Fatal(got)
	}
	var verified bool
	if err := h.pool.QueryRow(t.Context(), "SELECT EXISTS(SELECT 1 FROM identity_departments WHERE tenant_id='tenant-a' AND code='legacy' AND description='keep' AND wecom_corp_key='corp')").Scan(&verified); err != nil || !verified {
		t.Fatal("manual department changed", err)
	}
	// Failing the update after an authorized create must roll back the earlier write.
	limited := h.account(t, "dept-creator", preview, apply, "identity.departments.read", "identity.department.create")
	d.tree = append(d.tree, port.Department{ID: 12, Name: "Temporary"})
	d.tree[0].Name = "Blocked rename"
	limitedPlan := decodePayload[obj](t, h.ok(t, limited, preview, obj{}).Data)
	if _, err := h.call(t, limited, apply, obj{"digest": limitedPlan["digest"]}); c.Code(err) != "forbidden" {
		t.Fatal("updated without permission", err)
	}
	var partial bool
	if err := h.pool.QueryRow(t.Context(), "SELECT EXISTS(SELECT 1 FROM identity_departments WHERE tenant_id='tenant-a' AND wecom_department_id=12)").Scan(&partial); err != nil || partial {
		t.Fatal("partial writes after authorization failure", err)
	}
	lookup("Engineering", 1)
	d.tree = d.tree[:len(d.tree)-1]
	d.tree[0].Name = "Engineering"
	// A manual department cannot be silently merged or partially committed.
	createMembershipTestDepartment(t, h, h.root, "Manual", "manual")
	d.tree = append(d.tree, port.Department{ID: 8, Name: "New", ParentID: 1}, port.Department{ID: 9, Name: "Manual", ParentID: 1})
	if _, err := h.call(t, h.root, apply, plan()); err == nil {
		t.Fatal("silent merge")
	}
	var exists bool
	if err := h.pool.QueryRow(t.Context(), "SELECT EXISTS(SELECT 1 FROM identity_departments WHERE tenant_id='tenant-a' AND wecom_department_id=8)").Scan(&exists); err != nil || exists {
		t.Fatal("partial sync", err)
	}
}
