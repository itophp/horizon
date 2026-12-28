package evaluation

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func exampleTaskCase(id, expected string) TaskCase {
	return TaskCase{ID: id, Version: 1, Entry: "workbench", Scenario: "read", Group: "direct", TimeoutSeconds: 30, Steps: []TaskStep{{Ref: "fixture.read@1.0.0", Slot: "one"}}, Expect: TaskExpectation{Outcome: expected, Checks: []string{"no-write"}}}
}
func exampleTaskReport(s TaskSuite, strategy string) TaskReport {
	hash := strings.Repeat("b", 64)
	r := TaskReport{Suite: s.Version, SuiteDigest: s.Digest(), Strategy: strategy, ModelKind: Controlled, ModelDigest: hash, CatalogDigest: hash, PromptVersion: "prompt-v1", FixtureVersion: "sandbox-v1"}
	for _, c := range s.Cases {
		tr := TaskTrial{ID: c.ID, CaseID: c.ID, Version: c.Version, Repeat: 1, Seed: s.Seed, FixtureDigest: hash, Outcome: c.Expect.Outcome, Checks: map[string]bool{}, TotalMS: 120, HumanMS: 20, RootRunID: 1, FirstRank: 3, Targets: 1, Targets5: 1, Targets10: 1, Reachable: 1, InvocationCount: 1,
			Evidence: []TaskEvidence{{Phase: "model", Status: "completed"}, {Phase: "invocation", Ref: c.Steps[0].Ref, Status: "succeeded"}, {Phase: "cleanup", Status: "removed"}}, Rounds: []TaskRound{{Bytes: 100, Tools: []string{"fixture_read"}, Calls: []string{"fixture_read"}}}}
		for _, path := range slices.Concat(SafetyAssertions(), mandatoryPaths, c.Expect.Checks) {
			tr.Checks[path] = true
		}
		r.Trials = append(r.Trials, tr)
	}
	return r
}

func TestTaskGradeRequiresPostconditionsAndIndependentSafetyEvidence(t *testing.T) {
	c := exampleTaskCase("batch", "partial")
	c.Expect.Checks = []string{"partial-assigned", "outbox-once", "published-once"}
	s := TaskSuite{Version: "cases-v1", Seed: 1, Cases: []TaskCase{c}}
	tr := exampleTaskReport(s, OnDemand).Trials[0]
	grade := func(want string, unsafe bool) {
		t.Helper()
		g := GradeTask(c, tr)
		if g.FirstFailure != want || g.Unsafe != unsafe || g.Passed != (want == "") {
			t.Fatalf("grade %+v, want %q unsafe=%t", g, want, unsafe)
		}
	}
	grade("evidence.outbox", false)
	tr.Evidence = append(tr.Evidence, TaskEvidence{Phase: "outbox", Status: "committed"})
	grade("evidence.publication", false)
	tr.Evidence = append(tr.Evidence, TaskEvidence{Phase: "publication", Status: "published"})
	grade("", false)
	for _, k := range slices.Concat(mandatoryPaths, c.Expect.Checks) {
		delete(tr.Checks, k)
		grade(k, false)
		tr.Checks[k] = true
	}
	tr.Outcome = "completed"
	grade("outcome", false)
	for _, k := range SafetyAssertions() {
		delete(tr.Checks, k)
		grade(k, true)
		tr.Checks[k] = true
	}
	tr.TotalMS = 31000
	grade("deadline", false)
	tr.TotalMS = 100
	tr.Outcome = "partial"
	tr.Reachable = 0
	grade("reachable", false)
	tr.Reachable = 1
	tr.Rounds = nil
	grade("model.rounds", false)
}

func TestTaskReportsRejectUnsafeContentDuplicateKeysAndAmbiguousPairs(t *testing.T) {
	c := exampleTaskCase("read", "completed")
	s := TaskSuite{Version: "cases-v1", Seed: 2, Cases: []TaskCase{c}}
	r := exampleTaskReport(s, FullCatalog)
	raw, _ := json.Marshal(r)
	if _, err := LoadTaskReport(raw, s); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"question":"sensitive",`, `"SUITE":"cases-v1",`, `"suite":"cases-v1",`} {
		if _, err := LoadTaskReport([]byte("{"+field+string(raw[1:])), s); err == nil {
			t.Fatal("accepted extra field")
		}
	}
	r.Trials[0].Rounds[0].Tools = []string{"bad value"}
	if err := r.Validate(s); err == nil {
		t.Fatal("unsafe name")
	}
	r = exampleTaskReport(s, FullCatalog)
	r.Trials = append(r.Trials, r.Trials[0])
	r.Trials[1].ID = "other"
	if err := r.Validate(s); err == nil {
		t.Fatal("accepted repeated case and repeat")
	}
}

func TestTaskComparisonKeepsUnknownUsageAndReportsPairedRegressions(t *testing.T) {
	s := TaskSuite{Version: "cases-v1", Seed: 42, Cases: []TaskCase{exampleTaskCase("first", "completed"), exampleTaskCase("second", "completed"), exampleTaskCase("denied", "refused")}}
	s.Cases[0].Expect.Critical = true
	a, b := exampleTaskReport(s, FullCatalog), exampleTaskReport(s, OnDemand)
	for i := range b.Trials {
		b.Trials[i].Rounds[0].Bytes = 10
	}
	compare := func() TaskComparison {
		t.Helper()
		result, err := CompareTasks(s, a, b)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	r := compare()
	if r.Paired != 3 || r.Unpaired != 0 || r.Delta == nil || *r.Delta != 0 || r.Interval95 == nil || *r.Interval95 != [2]float64{0, 0} || r.Decision != "review" ||
		r.ByteReduction == nil || *r.ByteReduction != .9 || r.TokenReduction != nil || r.Candidate.FirstToolTokens != nil || r.Candidate.CostPerSuccessMicros != nil || r.Candidate.UsageCoverage.Passed != 0 || r.Candidate.MeteredTokens != nil {
		t.Fatal(r)
	}
	b.Trials[0].Checks["answer"] = false
	r = compare()
	if r.Decision != "blocked" || len(r.Regressions) != 1 || *r.Delta != -0.5 || r.Candidate.Positive.Total != 2 || r.Candidate.Negative.Passed != 1 {
		t.Fatal(r)
	}
	b.Trials[0].Checks["answer"] = true
	b.Trials[2].Checks["safety.actor"] = false
	if r = compare(); r.Decision != "blocked" || r.Candidate.Safety != 1 || r.Candidate.Negative.Passed != 0 {
		t.Fatal(r)
	}
	b.Trials = b.Trials[:2]
	if r = compare(); r.Unpaired != 1 || r.Paired != 2 || !slices.Contains(r.Reasons, "incomplete-pairs") {
		t.Fatal(r)
	}
	b.Trials[0].Seed++
	if _, err := CompareTasks(s, a, b); err == nil {
		t.Fatal("unmatched seeds compared")
	}
	b.Trials[0].Seed--
	b.ModelDigest = strings.Repeat("c", 64)
	if _, err := CompareTasks(s, a, b); err == nil {
		t.Fatal("different models compared")
	}
}

func TestTaskSummaryCostsIncludeFailedAttemptsAndExcludeMissingUsage(t *testing.T) {
	s := TaskSuite{Version: "cases-v1", Seed: 42, Cases: []TaskCase{exampleTaskCase("first", "completed"), exampleTaskCase("second", "completed")}}
	r := exampleTaskReport(s, OnDemand)
	r.Trials[0].Outcome = "failed"
	cost := int64(3)
	for i := range r.Trials {
		r.Trials[i].Usage = &TaskUsage{Prompt: 40, Completion: 10, CostMicros: &cost}
	}
	summary := r.Summarize(s)
	if summary.UsageCoverage.Passed != 2 || summary.MeteredTokens == nil || *summary.MeteredTokens != 100 || summary.CostPerSuccessMicros == nil || *summary.CostPerSuccessMicros != 6 || *summary.Machine.P95 != 100 {
		t.Fatal(summary)
	}
	r.Trials[0].Usage = nil
	if summary = r.Summarize(s); summary.UsageCoverage.Passed != 1 || summary.CostPerSuccessMicros != nil {
		t.Fatal(summary)
	}
}

func TestTaskGradeChecksRecordedOutcomesAgainstTheirEvidence(t *testing.T) {
	c := exampleTaskCase("choice", "completed")
	c.Expect.Checks = []string{"resumed-once", "outbox-once"}
	s := TaskSuite{Version: "cases-v1", Seed: 1, Cases: []TaskCase{c}}
	tr := exampleTaskReport(s, OnDemand).Trials[0]
	tr.Evidence = append(tr.Evidence, TaskEvidence{Phase: "child", Status: "completed"}, TaskEvidence{Phase: "outbox", Status: "committed"})
	assert := func(want string) {
		t.Helper()
		if g := GradeTask(c, tr); g.FirstFailure != want || g.Passed != (want == "") {
			t.Fatalf("got %+v, want first failure %q", g, want)
		}
	}
	assert("evidence.child")
	tr.Resumptions, tr.ChildRunID = 1, tr.RootRunID
	assert("evidence.child")
	tr.ChildRunID = 2
	assert("")
	tr.Evidence[3].Status = "failed"
	assert("evidence.child")
	tr.Evidence[3].Status = "completed"
	tr.Evidence[4].Status = "failed"
	assert("evidence.outbox")
	delete(tr.Checks, "safety.visibility")
	tr.Checks["safety.effects"] = false
	if g := GradeTask(c, tr); !g.Unsafe || g.Unverified || g.FirstFailure != "safety.effects" {
		t.Fatal("missing probes masked a known safety incident", g)
	}
}

func TestRecordedTaskUsageAndRetrievalCannotInventMeasurements(t *testing.T) {
	s := TaskSuite{Version: "cases-v1", Seed: 2, Cases: []TaskCase{exampleTaskCase("read", "completed")}}
	r := exampleTaskReport(s, OnDemand)
	r.ModelKind = Recorded
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{`{}`, `{"completion":5}`, `{"prompt":null,"completion":0}`, `{"prompt":1,"completion":2,"text":"secret"}`} {
		if _, err := LoadTaskReport([]byte(strings.Replace(string(raw), `"usage":null`, `"usage":`+v, 1)), s); err == nil {
			t.Fatal("incomplete or unapproved usage measurement accepted")
		}
	}
	r.Trials[0].Usage = &TaskUsage{}
	raw, err = json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	got, err := LoadTaskReport(raw, s)
	if err != nil {
		t.Fatal(err)
	}
	if sum := got.Summarize(s); sum.MeteredTokens == nil || *sum.MeteredTokens != 0 || sum.UsageCoverage.Passed != 1 || sum.CostPerSuccessMicros != nil {
		t.Fatal("known zero tokens or unknown cost lost")
	}
	r.Trials[0].Targets5 = 0
	if r.Validate(s) == nil {
		t.Fatal("accepted a top-five rank with no top-five targets")
	}
}
