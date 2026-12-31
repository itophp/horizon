package hr

import (
	"slices"
	"testing"

	c "horizon/foundation/kernel/capability/contracts"
)

func TestSupplementContractsSeparateEmployeeAndHRAccess(t *testing.T) {
	for _, e := range (Plugin{}).supplementEntries() {
		d := e.Definition
		if err := d.Validate(); err != nil {
			t.Fatal(d.Name, err)
		}
		if !d.ReadOnly && (!d.Idempotency.Required || e.Handler.ExecuteTx == nil || len(d.SuccessEvents) == 0) {
			t.Fatal("missing transactional submission", d.Name)
		}
		if d.Name == issueSupplementName {
			if d.Authority() != issueSupplementName || d.AllowsAnonymous() || !d.Input.Properties["supplementToken"].Confidential {
				t.Fatal("unprotected link replacement")
			}
			continue
		}
		if d.Authorization != c.AuthorizationAnonymous || !slices.Equal(d.AllowedOrigins, []c.Origin{c.OriginAnonymous}) ||
			d.Authority() != "" || !d.Input.Properties["token"].Confidential || len(d.Loggable) != 0 {
			t.Fatal("guest-only link access required", d.Name)
		}
		if d.Name == supplementName && !d.Input.Properties["profile"].Confidential {
			t.Fatal("employee submission was not confidential")
		}
	}
}

func TestSupplementGroupsOnlyShowMissingEmployeeFields(t *testing.T) {
	profile := object{
		"name": "Existing", "address": " ", "idNumber": "Existing",
		"contacts": []any{object{"phone": "Existing"}}, "experience": []any{},
	}
	got := map[string]group{}
	for _, g := range supplementGroups(profile) {
		got[g.Key] = g
	}
	if _, ok := got["contacts"]; ok || len(got) != 6 {
		t.Fatalf("unexpected supplement groups: %v", got)
	}
	if !slices.Equal(got["personal"].Fields, []string{"mobile", "email", "gender", "birthDate", "preferredName", "city", "address"}) ||
		!slices.Equal(got["identity"].Fields, []string{"idType", "idExpiry"}) ||
		!got["experience"].Multiple || !slices.Contains(got["experience"].Fields, "position") {
		t.Fatalf("incorrect projection: %v", got)
	}
}

func TestSupplementSchemaExcludesHiringAndVerificationFields(t *testing.T) {
	schema := supplementProfileSchema()
	for _, patch := range []object{
		{"departmentId": 1}, {"employeeNo": "E01"}, {"identityChecked": true},
		{"jobId": 1}, {"job": "Manager"}, {"supervisorId": 1}, {"grade": "A"},
		{"materialNotes": "verified"}, {"plannedDate": "2026-01-01"}, {"note": "HR"},
		{"contacts": []any{object{"name": "Test", "departmentId": 2}}},
		{"projects": []any{object{"projectName": "Private"}}},
	} {
		if schema.Validate(patch) == nil {
			t.Fatalf("accepted restricted fields %v", patch)
		}
	}
	patch := object{
		"mobile": "123", "idNumber": "Test", "birthDate": "2000-01-01",
		"education": []any{object{"highest": true, "school": "Test"}},
		"contacts":  []any{object{"name": "Contact", "phone": "123"}},
	}
	if err := schema.Validate(patch); err != nil {
		t.Fatal(err)
	}
	if err := validateSupplement(object{"name": "Existing", "mobile": " "}, patch); err != nil {
		t.Fatal(err)
	}
}

func TestSupplementRejectsConflictsAndEmptyUpdates(t *testing.T) {
	current := object{"mobile": "Existing", "contacts": []any{object{"name": "Existing"}}}
	for _, patch := range []object{
		{}, {"address": " "}, {"education": []any{}}, {"contacts": []any{object{"name": "New"}}},
		{"mobile": "New", "city": "New"}, {"birthDate": "2025-02-29"}, {"idExpiry": "invalid"},
		{"education": []any{object{"highest": false, "school": " "}}},
	} {
		if validateSupplement(current, patch) == nil {
			t.Fatalf("unexpectedly accepted patch %v", patch)
		}
	}
}
