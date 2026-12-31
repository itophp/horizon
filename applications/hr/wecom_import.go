package hr

import (
	"context"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

// PlanDirectoryEmployees compares only members in the reviewed snapshot.
// A link to an employee (including a departed one) always takes precedence
// over the employee number. A number alone never identifies an account.
func (p Plugin) PlanDirectoryEmployees(ctx context.Context, db dbgen.DBTX, users []string, linked []int64) ([]string, error) {
	actor, err := identity.Current(ctx)
	if err != nil {
		return nil, err
	}
	q := dbgen.New(db)
	apps, err := q.RuntimeScopeStamp(ctx, actor.TenantID)
	if err != nil {
		return nil, err
	}
	enabled := false
	for _, app := range apps {
		if app.PluginID == "builtin:hr" && app.ApplicationID == "hr" && app.Status == "enabled" && app.Enabled {
			if app.PublishedVersion == "" || app.DefinitionCompatibility != "compatible" {
				return nil, c.Problem("unavailable")
			}
			enabled = true
			break
		}
	}
	// Identity can operate in tenants without the personnel application.
	if !enabled {
		return nil, nil
	}
	scope, err := authorizeHR(ctx, p.Core.Identity.WithReadQueries(q), rosterName)
	if err != nil {
		return nil, err
	}
	// Serialize a reviewed import with departure confirmation. Preview is
	// read-only, and commit recalculates the digest after locking these rows.
	if tx, ok := db.(pgx.Tx); ok {
		if _, err := tx.Exec(ctx, `SELECT id FROM hr_employees
 WHERE tenant_id=$1 AND account_id=ANY($2::bigint[]) ORDER BY id FOR UPDATE`, scope.tenant, linked); err != nil {
			return nil, err
		}
	}
	rows, err := db.Query(ctx, `SELECT CASE
 WHEN existing.status='departed' THEN 'departed'
 WHEN existing.id IS NOT NULL THEN 'unchanged'
 WHEN occupied.id IS NOT NULL THEN 'conflict'
 ELSE 'create' END
 FROM unnest($2::text[], $3::bigint[]) WITH ORDINALITY AS u(userid, account_id, pos)
 LEFT JOIN hr_employees existing ON existing.tenant_id=$1 AND existing.account_id=u.account_id
 LEFT JOIN hr_person_numbers occupied ON occupied.tenant_id=$1 AND lower(occupied.employee_no)=lower(u.userid)
 ORDER BY pos`, scope.tenant, users, linked)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// CreateDirectoryEmployees runs after identity has resolved the reviewed links
// and primary departments, under the same tenant write lock and transaction.
func (p Plugin) CreateDirectoryEmployees(ctx context.Context, tx pgx.Tx, corp string, users []string) ([]int64, error) {
	scope, err := authorizeHR(ctx, p.Core.Identity.WithReadQueries(dbgen.New(tx)), rosterImportName)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `INSERT INTO hr_employees
 (tenant_id, employee_no, account_id, confirmed_by, owner_id, organization_id, status, assignment, provision)
 SELECT w.tenant_id, w.wecom_userid, w.account_id, $4, $4, o.id, 'regular',
        jsonb_strip_nulls(jsonb_build_object('name', p.display_name, 'departmentId', w.main_department_id)),
        '{"state":"complete"}'::jsonb
 FROM identity_wecom_accounts w
 JOIN identity_account_profiles p ON p.tenant_id=w.tenant_id AND p.account_id=w.account_id
 JOIN identity_organizations o ON o.tenant_id=w.tenant_id AND o.status='active'
 WHERE w.tenant_id=$1 AND w.corp_key=$2 AND w.wecom_userid=ANY($3::text[])
   AND ($5::bigint=0 OR o.id=$5)
   AND (w.main_department_id IS NULL OR EXISTS (
     SELECT 1 FROM identity_departments d WHERE d.tenant_id=w.tenant_id AND d.organization_id=o.id
       AND d.id=w.main_department_id AND d.status='active'))
 ORDER BY w.account_id
 ON CONFLICT DO NOTHING RETURNING id`, scope.tenant, corp, users, scope.actor, scope.org)
	if numberOccupied(err) {
		return nil, c.Invalid("wecomImportStale", "digest", "")
	}
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if numberOccupied(err) {
		return nil, c.Invalid("wecomImportStale", "digest", "")
	}
	if err != nil {
		return nil, err
	}
	if len(ids) != len(users) {
		return nil, c.Invalid("wecomImportStale", "digest", "")
	}
	return ids, nil
}
