package hr

import (
	"context"

	c "horizon/foundation/kernel/capability/contracts"
)

// The same statement determines membership for the list and the export.
// Resolve paths once per organization, including historical departments.
const temporaryTree = `WITH RECURSIVE departments AS (
 SELECT id,organization_id,name::text AS path FROM identity_departments
 WHERE tenant_id=$1 AND ($4::bigint=0 OR organization_id=$4) AND parent_id IS NULL
 UNION ALL
 SELECT d.id,d.organization_id,p.path || '/' || d.name FROM identity_departments d
 JOIN departments p ON p.id=d.parent_id AND p.organization_id=d.organization_id WHERE d.tenant_id=$1
) `
const temporaryFrom = ` FROM hr_temporary_workers e
 LEFT JOIN departments d ON d.organization_id=e.organization_id AND d.id=e.department_id
 LEFT JOIN hr_catalog_entries j ON j.tenant_id=e.tenant_id AND j.organization_id=e.organization_id AND j.id=e.job_id
 WHERE ` + staffScope
const temporaryStatus = `CASE WHEN e.start_date>$6::text::date THEN 'upcoming'
          WHEN e.end_date<$6::text::date THEN 'departed' ELSE 'active' END`
const temporarySelection = temporaryFrom + `
 AND ($7::text='all' OR ` + temporaryStatus + `=$7)
 AND NOT EXISTS (
 SELECT 1 FROM jsonb_to_recordset($5::jsonb) f(key text,condition text,value text)
 WHERE NOT COALESCE(CASE f.key
 WHEN 'keyword' THEN position(lower(f.value) in lower(concat_ws(' ',e.employee_no,e.profile->>'name')))>0
 WHEN 'company' THEN position(lower(f.value) in lower(e.profile->>'company'))>0
 WHEN 'department' THEN position(lower(f.value) in lower(d.path))>0
 WHEN 'startDate' THEN CASE f.condition WHEN 'gte' THEN e.start_date>=f.value::date WHEN 'lte' THEN e.start_date<=f.value::date ELSE e.start_date=f.value::date END
 WHEN 'endDate' THEN CASE f.condition WHEN 'gte' THEN e.end_date>=f.value::date WHEN 'lte' THEN e.end_date<=f.value::date ELSE e.end_date=f.value::date END
 END,false)) `

func (p Plugin) temporaryArgs(ctx context.Context, in c.Input, export bool) ([]any, error) {
	args, err := p.rosterArgs(ctx, temporaryList, in)
	if err != nil {
		return nil, err
	}
	if export {
		for _, permission := range []string{temporaryGet, temporaryExport} {
			scope, err := p.authorize(ctx, permission)
			if err != nil {
				return nil, err
			}
			args[1] = args[1].(bool) && scope.all
			if scope.org != 0 {
				if args[3].(int64) != 0 && args[3] != scope.org {
					return nil, c.Problem("forbidden")
				}
				args[3] = scope.org
			}
		}
	}
	day, err := p.today(ctx, args[0].(string))
	if err != nil {
		return nil, err
	}
	return append(args, day, str(in, "view")), nil
}

func (p Plugin) listTemporary(ctx context.Context, in c.Input) (c.Output, error) {
	args, err := p.temporaryArgs(ctx, in, false)
	if err != nil {
		return c.Output{}, err
	}
	page, size := integer(in, "page"), integer(in, "pageSize")
	if page == 0 {
		page = 1
	}
	if size == 0 {
		size = rosterPageSize
	}
	const query = temporaryTree + `, visible AS MATERIALIZED (
 SELECT e.id AS sort_id,e.id::text AS id,e.revision,e.employee_no AS "employeeNo",e.start_date::text AS "startDate",
 coalesce(e.end_date::text,'') AS "endDate",` + temporaryStatus + ` AS status,coalesce(d.path,'') AS department,coalesce(j.name,'') AS job,
 e.profile->>'name' AS name,e.profile->>'gender' AS gender,e.profile->>'channel' AS channel,
 e.profile->>'ethnicity' AS ethnicity,e.profile->>'education' AS education,e.profile->>'company' AS company,
 coalesce(e.profile->>'dormitory','unknown') AS dormitory,
 CASE WHEN length(e.profile->>'idNumber')>4 THEN '****'||right(e.profile->>'idNumber',4) WHEN length(e.profile->>'idNumber')>0 THEN '****' END AS "idNumber",
 CASE WHEN length(e.profile->>'phone')>4 THEN '****'||right(e.profile->>'phone',4) WHEN length(e.profile->>'phone')>0 THEN '****' END AS phone
 ` + temporarySelection + `)
 SELECT (SELECT count(*) FROM visible),coalesce(jsonb_agg(jsonb_strip_nulls(to_jsonb(x)-'sort_id') ORDER BY sort_id DESC),'[]')
 FROM (SELECT * FROM visible ORDER BY sort_id DESC LIMIT $8 OFFSET $9) x`
	var total int64
	var items []object
	err = p.Core.Pool.QueryRow(ctx, query, append(args, size, (page-1)*size)...).Scan(&total, &items)
	if err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"page": page, "pageSize": size, "total": total, "items": items}}, nil
}

func (p Plugin) getTemporary(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.authorize(ctx, temporaryGet)
	if err != nil {
		return c.Output{}, err
	}
	var row object
	err = p.Core.Pool.QueryRow(ctx, temporaryTree+`SELECT jsonb_strip_nulls(e.profile || jsonb_build_object(
 'id',e.id::text,'employeeNo',e.employee_no,'revision',e.revision,'startDate',e.start_date::text,
 'endDate',coalesce(e.end_date::text,''),'departmentId',e.department_id,'jobId',e.job_id,'department',d.path,'job',j.name))
 `+temporaryFrom+` AND e.id::text=$5`, s.tenant, s.all, s.actor, s.org, str(in, "id")).Scan(&row)
	if err != nil {
		return c.Output{}, readError(err)
	}
	return c.Output{Data: row}, nil
}
