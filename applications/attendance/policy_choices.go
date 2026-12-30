package attendance

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

func policyDirectory(kind string) string {
	switch kind {
	case "people":
		return `SELECT id,concat_ws(' · ',assignment->>'name',employee_no) AS name FROM hr_employees WHERE tenant_id=$1 AND organization_id=$2`
	case "jobs":
		return `SELECT id,name||' · '||code AS name FROM hr_catalog_entries WHERE tenant_id=$1 AND organization_id=$2 AND kind='job' AND active`
	case "departments":
		return `SELECT id,name||' · '||code AS name FROM identity_departments WHERE tenant_id=$1 AND organization_id=$2 AND status='active'`
	}
	panic("unknown policy directory")
}

func resolvePolicyNames(ctx context.Context, db dbgen.DBTX, s access, r *schedulePolicy) error {
	var names []string
	for _, v := range []struct {
		kind string
		id   int64
		name *string
	}{{"people", r.EmployeeID, &r.EmployeeName}, {"departments", r.DepartmentID, &r.DepartmentName}, {"jobs", r.JobID, &r.JobName}} {
		if v.id == 0 {
			continue
		}
		err := db.QueryRow(ctx, policyDirectory(v.kind)+" AND id=$3", s.tenant, s.org, v.id).Scan(new(int64), v.name)
		if errors.Is(err, pgx.ErrNoRows) {
			return c.Problem("not_found")
		}
		if err != nil {
			return err
		}
		names = append(names, *v.name)
	}
	if len(names) == 0 {
		return db.QueryRow(ctx, "SELECT name FROM identity_organizations WHERE tenant_id=$1 AND id=$2", s.tenant, s.org).Scan(&r.ScopeName)
	}
	r.ScopeName = strings.Join(names, " / ")
	return nil
}
func (p Plugin) scopeOptions(kind string) c.Executor {
	return func(ctx context.Context, in c.Input) (c.Output, error) {
		s, err := p.authorize(ctx, "attendance.policy."+kind)
		if err != nil {
			return c.Output{}, err
		}
		page, size := max(int64(1), integer(in, "page")), integer(in, "pageSize")
		if size == 0 {
			size = 20
		}
		var total int64
		items := []object{}
		err = p.Core.Pool.QueryRow(ctx, `WITH choices AS (SELECT * FROM (`+policyDirectory(kind)+`) v WHERE strpos(lower(name),lower($3::text))>0)
  SELECT (SELECT count(*) FROM choices),coalesce(jsonb_agg(to_jsonb(t) ORDER BY t.name,t.id),'[]'::jsonb) FROM (SELECT * FROM choices ORDER BY name,id LIMIT $4 OFFSET $5) t`, s.tenant, s.org, str(in, "keyword"), size, (page-1)*size).Scan(&total, &items)
		if err != nil {
			return c.Output{}, err
		}
		return c.Output{Data: object{"items": items, "total": total, "page": page, "pageSize": size}}, nil
	}
}
