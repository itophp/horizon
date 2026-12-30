package port

import (
	"context"

	"github.com/jackc/pgx/v5"
	approval "horizon/applications/approval/port"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

// SettlementBasis supplies only a version stamp. The final payroll reviewer
// attests payable units; raw punches are never converted directly to wages.
func SettlementBasis(ctx context.Context, db dbgen.DBTX, tenant string, org, employee, account int64, start, cutoff string) (string, error) {
	var present bool
	// HR may be deployed without the attendance application. A partial schema
	// or unreadable source is an error, not proof that there were zero hours.
	err := db.QueryRow(ctx, `SELECT to_regclass(format('%I.attendance_punches',current_schema())) IS NOT NULL`).Scan(&present)
	if err != nil {
		return "", err
	}
	sources := c.Input{"attendance": present, "employee": employee, "start": start, "cutoff": cutoff}
	if present {
		if tx, ok := db.(pgx.Tx); ok {
			// Attendance writes acquire this lock before employee locks. HR
			// already holds its employee lock, so never wait in reverse order.
			var acquired bool
			if err = tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended('attendance:'||$1::text,$2::bigint))`, tenant, org).Scan(&acquired); err != nil {
				return "", err
			}
			if !acquired {
				return "", c.Problem("conflict")
			}
		}
		// These sources are append-only. Include adjacent punches for night
		// shifts and the latest accepted employee report for each month.
		var evidence string
		err = db.QueryRow(ctx, `SELECT jsonb_build_array(
            (SELECT array_agg(id ORDER BY id) FROM attendance_punches
             WHERE tenant_id=$1 AND organization_id=$2 AND employee_id=$3
             AND punched_at>=($4::text::date-1)::timestamp AT TIME ZONE 'UTC'
             AND punched_at<($5::text::date+2)::timestamp AT TIME ZONE 'UTC'),
            (SELECT array_agg(id ORDER BY id) FROM attendance_recognitions WHERE tenant_id=$1 AND organization_id=$2 AND employee_id=$3 AND day BETWEEN $4::text::date AND $5::text::date),
            (SELECT array_agg(id ORDER BY id) FROM attendance_leave_returns WHERE tenant_id=$1 AND organization_id=$2 AND employee_id=$3 AND day BETWEEN $4::text::date AND $5::text::date),
            (SELECT array_agg(basis ORDER BY month) FROM (SELECT DISTINCT ON(month) basis,month FROM attendance_confirmations WHERE tenant_id=$1 AND organization_id=$2 AND employee_id=$3
              AND month BETWEEN left($4,7) AND left($5,7) ORDER BY month,id DESC) current_confirmations)
        )::text`, tenant, org, employee, start, cutoff).Scan(&evidence)
		if err != nil {
			return "", err
		}
		sources["entries"] = evidence
	}
	if account > 0 {
		facts, err := approval.AttendanceFacts(ctx, db, tenant, org, []int64{account}, start, cutoff)
		if err != nil {
			return "", err
		}
		for _, f := range facts {
			if f.Status == "approved" {
				sources[f.Instance+"/"+f.Field] = f
			}
		}
	}
	return c.Digest(sources), nil
}
