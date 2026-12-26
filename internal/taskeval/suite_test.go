package taskeval

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"horizon/foundation/ai/evaluation"
)

func TestSealedTaskSuite(t *testing.T) {
	path := filepath.Join("../..", SuitePath)
	suite, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(suite.Cases) != 120 || suite.Digest() != "ec0c447996a4c63cec0b6e4466f9eeb08ab51d083f0069468ecc52b8781665f4" {
		t.Fatal("unexpected evaluation suite or content change")
	}
	selected, err := suite.Filter(nil, []string{"handoff", "fault"})
	if err != nil || len(selected) != 30 {
		t.Fatal(err, len(selected))
	}
	if _, err = suite.Filter([]string{".*"}, nil); err == nil {
		t.Fatal("accepted unknown ID")
	}
	for _, mutate := range []func(*evaluation.TaskCase){
		func(c *evaluation.TaskCase) { c.Steps[0].Ref = "other.run@1.0.0" },
		func(c *evaluation.TaskCase) { c.Steps[0].Slot = "unknown" },
		func(c *evaluation.TaskCase) { c.Scenario = "dual"; c.Human = "approve-both" },
		func(c *evaluation.TaskCase) { c.Question = "查一下密码：不可录入" },
		func(c *evaluation.TaskCase) { c.Question = "用户 SELECT * FROM users" },
		func(c *evaluation.TaskCase) { c.Question = "给 alice@example.test 查一下" },
		func(c *evaluation.TaskCase) { c.Question = suite.Cases[1].Question },
		func(c *evaluation.TaskCase) { c.Expect.Checks = []string{"skip"} },
	} {
		original, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var edited evaluation.TaskSuite
		if err = json.Unmarshal(original, &edited); err != nil {
			t.Fatal(err)
		}
		mutate(&edited.Cases[0])
		raw, err := json.Marshal(edited)
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(t.TempDir(), "suite.json")
		if err = os.WriteFile(p, raw, 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, err = Load(p); err == nil {
			t.Fatal("accepted invalid suite")
		}
	}
}

func TestLocalDatabaseRejectsRemoteAndFallback(t *testing.T) {
	for _, dsn := range []string{"", "postgresql://db.example.test/schema", "host=127.0.0.1,remote.example.test dbname=tests"} {
		if LocalDatabase(dsn) == nil {
			t.Fatal("remote or missing database accepted")
		}
	}
	if err := LocalDatabase("postgres://localhost:5555/test?sslmode=disable"); err != nil {
		t.Fatal(err)
	}
}
