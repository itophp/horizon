package hr

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
)

func (p Plugin) payerPeople(ctx context.Context, s access, out object, id string) error {
	if _, err := p.orgAccess(ctx, payerAssignName); err != nil {
		if c.Code(err) == "forbidden" {
			return nil
		}
		return err
	}
	var rows []object
	if id == "" {
		today, err := p.today(ctx, s.tenant)
		if err != nil {
			return err
		}
		err = p.Core.Pool.QueryRow(ctx, `SELECT coalesce(jsonb_agg(jsonb_build_object(
 'id',e.id::text,'name',e.assignment->>'name','employeeNo',e.employee_no,'day',coalesce(e.actual_date::text,'')) ORDER BY e.employee_no),'[]')
 FROM hr_employees e WHERE e.tenant_id=$1 AND e.organization_id=$2
 AND NOT EXISTS(SELECT 1 FROM hr_payer_assignments a WHERE a.tenant_id=e.tenant_id AND a.employee_id=e.id AND a.effective_date<=$3::text::date)`, s.tenant, s.org, today).Scan(&rows)
		if err != nil {
			return err
		}
		out["unassigned"] = rows
		return nil
	}
	err := p.Core.Pool.QueryRow(ctx, `WITH links AS (
 SELECT *,lead(effective_date) OVER(PARTITION BY employee_id ORDER BY effective_date) AS until
 FROM hr_payer_assignments WHERE tenant_id=$1 AND organization_id=$2)
 SELECT coalesce(jsonb_agg(jsonb_build_object('id',a.id::text,'name',e.assignment->>'name','employeeNo',e.employee_no,
 'day',a.effective_date,'until',coalesce(a.until::text,'')) ORDER BY a.effective_date DESC,e.employee_no),'[]')
 FROM links a JOIN hr_employees e ON e.tenant_id=a.tenant_id AND e.id=a.employee_id WHERE a.payer_id::text=$3`, s.tenant, s.org, id).Scan(&rows)
	if err != nil {
		return err
	}
	out["assignments"] = rows
	return nil
}

func (p Plugin) assignPayer(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.orgAccessWith(ctx, tx, payerAssignName)
	if err != nil {
		return c.Output{}, err
	}
	var req struct {
		PayerID     int64
		Day         string
		EmployeeNos []string
	}
	if err = c.Bind(in, &req); err != nil {
		return c.Output{}, err
	}
	if err = parseDay(req.Day, "day"); err != nil {
		return c.Output{}, err
	}
	for i, n := range req.EmployeeNos {
		req.EmployeeNos[i] = strings.ToLower(strings.TrimSpace(n))
	}
	sort.Strings(req.EmployeeNos)
	var out c.Output
	for _, no := range req.EmployeeNos {
		var employeeID, id int64
		err = tx.QueryRow(ctx, `SELECT e.id FROM hr_employees e WHERE e.tenant_id=$1 AND e.organization_id=$2 AND lower(e.employee_no)=$3
 AND e.actual_date<=$4::text::date AND NOT EXISTS(SELECT 1 FROM hr_changes x WHERE x.tenant_id=e.tenant_id
 AND x.employee_id=e.id AND x.stage='applied' AND x.kind='departure' AND x.effective_date<=$4::text::date) FOR UPDATE`, s.tenant, s.org, no, req.Day).Scan(&employeeID)
		if errors.Is(err, pgx.ErrNoRows) {
			return c.Output{}, c.Invalid("hrPayerEmployee", "employeeNos", "")
		}
		if err != nil {
			return c.Output{}, err
		}
		err = tx.QueryRow(ctx, `INSERT INTO hr_payer_assignments(tenant_id,organization_id,payer_id,employee_id,effective_date,created_by)
 SELECT tenant_id,organization_id,id,$4,$5::text::date,$6 FROM hr_payers
 WHERE tenant_id=$1 AND organization_id=$2 AND id=$3 ON CONFLICT DO NOTHING RETURNING id`, s.tenant, s.org, req.PayerID, employeeID, req.Day, s.actor).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return c.Output{}, c.Invalid("hrPayerDuplicate", "employeeNos", "")
		}
		if err != nil {
			return c.Output{}, err
		}
		change := payChange(id, 1, payerAssignmentEntity, "hr.payer.assigned")
		out.Data = change.Data
		out.Events = append(out.Events, change.Events...)
	}
	return out, nil
}
