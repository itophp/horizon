package attendance

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"horizon/applications/attendance/port"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

const (
	ruleCheckName  = "attendance.wecom.ruleCheck"
	ruleGroupsName = "attendance.wecom.ruleGroups"
	ruleSyncName   = "attendance.wecom.ruleSync"
	ruleSentEvent  = "attendance.wecom.ruleSent"
)

func (p Plugin) ruleFeedEntries() []registry.Entry {
	line := required(fields{
		"id": c.Text(), "employeeNo": c.Text(), "target": c.Text(), "actual": c.Text(),
		"status": c.Enum("matched", "different", "unbound", "missing", "unsupported", "unconfigured", "failed"),
		"detail": c.Enum("ok", "member", "local", "remote", "group", "hours", "mode", "calendar", "unsupported", "unavailable"),
	})
	result := required(fields{"date": dateSchema(), "items": c.ConfidentialField(many(line)), "total": count()})
	group := required(fields{"id": c.Text(), "groupId": number(), "name": c.Text()})
	entries := []registry.Entry{
		entry(ruleCheckName, "Check the effective WeCom rule for each employee", "import", c.Object(fields{"date": dateSchema()}), result, c.Handler{Execute: p.checkRules}),
		entry(ruleGroupsName, "Select a WeCom group within the authorized organization", "manage", c.Object(fields{}), required(fields{"items": many(group), "total": count()}), c.Handler{Execute: p.ruleGroups}),
		entry(ruleSyncName, "Apply current check-in times and members, then read back effective rules", "manage", required(fields{"groupId": number()}), result, c.Handler{Execute: p.sendRules}, ruleSentEvent),
	}
	for i := range entries {
		d := &entries[i].Definition
		d.Kind = c.KindExternal
		d.Entity = policyEntity
		d.Entities = []string{policyEntity, "hr_employee", holidayEntity}
		if d.Name == ruleSyncName {
			d.Risk = c.RiskHigh
			d.Approval = c.ApprovalConfirm
		}
	}
	return entries
}

type memberRule struct {
	person  port.Posting
	rule    schedulePolicy
	holiday string
	linked  bool
}
type ruleScope struct {
	day     time.Time
	members []memberRule
	api     port.CheckinRules
}

func (p Plugin) ruleScope(ctx context.Context, action, date string) (ruleScope, error) {
	s, err := p.authorize(ctx, action)
	if err != nil {
		return ruleScope{}, err
	}
	zone, err := p.location(ctx, s.tenant)
	if err != nil {
		return ruleScope{}, err
	}
	if date == "" {
		date = time.Now().In(zone).Format(time.DateOnly)
	}
	day, err := time.ParseInLocation(time.DateOnly, date, zone)
	if err != nil {
		return ruleScope{}, c.Invalid("hrDate", "date", "")
	}
	db := p.Core.Pool
	people, err := p.People.Days(ctx, db, s.tenant, s.org, date, date, 0, 0)
	if err != nil {
		return ruleScope{}, err
	}
	accounts := make([]int64, 0, len(people))
	for _, v := range people {
		if v.AccountID > 0 {
			accounts = append(accounts, v.AccountID)
		}
	}
	feed, err := p.Checkins.CheckinFeed(ctx, db, s.tenant, s.org, accounts)
	if err != nil {
		return ruleScope{}, err
	}
	if feed.Rules == nil {
		return ruleScope{}, c.Invalid("attendanceWecomRead", "", "")
	}
	scope := ruleScope{day: day, api: feed.Rules}
	if action == ruleGroupsName {
		return scope, nil
	}
	assigned, err := effectivePolicies(ctx, db, s, people)
	if err != nil {
		return ruleScope{}, err
	}
	calendar, err := policies(ctx, db, s, date, date)
	if err != nil {
		return ruleScope{}, err
	}
	for _, v := range people {
		scope.members = append(scope.members, memberRule{v, assigned[dayKey{v.EmployeeID, date}], calendar[[2]string{date, v.PayType}].holiday, feed.Members[v.AccountID] != ""})
	}
	return scope, nil
}
func (p Plugin) ruleGroups(ctx context.Context, _ c.Input) (c.Output, error) {
	scope, err := p.ruleScope(ctx, ruleGroupsName, "")
	if err != nil {
		return c.Output{}, err
	}
	groups, err := scope.api.Groups(ctx)
	if err != nil {
		return c.Output{}, err
	}
	items := make([]object, 0, len(groups))
	for _, g := range groups {
		items = append(items, object{"id": strconv.FormatInt(g.ID, 10), "groupId": g.ID, "name": g.Name})
	}
	return c.Output{Data: object{"items": items, "total": len(items)}}, nil
}
func (p Plugin) checkRules(ctx context.Context, in c.Input) (c.Output, error) {
	scope, err := p.ruleScope(ctx, ruleCheckName, str(in, "date"))
	if err != nil {
		return c.Output{}, err
	}
	return scope.readback(ctx, nil)
}

// Only the fixed, non-rotating time windows can be translated without
// inventing a roster, an overtime policy or a free-mode punch requirement.
func (m memberRule) slots() ([]port.CheckinTime, bool) {
	if m.rule.Mode != "fixed" || m.rule.Weekend != "double" || m.rule.FlexibleUntil != "" {
		return nil, false
	}
	windows, err := parseWindows(m.rule.Windows)
	if err != nil || len(windows) == 0 {
		return nil, false
	}
	slots := make([]port.CheckinTime, 0, len(windows))
	for _, w := range windows {
		if w.End <= w.Start {
			return nil, false
		}
		slots = append(slots, port.CheckinTime{Start: 60 * w.Start, End: 60 * w.End})
	}
	slices.SortFunc(slots, func(a, b port.CheckinTime) int { return a.Start - b.Start })
	return slots, true
}
func (m memberRule) compare(day time.Time, r port.CheckinRule) (string, string) {
	switch {
	case m.rule.ID == 0 || m.rule.WecomGroupID == 0:
		return "unconfigured", "local"
	case !m.linked:
		return "unbound", "member"
	case r.GroupID == 0:
		return "missing", "remote"
	case r.GroupID != m.rule.WecomGroupID:
		return "different", "group"
	}
	if m.rule.Mode == "fixed" && r.Type != 1 || m.rule.Mode == "free" && r.Type != 3 {
		return "different", "mode"
	}
	slots, ok := m.slots()
	if !ok || r.Unsupported {
		return "unsupported", "unsupported"
	}
	switch m.holiday {
	case "full":
		slots = nil
	case "makeup":
	case "none":
		if day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
			slots = nil
		}
	default:
		return "unsupported", "calendar"
	}
	if (len(slots) == 0) != (len(r.Times) == 0) {
		return "different", "calendar"
	}
	if !slices.Equal(slots, r.Times) {
		return "different", "hours"
	}
	return "matched", "ok"
}
func remoteLabel(r port.CheckinRule) string {
	if r.GroupID == 0 {
		return ""
	}
	parts := []string{fmt.Sprintf("#%d", r.GroupID)}
	for _, slot := range r.Times {
		parts = append(parts, fmt.Sprintf("%02d:%02d-%02d:%02d", slot.Start/3600, slot.Start/60%60, slot.End/3600, slot.End/60%60))
	}
	return strings.Join(parts, " · ")
}
func (s ruleScope) readback(ctx context.Context, affected map[int64]bool) (c.Output, error) {
	rules, err := s.api.ForDay(ctx, s.day)
	if err != nil {
		if affected != nil {
			return c.Output{}, c.Invalid("attendanceWecomUnknown", "", "")
		}
		return c.Output{}, err
	}
	items := []object{}
	for _, m := range s.members {
		if affected != nil && !affected[m.person.AccountID] {
			continue
		}
		actual := rules[m.person.AccountID]
		status, detail := m.compare(s.day, actual)
		target := m.rule.Name
		if m.rule.WecomGroupID > 0 {
			target += fmt.Sprintf(" · #%d", m.rule.WecomGroupID)
		}
		if m.rule.Windows != "" {
			target += " · " + m.rule.Windows
		}
		items = append(items, object{"id": strconv.FormatInt(m.person.EmployeeID, 10), "employeeNo": m.person.EmployeeNo, "target": target, "actual": remoteLabel(actual), "status": status, "detail": detail})
	}
	return c.Output{Data: object{"date": s.day.Format(time.DateOnly), "items": items, "total": len(items)}}, nil
}
