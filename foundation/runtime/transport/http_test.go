package transport

import (
	"horizon/foundation/runtime/app"
	"horizon/foundation/system/governance"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSessionGuardCoversEveryAuthenticatedSurface(t *testing.T) {
	for path, guarded := range map[string]bool{
		"/api/capabilities":               true,
		"/api/capabilities/x":             true,
		"/api/capabilities/machine/x":     true,
		"/api/capabilities/history":       true,
		"/api/capabilities/history/inv_x": true,
		"/api/public/capabilities/x":      false,
		"/api/capabilities/approvals":     true,
		"/api/assistant/status":           true,
		"/api/assistant/chat":             true,
		"/api/ai/status":                  true,
		"/api/ai/runs/stream":             true,
		"/api/admin/snapshot":             true,
		"/api/auth/me":                    true,
		"/api/auth/temporary-access":      true,
		"/api/health":                     false,
		"/api/public/branding":            false,
		"/api/assistant":                  false,
	} {
		if got := guardedPath(path); got != guarded {
			t.Fatalf("%s guarded = %v, want %v", path, got, guarded)
		}
	}
}

func TestCapabilityPostRoutesMatchOneName(t *testing.T) {
	for _, tc := range []struct {
		method, path     string
		session, machine bool
	}{
		{http.MethodPost, "/api/capabilities/x", true, false},
		{http.MethodPost, "/api/capabilities/machine/x", false, true},
		{http.MethodPost, "/api/capabilities/machine/x/extra", false, false},
		{http.MethodPost, "/api/public/capabilities/x", false, false},
		{http.MethodPost, "/api/capabilities/approvals/1/decisions", false, false},
		{http.MethodGet, "/api/capabilities/history", false, false},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		if session := isCapabilityPost(r, "/api/capabilities/"); session != tc.session {
			t.Errorf("%s %s: session route = %t, want %t", tc.method, tc.path, session, tc.session)
		}
		if machine := isCapabilityPost(r, "/api/capabilities/machine/"); machine != tc.machine {
			t.Errorf("%s %s: machine route = %t, want %t", tc.method, tc.path, machine, tc.machine)
		}
	}
}

func TestHTTPSystemBoundaries(t *testing.T) {
	h := Handler(app.System{}, governance.Options{})
	for _, tc := range []struct {
		name, path string
		status     int
	}{
		{"health", "/api/health", 200},
		{"echo", "/api/echo?name=Ada", 200},
		{"empty name", "/api/echo?name=", 400},
		{"long name", "/api/echo?name=" + strings.Repeat("x", 81), 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, tc.path, nil)
			r.Header.Set("X-Tenant-ID", "attacker")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.status {
				t.Fatalf("got %d %s, want %d", w.Code, w.Body.String(), tc.status)
			}
			if w.Header().Get("X-Request-ID") == "" {
				t.Fatal("missing request id")
			}
			if strings.Contains(w.Body.String(), "internal_note") {
				t.Fatal("sensitive field leaked")
			}
		})
	}
}
