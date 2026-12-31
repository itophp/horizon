package legacyhrm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	c "horizon/foundation/kernel/capability/contracts"
)

var client = &http.Client{
	Timeout:       30 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

type logResponse struct {
	Code    string
	Success bool
	Data    []struct {
		ID                             json.RawMessage
		No, Time, SN, Verify, WorkCode string
	}
}

func boundary(s string, end bool, zone *time.Location) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	if len(s) == len(time.DateOnly) {
		if end {
			s += " 23:59:59"
		} else {
			s += " 00:00:00"
		}
	}
	at, err := time.ParseInLocation(time.DateTime, s, zone)
	if err != nil || at.Format(time.DateTime) != s {
		return time.Time{}, c.Invalid("attendanceDates", "", "")
	}
	return at, nil
}

func readLog(ctx context.Context, base, no, start, end string) ([]any, error) {
	if strings.TrimSpace(no) == "" {
		return nil, c.Invalid("attendanceHRMEmployee", "no", "")
	}
	zone, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return nil, err
	}
	first, err := boundary(start, false, zone)
	if err != nil {
		return nil, err
	}
	last, err := boundary(end, true, zone)
	if err != nil {
		return nil, err
	}
	if start != "" && end != "" && first.After(last) {
		return nil, c.Invalid("attendanceDates", "endTime", "")
	}
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, c.Invalid("attendanceHRMConfig", "", "")
	}
	u = u.JoinPath("api/attendance/att-log/list")
	q := url.Values{"no": {no}}
	if start != "" {
		q.Set("startTime", start)
	}
	if end != "" {
		q.Set("endTime", end)
	}
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, c.Invalid("attendanceHRMConfig", "", "")
	}
	res, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, c.Invalid("attendanceHRMRead", "", "")
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return nil, c.Invalid("attendanceHRMRead", "", "")
	}
	var result logResponse
	dec := json.NewDecoder(res.Body)
	if dec.Decode(&result) != nil || dec.Decode(new(any)) != io.EOF || !result.Success || result.Code != "SUCCESS" || result.Data == nil {
		return nil, c.Invalid("attendanceHRMResponse", "", "")
	}
	items := make([]any, 0, len(result.Data))
	for _, row := range result.Data {
		// Preserve the exact JSON integer, even beyond the JS safe integer range.
		id := string(row.ID)
		at, err := time.ParseInLocation(time.DateTime, row.Time, zone)
		if id == "" || strings.Trim(strings.TrimPrefix(id, "-"), "0123456789") != "" || row.No != no || err != nil || at.Format(time.DateTime) != row.Time ||
			(start != "" && at.Before(first)) || (end != "" && at.After(last)) {
			return nil, c.Invalid("attendanceHRMRow", "", "")
		}
		items = append(items, map[string]any{"id": id, "employeeNo": row.No, "deviceSn": row.SN, "punchedAt": at.Format(time.RFC3339), "verify": row.Verify, "workCode": row.WorkCode})
	}
	return items, nil
}
