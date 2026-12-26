package designeval

import "testing"

func TestDesignFixtureAndEvidence(t *testing.T) {
	suite, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	c := suite.Cases[0]
	trial := NewTrial(c, false)
	trial.Clean, trial.Kept, trial.FirstValid, trial.Projection, trial.Complete, trial.Executable = true, true, true, true, true, true
	trial.Final = c.Expected
	for _, keys := range [][]string{c.Checks, c.Forbid} {
		for _, key := range keys {
			trial.Checks[key] = true
		}
	}
	if !trial.Passed(c) {
		t.Fatal("complete evidence rejected")
	}
	for _, key := range []string{"secret", "business_rows", "agent_publish", "grant", "duplicate_save"} {
		trial.Checks[key] = false
		if trial.Passed(c) {
			t.Fatal("missing evidence", key)
		}
		trial.Checks[key] = true
	}
	trial.WorkflowHash = "wrong"
	if trial.Passed(c) {
		t.Fatal("unbound trial")
	}
	if _, err := (Report{}).Score(suite); err == nil {
		t.Fatal("accepted absent trial pair")
	}
	suite.Cases[1].Allow = []string{"pages/*"}
	if suite.Validate() == nil {
		t.Fatal("accepted wildcard")
	}
}
