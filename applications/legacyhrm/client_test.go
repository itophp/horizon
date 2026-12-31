package legacyhrm

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	c "horizon/foundation/kernel/capability/contracts"
)

func TestReadLog(t *testing.T) {
	const no = "0001+2"
	for _, tc := range []struct{ start, end string }{
		{"", ""}, {"2026-12-01", ""}, {"", "2026-12-01"}, {"2026-12-01", "2026-12-01"}, {"2026-12-01 00:00:00", "2026-12-01 23:59:59"},
	} {
		t.Run(tc.start+"-"+tc.end, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				if r.Method != "GET" || r.URL.Path != "/api/attendance/att-log/list" || q.Get("no") != no ||
					q.Has("startTime") != (tc.start != "") || q.Has("endTime") != (tc.end != "") || q.Get("startTime") != tc.start || q.Get("endTime") != tc.end ||
					r.Header.Get("AppDataAuthorization") != "" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
					t.Errorf("invalid query %s", r.URL)
				}
				fmt.Fprint(w, `{"success":true,"code":"SUCCESS","data":[{"id":9007199254740993,"no":"0001+2","time":"2026-12-01 23:59:59","sn":"west","verify":"15","workCode":"0","temperature":"ignored"},{"id":2,"no":"0001+2","time":"2026-12-01 00:00:00","sn":"east","verify":null}]}`)
			}))
			defer server.Close()
			items, err := readLog(t.Context(), server.URL, no, tc.start, tc.end)
			if err != nil || len(items) != 2 {
				t.Fatalf("log %v %v", items, err)
			}
			row := items[0].(map[string]any)
			if len(row) != 6 || row["id"] != "9007199254740993" || row["employeeNo"] != no || row["punchedAt"] != "2026-12-01T23:59:59+08:00" || row["verify"] != "15" || row["workCode"] != "0" || row["deviceSn"] != "west" {
				t.Fatal(row)
			}
		})
	}
}
func TestReadLogFailures(t *testing.T) {
	for _, tc := range []struct {
		code         int
		body, reason string
	}{
		{200, `{"success":true,"code":"SUCCESS","data":[]}`, ""},
		{200, `{"success":false,"code":"SUCCESS","data":[]}`, "attendanceHRMResponse"},
		{200, `{"success":true,"code":"ERROR","data":[]}`, "attendanceHRMResponse"},
		{200, `{"success":true,"code":"SUCCESS","data":null}`, "attendanceHRMResponse"},
		{200, `{"success":true,"code":"SUCCESS","data":[]}trailing`, "attendanceHRMResponse"},
		{200, `{"success":true,"code":"SUCCESS","data":[{"id":1.5,"no":"a","time":"2026-12-01 12:00:00"}]}`, "attendanceHRMRow"},
		{200, `{"success":true,"code":"SUCCESS","data":[{"id":1,"no":"b","time":"2026-12-01 12:00:00"}]}`, "attendanceHRMRow"},
		{200, `{"success":true,"code":"SUCCESS","data":[{"id":1,"no":"a","time":"2026-12-02 00:00:00"}]}`, "attendanceHRMRow"},
		{503, "", "attendanceHRMRead"}, {302, "", "attendanceHRMRead"},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/attendance/att-log/list" {
					t.Error("followed redirect")
				}
				if tc.code == 302 {
					w.Header().Set("Location", "/redirect")
				}
				w.WriteHeader(tc.code)
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			items, err := readLog(t.Context(), server.URL, "a", "2026-12-01", "2026-12-01")
			if tc.reason == "" {
				if err != nil || items == nil || len(items) != 0 {
					t.Fatal(items, err)
				}
				return
			}
			if issue := c.IssueOf(err); issue == nil || issue.Reason != tc.reason {
				t.Fatal(err)
			}
		})
	}
	for _, tc := range [][3]string{{"", "2026-12-01", ""}, {"a", "2026-12-32", ""}, {"a", "2026-12-02", "2026-12-01"}} {
		_, err := readLog(t.Context(), "", tc[0], tc[1], tc[2])
		if issue := c.IssueOf(err); issue == nil || issue.Reason == "attendanceHRMConfig" {
			t.Fatal("did not reject invalid input", tc, err)
		}
	}
}
