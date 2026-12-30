package attendance

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"horizon/applications/attendance/port"
)

func TestHRMMappingAndEvidence(t *testing.T) {
	good := intakeLine{EmployeeNo: "a", PersonNo: "old-a", SourceNo: "1", DeviceID: "west", Direction: "in", PunchedAt: "2026-01-02T08:00:00Z"}
	cases := []struct {
		change func(*intakeLine)
		issue  string
	}{
		{func(l *intakeLine) { l.EmployeeNo = "" }, "unbound"},
		{func(l *intakeLine) { l.PersonNo = "" }, "person"},
		{func(l *intakeLine) { l.SourceNo = "" }, "columns"},
		{func(l *intakeLine) { l.Direction = "bad" }, "direction"},
		{func(l *intakeLine) { l.DeviceID = "" }, "device"},
	}
	for _, tc := range cases {
		r := good
		tc.change(&r)
		r.validateHRM()
		if r.Status != "error" || r.Issue != tc.issue {
			t.Fatalf("expected %s: %+v", tc.issue, r)
		}
	}
	b := intakeBatch{source: "device", lines: []intakeLine{good, good, good, good}}
	b.lines[2].PunchedAt = "2026-01-02T08:02:00Z"
	b.lines[3].PunchedAt = "2026-01-03T08:02:00Z"
	b.match([]port.Person{{ID: 5, EmployeeNo: "a", Start: "2026-01-01", End: "2026-01-02"}})
	history := intakeHistory{seen: map[string]intakeLine{}, assigned: map[[3]string]int64{}}
	for i, status := range []string{"new", "duplicate", "conflict", "error"} {
		got, _ := history.compare(b.lines[i])
		if got != status {
			t.Fatalf("row %d: %s instead of %s", i, got, status)
		}
	}
}

type testRuleFeed struct {
	sent, read int
	accounts   []int64
	failure    bool
}

func (f *testRuleFeed) Groups(context.Context) ([]port.CheckinGroup, error) {
	panic("unexpected discovery")
}
func (f *testRuleFeed) Update(_ context.Context, _ port.CheckinGroup, accounts []int64, times []port.CheckinTime) error {
	f.sent++
	f.accounts = accounts
	if !slices.Equal(times, []port.CheckinTime{{Start: 8 * 3600, End: 12 * 3600}}) {
		return errors.New("wrong slots")
	}
	return nil
}
func (f *testRuleFeed) ForDay(context.Context, time.Time) (map[int64]port.CheckinRule, error) {
	f.read++
	if f.failure {
		return nil, errors.New("readback failed")
	}
	return map[int64]port.CheckinRule{
		11: {GroupID: 8, Type: 1, Times: []port.CheckinTime{{Start: 8 * 3600, End: 12 * 3600}}},
		12: {GroupID: 9, Type: 1},
	}, nil
}
func exampleMember(account int64) memberRule {
	return memberRule{person: port.Posting{EmployeeID: account + 100, AccountID: account, EmployeeNo: "a"}, rule: schedulePolicy{ID: 50, Mode: "fixed", Weekend: "double", Windows: "08:00-12:00", WecomGroupID: 8}, linked: true, holiday: "none"}
}
func TestRuleWriteRequiresOwnedExplicitScope(t *testing.T) {
	group := port.CheckinGroup{ID: 8, Accounts: []int64{11, 12}}
	for _, change := range []func(*memberRule){
		func(m *memberRule) { m.linked = false },
		func(m *memberRule) { m.rule.WecomGroupID = 0 },
		func(m *memberRule) { m.person.AccountID = 15 },
		func(m *memberRule) { m.person.AccountID = 11 },
		func(m *memberRule) { m.rule.Mode = "free" },
		func(m *memberRule) { m.rule.FlexibleUntil = "08:30" },
		func(m *memberRule) { m.rule.Weekend = "alternating" },
		func(m *memberRule) { m.rule.Windows = "09:00-12:00" },
	} {
		feed := &testRuleFeed{}
		s := ruleScope{members: []memberRule{exampleMember(11), exampleMember(12)}, api: feed}
		change(&s.members[1])
		if _, err := s.applyGroup(t.Context(), group); err == nil || feed.sent != 0 {
			t.Fatalf("unsafe group update %+v", s.members)
		}
	}
}
func TestRuleDispatchIsNotProofOfActivation(t *testing.T) {
	feed := &testRuleFeed{}
	s := ruleScope{day: time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC), members: []memberRule{exampleMember(11), exampleMember(12), exampleMember(13)}, api: feed}
	group := port.CheckinGroup{ID: 8, Accounts: []int64{11}}
	result, err := s.applyGroup(t.Context(), group)
	if err != nil || feed.sent != 1 || feed.read != 1 || len(result.Events) != 1 || !slices.Equal(feed.accounts, []int64{11, 12, 13}) {
		t.Fatalf("dispatch: %v %+v", err, feed)
	}
	rows := result.Data.(object)["items"].([]object)
	if len(rows) != 3 || rows[0]["status"] != "matched" || rows[1]["detail"] != "group" || rows[2]["status"] != "missing" {
		t.Fatalf("unexpected results: %+v", rows)
	}
	s.members[1].rule.WecomGroupID = 9
	group.Accounts = []int64{11, 12}
	result, err = s.applyGroup(t.Context(), group)
	if err != nil || !slices.Equal(feed.accounts, []int64{11, 13}) || result.Data.(object)["total"] != 3 {
		t.Fatalf("expected affected leaver read back: %+v", result)
	}
	feed.failure = true
	if _, err = s.applyGroup(t.Context(), group); err == nil || feed.sent != 3 || feed.read != 3 {
		t.Fatalf("ambiguous result hidden or retried: %v", err)
	}
}
func TestRuleComparisonIncludesCalendar(t *testing.T) {
	m := exampleMember(11)
	actual := port.CheckinRule{Type: 1, GroupID: 8}
	day := time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)
	if status, _ := m.compare(day, actual); status != "matched" {
		t.Error("Saturday should be off")
	}
	m.holiday = "makeup"
	if _, detail := m.compare(day, actual); detail != "calendar" {
		t.Error("missing makeup date")
	}
	actual.Times = []port.CheckinTime{{Start: 8 * 3600, End: 13 * 3600}}
	if _, detail := m.compare(day, actual); detail != "hours" {
		t.Error("wrong time not detected")
	}
	m.holiday = "pm"
	if status, _ := m.compare(day, actual); status != "unsupported" {
		t.Error("unsupported half day confirmed")
	}
}
