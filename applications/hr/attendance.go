package hr

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	"horizon/applications/attendance/port"
	"horizon/internal/repository/dbgen"
)

// AttendancePeople exposes a tenant/organization-scoped read model, without
// pay amounts, the personnel dossier or any authority to change HR records.
type AttendancePeople struct{}

func (AttendancePeople) LinkedEmployee(ctx context.Context, db dbgen.DBTX, tenant string, org, account int64) (int64, error) {
	var id int64
	err := db.QueryRow(ctx, `SELECT coalesce((SELECT id FROM hr_employees WHERE tenant_id=$1 AND organization_id=$2 AND account_id=$3),0)`, tenant, org, account).Scan(&id)
	return id, err
}

func (AttendancePeople) List(ctx context.Context, db dbgen.DBTX, tenant string, org int64, from, until string) ([]port.Person, error) {
	rows, err := db.Query(ctx, `SELECT e.id,coalesce(e.account_id,0),e.employee_no,e.actual_date::text,
 coalesce((departure.day-1)::text,''),coalesce((e.assignment->>'departmentId')::bigint,0),coalesce(e.assignment->>'name','')
 FROM hr_employees e LEFT JOIN LATERAL (
 SELECT min(x.effective_date) AS day FROM hr_changes x WHERE x.tenant_id=e.tenant_id AND
 x.employee_id=e.id AND x.kind='departure' AND x.stage='applied') departure ON true
 WHERE e.tenant_id=$1 AND e.organization_id=$2 AND e.actual_date<=$4::text::date
 AND (departure.day IS NULL OR departure.day>$3::text::date) ORDER BY e.id`, tenant, org, from, until)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []port.Person
	for rows.Next() {
		var v port.Person
		if err = rows.Scan(&v.ID, &v.AccountID, &v.EmployeeNo, &v.Start, &v.End, &v.DepartmentID, &v.Name); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Reuse the exact effective-posting lookup used by HR. The lateral range is
// made of calendar days, so a job change never rewrites earlier dates.
func (AttendancePeople) Days(ctx context.Context, db dbgen.DBTX, tenant string, org int64, from, until string, accountID, employeeID int64) ([]port.Posting, error) {
	// HR locks the employee before changing a pay basis or applying a move.
	// Acquire shared locks before taking the effective-date snapshot for a
	// determination or close. Plain list calls use the pool and take no locks.
	if tx, ok := db.(pgx.Tx); ok {
		_, err := tx.Exec(ctx, `SELECT id FROM hr_employees WHERE tenant_id=$1 AND organization_id=$2
 AND actual_date<=$3::text::date AND ($4::bigint=0 OR account_id=$4) AND ($5::bigint=0 OR id=$5)
 ORDER BY id FOR SHARE`, tenant, org, until, accountID, employeeID)
		if err != nil {
			return nil, err
		}
	}
	projection := strings.ReplaceAll(payPostings, "$3::text::date", "calendar.day")
	rows, err := db.Query(ctx, `SELECT calendar.day::text,q.id,coalesce(e.account_id,0),e.employee_no,
 coalesce(q.assignment->>'name',''),coalesce(d.id,0),coalesce(d.name,''),coalesce(q.job_id,0),
 coalesce(q.assignment->>'job',''),q.posting,coalesce(q.version_id,0),coalesce(q.pay_type,'pending'),coalesce(q.source,'')
 FROM (SELECT $3::text::date+i AS day FROM generate_series(0,$4::text::date-$3::text::date) AS g(i)) calendar
 CROSS JOIN LATERAL (`+projection+` SELECT id,assignment,job_id,posting,version_id,pay_type,source FROM payroll) q
 JOIN hr_employees e ON e.tenant_id=$1 AND e.organization_id=$2 AND e.id=q.id
 LEFT JOIN identity_departments d ON d.tenant_id=e.tenant_id AND d.organization_id=e.organization_id
 AND d.id=(q.assignment->>'departmentId')::bigint
 WHERE ($5::bigint=0 OR e.account_id=$5) AND ($6::bigint=0 OR e.id=$6) ORDER BY calendar.day DESC,e.id`, tenant, org, from, until, accountID, employeeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []port.Posting
	for rows.Next() {
		var v port.Posting
		if err = rows.Scan(&v.Date, &v.EmployeeID, &v.AccountID, &v.EmployeeNo, &v.Name, &v.DepartmentID, &v.Department, &v.JobID, &v.Job, &v.Revision, &v.PayVersion, &v.PayType, &v.Source); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
