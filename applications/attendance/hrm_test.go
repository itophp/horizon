package attendance

import (
	"testing"
	"time"

	"horizon/applications/attendance/port"
)

func TestHRMSourceIdentity(t *testing.T) {
	line := intakeLine{SourceNo: "001", DeviceID: "west", PersonNo: "00001", EmployeeNo: "00001", PunchedAt: "2026-12-01T08:00:00+08:00", Direction: "unknown", SourceType: "hrm"}
	b := intakeBatch{source: "device", connection: hrmConnection, lines: []intakeLine{line, line, line, line, line}}
	b.lines[2].DeviceID = "east"
	b.lines[3].Detail.Verify = "15"
	b.lines[4].SourceNo = "002"
	b.match([]port.Person{{ID: 1, EmployeeNo: "00001", Start: "2026-01-01"}})
	h := intakeHistory{seen: map[string]intakeLine{}, assigned: map[[3]string]int64{}}
	for i, want := range []string{"new", "duplicate", "conflict", "conflict", "new"} {
		if got, _ := h.compare(b.lines[i]); got != want {
			t.Fatalf("line %d: %s, want %s", i, got, want)
		}
	}
}
func TestHRMEffectiveDaysAndLookback(t *testing.T) {
	roster, err := hrmRoster([]port.Person{{ID: 7, EmployeeNo: "001", Start: "2026-02-03", End: "2026-02-06"}}, "2026-02-01", "2026-02-28")
	if err != nil || len(roster) != 1 || roster[0] != (hrmEmployee{7, "001", "2026-02-03", "2026-02-06"}) {
		t.Fatal(roster, err)
	}
	due := time.Date(2026, 12, 31, 18, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		zone        string
		from, until string
	}{{"Asia/Shanghai", "2026-12-30", "2026-12-31"}, {"UTC", "2026-12-29", "2026-12-30"}} {
		z, err := time.LoadLocation(test.zone)
		if err != nil {
			t.Fatal(err)
		}
		in, err := scheduleWindow(due, z, 2)
		if err != nil || in["from"] != test.from || in["until"] != test.until {
			t.Fatal(in, err)
		}
	}
	if _, err := scheduleWindow(due, time.UTC, 0); err == nil {
		t.Fatal("unconfigured lookback accepted")
	}
}
