package channel

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"horizon/applications/attendance/port"
)

func TestCheckinGroupOwnershipAndUpdate(t *testing.T) {
	writes := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/gettoken":
			fmt.Fprint(w, `{"errcode":0,"access_token":"token","expires_in":7200}`)
		case "/checkin/getcorpcheckinoption":
			fmt.Fprint(w, `{"errcode":0,"group":[
   {"groupid":1,"groupname":"fixed","grouptype":1,"range":{"userid":["one"],"party_id":[],"tagid":[]}},
   {"groupid":2,"groupname":"outsider","grouptype":1,"range":{"userid":["other"]}},
   {"groupid":3,"groupname":"department","grouptype":1,"range":{"userid":["one"],"party_id":[3]}},
   {"groupid":4,"groupname":"tags","grouptype":1,"range":{"userid":["one"],"tagid":[1]}},
   {"groupid":5,"groupname":"exempt","grouptype":1,"range":{"userid":["one"]},"white_users":["two"]},
   {"groupid":6,"groupname":"shift","grouptype":2,"range":{"userid":["one"]}},
   {"groupid":7,"groupname":"all","grouptype":1}
   ]}`)
		case "/checkin/update_checkin_option":
			writes++
			var body struct {
				Now   bool                       `json:"effective_now"`
				Group map[string]json.RawMessage `json:"group"`
			}
			if r.Method != "POST" || r.URL.Query().Get("access_token") != "token" || json.NewDecoder(r.Body).Decode(&body) != nil ||
				!body.Now || len(body.Group) != 3 || string(body.Group["groupid"]) != "1" ||
				string(body.Group["range"]) != `{"party_id":[],"tagid":[],"userid":["one","two"]}` ||
				string(body.Group["checkindate"]) != `[{"checkintime":[{"off_work_sec":43200,"time_id":1,"work_sec":28800}],"workdays":[1,2,3,4,5]}]` {
				t.Errorf("unexpected update: %+v", body)
			}
			if writes == 1 {
				fmt.Fprint(w, `{"errcode":0}`)
			} else {
				http.Error(w, "interrupted", 503)
			}
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	conn := newConnection(settings{}, "test")
	conn.endpoint = srv.URL
	members := map[string]int64{"one": 101, "two": 102}
	groups, err := conn.CheckinGroups(t.Context(), members)
	if err != nil || len(groups) != 1 || groups[0].ID != 1 || !slices.Equal(groups[0].Accounts, []int64{101}) {
		t.Fatalf("unexpected discovery: %+v %v", groups, err)
	}
	times := []port.CheckinTime{{Start: 28800, End: 43200}}
	for _, invalid := range [][]int64{nil, {999}, {101, 101}} {
		if err := conn.UpdateCheckinGroup(t.Context(), members, groups[0], invalid, times); !errors.Is(err, ErrRejected) {
			t.Fatalf("unsafe members: %v", err)
		}
	}
	stale := groups[0]
	stale.Accounts = []int64{101, 102}
	if err := conn.UpdateCheckinGroup(t.Context(), members, stale, []int64{101, 102}, times); !errors.Is(err, ErrRejected) || writes != 0 {
		t.Fatalf("stale approval sent: %v", err)
	}
	for i, want := range []error{nil, ErrUnknown} {
		if err := conn.UpdateCheckinGroup(t.Context(), members, groups[0], []int64{101, 102}, times); !errors.Is(err, want) || writes != i+1 {
			t.Fatalf("write count=%d err=%v", writes, err)
		}
	}
}

func TestCheckinRulesUseActualMemberAndSpecialDay(t *testing.T) {
	day := time.Date(2026, 1, 5, 0, 0, 0, 0, time.FixedZone("local", 8*3600))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gettoken" {
			fmt.Fprint(w, `{"errcode":0,"access_token":"token","expires_in":7200}`)
			return
		}
		var body struct {
			Day   int64    `json:"datetime"`
			Users []string `json:"useridlist"`
		}
		if r.URL.Path != "/checkin/getcheckinoption" || json.NewDecoder(r.Body).Decode(&body) != nil || body.Day != day.Unix() || len(body.Users) > 100 {
			t.Error("invalid rule read")
			return
		}
		fmt.Fprintf(w, `{"errcode":0,"info":[
  {"userid":"one","group":{"groupid":1,"grouptype":1,"checkindate":[{"workdays":[1,2],"checkintime":[{"work_sec":28800,"off_work_sec":43200}]}]}},
  {"userid":"two","group":{"groupid":2,"grouptype":1,"checkindate":[{"workdays":[1]}],"spe_offdays":[{"timestamp":%d}]}},
  {"userid":"three","group":{"groupid":3,"grouptype":1,"checkindate":[{"workdays":[2]}],"spe_workdays":[{"timestamp":%d,"checkintime":[{"work_sec":30600,"off_work_sec":43200}]}]}},
  {"userid":"four","group":{"groupid":4,"grouptype":1,"checkindate":[{"workdays":[1],"noneed_offwork":true}]}}
  ]}`, day.Unix(), day.Unix())
	}))
	defer srv.Close()
	conn := newConnection(settings{}, "test")
	conn.endpoint = srv.URL
	members := map[string]int64{"one": 101, "two": 102, "three": 103, "four": 104}
	result, err := conn.CheckinOptions(t.Context(), members, day)
	if err != nil || len(result) != 4 || result[101].Times[0].Start != 28800 || result[102].Unsupported || len(result[102].Times) != 0 || result[103].Times[0].Start != 30600 || !result[104].Unsupported {
		t.Fatalf("bad readback: %+v %v", result, err)
	}
	delete(members, "four")
	if _, err = conn.CheckinOptions(t.Context(), members, day); !errors.Is(err, ErrUnavailable) {
		t.Fatal("accepted an unrelated user")
	}
}
