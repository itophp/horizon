package attendance

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"horizon/applications/attendance/engine"
	"horizon/applications/attendance/port"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

type dayKey struct {
	employee int64
	date     string
}
type daily struct {
	person                                  port.Posting
	input                                   engine.Day
	requestVersion                          string
	ruleID, holidayID, coverageID, revision int64
	punchIDs                                []int64
	basis, reason                           string
	stale, closed, pendingApproval          bool
}

func (d *daily) evidence() c.Input {
	return c.Input{"person": d.person, "rule": d.ruleID, "holiday": d.holidayID, "coverage": d.coverageID, "punches": d.punchIDs,
		"requests": d.requestVersion, "day": d.input, "zone": d.input.Date.Location().String()}
}
func optionalPeriod(v string) string {
	if v == "none" || v == "makeup" {
		return ""
	}
	return v
}
func displayedPeriod(v string) string {
	if v == "" {
		return "none"
	}
	return v
}

type policyDay struct {
	day, holiday, kind, split     string
	ruleID, holidayID, coverageID int64
	closed                        bool
}

func policies(ctx context.Context, db dbgen.DBTX, s access, from, until string) (map[[2]string]policyDay, error) {
	rows, err := db.Query(ctx, `WITH calendar AS (SELECT $3::text::date+i AS day FROM generate_series(0,$4::text::date-$3::text::date) AS days(i))
 SELECT d.day::text,k.kind,coalesce(r.id,0),coalesce(r.split_time,''),coalesce(h.id,0),coalesce(h.period,'none'),coalesce(c.id,0),p.id IS NOT NULL
 FROM calendar d CROSS JOIN (VALUES ('monthly'),('hourly'),('pending')) k(kind)
 LEFT JOIN LATERAL (SELECT id,split_time FROM attendance_rules WHERE tenant_id=$1 AND organization_id=$2 AND pay_type=k.kind AND effective_date<=d.day ORDER BY effective_date DESC,id DESC LIMIT 1) r ON true
 LEFT JOIN LATERAL (SELECT id,period FROM attendance_holidays WHERE tenant_id=$1 AND organization_id=$2 AND day=d.day ORDER BY revision DESC LIMIT 1) h ON true
 LEFT JOIN attendance_periods p ON p.tenant_id=$1 AND p.organization_id=$2 AND p.month=left(d.day::text,7) AND p.state='closed'
 LEFT JOIN attendance_coverage c ON c.tenant_id=$1 AND c.organization_id=$2 AND c.day=d.day`, s.tenant, s.org, from, until)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byDay := map[[2]string]policyDay{}
	for rows.Next() {
		var v policyDay
		if err = rows.Scan(&v.day, &v.kind, &v.ruleID, &v.split, &v.holidayID, &v.holiday, &v.coverageID, &v.closed); err != nil {
			return nil, err
		}
		byDay[[2]string{v.day, v.kind}] = v
	}
	return byDay, rows.Err()
}

type rawPunch struct {
	id, employee      int64
	at                time.Time
	direction, source string
}

func readPunches(ctx context.Context, db dbgen.DBTX, s access, from, until string, zone *time.Location, ids []int64, visit func(rawPunch)) error {
	rows, err := db.Query(ctx, `SELECT id,employee_id,punched_at,direction,source FROM attendance_punches
 WHERE tenant_id=$1 AND organization_id=$2 AND employee_id=ANY($6::bigint[])
 AND punched_at>=($3::text::date::timestamp AT TIME ZONE $5)
 AND punched_at<(($4::text::date+1)::timestamp AT TIME ZONE $5) ORDER BY punched_at,id`, s.tenant, s.org, from, until, zone.String(), ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var v rawPunch
		if err = rows.Scan(&v.id, &v.employee, &v.at, &v.direction, &v.source); err != nil {
			return err
		}
		v.at = v.at.In(zone)
		visit(v)
	}
	return rows.Err()
}

// Load immutable facts before attaching an operator determination. The same
// digest is checked on submit and on replay, including late approvals and cards.
func (p Plugin) loadDays(ctx context.Context, db dbgen.DBTX, s access, from, until string, account, employee int64, zone *time.Location) ([]*daily, error) {
	people, err := p.People.Days(ctx, db, s.tenant, s.org, from, until, account, employee)
	if err != nil {
		return nil, err
	}
	return collectDays(ctx, db, s, people, zone)
}

func collectDays(ctx context.Context, db dbgen.DBTX, s access, people []port.Posting, zone *time.Location) ([]*daily, error) {
	if len(people) == 0 {
		return nil, nil
	}
	from, until := people[0].Date, people[0].Date
	for _, v := range people[1:] {
		from = min(from, v.Date)
		until = max(until, v.Date)
	}
	calendar, err := policies(ctx, db, s, from, until)
	if err != nil {
		return nil, err
	}
	days := map[dayKey]*daily{}
	out := make([]*daily, 0, len(people))
	var ids []int64
	seen := map[int64]bool{}
	for _, v := range people {
		key := dayKey{v.EmployeeID, v.Date}
		if _, exists := days[key]; exists {
			return nil, fmt.Errorf("ambiguous employment for attendance date")
		}
		if !seen[v.EmployeeID] {
			ids = append(ids, v.EmployeeID)
			seen[v.EmployeeID] = true
		}
		policy, ok := calendar[[2]string{v.Date, v.PayType}]
		if !ok {
			return nil, fmt.Errorf("unresolved attendance policy")
		}
		date, err := time.ParseInLocation(time.DateOnly, v.Date, zone)
		if err != nil {
			return nil, err
		}
		d := &daily{person: v, ruleID: policy.ruleID, holidayID: policy.holidayID, coverageID: policy.coverageID, closed: policy.closed}
		d.input = engine.Day{Date: date, PayType: v.PayType, Holiday: optionalPeriod(policy.holiday), Ready: policy.ruleID > 0 && policy.coverageID > 0}
		if policy.split != "" {
			split, err := time.Parse("15:04", policy.split)
			if err != nil {
				return nil, err
			}
			d.input.SplitMinute = split.Hour()*60 + split.Minute()
		}
		days[key] = d
		out = append(out, d)
	}
	err = readPunches(ctx, db, s, from, until, zone, ids, func(v rawPunch) {
		if d := days[dayKey{v.employee, v.at.Format(time.DateOnly)}]; d != nil {
			d.punchIDs = append(d.punchIDs, v.id)
			d.input.Cards = append(d.input.Cards, engine.Card{At: v.at, Direction: v.direction})
		}
	})
	if err != nil {
		return nil, err
	}
	if err = applyRequests(ctx, db, s, from, until, days); err != nil {
		return nil, err
	}
	for _, d := range out {
		d.basis = c.Digest(d.evidence())
	}
	rows, err := db.Query(ctx, `SELECT DISTINCT ON(day,employee_id) day::text AS date_key,employee_id,revision,basis,attendance,holiday_work,minutes,holiday_minutes,reason
 FROM attendance_recognitions WHERE tenant_id=$1 AND organization_id=$2 AND day BETWEEN $3::text::date AND $4::text::date
 AND employee_id=ANY($5::bigint[]) ORDER BY day,employee_id,revision DESC`, s.tenant, s.org, from, until, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k dayKey
		var r engine.Recognition
		var rev int64
		var basis, reason string
		if err = rows.Scan(&k.date, &k.employee, &rev, &basis, &r.Attendance, &r.HolidayWork, &r.Minutes, &r.HolidayMinutes, &reason); err != nil {
			return nil, err
		}
		d := days[k]
		if d == nil {
			continue
		}
		d.revision = rev
		if d.basis != basis {
			d.stale = true
			continue
		}
		r.Attendance = optionalPeriod(r.Attendance)
		r.HolidayWork = optionalPeriod(r.HolidayWork)
		d.input.Recognition = &r
		d.reason = reason
	}
	return out, rows.Err()
}

func (p Plugin) confirm(kind string) c.TxExecutor {
	return func(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
		s, err := p.writeScope(ctx, tx, kind+".confirm")
		if err != nil {
			return c.Output{}, err
		}
		date, emp, reason := str(in, "date"), integer(in, "employeeId"), str(in, "reason")
		if err = openDate(ctx, tx, s, date); err != nil {
			return c.Output{}, err
		}
		if reason == "" {
			return c.Output{}, c.Invalid("required", "reason", "")
		}
		zone, err := p.zone(ctx, tx, s.tenant)
		if err != nil {
			return c.Output{}, err
		}
		days, err := p.loadDays(ctx, tx, s, date, date, 0, emp, zone)
		if err != nil {
			return c.Output{}, err
		}
		if len(days) == 0 {
			return c.Output{}, c.Problem("not_found")
		}
		d := days[0]
		if d.person.PayType != kind || d.revision != integer(in, "revision") || d.basis != str(in, "basis") {
			return c.Output{}, c.Problem("conflict")
		}
		if !d.input.Ready || d.input.UnderReview || d.pendingApproval || date >= time.Now().In(zone).Format(time.DateOnly) {
			return c.Output{}, c.Invalid("attendanceNotReady", "date", "")
		}
		r := &engine.Recognition{Attendance: optionalPeriod(str(in, "attendance")), HolidayWork: optionalPeriod(str(in, "holidayWork")),
			Minutes: int(integer(in, "minutes")), HolidayMinutes: int(integer(in, "holidayMinutes"))}
		d.input.Recognition = r
		if _, err = engine.Calculate(d.input); err != nil {
			return c.Output{}, c.Invalid("attendanceRecognition", "date", "")
		}
		var id int64
		err = tx.QueryRow(ctx, `INSERT INTO attendance_recognitions(tenant_id,organization_id,employee_id,day,pay_type,revision,basis,attendance,holiday_work,minutes,holiday_minutes,reason,created_by)
 VALUES ($1,$2,$3,$4::text::date,$5,$6,$7,$8,$9,$10,$11,$12,$13) RETURNING id`,
			s.tenant, s.org, emp, date, kind, d.revision+1, d.basis, displayedPeriod(r.Attendance), displayedPeriod(r.HolidayWork), r.Minutes, r.HolidayMinutes, reason, s.actor).Scan(&id)
		if err != nil {
			return c.Output{}, err
		}
		return receipt(id, recognitionEntity, recognitionEvent), nil
	}
}

func (d *daily) row(id string, self bool, now time.Time) (object, error) {
	result, err := engine.Check(d.input, now)
	if err != nil {
		return nil, err
	}
	v := d.person
	var punches []string
	for _, card := range d.input.Cards {
		punches = append(punches, card.At.In(d.input.Date.Location()).Format("15:04:05"))
	}
	row := object{"id": id, "employeeNo": v.EmployeeNo, "displayName": v.Name, "payType": v.PayType,
		"date": v.Date, "punches": strings.Join(punches, " · "), "issue": result.State, "holiday": displayedPeriod(d.input.Holiday)}
	if self {
		row["remind"] = result.Remind && !d.closed
		return row, nil
	}
	r := engine.Recognition{}
	if d.input.Recognition != nil {
		r = *d.input.Recognition
	}
	if d.stale {
		row["issue"] = "review"
	}
	row["ready"] = d.input.Ready && !d.input.UnderReview && !d.pendingApproval && !d.closed
	row["revision"] = d.revision
	row["employeeId"] = v.EmployeeID
	row["basis"] = d.basis
	row["attendance"] = displayedPeriod(r.Attendance)
	row["holidayWork"] = displayedPeriod(r.HolidayWork)
	row["minutes"] = r.Minutes
	row["holidayMinutes"] = r.HolidayMinutes
	row["reason"] = d.reason
	return row, nil
}
