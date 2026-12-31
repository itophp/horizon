package attendance

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"horizon/applications/attendance/port"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

type intakeBatch struct {
	id                                       int64
	source, from, until, devices, connection string
	zone                                     *time.Location
	lines                                    []intakeLine
	matched, duplicates, conflicts, errors   int
}

// Keep the normalized source facts and the proposed match separately.
// Only the projection in batchDetail is shown to operators.
type intakeLine struct {
	Line                                                           int
	EmployeeNo, DeviceID, PersonNo, PunchedAt, Direction, SourceNo string
	SourceType                                                     string
	Detail                                                         checkinDetail
	EmployeeID                                                     int64
	SourceKey, Status, Issue                                       string
}
type checkinDetail struct {
	Verify       string `json:"verify,omitempty"`
	WorkCode     string `json:"workCode,omitempty"`
	Exception    string `json:"exception,omitempty"`
	StandardTime int64  `json:"standardTime,omitempty"`
	GroupID      int64  `json:"groupId,omitempty"`
	ScheduleID   int64  `json:"scheduleId,omitempty"`
	TimelineID   int64  `json:"timelineId,omitempty"`
}

func (p Plugin) intakeWindow(ctx context.Context, db dbgen.DBTX, s access, in object, source string) (intakeBatch, error) {
	b := intakeBatch{source: source, from: str(in, "from"), until: str(in, "until"), lines: []intakeLine{}}
	if b.from > b.until || strings.HasPrefix(b.from, "0000-") {
		return b, c.Invalid("attendanceDates", "until", "")
	}
	var err error
	b.zone, err = p.zone(ctx, db, s.tenant)
	return b, err
}

func (b intakeBatch) window() (time.Time, time.Time, error) {
	first, err := time.ParseInLocation(time.DateOnly, b.from, b.zone)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	last, err := time.ParseInLocation(time.DateOnly, b.until, b.zone)
	return first, last.AddDate(0, 0, 1), err
}

const deviceColumns = "employeeNo,deviceId,personNo,punchedAt,direction,sourceNo"

func (b *intakeBatch) parseCSV(devices, body string) error {
	parts := strings.Split(devices, ",")
	for i, id := range parts {
		parts[i] = strings.TrimSpace(id)
		if parts[i] == "" || strings.ContainsAny(id, "\x00\r\n") {
			return c.Invalid("attendanceDevices", "devices", "")
		}
	}
	b.devices = strings.Join(parts, ",")
	if strings.ContainsRune(body, 0) {
		return c.Invalid("attendanceCSV", "csv", "")
	}
	reader := csv.NewReader(strings.NewReader(strings.TrimPrefix(body, "\ufeff")))
	reader.FieldsPerRecord = -1
	header, err := reader.Read()
	if err != nil || !slices.Equal(header, strings.Split(deviceColumns, ",")) {
		return c.Invalid("attendanceCSV", "csv", "")
	}
	for {
		values, err := reader.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return c.Invalid("attendanceCSV", "csv", "")
		}
		line, _ := reader.FieldPos(0)
		r := intakeLine{Line: line, Direction: "unknown"}
		if len(values) != len(header) {
			r.Status, r.Issue = "error", "columns"
		} else {
			for i, v := range values {
				values[i] = strings.TrimSpace(v)
			}
			r.EmployeeNo, r.DeviceID, r.PersonNo, r.PunchedAt, r.SourceNo = values[0], values[1], values[2], values[3], values[5]
			if values[4] != "" {
				r.Direction = values[4]
			}
			at, err := time.ParseInLocation(time.DateTime, r.PunchedAt, b.zone)
			switch {
			case !slices.Contains(parts, r.DeviceID):
				r.Issue = "device"
			case r.PersonNo == "":
				r.Issue = "person"
			case err != nil || at.Format(time.DateTime) != r.PunchedAt || r.PunchedAt[:10] < b.from || r.PunchedAt[:10] > b.until:
				r.Issue = "time"
			case r.Direction != "in" && r.Direction != "out" && r.Direction != "unknown":
				r.Issue = "direction"
			default:
				r.PunchedAt = at.Format(time.RFC3339Nano)
			}
			if r.Issue != "" {
				r.Status = "error"
			}
		}
		b.lines = append(b.lines, r)
	}
}

func sourceDigest(parts ...string) string {
	h := sha256.New()
	for _, part := range parts {
		io.WriteString(h, strconv.Itoa(len(part))+":"+part)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Without a provider serial the occurrence number preserves several identical
// observations within the same snapshot, including two punches in one second.
func (b *intakeBatch) match(people []port.Person) {
	employees := make(map[string]port.Person, len(people))
	for _, e := range people {
		employees[e.EmployeeNo] = e
	}
	count := map[string]int{}
	for i := range b.lines {
		r := &b.lines[i]
		if r.Issue != "" {
			continue
		}
		e, ok := employees[r.EmployeeNo]
		day := r.PunchedAt[:10]
		if !ok || e.Start > day || (e.End != "" && e.End < day) {
			r.Status, r.Issue = "error", "employee"
			if b.source == "wecom" {
				r.Issue = "outside"
			}
			continue
		}
		r.EmployeeID = e.ID
		if b.connection == hrmConnection {
			r.SourceKey = sourceDigest(hrmConnection, r.SourceNo)
		} else if r.SourceNo != "" {
			r.SourceKey = sourceDigest(r.DeviceID, r.SourceNo)
		} else {
			key := sourceDigest(r.DeviceID, r.PersonNo, r.PunchedAt, r.Direction, r.SourceType)
			count[key]++
			r.SourceKey = sourceDigest(key, strconv.Itoa(count[key]))
		}
	}
}

type intakeHistory struct {
	seen     map[string]intakeLine
	assigned map[[3]string]int64
}

func (h *intakeHistory) compare(r intakeLine) (string, string) {
	if r.Issue != "" {
		return r.Status, r.Issue
	}
	key := [3]string{r.DeviceID, r.PersonNo, r.PunchedAt[:10]}
	if employee := h.assigned[key]; employee != 0 && employee != r.EmployeeID {
		return "conflict", "mapping"
	}
	if prev, ok := h.seen[r.SourceKey]; ok {
		if prev.EmployeeID != r.EmployeeID || prev.PersonNo != r.PersonNo || prev.DeviceID != r.DeviceID || prev.PunchedAt != r.PunchedAt || prev.Direction != r.Direction || prev.Detail != r.Detail {
			return "conflict", "changed"
		}
		return "duplicate", ""
	}
	h.assigned[key] = r.EmployeeID
	h.seen[r.SourceKey] = r
	return "new", ""
}

func (b *intakeBatch) classify(ctx context.Context, db dbgen.DBTX, s access) error {
	from, end, err := b.window()
	if err != nil {
		return err
	}
	keys := make([]string, 0, len(b.lines))
	for _, r := range b.lines {
		if r.SourceKey != "" {
			keys = append(keys, r.SourceKey)
		}
	}
	h := intakeHistory{seen: map[string]intakeLine{}, assigned: map[[3]string]int64{}}
	// Serial numbers can conflict outside this date range. Equipment IDs can
	// be reassigned, so compare their owner only on the observation date.
	rows, err := db.Query(ctx, `SELECT source_key,employee_id,device_id,person_no,punched_at,direction,source_detail
 FROM attendance_punches WHERE tenant_id=$1 AND organization_id=$2 AND source=$3
 AND (source_key=ANY($4::text[]) OR ($3='device' AND punched_at >= $5 AND punched_at < $6))`, s.tenant, s.org, b.source, keys, from, end)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var r intakeLine
		var at time.Time
		if err = rows.Scan(&r.SourceKey, &r.EmployeeID, &r.DeviceID, &r.PersonNo, &at, &r.Direction, &r.Detail); err != nil {
			return err
		}
		r.PunchedAt = at.In(b.zone).Format(time.RFC3339Nano)
		h.seen[r.SourceKey] = r
		h.assigned[[3]string{r.DeviceID, r.PersonNo, r.PunchedAt[:10]}] = r.EmployeeID
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for i := range b.lines {
		r := &b.lines[i]
		r.Status, r.Issue = h.compare(*r)
		switch r.Status {
		case "new":
			b.matched++
		case "duplicate":
			b.duplicates++
		case "conflict":
			b.conflicts++
		case "error":
			b.errors++
		}
	}
	return nil
}
