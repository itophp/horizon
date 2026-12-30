package attendance

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
)

func (p Plugin) writeScope(ctx context.Context, tx pgx.Tx, name string) (access, error) {
	s, err := p.authorize(ctx, "attendance."+name)
	if err != nil {
		return s, err
	}
	return s, lockOrg(ctx, tx, s)
}

func openDate(ctx context.Context, tx pgx.Tx, s access, date string) error {
	if strings.HasPrefix(date, "0000-") {
		return c.Invalid("hrDate", "date", "")
	}
	var closed bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM attendance_periods WHERE tenant_id=$1 AND organization_id=$2 AND month=$3 AND state='closed')`, s.tenant, s.org, date[:7]).Scan(&closed)
	if err != nil {
		return err
	}
	if closed {
		return c.Problem("conflict")
	}
	return nil
}

func (p Plugin) saveRule(kind string) c.TxExecutor {
	return func(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
		s, err := p.writeScope(ctx, tx, "rule."+kind+"Save")
		if err != nil {
			return c.Output{}, err
		}
		date, split, description := str(in, "effectiveDate"), str(in, "splitTime"), str(in, "description")
		if err = openDate(ctx, tx, s, date); err != nil {
			return c.Output{}, err
		}
		if description == "" {
			return c.Output{}, c.Invalid("required", "description", "")
		}
		if kind == "monthly" {
			if _, err = time.Parse("15:04", split); err != nil || split == "00:00" {
				return c.Output{}, c.Invalid("attendanceSplit", "splitTime", "")
			}
		}
		var id int64
		err = tx.QueryRow(ctx, `INSERT INTO attendance_rules(tenant_id,organization_id,pay_type,effective_date,split_time,description,created_by)
 VALUES ($1,$2,$3,$4::text::date,$5,$6,$7) RETURNING id`, s.tenant, s.org, kind, date, split, description, s.actor).Scan(&id)
		if err != nil {
			return c.Output{}, err
		}
		return receipt(id, ruleEntity, ruleEvent), nil
	}
}

func (p Plugin) listRules(kind string) c.Executor {
	return func(ctx context.Context, _ c.Input) (c.Output, error) {
		s, err := p.authorize(ctx, "attendance.rule."+kind+"List")
		if err != nil {
			return c.Output{}, err
		}
		rows, err := p.Core.Pool.Query(ctx, `SELECT id,effective_date::text,split_time,description FROM attendance_rules
 WHERE tenant_id=$1 AND organization_id=$2 AND pay_type=$3 ORDER BY effective_date DESC,id DESC`, s.tenant, s.org, kind)
		if err != nil {
			return c.Output{}, err
		}
		defer rows.Close()
		items := []object{}
		for rows.Next() {
			var id int64
			var date, split, description string
			if err = rows.Scan(&id, &date, &split, &description); err != nil {
				return c.Output{}, err
			}
			row := object{"id": strconv.FormatInt(id, 10), "effectiveDate": date, "description": description, "revision": id}
			if kind == "monthly" {
				row["splitTime"] = split
			}
			items = append(items, row)
		}
		return c.Output{Data: object{"items": items}}, rows.Err()
	}
}

func (p Plugin) saveHoliday(action string) c.TxExecutor {
	return func(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
		s, err := p.writeScope(ctx, tx, action)
		if err != nil {
			return c.Output{}, err
		}
		date, label, period := str(in, "date"), str(in, "label"), str(in, "period")
		if err = openDate(ctx, tx, s, date); err != nil {
			return c.Output{}, err
		}
		if label == "" {
			return c.Output{}, c.Invalid("required", "label", "")
		}
		var latest, id int64
		err = tx.QueryRow(ctx, `SELECT coalesce(max(revision),0) FROM attendance_holidays
 WHERE tenant_id=$1 AND organization_id=$2 AND day=$3::text::date`, s.tenant, s.org, date).Scan(&latest)
		if err != nil {
			return c.Output{}, err
		}
		if latest != integer(in, "revision") || latest == 0 && period == "none" {
			return c.Output{}, c.Problem("conflict")
		}
		err = tx.QueryRow(ctx, `INSERT INTO attendance_holidays(tenant_id,organization_id,day,period,label,revision,created_by)
 VALUES ($1,$2,$3::text::date,$4,$5,$6,$7) RETURNING id`, s.tenant, s.org, date, period, label, latest+1, s.actor).Scan(&id)
		if err != nil {
			return c.Output{}, err
		}
		return receipt(id, holidayEntity, holidayEvent), nil
	}
}

func (p Plugin) cover(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.writeScope(ctx, tx, "coverage.confirm")
	if err != nil {
		return c.Output{}, err
	}
	date, reason := str(in, "date"), str(in, "reason")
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
	if date >= time.Now().In(zone).Format(time.DateOnly) {
		return c.Output{}, c.Invalid("attendanceNotReady", "date", "")
	}
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO attendance_coverage(tenant_id,organization_id,day,reason,created_by)
 VALUES ($1,$2,$3::text::date,$4,$5) ON CONFLICT DO NOTHING RETURNING id`, s.tenant, s.org, date, reason, s.actor).Scan(&id)
	if err == pgx.ErrNoRows {
		return c.Output{}, c.Problem("conflict")
	}
	if err != nil {
		return c.Output{}, err
	}
	return receipt(id, coverageEntity, coverageEvent), nil
}
