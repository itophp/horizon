package channel

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReadWecomDirectory(t *testing.T) {
	const denied = "private-upstream-text"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != "GET" {
			t.Error("non-read operation")
		}
		if r.URL.Path == "/gettoken" {
			fmt.Fprint(w, `{"errcode":0,"access_token":"fixture","expires_in":7200}`)
			return
		}
		if q.Get("access_token") != "fixture" {
			t.Error("missing access token")
		}
		switch r.URL.Path {
		case "/department/simplelist":
			fmt.Fprint(w, `{"errcode":0,"department_id":[{"id":2},{"id":1}]}`)
		case "/department/get":
			if q.Get("id") == "2" {
				fmt.Fprint(w, `{"errcode":0,"department":{"id":2,"name":"Child","parentid":1}}`)
			} else {
				fmt.Fprint(w, `{"errcode":0,"department":{"id":1,"name":"Root","parentid":0}}`)
			}
		case "/user/list":
			if q.Get("department_id") == "2" {
				fmt.Fprint(w, `{"errcode":0,"userlist":[{"userid":"Jane","name":"Jane Doe","department":[1,2],"main_department":2}]}`)
			} else {
				fmt.Fprint(w, `{"errcode":60011,"errmsg":"private-upstream-text"}`)
			}
		case "/user/get":
			if q.Get("userid") != "Jane" {
				t.Error("wrong user")
			}
			fmt.Fprint(w, `{"errcode":0,"userid":"Jane","department":[2]}`)
		default:
			t.Error("unexpected route")
		}
	}))
	defer srv.Close()
	conn := newConnection(settings{Tenant: "a", Corp: "corp"}, "test")
	conn.endpoint = srv.URL
	ctx := context.Background()
	ds, err := conn.Departments(ctx)
	if err != nil || len(ds) != 2 || ds[0].ParentID != 1 || ds[1].Name != "Root" {
		t.Fatal(ds, err)
	}
	users, err := conn.DepartmentMembers(ctx, 2)
	if err != nil || len(users) != 1 || users[0].MainDepartment != 2 || len(users[0].Departments) != 2 {
		t.Fatal(users, err)
	}
	if u, err := conn.Member(ctx, "Jane"); err != nil || u.UserID != "Jane" {
		t.Fatal(u, err)
	}
	if _, err := conn.DepartmentMembers(ctx, 1); !errors.Is(err, ErrRejected) || strings.Contains(err.Error(), denied) {
		t.Fatal("unsafe error", err)
	}
	if conn.CorpKey() != newConnection(settings{Tenant: "a", Corp: "corp", Agent: "new"}, "rotated").CorpKey() || conn.CorpKey() == newConnection(settings{Tenant: "b", Corp: "corp"}, "test").CorpKey() {
		t.Fatal("corporation scope")
	}
}
