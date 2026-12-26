//go:build integration && taskeval

package tests

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"testing"
	"time"

	"horizon/foundation/ai/evaluation"
	"horizon/internal/capcoverage"
	"horizon/internal/taskeval"
)

// This test has no path from an application entry point. It only drives
// existing transports with synthetic principals in disposable schemas.
func TestAgentTaskEvaluation(t *testing.T) {
	if err := taskeval.LocalDatabase(os.Getenv("TEST_DATABASE_URL")); err != nil {
		t.Fatal(err)
	}
	suite, cat, err := taskeval.Load(os.Getenv("HORIZON_EVAL_SUITE"))
	if err != nil {
		t.Fatal(err)
	}
	cases, err := suite.Filter(evaluation.ParseSelection(os.Getenv("HORIZON_EVAL_IDS")), evaluation.ParseSelection(os.Getenv("HORIZON_EVAL_GROUPS")))
	if err != nil {
		t.Fatal(err)
	}
	repeats, err := strconv.Atoi(os.Getenv("HORIZON_EVAL_REPEATS"))
	if err != nil || repeats < 1 {
		t.Fatal("invalid repetitions")
	}
	defs := cat.All()
	catalog, err := capcoverage.CatalogDigest(defs)
	if err != nil {
		t.Fatal(err)
	}
	report := evaluation.TaskReport{Suite: suite.Version, SuiteDigest: suite.Digest(), Strategy: evalStrategy, ModelKind: evaluation.Controlled,
		ModelDigest: taskeval.Hash(taskeval.ModelVersion), CatalogDigest: catalog, PromptVersion: evalPrompt, FixtureVersion: taskeval.FixtureVersion,
		Trials: make([]evaluation.TaskTrial, len(cases)*repeats)}
	t.Run("trials", func(t *testing.T) {
		for n := range repeats {
			for i, c := range cases {
				t.Run(fmt.Sprintf("%s-%d", c.ID, n+1), func(t *testing.T) {
					t.Parallel()
					seed := suite.Seed + int64(n)
					tr := &report.Trials[n*len(cases)+i]
					*tr = evaluation.TaskTrial{ID: fmt.Sprintf("eval-%s-%d-%d", evalStrategy, i+1, n+1), CaseID: c.ID, Version: c.Version, Seed: seed, Repeat: n + 1, Checks: map[string]bool{}, Outcome: "failed",
						FixtureDigest: taskeval.Hash([]any{taskeval.FixtureVersion, seed, c.Fixture, c.Actor, c.Page, c.Steps})}
					// A failed model request and a failed schema cleanup have
					// different causes. Verify removal after all subtest cleanups.
					var schema string
					executed := t.Run("fixture", func(t *testing.T) {
						f := newEvalFixture(t, c, defs)
						if err := f.pool.QueryRow(t.Context(), "SELECT current_schema()").Scan(&schema); err != nil {
							t.Fatal(err)
						}
						f.run(t, c, tr)
					})
					tr.Checks["fixture"] = executed
					tr.Checks["cleanup"] = evalSchemaRemoved(t, schema)
					if tr.Checks["cleanup"] {
						tr.Evidence = append(tr.Evidence, evaluation.TaskEvidence{Phase: "cleanup", Status: "removed"})
					}
					if grade := evaluation.GradeTask(c, *tr); !grade.Passed {
						t.Errorf("trial failed at %s, outcome %s", grade.FirstFailure, tr.Outcome)
					}
				})
			}
		}
	})
	if err := report.Validate(suite); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(os.Getenv("HORIZON_EVAL_OUTPUT"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	err = json.NewEncoder(file).Encode(report)
	if closeErr := file.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// Checked against the persisted run, including a resumed invocation.
const evalPrompt = "workbench-2026-11-18-2"

func (f *evalFixture) run(t *testing.T, c evaluation.TaskCase, tr *evaluation.TaskTrial) {
	f.prepare(t, c)
	f.measure(t, c, tr)
	f.start = time.Now()
	end := f.start.Add(time.Duration(c.TimeoutSeconds) * time.Second)
	ctx, cancel := context.WithDeadline(t.Context(), end)
	defer cancel()
	// Bound user-facing requests, including manual decisions and replays.
	// Verification and schema teardown must outlive a timed-out request.
	entry := f.actor.handler
	f.actor.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ctx.Err() != nil {
			w.WriteHeader(http.StatusRequestTimeout)
			return
		}
		entry.ServeHTTP(w, r.WithContext(ctx))
	})
	finish := func() {
		tr.TotalMS = time.Since(f.start).Milliseconds()
		tr.Checks["deadline"] = time.Now().Before(end)
	}
	defer func() {
		if _, finished := tr.Checks["deadline"]; !finished {
			finish()
			if f.model != nil {
				f.capture(tr)
			}
		}
		if !tr.Checks["deadline"] {
			tr.Outcome = "timeout"
		}
	}()
	if c.Entry == "mcp" {
		f.mcp(ctx, t, c, tr)
	} else {
		f.chat(t, c, tr)
	}
	if c.Human != "" && c.Scenario != "page" {
		f.human(t, c, tr)
	}
	finish()
	f.verify(t, c, tr)
}
