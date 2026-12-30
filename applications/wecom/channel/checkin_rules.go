package channel

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"time"

	"horizon/applications/attendance/port"
)

// Keep only the fields needed to resolve a day's actual check-in requirements.
// Location data, remarks, payroll rules and media never cross this boundary.
type checkinSlot struct {
	Start *int `json:"work_sec"`
	End   *int `json:"off_work_sec"`
}
type checkinDate struct {
	Weekdays []int         `json:"workdays"`
	Slots    []checkinSlot `json:"checkintime"`
	NoEnd    bool          `json:"noneed_offwork"`
	Flex     int           `json:"flex_time"`
	Before   int           `json:"flex_on_duty_time"`
	After    int           `json:"flex_off_duty_time"`
}
type specialDate struct {
	Stamp int64         `json:"timestamp"`
	Slots []checkinSlot `json:"checkintime"`
}
type checkinGroup struct {
	ID    int64  `json:"groupid"`
	Name  string `json:"groupname"`
	Type  int    `json:"grouptype"`
	Scope *struct {
		Users       []string          `json:"userid"`
		Departments []json.RawMessage `json:"party_id"`
		Tags        []json.RawMessage `json:"tagid"`
	} `json:"range"`
	Exempt       []string      `json:"white_users"`
	Dates        []checkinDate `json:"checkindate"`
	Work         []specialDate `json:"spe_workdays"`
	Off          []specialDate `json:"spe_offdays"`
	SyncHolidays bool          `json:"sync_holidays"`
}

func (g checkinGroup) eligible(members map[string]int64) (port.CheckinGroup, bool) {
	if g.ID <= 0 || g.Type != 1 || g.Scope == nil || len(g.Scope.Users) == 0 || len(g.Scope.Departments) != 0 || len(g.Scope.Tags) != 0 || len(g.Exempt) != 0 {
		return port.CheckinGroup{}, false
	}
	v := port.CheckinGroup{ID: g.ID, Name: g.Name}
	for _, user := range g.Scope.Users {
		if members[user] <= 0 {
			return port.CheckinGroup{}, false
		}
		v.Accounts = append(v.Accounts, members[user])
	}
	slices.Sort(v.Accounts)
	if len(slices.Compact(v.Accounts)) != len(g.Scope.Users) {
		return port.CheckinGroup{}, false
	}
	return v, true
}

// Return only groups whose entire scope can be resolved to local members.
// Never expose unrelated groups from the same enterprise to the caller.
func (c *Connection) CheckinGroups(ctx context.Context, members map[string]int64) ([]port.CheckinGroup, error) {
	var reply struct {
		Groups []checkinGroup `json:"group"`
	}
	if err := c.post(ctx, "/checkin/getcorpcheckinoption", struct{}{}, &reply, false); err != nil {
		return nil, err
	}
	if reply.Groups == nil {
		return nil, ErrUnavailable
	}
	seen := map[int64]bool{}
	groups := []port.CheckinGroup{}
	for _, g := range reply.Groups {
		if g.ID != 0 && seen[g.ID] {
			return nil, ErrUnavailable
		}
		seen[g.ID] = true
		if v, ok := g.eligible(members); ok {
			groups = append(groups, v)
		}
	}
	return groups, nil
}

func (g checkinGroup) option(day time.Time, user string) port.CheckinRule {
	r := port.CheckinRule{GroupID: g.ID, Type: g.Type, Unsupported: true}
	if g.Type != 1 || len(g.Dates) == 0 || slices.Contains(g.Exempt, user) {
		return r
	}
	var slots []checkinSlot
	count := 0
	sameDay := func(at int64) bool {
		return time.Unix(at, 0).In(day.Location()).Format(time.DateOnly) == day.Format(time.DateOnly)
	}
	for _, d := range g.Work {
		if d.Stamp <= 0 {
			return r
		}
		if sameDay(d.Stamp) {
			slots = d.Slots
			count++
		}
	}
	off := false
	for _, d := range g.Off {
		if d.Stamp <= 0 {
			return r
		}
		if sameDay(d.Stamp) {
			off = true
			count++
		}
	}
	if count == 0 {
		// A synchronized national calendar has no per-day flag in this response.
		if g.SyncHolidays {
			return r
		}
		for _, d := range g.Dates {
			if len(d.Weekdays) == 0 {
				return r
			}
			if !slices.Contains(d.Weekdays, int(day.Weekday())) {
				continue
			}
			if d.NoEnd || d.Flex != 0 || d.Before != 0 || d.After != 0 {
				return r
			}
			count++
			slots = d.Slots
		}
	}
	if count > 1 || (count == 1 && !off && len(slots) == 0) {
		return r
	}
	for _, slot := range slots {
		if slot.Start == nil || slot.End == nil || *slot.Start < 0 || *slot.Start >= *slot.End || *slot.End >= 86400 {
			return r
		}
		r.Times = append(r.Times, port.CheckinTime{Start: *slot.Start, End: *slot.End})
	}
	r.Unsupported = false
	return r
}

func (c *Connection) CheckinOptions(ctx context.Context, members map[string]int64, day time.Time) (map[int64]port.CheckinRule, error) {
	rules := map[int64]port.CheckinRule{}
	for users := range slices.Chunk(slices.Sorted(maps.Keys(members)), 100) {
		var reply struct {
			Info []struct {
				User  string       `json:"userid"`
				Group checkinGroup `json:"group"`
			} `json:"info"`
		}
		body := map[string]any{"datetime": day.Unix(), "useridlist": users}
		if err := c.post(ctx, "/checkin/getcheckinoption", body, &reply, false); err != nil {
			return nil, err
		}
		if reply.Info == nil {
			return nil, ErrUnavailable
		}
		for _, item := range reply.Info {
			if _, ok := slices.BinarySearch(users, item.User); !ok {
				return nil, ErrUnavailable
			}
			account := members[item.User]
			if _, ok := rules[account]; ok || account <= 0 {
				return nil, ErrUnavailable
			}
			rules[account] = item.Group.option(day, item.User)
		}
	}
	return rules, nil
}

// The rule API replaces arrays in their entirety. Recheck group ownership
// immediately before sending the two managed fields. Do not send credentials,
// GPS, Wi-Fi, special dates, overtime or any other unrelated group settings.
func (c *Connection) UpdateCheckinGroup(ctx context.Context, members map[string]int64, expected port.CheckinGroup, accounts []int64, times []port.CheckinTime) error {
	if len(accounts) == 0 || len(times) == 0 {
		return ErrRejected
	}
	byAccount := map[int64]string{}
	for user, id := range members {
		if user == "" || id <= 0 || byAccount[id] != "" {
			return ErrRejected
		}
		byAccount[id] = user
	}
	users := make([]string, 0, len(accounts))
	for _, id := range accounts {
		if byAccount[id] == "" {
			return ErrRejected
		}
		users = append(users, byAccount[id])
		delete(byAccount, id)
	}
	slots := make([]map[string]int, 0, len(times))
	for i, t := range times {
		if t.Start < 0 || t.End <= t.Start || t.End >= 86400 || (i > 0 && t.Start < times[i-1].End) {
			return ErrRejected
		}
		slots = append(slots, map[string]int{"time_id": i + 1, "work_sec": t.Start, "off_work_sec": t.End})
	}
	groups, err := c.CheckinGroups(ctx, members)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(groups, func(g port.CheckinGroup) bool {
		return g.ID == expected.ID && g.Name == expected.Name && slices.Equal(g.Accounts, expected.Accounts)
	}) {
		return ErrRejected
	}
	group := map[string]any{
		"groupid":     expected.ID,
		"range":       map[string]any{"userid": users, "party_id": []int{}, "tagid": []int{}},
		"checkindate": []any{map[string]any{"workdays": []int{1, 2, 3, 4, 5}, "checkintime": slots}},
	}
	return c.post(ctx, "/checkin/update_checkin_option", map[string]any{"group": group, "effective_now": true}, &struct{}{}, true)
}
