package attendance

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
)

func batchOutput(data object, event string) c.Output {
	id := integer(data, "id")
	return c.Output{Data: data, Events: []c.Event{{Type: event, AggregateType: batchEntity, AggregateID: strconv.FormatInt(id, 10), Payload: object{"id": id}}}}
}

func (b intakeBatch) result(status string) object {
	return object{"id": b.id, "status": status, "total": len(b.lines), "matched": b.matched, "duplicates": b.duplicates, "conflicts": b.conflicts, "errors": b.errors}
}

func (b *intakeBatch) create(ctx context.Context, tx pgx.Tx, s access, status string) error {
	return tx.QueryRow(ctx, `INSERT INTO attendance_batches
 (tenant_id,organization_id,source,status,from_date,until_date,timezone,devices,connection_key,lines,matched,duplicates,conflicts,errors,created_by,committed_by,committed_at)
 VALUES($1,$2,$3,$4,$5::text::date,$6::text::date,$7,$8,$9,$10,$11,$12,$13,$14,$15,
 CASE WHEN $4='committed' THEN $15::bigint END,CASE WHEN $4='committed' THEN now() END)
 RETURNING id`, s.tenant, s.org, b.source, status, b.from, b.until, b.zone.String(), b.devices, b.connection, b.lines, b.matched, b.duplicates, b.conflicts, b.errors, s.actor).Scan(&b.id)
}

func (b intakeBatch) insertPunches(ctx context.Context, tx pgx.Tx, s access) error {
	tag, err := tx.Exec(ctx, `INSERT INTO attendance_punches
 (tenant_id,organization_id,employee_id,punched_at,direction,source,source_key,batch_id,line_no,device_id,person_no,source_no,source_type,source_detail)
 SELECT tenant_id,organization_id,(r->>'EmployeeID')::bigint,(r->>'PunchedAt')::timestamptz,r->>'Direction',source,r->>'SourceKey',
 id,(r->>'Line')::integer,r->>'DeviceID',r->>'PersonNo',r->>'SourceNo',r->>'SourceType',r->'Detail'
 FROM attendance_batches CROSS JOIN LATERAL jsonb_array_elements(lines) AS r
 WHERE tenant_id=$1 AND organization_id=$2 AND id=$3 AND status='committed' AND r->>'Status'='new'`, s.tenant, s.org, b.id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != int64(b.matched) {
		return c.Problem("conflict")
	}
	return nil
}

func (p Plugin) previewDevice(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.authorize(ctx, devicePreviewName)
	if err != nil {
		return c.Output{}, err
	}
	b, err := p.intakeWindow(ctx, tx, s, in, "device")
	if err != nil {
		return c.Output{}, err
	}
	if err = b.parseCSV(str(in, "devices"), str(in, "csv")); err != nil {
		return c.Output{}, err
	}
	if err = lockOrg(ctx, tx, s); err != nil {
		return c.Output{}, err
	}
	people, err := p.People.List(ctx, tx, s.tenant, s.org, b.from, b.until)
	if err != nil {
		return c.Output{}, err
	}
	b.match(people)
	if err = b.classify(ctx, tx, s); err != nil {
		return c.Output{}, err
	}
	if err = b.create(ctx, tx, s, "preview"); err != nil {
		return c.Output{}, err
	}
	return batchOutput(b.result("preview"), "attendance.device.previewed"), nil
}

func (p Plugin) commitDevice(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.authorize(ctx, deviceCommitName)
	if err != nil {
		return c.Output{}, err
	}
	if err = lockOrg(ctx, tx, s); err != nil {
		return c.Output{}, err
	}
	b := intakeBatch{source: "device", id: integer(in, "batchId")}
	var zone, status string
	var issues int
	err = tx.QueryRow(ctx, `SELECT from_date::text,until_date::text,timezone,lines,status,conflicts+errors
 FROM attendance_batches WHERE tenant_id=$1 AND organization_id=$2 AND id=$3 AND source='device' FOR UPDATE`, s.tenant, s.org, b.id).
		Scan(&b.from, &b.until, &zone, &b.lines, &status, &issues)
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{}, c.Problem("not_found")
	}
	if err != nil {
		return c.Output{}, err
	}
	if status != "preview" {
		return c.Output{}, c.Problem("conflict")
	}
	if issues > 0 {
		return c.Output{}, c.Invalid("attendanceIssues", "batchId", "")
	}
	b.zone, err = p.zone(ctx, tx, s.tenant)
	if err != nil {
		return c.Output{}, err
	}
	if zone != b.zone.String() {
		return c.Output{}, c.Problem("conflict")
	}
	people, err := p.People.List(ctx, tx, s.tenant, s.org, b.from, b.until)
	if err != nil {
		return c.Output{}, err
	}
	before := slices.Clone(b.lines)
	b.match(people)
	if err = b.classify(ctx, tx, s); err != nil {
		return c.Output{}, err
	}
	if !slices.Equal(before, b.lines) {
		return c.Output{}, c.Problem("conflict")
	}
	if _, err = tx.Exec(ctx, `UPDATE attendance_batches SET status='committed',committed_at=now(),committed_by=$4
 WHERE tenant_id=$1 AND organization_id=$2 AND id=$3 AND status='preview'`, s.tenant, s.org, b.id, s.actor); err != nil {
		return c.Output{}, err
	}
	if err = b.insertPunches(ctx, tx, s); err != nil {
		return c.Output{}, err
	}
	return batchOutput(b.result("committed"), "attendance.device.imported"), nil
}

const batchColumns = `SELECT id,source,status,from_date::text,until_date::text,devices,created_at,
 jsonb_array_length(lines),matched,duplicates,conflicts,errors`

func scanBatch(row pgx.Row, lines *[]intakeLine) (object, error) {
	var b intakeBatch
	var status string
	var total int
	var created time.Time
	values := []any{&b.id, &b.source, &status, &b.from, &b.until, &b.devices, &created, &total, &b.matched, &b.duplicates, &b.conflicts, &b.errors}
	if lines != nil {
		values = append(values, lines)
	}
	if err := row.Scan(values...); err != nil {
		return nil, err
	}
	data := b.result(status)
	data["total"], data["source"], data["from"], data["until"], data["devices"], data["createdAt"] = total, b.source, b.from, b.until, b.devices, created.Format(time.RFC3339)
	return data, nil
}

func (p Plugin) listBatches(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.authorize(ctx, batchListName)
	if err != nil {
		return c.Output{}, err
	}
	rows, err := p.Core.Pool.Query(ctx, batchColumns+` FROM attendance_batches WHERE tenant_id=$1 AND organization_id=$2 AND ($3::text='' OR source=$3) ORDER BY id DESC`, s.tenant, s.org, str(in, "source"))
	if err != nil {
		return c.Output{}, err
	}
	defer rows.Close()
	items := []any{}
	for rows.Next() {
		item, err := scanBatch(rows, nil)
		if err != nil {
			return c.Output{}, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"items": items, "total": len(items)}}, nil
}

func (p Plugin) batchDetail(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.authorize(ctx, batchGetName)
	if err != nil {
		return c.Output{}, err
	}
	id, err := strconv.ParseInt(str(in, "id"), 10, 64)
	if err != nil || id <= 0 {
		return c.Output{}, c.Problem("not_found")
	}
	var lines []intakeLine
	data, err := scanBatch(p.Core.Pool.QueryRow(ctx, batchColumns+`,lines FROM attendance_batches WHERE tenant_id=$1 AND organization_id=$2 AND id=$3`, s.tenant, s.org, id), &lines)
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{}, c.Problem("not_found")
	}
	if err != nil {
		return c.Output{}, err
	}
	items := make([]any, 0, len(lines))
	for _, r := range lines {
		issue := r.Issue
		if issue == "" {
			issue = "ok"
		}
		direction := r.Direction
		if direction != "in" && direction != "out" {
			direction = "unknown"
		}
		person := r.PersonNo
		if data["source"] == "wecom" {
			person = ""
		}
		items = append(items, object{"line": r.Line, "employeeNo": r.EmployeeNo, "deviceId": r.DeviceID, "personNo": person, "punchedAt": r.PunchedAt, "direction": direction, "sourceNo": r.SourceNo, "sourceType": r.SourceType, "status": r.Status, "issue": issue})
	}
	data["items"] = items
	return c.Output{Data: data}, nil
}
