package attendance

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"horizon/applications/attendance/port"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

const hrmConnection = "legacyhrm.att_log"

type hrmEmployee struct {
	ID              int64
	No, From, Until string
}

type hrmSnapshot struct {
	Tenant, From, Until, Zone string
	Org, Actor                int64
	People                    []hrmEmployee
	Lines                     []intakeLine
	StartedAt                 time.Time
}

func hrmRoster(people []port.Person, from, until string) ([]hrmEmployee, error) {
	roster := make([]hrmEmployee, 0, len(people))
	seen := map[string]bool{}
	for _, employee := range people {
		no := employee.EmployeeNo
		if strings.TrimSpace(no) == "" || seen[no] {
			return nil, c.Invalid("attendanceHRMEmployee", "", "")
		}
		seen[no] = true
		end := until
		if employee.End != "" {
			end = min(until, employee.End)
		}
		roster = append(roster, hrmEmployee{employee.ID, no, max(from, employee.Start), end})
	}
	return roster, nil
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
	people, err := p.People.List(ctx, p.Core.Pool, s.tenant, s.org, b.from, b.until)
	if err != nil {
		return c.Output{}, err
	}
	roster, err := hrmRoster(people, b.from, b.until)
	if err != nil {
		return c.Output{}, err
	}
	snap := hrmSnapshot{Tenant: s.tenant, Org: s.org, Actor: s.actor, Zone: b.zone.String(), From: b.from, Until: b.until, People: roster, Lines: []intakeLine{}}
	body, err := json.Marshal(snap)
	if err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"snapshot": string(body)}}, nil
}

func (p Plugin) syncHRM(ctx context.Context, in c.Input) (c.Output, error) {
	input, err := p.child(ctx, hrmFetchName, in)
	if err != nil {
		return c.Output{}, err
	}
	var snap hrmSnapshot
	if err = json.Unmarshal([]byte(str(input, "snapshot")), &snap); err != nil {
		return c.Output{}, err
	}
	zone, err := time.LoadLocation(snap.Zone)
	if err != nil {
		return c.Output{}, err
	}
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return c.Output{}, err
	}

	// Keep the in-flight HTTP requests bounded and assign stable batch line numbers
	// independently of the order in which employees finish.
	snap.StartedAt = time.Now()
	for chunk := range slices.Chunk(snap.People, 4) {
		lines := make([][]intakeLine, len(chunk))
		failures := make([]error, len(chunk))
		var group sync.WaitGroup
		for i, employee := range chunk {
			group.Go(func() {
				lines[i], failures[i] = p.readEmployeeLogs(ctx, employee, zone, shanghai)
			})
		}
		group.Wait()
		for i, rows := range lines {
			if failures[i] != nil {
				return c.Output{}, failures[i]
			}
			for _, line := range rows {
				line.Line = len(snap.Lines) + 1
				snap.Lines = append(snap.Lines, line)
			}
		}
	}
	body, err := json.Marshal(snap)
	if err != nil {
		return c.Output{}, err
	}
	data, err := p.child(ctx, hrmRecordName, object{"snapshot": string(body)})
	if err != nil {
		return c.Output{}, err
	}
	return batchOutput(data, "attendance.hrm.synchronized"), nil
}

func (p Plugin) readEmployeeLogs(ctx context.Context, e hrmEmployee, zone, shanghai *time.Location) ([]intakeLine, error) {
	first, end, err := (intakeBatch{from: e.From, until: e.Until, zone: zone}).window()
	if err != nil {
		return nil, err
	}
	input := object{"no": e.No, "startTime": first.In(shanghai).Format(time.DateTime), "endTime": end.Add(-time.Second).In(shanghai).Format(time.DateTime)}
	data, err := p.invoke(ctx, hrmListName, input, "")
	if err != nil {
		return nil, err
	}
	var result struct {
		Items []struct {
			ID, EmployeeNo, DeviceSN, Verify, WorkCode string
			PunchedAt                                  time.Time
		}
	}
	if err = c.Bind(data, &result); err != nil {
		return nil, err
	}
	lines := make([]intakeLine, 0, len(result.Items))
	for _, v := range result.Items {
		r := intakeLine{EmployeeNo: e.No, PersonNo: v.EmployeeNo, DeviceID: v.DeviceSN, SourceNo: v.ID, SourceType: "hrm", Direction: "unknown",
			PunchedAt: v.PunchedAt.In(zone).Format(time.RFC3339Nano), Detail: checkinDetail{Verify: v.Verify, WorkCode: v.WorkCode}}
		r.validateHRM()
		lines = append(lines, r)
	}
	return lines, nil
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
	// Recheck source access at commit, including windows with no employees
	// where there was no individual query to enforce the read permission.
	if _, _, err := p.Core.Identity.Authorize(ctx, hrmListName, false); err != nil {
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
	b := intakeBatch{source: "device", connection: hrmConnection, from: snap.From, until: snap.Until, zone: zone, lines: snap.Lines}
	people, err := p.People.List(ctx, tx, s.tenant, s.org, b.from, b.until)
	if err != nil {
		return c.Output{}, err
	}
	roster, err := hrmRoster(people, b.from, b.until)
	if err != nil {
		return c.Output{}, err
	}
	if !slices.Equal(roster, snap.People) {
		return c.Output{}, c.Problem("conflict")
	}
	// A batch read before midnight cannot attest to the completed day.
	started := snap.StartedAt.In(zone).Format(time.DateOnly)
	if b.until >= started && time.Now().In(zone).Format(time.DateOnly) != started {
		return c.Output{}, c.Invalid("attendanceHRMMidnight", "", "")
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
 AND bool_and(errors=0 AND conflicts=0 AND committed_at>=((day+1)::timestamp AT TIME ZONE timezone))`, s.tenant, s.org, from, until, hrmConnection)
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
