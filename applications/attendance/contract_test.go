package attendance

import (
	"slices"
	"strings"
	"testing"

	c "horizon/foundation/kernel/capability/contracts"
)

// A new public action must not accidentally expose another employee's
// private context or opt out of the gateway's idempotency requirements.
func TestAttendanceCapabilityBoundaries(t *testing.T) {
	personal := []string{"attendance.self.list", "attendance.period.mine", requestList, requestPreview, requestSubmit, requestSync}
	personal = append(personal, "attendance.day.mine", "attendance.report.mine", "attendance.report.confirm", "attendance.feedback.create", "attendance.feedback.mine")
	seen := map[string]bool{}
	for _, entry := range (Plugin{}).Entries() {
		d := entry.Definition
		if seen[d.Name] {
			t.Fatalf("duplicate registration: %s", d.Name)
		}
		seen[d.Name] = true
		if d.ReadOnly && !d.TransientResult {
			t.Errorf("persistent read result: %s", d.Name)
		}
		if !d.ReadOnly && (!d.Idempotency.Required || len(d.SuccessEvents) == 0) {
			t.Errorf("write lacks receipt or event: %s", d.Name)
		}
		if slices.Contains(d.Tags, "internal-only") {
			if !slices.Equal(d.AllowedOrigins, []c.Origin{c.OriginCapability}) {
				t.Errorf("unrestricted internal step: %s", d.Name)
			}
			continue
		}
		if slices.Contains(d.Tags, c.TagPrivateContext) || !d.AllowsOrigin(c.OriginHumanUI) || !d.AllowsOrigin(c.OriginAgent) {
			t.Errorf("public action differs by caller: %s", d.Name)
		}
		if slices.Contains(personal, d.Name) {
			if d.Authorization != c.AuthorizationAuthenticated || d.Permission != "" {
				t.Errorf("wrong employee boundary: %s", d.Name)
			}
			for _, key := range []string{"employeeId", "accountId", "organizationId", "tenantId"} {
				if _, exists := d.Input.Properties[key]; exists {
					t.Errorf("employee input controls %s on %s", key, d.Name)
				}
			}
		} else if !strings.HasPrefix(d.Permission, "attendance:") {
			t.Errorf("unscoped management action: %s", d.Name)
		}
	}
	for _, name := range personal {
		if !seen[name] {
			t.Errorf("missing personal capability %s", name)
		}
	}
}

func TestSeparateReviewContracts(t *testing.T) {
	for _, e := range (Plugin{}).Entries() {
		d := e.Definition
		switch d.Name {
		case "attendance.monthly.confirm":
			if d.Input.Properties["minutes"] != nil || d.Input.Properties["holidayMinutes"] != nil || !slices.Contains(d.Input.Required, "attendance") {
				t.Fatal(d.Name)
			}
		case "attendance.hourly.confirm":
			if d.Input.Properties["attendance"] != nil || d.Input.Properties["holidayWork"] != nil || !slices.Contains(d.Input.Required, "minutes") {
				t.Fatal(d.Name)
			}
		default:
			continue
		}
		for _, key := range []string{"employeeId", "date", "basis", "revision", "reason"} {
			if !slices.Contains(d.Input.Required, key) {
				t.Errorf("missing %s on %s", key, d.Name)
			}
		}
	}
}
