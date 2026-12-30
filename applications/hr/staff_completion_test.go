package hr

import (
	"maps"
	"slices"
	"testing"

	ar "horizon/foundation/kernel/applicationruntime"
	c "horizon/foundation/kernel/capability/contracts"
)

func TestCompleteEmployeeMissingDates(t *testing.T) {
	app := RuntimeApplication().Protocol
	for _, test := range []struct{ page, table, field string }{
		{"hr.staff", "roster-table", "actualDate"},
		{"hr.staff", "roster-table", "probationDue"},
		{staffPage, "employment-history", "effectiveDate"},
	} {
		index := slices.IndexFunc(app.Pages, func(page ar.PageV3) bool { return page.ID == test.page })
		if index < 0 {
			t.Fatalf("missing page %s", test.page)
		}
		table, _ := ar.FindAIComponent(app.Pages[index].Root, test.table)
		if table == nil || !slices.ContainsFunc(table.Props["columns"].([]object), func(field object) bool {
			return field["name"] == test.field && field["display"] == "fallback" && field["emptyKey"] == "hr:roster.empty"
		}) {
			t.Errorf("%s.%s needs the empty personnel field label", test.table, test.field)
		}
	}
}

func TestCompleteEmployeeRuntimeVersions(t *testing.T) {
	for _, app := range []ar.ApplicationV2{runtimeApplicationV140(), personnelMenu("1.4.1"), personnelMenu("1.4.2"), RuntimeApplication()} {
		count := 0
		for _, page := range app.Protocol.Pages {
			for _, ref := range ar.ProtocolPageCapabilityRefs(page) {
				if ref.Name == completeEmployeeName {
					if page.ID != staffPage || ref.Version != version {
						t.Fatalf("unexpected completion entry %s@%s", page.ID, ref.Version)
					}
					count++
				}
			}
		}
		want := 1
		if app.Version == "1.4.0" || app.Version == "1.4.1" {
			want = 0
		}
		if count != want {
			t.Errorf("version %s has %d completion entries", app.Version, count)
		}
	}
}

func TestCompleteEmployeeFillsOnlyMissingAssignmentFields(t *testing.T) {
	current := object{"name": "Employee", "departmentId": 7}
	patch := object{"job": " Engineer ", "jobId": 16, "supervisorId": 12, "employment": "Full-time"}
	completed, err := completedAssignment(current, patch)
	if err != nil || len(current) != 2 || !maps.Equal(completed, object{
		"name": "Employee", "departmentId": 7, "job": "Engineer", "jobId": 16, "supervisorId": 12, "employment": "Full-time",
	}) {
		t.Fatalf("unexpected completion: %v %v", completed, err)
	}
	if _, err = completedAssignment(completed, object{}); err != nil {
		t.Fatalf("completion must support a date-only update after a transfer: %v", err)
	}
	for _, field := range []string{"job", "employment", "supervisorId"} {
		missing := maps.Clone(patch)
		delete(missing, field)
		if _, err = completedAssignment(current, missing); err == nil {
			t.Errorf("missing %s allowed", field)
		}
	}
	for key, value := range map[string]any{"departmentId": 9, "supervisorId": 13, "job": "Lead", "jobId": 17, "employment": "Part-time"} {
		if _, err = completedAssignment(completed, object{key: value}); err == nil {
			t.Errorf("unexpected assignment overwrite of %s", key)
		}
	}
}

func TestCompleteEmployeeRejectsAccountAndNumberChanges(t *testing.T) {
	input := Plugin{}.completeEmployeeEntry().Definition.Input
	patch := object{"job": "Engineer", "departmentId": 7, "supervisorId": 12, "employment": "Full-time"}
	request := c.Input{"id": "11", "revision": 3, "actualDate": "2026-01-02", "assignment": patch}
	if err := input.Validate(request); err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]any{"accountId": 2, "employeeNo": "ABC", "name": "Other"} {
		patch[key] = value
		if err := input.Validate(request); err == nil {
			t.Errorf("assignment allowed %s", key)
		}
		delete(patch, key)
	}
}
