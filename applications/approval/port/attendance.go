package port

import (
	"context"

	"github.com/jackc/pgx/v5"
	"horizon/internal/repository/dbgen"
)

// AttendanceFact projects the published control type and the verified channel
// decision. It deliberately carries no contact, attachment, opinion or reason.
// The immutable template version, not the design currently open for editing,
// determines which submitted values can affect attendance.
type AttendanceFact struct {
	AccountID                                                              int64
	Instance, Field, Kind, Begin, End, Unit, Direction, LeaveLabel, Status string
	Days                                                                   []AttendanceDay
}

type AttendanceDay struct {
	Date    string
	Seconds int64
}

func AttendanceFacts(ctx context.Context, db dbgen.DBTX, tenant string, org int64, accounts []int64, from, through string) ([]AttendanceFact, error) {
	if len(accounts) == 0 {
		return nil, nil
	}
	query := `SELECT i.applicant_id,i.id,f->>'key',f->>'type',
 coalesce(v.data->>'begin',v.data->>'time',''),coalesce(v.data->>'end',''),
 coalesce(nullif(v.data->>'unit',''),f->>'unit',''),coalesce(v.data->>'direction',''),
 coalesce((SELECT opt->>'Label' FROM jsonb_array_elements(i.snapshot->'vacations') opt
   WHERE opt->>'Key'=v.data->>'leaveKey' LIMIT 1),''),
 i.snapshot->'detail'->>'businessStatus',coalesce(v.data->'days','[]'::jsonb)
 FROM approval_instances i
 JOIN approval_submissions s ON s.tenant_id=i.tenant_id AND s.instance_id=i.id
 JOIN approval_template_versions t ON t.tenant_id=i.tenant_id AND t.id=i.version_id
 JOIN identity_departments d ON d.tenant_id=i.tenant_id AND d.id::text=i.snapshot->>'departmentId'
 CROSS JOIN LATERAL jsonb_array_elements(t.design->'fields') f
 CROSS JOIN LATERAL (SELECT i.snapshot->'values'->(f->>'key') AS data) v
 WHERE i.tenant_id=$1 AND d.organization_id=$2 AND i.applicant_id=ANY($3::bigint[])
 AND f->>'type' IN ('vacation','out','punch','overtime') AND jsonb_typeof(v.data)='object'
 AND left(coalesce(v.data->>'begin',v.data->>'time',''),10)<=$4
 AND (f->>'type'='out' OR left(coalesce(v.data->>'end',v.data->>'time',''),10)>=$5)
 AND i.snapshot->>'applicantId'=i.applicant_id::text
 AND i.snapshot->>'submissionStatus'='accepted' AND i.snapshot->>'syncStatus'='synced'
 AND i.snapshot->'detail'->>'businessStatus' IN ('approved','pending')
 AND (i.snapshot->'detail'->>'sequence')::bigint>0
 AND i.connection_key<>'' AND i.external_no<>'' AND i.snapshot->>'externalTemplateId'<>''
 AND i.snapshot ? 'configRevision' AND s.receipt->>'instanceId'=i.id
 AND s.receipt->>'externalNo'=i.external_no AND s.receipt->>'submissionStatus'='accepted'
 ORDER BY i.id,f->>'key'`
	if _, ok := db.(pgx.Tx); ok {
		query += " FOR SHARE OF i"
	}
	rows, err := db.Query(ctx, query, tenant, org, accounts, through, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []AttendanceFact
	for rows.Next() {
		var r AttendanceFact
		if err := rows.Scan(&r.AccountID, &r.Instance, &r.Field, &r.Kind, &r.Begin, &r.End, &r.Unit, &r.Direction, &r.LeaveLabel, &r.Status, &r.Days); err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	return result, rows.Err()
}
