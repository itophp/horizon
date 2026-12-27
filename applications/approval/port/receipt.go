package port

import (
	"context"

	"github.com/jackc/pgx/v5"
	"horizon/internal/repository/dbgen"
)

// ReceiptBinding is supplied by a business module from its own authorized,
// persisted request. A preview, instance number or applicant alone cannot
// identify a business decision.
type ReceiptBinding struct {
	Key       string         `json:"key"`
	Applicant int64          `json:"applicant"`
	Expected  map[string]any `json:"expected"`
}

// Receipt exposes no form contents, files, route, connection or channel IDs.
type Receipt struct {
	InstanceID string
	Submission string
	Sync       string
	Business   string
	Sequence   int64
}

// BoundReceipts resolves the latest verified results in one statement.
// Expected is the immutable projection of the preview and approved form.
// The channel sync worker verifies the issuer and participants on readback.
func BoundReceipts(ctx context.Context, db dbgen.DBTX, tenant string, bindings []ReceiptBinding) (map[string]Receipt, error) {
	out := make(map[string]Receipt, len(bindings))
	if len(bindings) == 0 {
		return out, nil
	}
	query := `SELECT s.request_id,i.id,i.snapshot->>'submissionStatus',
	coalesce(i.snapshot->>'syncStatus','pending'),
	coalesce(i.snapshot->'detail'->>'businessStatus',''),
	coalesce((i.snapshot->'detail'->>'sequence')::bigint,0)
	FROM jsonb_to_recordset($2::jsonb) AS b(key text,applicant bigint,expected jsonb)
	JOIN approval_submissions s ON s.tenant_id=$1 AND s.request_id=b.key
	JOIN approval_instances i ON i.tenant_id=s.tenant_id AND i.id=s.instance_id AND i.applicant_id=b.applicant
	WHERE b.expected->>'previewId'<>'' AND b.expected->>'templateCode'<>''
	AND b.expected->>'draftId'<>'' AND b.expected ?& ARRAY['departmentId','expectedRevision','version','values']
	AND i.snapshot @> b.expected AND i.snapshot->'values'=b.expected->'values'
	AND i.snapshot->>'applicantId'=b.applicant::text
	AND s.receipt->>'instanceId'=i.id AND s.receipt->>'submissionStatus'=i.snapshot->>'submissionStatus'
	AND (i.snapshot->>'submissionStatus'<>'accepted' OR
	     (i.external_no<>'' AND s.receipt->>'externalNo'=i.external_no AND i.connection_key<>''
	      AND i.snapshot->>'externalTemplateId'<>'' AND i.snapshot ? 'configRevision'))`
	if _, inTx := db.(pgx.Tx); inTx {
		// Keep the verified status stable until the business write commits.
		// Lock in a common order when several receipts contribute to one write.
		query += " ORDER BY i.id FOR SHARE OF i"
	}
	rows, err := db.Query(ctx, query, tenant, bindings)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var r Receipt
		if err := rows.Scan(&key, &r.InstanceID, &r.Submission, &r.Sync, &r.Business, &r.Sequence); err != nil {
			return nil, err
		}
		out[key] = r
	}
	return out, rows.Err()
}

// SubmissionClaimed checks the durable claim even when its receipt is
// unavailable. Only an unclaimed attempt may release a reservation.
func SubmissionClaimed(ctx context.Context, db dbgen.DBTX, tenant, key string) (bool, error) {
	var claimed bool
	err := db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM approval_submissions WHERE tenant_id=$1 AND request_id=$2)`, tenant, key).Scan(&claimed)
	return claimed, err
}
