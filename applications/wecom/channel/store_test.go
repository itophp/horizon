package channel

import (
	"errors"
	"testing"
)

func TestWorkspaceSettings(t *testing.T) {
	values := map[string]string{"corpId": "corp", "agentId": "42", "secret": "not-real", "display.timezone": "Asia/Shanghai"}
	cfg, err := parseSettings("a", values)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := cfg.ForOrganization("a", 11)
	if err != nil || conn.Key() == "" || conn.Revision() != 1 || cfg.Timezone().String() != "Asia/Shanghai" {
		t.Fatal("binding", err)
	}
	if c, err := cfg.ForOrganization("a", 12); err != nil || c != conn {
		t.Fatal("unexpected organization routing")
	}
	if _, err := cfg.ForOrganization("b", 11); !errors.Is(err, ErrConnection) {
		t.Fatal("tenant isolation")
	}
	for _, key := range []string{"corpId", "agentId", "secret"} {
		before := values[key]
		values[key] = " "
		if _, err := parseSettings("a", values); !errors.Is(err, Issue(key)) {
			t.Fatal(key, err)
		}
		values[key] = before
	}
	values["agentId"] = "43"
	next, err := parseSettings("a", values)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := next.ForKey("a", conn.Key()); !errors.Is(err, ErrConnection) {
		t.Fatal("redirected old orders")
	}
}
