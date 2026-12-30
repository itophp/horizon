package attendance

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

// The integration owner exposes this read-only view in the application schema.
// It maps the upstream employee identity to the effective local employee number
// at punched_at. No API caller can specify a DSN, table, mapping or punch.
const hrmView = "attendance_hrm_punch_feed_v1"

type hrmSnapshot struct {
	Tenant, From, Until, Zone string
	Org, Actor                int64
	Lines                     []intakeLine
}

func (p Plugin) syncHRM(ctx context.Context, in c.Input) (c.Output, error) {
	snap, err := p.child(ctx, hrmFetchName, in)
	if err != nil {
		return c.Output{}, err
	}
	data, err := p.child(ctx, hrmRecordName, snap)
	if err != nil {
		return c.Output{}, err
	}
	return batchOutput(data, "attendance.hrm.synchronized"), nil
}

func (p Plugin) fetchHRM(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.authorize(ctx, hrmSyncName)
	if err != nil {
		return c.Output{}, err
	}
	b, err := p.intakeWindow(ctx, p.Core.Pool, s, in, "device")
	if err != nil {
		return c.Output{}, err
	}
	from, end, err := b.window()
	if err != nil {
		return c.Output{}, err
	}
	snap := hrmSnapshot{Tenant: s.tenant, Org: s.org, Actor: s.actor, Zone: b.zone.String(), From: b.from, Until: b.until, Lines: []intakeLine{}}
	err = pgx.BeginTxFunc(ctx, p.Core.Pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var schema string
		if err := tx.QueryRow(ctx, `SELECT n.nspname FROM pg_catalog.pg_class c
 JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
 WHERE n.nspname=current_schema() AND c.relname=$1 AND c.relkind='v'`, hrmView).Scan(&schema); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT coalesce(employee_no,''),hrm_employee_id,device_id,source_no,punched_at,direction
 FROM `+pgx.Identifier{schema, hrmView}.Sanitize()+`
 WHERE tenant_id=$1 AND organization_id=$2 AND punched_at >= $3 AND punched_at < $4
 ORDER BY punched_at,device_id,source_no,hrm_employee_id`, s.tenant, s.org, from, end)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var at time.Time
			var r intakeLine
			if err := rows.Scan(&r.EmployeeNo, &r.PersonNo, &r.DeviceID, &r.SourceNo, &at, &r.Direction); err != nil {
				return err
			}
			r.Line = len(snap.Lines) + 1
			r.PunchedAt = at.In(b.zone).Format(time.RFC3339Nano)
			r.SourceType = "hrm"
			r.validateHRM()
			snap.Lines = append(snap.Lines, r)
		}
		return rows.Err()
	})
	if err != nil {
		if ctx.Err() != nil {
			return c.Output{}, ctx.Err()
		}
		return c.Output{}, c.Invalid("attendanceHRMRead", "", "")
	}
	body, err := json.Marshal(snap)
	if err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"snapshot": string(body)}}, nil
}

func (r *intakeLine) validateHRM() {
	switch {
	case strings.TrimSpace(r.DeviceID) == "":
		r.Issue = "device"
	case strings.TrimSpace(r.PersonNo) == "":
		r.Issue = "person"
	case strings.TrimSpace(r.EmployeeNo) == "":
		r.Issue = "unbound"
	case strings.TrimSpace(r.SourceNo) == "":
		r.Issue = "columns"
	case r.Direction != "in" && r.Direction != "out" && r.Direction != "unknown":
		r.Issue = "direction"
	default:
		return
	}
	r.Status = "error"
}

func (p Plugin) recordHRM(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.authorize(ctx, hrmSyncName)
	if err != nil {
		return c.Output{}, err
	}
	var snap hrmSnapshot
	if err := json.Unmarshal([]byte(str(in, "snapshot")), &snap); err != nil {
		return c.Output{}, err
	}
	if snap.Tenant != s.tenant || snap.Org != s.org || snap.Actor != s.actor {
		return c.Output{}, c.Problem("forbidden")
	}
	if err := lockOrg(ctx, tx, s); err != nil {
		return c.Output{}, err
	}
	zone, err := p.zone(ctx, tx, s.tenant)
	if err != nil {
		return c.Output{}, err
	}
	if zone.String() != snap.Zone {
		return c.Output{}, c.Problem("conflict")
	}
	b := intakeBatch{source: "device", connection: hrmView, from: snap.From, until: snap.Until, zone: zone, lines: snap.Lines}
	people, err := p.People.List(ctx, tx, s.tenant, s.org, b.from, b.until)
	if err != nil {
		return c.Output{}, err
	}
	devices := []string{}
	for _, r := range b.lines {
		if r.DeviceID != "" && !slices.Contains(devices, r.DeviceID) {
			devices = append(devices, r.DeviceID)
		}
	}
	slices.Sort(devices)
	b.devices = strings.Join(devices, ",")
	b.match(people)
	if err := b.classify(ctx, tx, s); err != nil {
		return c.Output{}, err
	}
	if err := b.create(ctx, tx, s, "committed"); err != nil {
		return c.Output{}, err
	}
	if err := b.insertPunches(ctx, tx, s); err != nil {
		return c.Output{}, err
	}
	return batchOutput(b.result("committed"), "attendance.hrm.recorded"), nil
}

// Each day must have a complete read from both feeds after its local midnight.
// Manual imports and previews cannot attest that either source is up to date.
// A subsequent batch with unresolved mappings overrides earlier clean reads.
func coverageForDates(ctx context.Context, db dbgen.DBTX, s access, from, until string) (map[string]bool, error) {
	rows, err := db.Query(ctx, `WITH latest AS (
 SELECT DISTINCT ON (g.day,b.source) g.day,b.source,b.errors,b.conflicts,b.committed_at,b.timezone
 FROM attendance_batches b
 CROSS JOIN LATERAL (SELECT greatest(b.from_date,$3::text::date)+i AS day
  FROM generate_series(0,least(b.until_date,$4::text::date)-greatest(b.from_date,$3::text::date)) AS calendar(i)) g
 WHERE b.tenant_id=$1 AND b.organization_id=$2 AND b.status='committed'
 AND b.from_date<=$4::text::date AND b.until_date>=$3::text::date
 AND ((b.source='device' AND b.connection_key=$5) OR (b.source='wecom' AND b.connection_key<>''))
 ORDER BY g.day,b.source,b.id DESC
 )
 SELECT day::text FROM latest GROUP BY day HAVING count(*)=2 AND count(distinct timezone)=1
 AND bool_and(errors=0 AND conflicts=0 AND committed_at>=((day+1)::timestamp AT TIME ZONE timezone))`, s.tenant, s.org, from, until, hrmView)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]bool{}
	for rows.Next() {
		var day string
		if err := rows.Scan(&day); err != nil {
			return nil, err
		}
		result[day] = true
	}
	return result, rows.Err()
}
