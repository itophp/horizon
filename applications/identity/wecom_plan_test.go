package identityapp

import (
	"horizon/applications/identity/port"
	"horizon/internal/repository/dbgen/identitydb"
	"slices"
	"testing"
)

func TestDepartmentDiff(t *testing.T) {
	type row = identitydb.WecomLocalDepartmentsRow
	remote := directorySnapshot{Actor: 1, Tenant: "a", Corp: "corp", Departments: []port.Department{
		{ID: 2, Name: "Moved", ParentID: 3}, {ID: 1, Name: "Root"}, {ID: 3, Name: "New", ParentID: 1}, {ID: 4, Name: "Manual", ParentID: 1}, {ID: 6, Name: "Collision", ParentID: 1}}}
	local := []row{{ID: 11, ExternalID: 1, Name: "Root"}, {ID: 12, ExternalID: 2, Name: "Moved", ParentID: 11, CorpKey: "corp"}, {ID: 13, Name: "Manual"}, {ID: 14, ExternalID: 5}, {ID: 15, ExternalID: 6, CorpKey: "other"}}
	changes, digest, err := planDepartments(remote, local)
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, ch := range changes {
		actions = append(actions, ch.action)
	}
	if !slices.Equal(actions, []string{"verify", "create", "conflict", "conflict", "update", "missing"}) {
		t.Fatal(actions)
	}
	slices.Reverse(remote.Departments)
	if _, next, _ := planDepartments(remote, local); next != digest {
		t.Fatal("unstable source order")
	}
	remote.Actor++
	if _, next, _ := planDepartments(remote, local); next == digest {
		t.Fatal("shared preview")
	}
	remote.Actor--
	local[0].Code = "changed"
	if _, next, _ := planDepartments(remote, local); next == digest {
		t.Fatal("stale preview")
	}
	for _, bad := range [][]port.Department{nil, {{ID: 1, Name: "A", ParentID: 2}}, {{ID: 1, Name: "A"}, {ID: 1, Name: "B"}}, {{ID: 1, Name: "A", ParentID: 2}, {ID: 2, Name: "B", ParentID: 1}}} {
		remote.Departments = bad
		if _, _, err := planDepartments(remote, nil); err == nil {
			t.Fatal("accepted invalid tree", bad)
		}
	}
}
