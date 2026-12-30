package channel

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"horizon/applications/identity/port"
)

func TestDeleteMemberSingleWriteAndRedactedReceipt(t *testing.T) {
	var count atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gettoken" {
			fmt.Fprint(w, `{"errcode":0,"access_token":"secret-token","expires_in":3600}`)
			return
		}
		q := r.URL.Query()
		if r.Method != "GET" || r.URL.Path != "/user/delete" || q.Get("userid") != "A+2@employee" || q.Get("access_token") != "secret-token" || len(q) != 2 {
			t.Error("unexpected removal projection")
		}
		switch count.Add(1) {
		case 1:
			fmt.Fprint(w, `{"errcode":0,"errmsg":"deleted"}`)
		case 2:
			fmt.Fprint(w, `{"errcode":301005,"errmsg":"secret-response"}`)
		case 3:
			fmt.Fprint(w, `{"errmsg":"deleted"}`)
		case 4:
			http.Redirect(w, r, "/redirect", 302)
		default:
			t.Error("unexpected retry")
		}
	}))
	defer server.Close()
	c := newConnection(settings{Tenant: "tenant", Corp: "corp"}, "secret")
	c.endpoint = server.URL
	run := func() error { return c.DeleteMember(t.Context(), "A+2@employee") }
	if err := run(); err != nil {
		t.Fatal(err)
	}
	var rejection *port.MemberDeleteError
	if err := run(); !errors.As(err, &rejection) || rejection.Code != 301005 || strings.Contains(err.Error(), "secret") {
		t.Fatal("lost or unredacted rejection", err)
	}
	for i := 0; i < 2; i++ {
		if err := run(); !errors.Is(err, port.ErrRemovalUncertain) {
			t.Fatal("ambiguous write", err)
		}
	}
	if count.Load() != 4 {
		t.Fatal("unexpected attempt count", count.Load())
	}
}

func TestDeleteMemberStopsAtTokenRejection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/gettoken" {
			t.Error("unexpected directory write after token rejection")
		}
		fmt.Fprint(w, `{"errcode":40013,"errmsg":"secret-response"}`)
	}))
	defer server.Close()
	c := newConnection(settings{Tenant: "tenant", Corp: "corp"}, "secret")
	c.endpoint = server.URL
	err := c.DeleteMember(t.Context(), "EMP01")
	var rejection *port.MemberDeleteError
	if !errors.As(err, &rejection) || !rejection.TokenRequest || rejection.Code != 40013 || strings.Contains(err.Error(), "secret") {
		t.Fatal("token rejection was not isolated from the member response", err)
	}
}
