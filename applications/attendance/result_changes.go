package attendance

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"horizon/applications/attendance/port"
	c "horizon/foundation/kernel/capability/contracts"
)

func (p Plugin) myCurrentResult(ctx context.Context, tx pgx.Tx, month, basis string) (access, acceptedMonth, error) {
	s, err := p.self(ctx)
	if err != nil {
		return s, acceptedMonth{}, err
	}
	if err = lockOrg(ctx, tx, s); err != nil {
		return s, acceptedMonth{}, err
	}
	v, err := p.period(ctx, tx, s, c.Input{"month": month})
	if err != nil {
		return s, acceptedMonth{}, err
	}
	if v.state == "closed" {
		return s, acceptedMonth{}, c.Problem("conflict")
	}
	reports, err := p.reports(ctx, tx, s, v, s.actor)
	if err != nil {
		return s, acceptedMonth{}, err
	}
	for _, r := range reports {
		if r.Account == s.actor && r.Basis == basis {
			return s, r, nil
		}
	}
	return s, acceptedMonth{}, c.Problem("conflict")
}

func (p Plugin) confirmResult(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, r, err := p.myCurrentResult(ctx, tx, str(in, "month"), str(in, "basis"))
	if err != nil {
		return c.Output{}, err
	}
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO attendance_confirmations(tenant_id,organization_id,employee_id,month,basis,result,created_by)
 VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, s.tenant, s.org, r.Employee, r.Month, r.Basis, r, s.actor).Scan(&id)
	if err != nil {
		return c.Output{}, err
	}
	return receipt(id, confirmationEntity, confirmedEvent), nil
}

func (p Plugin) createFeedback(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	date, reason := str(in, "date"), str(in, "reason")
	if reason == "" {
		return c.Output{}, c.Invalid("required", "reason", "")
	}
	s, r, err := p.myCurrentResult(ctx, tx, date[:7], str(in, "basis"))
	if err != nil {
		return c.Output{}, err
	}
	if _, exists := r.Dates[date]; !exists {
		return c.Output{}, c.Invalid("hrDate", "date", "")
	}
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO attendance_feedback(tenant_id,organization_id,employee_id,day,basis,revision,reason,reply,created_by)
 VALUES ($1,$2,$3,$4::text::date,$5,1,$6,'',$7) RETURNING id`, s.tenant, s.org, r.Employee, date, r.Basis, reason, s.actor).Scan(&id)
	if err != nil {
		return c.Output{}, err
	}
	return receipt(id, feedbackEntity, feedbackEvent), nil
}

func (p Plugin) replyFeedback(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.writeScope(ctx, tx, "feedback.reply")
	if err != nil {
		return c.Output{}, err
	}
	reply := str(in, "reply")
	if reply == "" {
		return c.Output{}, c.Invalid("required", "reply", "")
	}
	var id int64
	err = tx.QueryRow(ctx, `UPDATE attendance_feedback SET revision=revision+1,reply=$5,answered_by=$6,answered_at=now()
 WHERE tenant_id=$1 AND organization_id=$2 AND id::text=$3 AND revision=$4 RETURNING id`, s.tenant, s.org, str(in, "id"), integer(in, "revision"), reply, s.actor).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{}, c.Problem("conflict")
	}
	if err != nil {
		return c.Output{}, err
	}
	return receipt(id, feedbackEntity, repliedEvent), nil
}

func (p Plugin) resultFeedback(own bool) c.Executor {
	return func(ctx context.Context, in c.Input) (c.Output, error) {
		s, account, err := p.resultAccess(ctx, own, "feedback")
		if err != nil {
			return c.Output{}, err
		}
		q, err := p.query(ctx, s, in)
		if err != nil {
			return c.Output{}, err
		}
		rows, err := p.Core.Pool.Query(ctx, `SELECT f.id::text,f.day::text,e.employee_no,coalesce(e.assignment->>'name',''),f.reason,f.reply,f.revision
 FROM attendance_feedback f JOIN hr_employees e ON e.tenant_id=f.tenant_id AND e.organization_id=f.organization_id AND e.id=f.employee_id
 WHERE f.tenant_id=$1 AND f.organization_id=$2 AND ($3::bigint=0 OR (f.created_by=$3 AND e.account_id=$3))
 AND ($4::text='' OR f.day>=nullif($4::text,'')::date) AND ($5::text='' OR f.day<=nullif($5::text,'')::date)
 ORDER BY f.id DESC`, s.tenant, s.org, account, q.from, q.until)
		if err != nil {
			return c.Output{}, err
		}
		defer rows.Close()
		items := []object{}
		for rows.Next() {
			var id, date, number, name, reason, reply string
			var rev int64
			if err = rows.Scan(&id, &date, &number, &name, &reason, &reply, &rev); err != nil {
				return c.Output{}, err
			}
			if q.matches(port.Posting{EmployeeNo: number, Name: name}) {
				items = append(items, object{"id": id, "date": date, "employeeNo": number, "displayName": name, "reason": reason, "reply": reply, "revision": rev})
			}
		}
		if err = rows.Err(); err != nil {
			return c.Output{}, err
		}
		return q.output(items), nil
	}
}

func (p Plugin) shortenLeave(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.writeScope(ctx, tx, "leave.shorten")
	if err != nil {
		return c.Output{}, err
	}
	zone, err := p.zone(ctx, tx, s.tenant)
	if err != nil {
		return c.Output{}, err
	}
	employee, date := integer(in, "employeeId"), str(in, "date")
	end, err := time.ParseInLocation("2006-01-02 15:04", date+" "+str(in, "endTime"), zone)
	if err != nil || end.After(time.Now()) {
		return c.Output{}, c.Invalid("attendanceReturn", "endTime", "")
	}
	days, _, err := p.workResults(ctx, tx, s, query{from: date, until: date, zone: zone}, 0, employee)
	if err != nil {
		return c.Output{}, err
	}
	var key string
	for _, d := range days {
		if d.person.Date != date || d.person.EmployeeID != employee || d.leaveBasis() != str(in, "basis") {
			continue
		}
		for _, l := range d.leaves {
			if !end.Before(l.Start) && end.Before(l.End) {
				if key != "" {
					return c.Output{}, c.Invalid("attendanceReturn", "endTime", "")
				}
				key = l.Key
			}
		}
		if key == "" {
			return c.Output{}, c.Invalid("attendanceReturn", "endTime", "")
		}
	}
	if key == "" {
		return c.Output{}, c.Problem("conflict")
	}
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO attendance_leave_returns(tenant_id,organization_id,employee_id,day,source_key,end_time,created_by)
 VALUES($1,$2,$3,$4::text::date,$5,$6,$7) RETURNING id`, s.tenant, s.org, employee, date, key, end, s.actor).Scan(&id)
	if err != nil {
		return c.Output{}, err
	}
	return receipt(id, shorteningEntity, shortenedEvent), nil
}
