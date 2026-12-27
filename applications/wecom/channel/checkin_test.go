package channel

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCheckinBatchesAndProjection(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, 0)
	members := map[string]int64{}
	for i := 1; i <= 101; i++ {
		members[fmt.Sprint(i)] = int64(i)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gettoken" {
			fmt.Fprint(w, `{"errcode":0,"access_token":"token","expires_in":7200}`)
			return
		}
		var body struct {
			Type  int      `json:"opencheckindatatype"`
			Start int64    `json:"starttime"`
			End   int64    `json:"endtime"`
			IDs   []string `json:"useridlist"`
		}
		if r.Method != "POST" || r.URL.Path != "/checkin/getcheckindata" || r.URL.Query().Get("access_token") != "token" || json.NewDecoder(r.Body).Decode(&body) != nil ||
			body.Type != 3 || len(body.IDs) > 100 || len(body.IDs) == 0 || body.Start < start.Unix() || body.End != min(body.Start+30*86400, end.Unix())-1 {
			t.Error("invalid read window or body")
			http.Error(w, "bad", 400)
			return
		}
		var rows []map[string]any
		for _, id := range body.IDs {
			rows = append(rows, map[string]any{"userid": id, "checkin_type": "上班打卡", "checkin_time": body.Start, "mediaids": []string{"SECRET"}, "location_detail": "SECRET", "notes": "SECRET", "groupid": 3})
		}
		rows = append(rows, map[string]any{"userid": body.IDs[0], "checkin_type": "下班打卡", "checkin_time": body.End}, map[string]any{"userid": body.IDs[0], "checkin_type": "外出打卡", "checkin_time": body.End}, map[string]any{"userid": body.IDs[0], "checkin_type": "上班打卡", "exception_type": "未打卡", "checkin_time": 0})
		if err := json.NewEncoder(w).Encode(map[string]any{"errcode": 0, "checkindata": rows}); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	conn := newConnection(settings{}, "test")
	conn.endpoint = srv.URL
	rows, err := conn.ReadCheckins(t.Context(), members, start, end)
	if err != nil || len(rows) != 210 {
		t.Fatalf("expected 202 in, 4 out, 4 field, got %d: %v", len(rows), err)
	}
	seen := map[int64][]time.Time{}
	for _, r := range rows {
		if r.Direction == "in" && r.GroupID == 3 {
			seen[r.AccountID] = append(seen[r.AccountID], r.At)
		}
		if r.Kind == "下班打卡" && r.Direction != "out" || r.Kind == "外出打卡" && r.Direction != "unknown" {
			t.Error("incorrect direction")
		}
	}
	for _, id := range members {
		times := seen[id]
		if len(times) != 2 || !times[0].Equal(start) || !times[1].Equal(start.AddDate(0, 0, 30)) {
			t.Error("missing, overlapping or duplicated batch")
		}
	}
	encoded, err := json.Marshal(rows)
	if err != nil || strings.Contains(string(encoded), "SECRET") {
		t.Fatal("unnecessary source fields retained")
	}
}

func TestCheckinRejectsForeignOrIncompleteReplies(t *testing.T) {
	for _, reply := range []string{`{"errcode":0}`, `{"errcode":0,"checkindata":[{"userid":"foreign","checkin_type":"上班打卡","checkin_time":10}]}`, `{"errcode":0,"checkindata":[{"userid":"member","checkin_type":"下班打卡","checkin_time":20}]}`, `{"errcode":40014,"errmsg":"SECRET"}`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/gettoken" {
				fmt.Fprint(w, `{"errcode":0,"access_token":"SECRET","expires_in":7200}`)
				return
			}
			fmt.Fprint(w, reply)
		}))
		conn := newConnection(settings{}, "test")
		conn.endpoint = srv.URL
		rows, err := conn.ReadCheckins(t.Context(), map[string]int64{"member": 1}, time.Unix(1, 0), time.Unix(20, 0))
		srv.Close()
		if len(rows) != 0 || !errors.Is(err, ErrUnavailable) && !errors.Is(err, ErrCredentials) || strings.Contains(err.Error(), "SECRET") {
			t.Fatal("unsafe result or unredacted error")
		}
	}
}
