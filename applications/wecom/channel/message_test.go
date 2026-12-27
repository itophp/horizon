package channel

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestSendMemberTextRequiresSingleRecipientAndReceipt(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gettoken" {
			fmt.Fprint(w, `{"errcode":0,"access_token":"test-only","expires_in":3600}`)
			return
		}
		var data map[string]any
		if r.URL.Path != "/message/send" || r.Method != "POST" || r.URL.Query().Get("access_token") != "test-only" ||
			json.NewDecoder(r.Body).Decode(&data) != nil || len(data) != 4 || data["touser"] != "owner" || data["agentid"] != float64(21) || data["msgtype"] != "text" || data["text"].(map[string]any)["content"] != "Reminder" {
			t.Error("unexpected message projection")
		}
		switch calls.Add(1) {
		case 1:
			fmt.Fprint(w, `{"errcode":0,"msgid":"receipt"}`)
		case 2:
			fmt.Fprint(w, `{"errcode":0,"invaliduser":"owner"}`)
		case 3:
			fmt.Fprint(w, `{"errcode":0}`)
		case 4:
			w.WriteHeader(502)
		case 5:
			fmt.Fprint(w, `{"errcode":81013,"errmsg":"not for logs"}`)
		}
	}))
	defer srv.Close()
	conn := newConnection(settings{Agent: "21"}, "fixture")
	conn.endpoint = srv.URL
	for _, id := range []string{"", "@all", "@ALL", "x|y", " @all "} {
		if err := conn.SendMemberText(t.Context(), id, "Reminder"); !errors.Is(err, ErrMapping) {
			t.Fatal("unsafe recipient accepted")
		}
	}
	for i, expected := range []error{nil, ErrRejected, ErrUnknown, ErrUnknown, ErrRejected} {
		if err := conn.SendMemberText(t.Context(), "owner", "Reminder"); !errors.Is(err, expected) || calls.Load() != int32(i+1) {
			t.Fatalf("send %d: %v", i, err)
		}
	}
}
