package channel

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"horizon/applications/identity/port"
)

func TestCreateMemberIsNarrowAndDoesNotRetry(t *testing.T) {
	var count atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/gettoken":
			fmt.Fprint(w, `{"errcode":0,"access_token":"fixture","expires_in":3600}`)
		case "/user/get":
			if r.URL.Query().Get("userid") == "hidden" {
				fmt.Fprint(w, `{"errcode":60011,"errmsg":"private"}`)
				return
			}
			fmt.Fprint(w, `{"errcode":60111}`)
		case "/user/create":
			var body map[string]any
			if r.Method != http.MethodPost || r.URL.Query().Get("access_token") != "fixture" || json.NewDecoder(r.Body).Decode(&body) != nil {
				t.Error("invalid request")
				return
			}
			if len(body) != 7 || body["userid"] != "EMP001" || body["name"] != "Example" || body["mobile"] != "13800000000" || body["position"] != "Engineer" || body["main_department"] != float64(9) || fmt.Sprint(body["department"]) != "[9]" || body["to_invite"] != false {
				t.Error("unexpected contact projection")
			}
			switch count.Add(1) {
			case 1:
				fmt.Fprint(w, `{"errcode":0}`)
			case 2:
				fmt.Fprint(w, `{"errcode":60102,"errmsg":"private"}`)
			default:
				fmt.Fprint(w, `{"unexpected":true}`)
			}
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	writer := newConnection(settings{Tenant: "A", Corp: "Corp"}, "fixture")
	writer.endpoint = srv.URL
	ctx := t.Context()
	if _, found, err := writer.Lookup(ctx, "EMP001"); err != nil || found {
		t.Fatal("not found", err)
	}
	if _, _, err := writer.Lookup(ctx, "hidden"); !errors.Is(err, ErrRejected) {
		t.Fatal("read denial reported as absence")
	}
	req := port.NewMember{UserID: "EMP001", Name: "Example", Mobile: "13800000000", Position: "Engineer", DepartmentID: 9}
	if err := writer.CreateMember(ctx, req); err != nil {
		t.Fatal(err)
	}
	if err := writer.CreateMember(ctx, req); !errors.Is(err, ErrRejected) || strings.Contains(err.Error(), "private") {
		t.Fatal("rejection leaked or incorrectly classified", err)
	}
	if err := writer.CreateMember(ctx, req); !errors.Is(err, port.ErrMemberUncertain) || count.Load() != 3 {
		t.Fatal("ambiguous write must not retry", err)
	}
}
