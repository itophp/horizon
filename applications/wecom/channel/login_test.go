package channel

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestLoginAuthorization(t *testing.T) {
	c := newConnection(settings{Corp: "corp", Agent: "77"}, "private-secret")
	u, err := c.AuthorizationURL("https://mobile.example:8443", "mystate")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(u)
	if err != nil || parsed.Host != "open.weixin.qq.com" || parsed.Fragment != "wechat_redirect" || strings.Contains(u, "private-secret") {
		t.Fatal("invalid authorization address")
	}
	q := parsed.Query()
	for k, v := range map[string]string{"agentid": "77", "appid": "corp", "scope": "snsapi_base", "state": "mystate", "response_type": "code", "redirect_uri": "https://mobile.example:8443/login/wecom/callback"} {
		if q.Get(k) != v {
			t.Error(k)
		}
	}
	for _, origin := range []string{"", "http://mobile.example", "https://u@host", "https://m.example/other", "https://m.example?bad=yes"} {
		if _, err := c.AuthorizationURL(origin, "x"); err == nil {
			t.Error("accepted unsafe origin")
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gettoken" {
			fmt.Fprint(w, `{"errcode":0,"access_token":"secret-token","expires_in":7200}`)
			return
		}
		if r.URL.Path != "/auth/getuserinfo" || r.URL.Query().Get("access_token") != "secret-token" {
			t.Error("invalid request")
		}
		switch r.URL.Query().Get("code") {
		case "ok":
			fmt.Fprint(w, `{"errcode":0,"userid":"Alice","user_ticket":"unused"}`)
		case "guest":
			fmt.Fprint(w, `{"errcode":0,"openid":"untrusted"}`)
		case "foreign":
			fmt.Fprint(w, `{"errcode":0,"userid":"corp/Alice"}`)
		default:
			fmt.Fprint(w, `{"errcode":40029,"errmsg":"secret-token"}`)
		}
	}))
	defer server.Close()
	c.endpoint = server.URL
	if sub, err := c.LoginSubject(t.Context(), "ok"); err != nil || sub != "alice" {
		t.Fatalf("login failed: %v", err)
	}
	for _, bad := range []string{"guest", "foreign", "replayed", "", strings.Repeat("x", 513)} {
		if sub, err := c.LoginSubject(t.Context(), bad); err == nil || sub != "" || strings.Contains(err.Error(), "secret-token") {
			t.Fatal("expected redacted denial")
		}
	}
}
