package attendance

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"horizon/applications/attendance/port"
	c "horizon/foundation/kernel/capability/contracts"
)

type query struct {
	page, size  int64
	from, until string
	keywords    []string
	zone        *time.Location
}

func (p Plugin) query(ctx context.Context, s access, in c.Input) (query, error) {
	q := query{page: max(1, integer(in, "page")), size: integer(in, "pageSize")}
	if q.size == 0 {
		q.size = 20
	}
	zone, err := p.location(ctx, s.tenant)
	if err != nil {
		return q, err
	}
	q.zone = zone
	raw, err := c.ListFiltersJSON(in)
	if err != nil {
		return q, err
	}
	var filters []struct{ Key, Condition, Value string }
	if err = json.Unmarshal(raw, &filters); err != nil {
		return q, err
	}
	for _, f := range filters {
		if f.Key == "keyword" {
			q.keywords = append(q.keywords, strings.ToLower(f.Value))
			continue
		}
		if strings.HasPrefix(f.Value, "0000-") {
			return q, c.Invalid("hrDate", "date", "")
		}
		if f.Condition != "lte" {
			q.from = max(q.from, f.Value)
		}
		if f.Condition != "gte" && (q.until == "" || q.until > f.Value) {
			q.until = f.Value
		}
	}
	return q, nil
}

func (q *query) dayWindow() error {
	today := time.Now().In(q.zone)
	if q.until == "" {
		q.until = today.Format(time.DateOnly)
	}
	end, err := time.Parse(time.DateOnly, q.until)
	if err != nil {
		return err
	}
	if q.from == "" {
		q.from = max("0001-01-01", end.AddDate(0, 0, -30).Format(time.DateOnly))
	}
	return nil
}
func (q query) matches(v port.Posting) bool {
	for _, word := range q.keywords {
		if !strings.Contains(strings.ToLower(v.EmployeeNo+" "+v.Name+" "+v.Department), word) {
			return false
		}
	}
	return true
}
func (q query) output(items []object) c.Output {
	n := int64(len(items))
	first := min(n, (q.page-1)*q.size)
	return c.Output{Data: object{"items": items[first:min(n, first+q.size)], "page": q.page, "pageSize": q.size, "total": n}}
}

func (p Plugin) listHolidays(action string) c.Executor {
	return func(ctx context.Context, in c.Input) (c.Output, error) {
		s, err := p.authorize(ctx, "attendance."+action)
		if err != nil {
			return c.Output{}, err
		}
		q, err := p.query(ctx, s, in)
		if err != nil {
			return c.Output{}, err
		}
		rows, err := p.Core.Pool.Query(ctx, `SELECT DISTINCT ON (day) id::text,day::text AS date_key,label,period,revision FROM attendance_holidays
 WHERE tenant_id=$1 AND organization_id=$2 AND ($3::text='' OR day>=nullif($3::text,'')::date) AND ($4::text='' OR day<=nullif($4::text,'')::date)
 ORDER BY day DESC,revision DESC`, s.tenant, s.org, q.from, q.until)
		if err != nil {
			return c.Output{}, err
		}
		defer rows.Close()
		items := []object{}
		for rows.Next() {
			var id, date, label, period string
			var revision int64
			if err = rows.Scan(&id, &date, &label, &period, &revision); err != nil {
				return c.Output{}, err
			}
			if action == "calendar.list" && period == "makeup" {
				continue
			}
			items = append(items, object{"id": id, "date": date, "label": label, "period": period, "revision": revision})
		}
		return q.output(items), rows.Err()
	}
}

func (p Plugin) records(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.authorize(ctx, "attendance.records.list")
	if err != nil {
		return c.Output{}, err
	}
	q, err := p.query(ctx, s, in)
	if err != nil {
		return c.Output{}, err
	}
	if err = q.dayWindow(); err != nil {
		return c.Output{}, err
	}
	items := []object{}
	people, err := p.People.List(ctx, p.Core.Pool, s.tenant, s.org, q.from, q.until)
	if err != nil {
		return c.Output{}, err
	}
	directory := map[int64]port.Person{}
	var ids []int64
	for _, v := range people {
		if q.matches(port.Posting{EmployeeNo: v.EmployeeNo, Name: v.Name}) {
			directory[v.ID] = v
			ids = append(ids, v.ID)
		}
	}
	err = readPunches(ctx, p.Core.Pool, s, q.from, q.until, q.zone, ids, func(card rawPunch) {
		v := directory[card.employee]
		items = append(items, object{"id": strconv.FormatInt(card.id, 10), "date": card.at.Format(time.DateOnly), "time": card.at.Format("15:04:05"), "employeeNo": v.EmployeeNo, "displayName": v.Name, "source": card.source, "direction": card.direction})
	})
	slices.Reverse(items)
	return q.output(items), err
}

func (p Plugin) daysList(kind string) c.Executor {
	return func(ctx context.Context, in c.Input) (c.Output, error) {
		var s access
		var err error
		var account int64
		if kind == "" {
			s, err = p.self(ctx)
			account = s.actor
		} else {
			s, err = p.authorize(ctx, "attendance."+kind+".list")
		}
		if err != nil {
			return c.Output{}, err
		}
		q, err := p.query(ctx, s, in)
		if err != nil {
			return c.Output{}, err
		}
		if err = q.dayWindow(); err != nil {
			return c.Output{}, err
		}
		people, err := p.People.Days(ctx, p.Core.Pool, s.tenant, s.org, q.from, q.until, account, 0)
		if err != nil {
			return c.Output{}, err
		}
		// For organization-wide review fetch evidence only for this page.
		// Personal reminders must cover the entire filtered date interval.
		if kind != "" {
			people = slices.DeleteFunc(people, func(v port.Posting) bool { return v.PayType != kind || !q.matches(v) })
		}
		total := int64(len(people))
		first := min(total, (q.page-1)*q.size)
		last := min(total, first+q.size)
		if kind != "" {
			people = people[first:last]
		}
		days, err := collectDays(ctx, p.Core.Pool, s, people, q.zone)
		if err != nil {
			return c.Output{}, err
		}
		now := time.Now()
		items := []object{}
		reminders := []object{}
		for i, d := range days {
			row, err := d.row(strconv.Itoa(i+1), kind == "", now)
			if err != nil {
				return c.Output{}, err
			}
			if row["remind"] == true {
				reminders = append(reminders, object{"id": row["id"], "date": row["date"], "punches": row["punches"], "issue": row["issue"]})
			}
			items = append(items, row)
		}
		data := object{"page": q.page, "pageSize": q.size, "total": total, "items": items}
		if kind == "" {
			data["reminders"] = reminders
			data["items"] = items[first:last]
		}
		return c.Output{Data: data}, nil
	}
}
