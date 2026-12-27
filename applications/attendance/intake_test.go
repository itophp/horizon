package attendance

import (
	"strings"
	"testing"
	"time"

	"horizon/applications/attendance/port"
	c "horizon/foundation/kernel/capability/contracts"
)

func TestIntakeDevicePreview(t *testing.T) {
	data := []string{
		deviceColumns,
		"E-1,A,0007,2026-01-01 09:00:00,in,0003",
		"E-1,A,0007,2026-01-01 09:00:00,in,0003",
		"E-1,A,0007,2026-01-01 09:01:00,in,0003",
		"E-2,A,0007,2026-01-01 12:00:00,,0004",
		"E-2,A,0007,2026-01-02 09:00:00,,0005",
		"E-1,B,0007,2026-01-01 18:02:00,out,",
		"E-1,B,0007,2026-01-01 18:02:00,out,",
		"E-1,B,0007,2026-01-02 18:02:00,out,",
		",B,E-1,2026-01-01 18:02:00,out,",
		"E-1,X,0007,2026-01-01 18:02:00,out,",
		"E-1,B,,2026-01-01 18:02:00,out,",
		"E-1,B,007,2026-01-01 25:02:00,out,",
		"E-1,B,007,2026-01-04 18:02:00,out,",
		"E-1,B,007,2026-01-01 18:02:00,invalid,",
		"E-1,B,007",
	}
	b := intakeBatch{source: "device", from: "2026-01-01", until: "2026-01-03", zone: time.FixedZone("local", 8*3600)}
	if err := b.parseCSV("A, B", "\ufeff"+strings.Join(data, "\r\n")); err != nil {
		t.Fatal(err)
	}
	b.match([]port.Person{{EmployeeNo: "E-1", ID: 1, Start: "2026-01-01", End: "2026-01-01"}, {EmployeeNo: "E-2", ID: 2, Start: "2025-12-10"}})
	want := []string{"new", "duplicate", "conflict:changed", "conflict:mapping", "new", "new", "new", "error:employee", "error:employee", "error:device", "error:person", "error:time", "error:time", "error:direction", "error:columns"}
	h := intakeHistory{seen: map[string]intakeLine{}, assigned: map[[3]string]int64{}}
	if len(b.lines) != len(want) {
		t.Fatal("incorrect source line count")
	}
	for i, r := range b.lines {
		status, issue := h.compare(r)
		if issue != "" {
			status += ":" + issue
		}
		if status != want[i] || r.Line != i+2 {
			t.Errorf("line %d: %s, want %s", r.Line, status, want[i])
		}
	}
	if r := b.lines[0]; r.PersonNo != "0007" || r.SourceNo != "0003" || r.PunchedAt != "2026-01-01T09:00:00+08:00" {
		t.Fatal("time or source precision changed")
	}
	if b.lines[4].Direction != "unknown" || b.lines[5].SourceKey == b.lines[6].SourceKey {
		t.Fatal("assigned a direction or dropped same-second observations")
	}
	for _, r := range b.lines[5:7] {
		if state, _ := h.compare(r); state != "duplicate" {
			t.Fatal("snapshot replay added a new punch")
		}
	}
}

func TestIntakeDeviceFileErrors(t *testing.T) {
	for _, tc := range []struct{ devices, body, reason string }{
		{"A,", deviceColumns, "attendanceDevices"}, {"A", "wrong,columns", "attendanceCSV"}, {"A", deviceColumns + "\n\"unclosed", "attendanceCSV"},
	} {
		b := intakeBatch{}
		err := b.parseCSV(tc.devices, tc.body)
		if issue := c.IssueOf(err); issue == nil || issue.Reason != tc.reason {
			t.Fatalf("expected %s got %v", tc.reason, err)
		}
	}
}

func TestIntakeWecomRequiresBoundEmployee(t *testing.T) {
	b := intakeBatch{source: "wecom", zone: time.UTC}
	people := []port.Person{{ID: 1, EmployeeNo: "E1", Start: "2026-02-01", AccountID: 52}, {ID: 2, EmployeeNo: "E2", Start: "2026-02-06"}}
	members := map[int64]string{52: "opaque-source"}
	records := []port.Checkin{{AccountID: 52, At: time.Date(2026, 1, 31, 23, 0, 0, 0, time.UTC), Kind: "下班打卡", Direction: "out"}}
	if err := b.loadWecom(people, members, records); err != nil || len(b.lines) != 2 || b.lines[0].Issue != "unbound" || b.lines[1].Issue != "outside" {
		t.Fatal("unknown or inactive employee treated as matched", err)
	}
	records[0].AccountID = 9
	if err := b.loadWecom(people, members, records); c.Code(err) != "conflict" {
		t.Fatal("unrequested member accepted", err)
	}
}
