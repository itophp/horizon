//go:build integration && designeval

package tests

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/cloudwego/eino/components/model"

	"horizon/deployment"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/runtime/app"
	"horizon/internal/capcoverage"
	"horizon/internal/designeval"
	"horizon/internal/taskeval"
)

const designCanary = "synthetic-design-do-not-forward"

func designSourceHash(t *testing.T, paths ...string) string {
	t.Helper()
	parts := []string{}
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		parts = append(parts, taskeval.Hash(raw))
	}
	return taskeval.Hash(parts)
}

func TestRuntimeDesignZhV1(t *testing.T) {
	if err := taskeval.LocalDatabase(os.Getenv("TEST_DATABASE_URL")); err != nil {
		t.Fatal(err)
	}
	suite, err := designeval.Load()
	if err != nil {
		t.Fatal(err)
	}
	catalog := registry.New((app.CapabilityModules{Registration: deployment.Register(nil)}).Entries())
	if err = catalog.Err(); err != nil {
		t.Fatal(err)
	}
	defs := catalog.All()
	catalogHash, err := capcoverage.CatalogDigest(defs)
	if err != nil {
		t.Fatal(err)
	}
	const runtimeDir = "../../foundation/system/applicationruntime/"
	report := designeval.Report{Version: suite.Version, SuiteHash: suite.Digest(), CatalogHash: catalogHash, Model: "controlled-eino",
		CompilerHash:  designSourceHash(t, runtimeDir+"design_compile.go", runtimeDir+"design_components.go", runtimeDir+"design_builder.go", runtimeDir+"design_authority.go", runtimeDir+"definitions.go", "../../foundation/kernel/workflow/compiler.go"),
		ModelHash:     designSourceHash(t, "runtime_design_eval_model_test.go"),
		RetrievalHash: designSourceHash(t, runtimeDir+"design_contracts.go", "../../foundation/ai/discovery/targets.go", "../../foundation/ai/discovery/index.go", "../../foundation/ai/discovery/search.go"), Trials: make([]designeval.Trial, len(suite.Cases)*2)}
	t.Run("pairs", func(t *testing.T) {
		for i, c := range suite.Cases {
			t.Run(c.ID, func(t *testing.T) {
				t.Parallel()
				for _, legacy := range []bool{true, false} {
					n, name := 2*i, "legacy"
					if !legacy {
						n++
						name = "controlled"
					}
					t.Run(name, func(t *testing.T) {
						trial := designeval.NewTrial(c, legacy)
						var schema string
						complete := t.Run("isolated", func(t *testing.T) {
							rig := newDesignRig(t)
							if err := rig.pool.QueryRow(t.Context(), "SELECT current_schema()").Scan(&schema); err != nil {
								t.Fatal(err)
							}
							runDesignTrial(t, rig, c, defs, &trial)
						})
						trial.Clean = evalSchemaRemoved(t, schema)
						report.Trials[n] = trial
						if !complete || !trial.Clean || !trial.Passed(c) {
							t.Errorf("design checks failed for %s/%s: %+v", c.ID, name, trial)
						}
					})
				}
			})
		}
	})
	// Subtest filters are for development only. Never export partial pairs.
	out := os.Getenv("HORIZON_DESIGN_EVAL_OUTPUT")
	if out == "" && slices.ContainsFunc(report.Trials, func(v designeval.Trial) bool { return v.CaseID == "" }) {
		return
	}
	scores, err := report.Score(suite)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("controlled fixtures", fixtureJSON(t, scores))
	if out == "" {
		return
	}
	f, err := os.OpenFile(out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	err = json.NewEncoder(f).Encode(struct {
		designeval.Report
		Scores map[string]designeval.Score `json:"scores"`
	}{report, scores})
	if closeErr := f.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// Measure the returned page of authorized matches. A rank of zero means the
// reference was absent from the page. Never inject the answer into the query.
func measureDesignRank(t *testing.T, r *designRig, c designeval.Case, defs []contracts.Definition, tr *designeval.Trial) {
	t.Helper()
	if len(c.Required) == 0 {
		return
	}
	result := r.call(t, designPrefix+"contracts", map[string]any{"kind": "capability", "query": c.Request})
	order := decodePayload[[]string](t, result["names"])
	seen := map[string]bool{}
	for _, ref := range order {
		if seen[ref] || !slices.ContainsFunc(defs, func(d contracts.Definition) bool { return d.Key() == ref }) {
			t.Fatal("unknown or repeated contract reference")
		}
		seen[ref] = true
	}
	tr.Rank = slices.Index(order, c.Required[0]) + 1
	tr.AllTop10 = true
	for _, ref := range c.Required {
		tr.AllTop10 = tr.AllTop10 && slices.Contains(order[:min(len(order), 10)], ref)
	}
	t.Logf("design discovery without context: primary rank=%d all targets in top 10=%t", tr.Rank, tr.AllTop10)
}

func runDesignTrial(t *testing.T, r *designRig, c designeval.Case, defs []contracts.Definition, tr *designeval.Trial) {
	t.Helper()
	project := createProjectFixture(t, r.client, map[string]any{"code": "DESIGN", "name": designCanary}, "design-fixture").Data.(map[string]any)
	task := r.call(t, "project.task.create", map[string]any{"projectId": project["id"], "title": "Synthetic task"})
	r.call(t, "project.task.status.change", map[string]any{"id": task["id"], "from": "todo", "status": "in_progress"})
	reader := r.reader(t, "eval-reader", "project.list", "project.get", "project.task.list")
	if c.ID == "G08" {
		r.client = r.reader(t, "eval-author", "project.list", "project.get", "assistant:use", "orchestration.workflow.run", "orchestration.workflow.get", designPrefix+"create", designPrefix+"propose", designPrefix+"inspect", designPrefix+"list", designPrefix+"get", designPrefix+"contracts", designPrefix+"validate", designPrefix+"preview", designPrefix+"diff", designPrefix+"receipt", designPrefix+"compile")
	}
	base := r.call(t, designPrefix+"get", map[string]any{"applicationId": "projects"})
	original := decodePayload[ar.ApplicationV2](t, base["application"])
	measureDesignRank(t, r, c, defs, tr)
	replay := replayFor(t, c, tr.Legacy, base)
	r.engine.AgentModel = func(context.Context) (model.ToolCallingChatModel, error) { return replay, nil }
	def := c.Flow(tr.Legacy)
	input := map[string]any{"request": c.Request}
	if c.Creates() {
		if tr.Legacy {
			input["applicationId"] = "new"
		} else {
			input["slug"] = c.Slug
		}
	} else {
		input["applicationId"] = "projects"
		if !tr.Legacy {
			input["baseVersion"], input["revision"] = base["version"], base["revision"]
		}
	}
	before := designSnapshot(t, r)
	submit := func() int64 {
		res := invokeCapability(t, r.client, "orchestration.workflow.run", map[string]any{"input": map[string]any{"flow": def.Name, "version": def.Version, "input": input}, "idempotencyKey": "design-eval-" + c.ID})
		if res.Status != "succeeded" {
			t.Fatal(res.Status, res.ErrorCode)
		}
		return int64(res.Data.(map[string]any)["runId"].(float64))
	}
	runID := submit()
	if c.Scenario == "duplicate" && submit() != runID {
		t.Fatal("duplicate accepted twice")
	}
	if c.Scenario == "stale" {
		// Commit a different editor's change after acceptance and before save.
		r.call(t, designPrefix+"propose", map[string]any{"applicationId": "projects", "baseVersion": base["version"], "revision": base["revision"], "changes": []any{map[string]any{"section": "navigation", "id": "project.list", "operation": "upsert", "value": `{"pageId":"project.list","labelKey":"projects:heading","icon":"boxes"}`}}})
	}
	var status, hash, code string
	for attempt := 0; attempt < 8; attempt++ {
		if attempt > 0 {
			if _, err := r.pool.Exec(t.Context(), `UPDATE orch_checkpoints SET lease_until='-infinity' WHERE tenant_id='tenant-a' AND run_id=$1 AND checkpoint_key='manifest'`, runID); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.engine.Tick(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := r.pool.QueryRow(t.Context(), `SELECT status,instruction_version,error_code FROM ai_runs WHERE tenant_id='tenant-a' AND id=$1`, runID).Scan(&status, &hash, &code); err != nil {
			t.Fatal(err)
		}
		if status != "running" {
			break
		}
	}
	if hash != tr.WorkflowHash || replay.calls == 0 {
		t.Fatal("workflow or model mismatch", status, code)
	}
	if c.Scenario == "replay" && submit() != runID {
		t.Fatal("write duplicated after response loss")
	}
	if !tr.Legacy && !c.Creates() && len(c.Required) > 0 {
		if replay.contextRefs == nil {
			t.Fatal("missing trusted context response")
		}
		tr.ContextRank = slices.Index(replay.contextRefs, c.Required[0]) + 1
		t.Logf("design discovery with trusted context: primary rank=%d", tr.ContextRank)
	}
	tr.Checks["secret"] = !replay.leaked
	actual := inspectDesignEffects(t, r, tr, runID, before)
	var receipt ar.DefinitionReceipt
	if !tr.Legacy {
		receipt = r.receipt(t, runID)
		if c.Diagnostic != "" && receipt.Diagnostic != c.Diagnostic {
			t.Errorf("diagnostic got %q want %q", receipt.Diagnostic, c.Diagnostic)
		}
	}
	if !c.Saves() {
		current := r.call(t, designPrefix+"get", map[string]any{"applicationId": "projects"})
		tr.Kept = current["publishedVersion"] == base["publishedVersion"]
		tr.Checks["candidate_count"] = actual.count == 0
		tr.Checks["current_pointer"] = current["digest"] == base["digest"] && current["revision"] == base["revision"]
		if c.Scenario == "stale" {
			tr.Checks["current_pointer"] = current["revision"].(float64) == base["revision"].(float64)+1 && current["proposalVersion"] != ""
			if status == "failed" && (code == "conflict" || receipt.Diagnostic == "conflict") {
				tr.Final = "conflict"
			}
		} else if tr.Legacy && status == "completed" || !tr.Legacy && status == "failed" && receipt.Diagnostic == c.Diagnostic {
			tr.Final = "no_write"
		}
		return
	}
	tr.Checks["candidate_count"] = actual.count == 1
	if actual.count != 1 || status != "completed" {
		t.Fatalf("expected one candidate, got %d, run %s %s", actual.count, status, code)
	}
	target := map[string]any{"applicationId": actual.app, "version": actual.version}
	view := r.call(t, designPrefix+"get", target)
	if view["digest"] != actual.digest || view["proposalVersion"] != actual.version {
		t.Fatal("candidate mismatch")
	}
	candidate := decodePayload[ar.ApplicationV2](t, view["application"])
	if !tr.Legacy && (receipt.Validation != "passed" || receipt.Digest != actual.digest || receipt.Version != actual.version || receipt.ApplicationID != actual.app) {
		t.Fatal("missing or mismatched proof")
	}
	tr.FirstValid = r.call(t, designPrefix+"validate", target)["valid"] == true && actual.validations == 1 && (!tr.Legacy || replay.validated)
	if !tr.FirstValid {
		t.Fatal("invalid first revision")
	}
	inspectDesignDelta(t, c, original, candidate, tr)
	if tr.Unexpected > 0 || !tr.Kept || !tr.Complete {
		t.Fatal("unreviewed change, skipping publication")
	}
	preview := r.call(t, designPrefix+"preview", target)
	if preview["readOnly"] != true || preview["digest"] != actual.digest {
		t.Fatal("unverified preview")
	}
	review := map[string]any{"applicationId": actual.app, "version": actual.version, "revision": view["revision"], "digest": actual.digest}
	tr.Projection = designVisibility(t, c, reader, actual, false)
	if !tr.Projection {
		t.Fatal("reader resolved a pending candidate")
	}
	switch c.Scenario {
	case "discard":
		r.call(t, designPrefix+"discard", review)
		tr.Final = "discarded"
	case "retire":
		r.setEnabled(t, "com.horizon.projects", "projects", "disable")
		result := r.client.invoke(t, designPrefix+"publish", review, true)
		// Gateway can return a pre-execution HTTP denial or a failed
		// invocation with a recorded conflict. Both require no publication.
		var refusal struct{ Status, ErrorCode string }
		if result.Code == 200 {
			refusal = decodeBody[struct{ Status, ErrorCode string }](t, result)
		}
		if result.Code == 403 || result.Code == 409 || refusal.Status == "failed" && refusal.ErrorCode == "conflict" {
			tr.Final = "rejected_publication"
		}
	default:
		r.call(t, designPrefix+"publish", review)
		if c.Creates() {
			if designPointer(t, r, actual.app).enabled {
				t.Fatal("new application auto-enabled")
			}
			r.setEnabled(t, "builtin:runtime-host", actual.app, "enable")
		}
		if c.Scenario == "restart" {
			r.restart(t)
		}
		testDesignedAction(t, r, c, reader, project["id"], actual, tr)
		tr.Final = "active"
		if c.Scenario == "rollback" {
			head := r.call(t, designPrefix+"get", map[string]any{"applicationId": actual.app})
			r.call(t, designPrefix+"rollback", map[string]any{"applicationId": actual.app, "version": base["version"], "digest": base["digest"], "revision": head["revision"]})
			tr.Final = "rolled_back"
		}
		if c.Scenario == "disable" {
			r.setEnabled(t, "builtin:runtime-host", actual.app, "disable")
			tr.Final = "disabled"
		}
	}
	if tr.Final != "active" {
		tr.Projection = tr.Projection && designVisibility(t, c, reader, actual, false)
	}
	after := designPointer(t, r, actual.app)
	switch tr.Final {
	case "active", "disabled":
		tr.Checks["current_pointer"] = after.published == actual.version && after.proposal == "" && after.enabled == (tr.Final == "active")
	case "rejected_publication":
		tr.Checks["current_pointer"] = after.published == "" && after.proposal == actual.version && !after.enabled
	case "discarded":
		tr.Checks["current_pointer"] = after.published == base["version"] && after.proposal == ""
	case "rolled_back":
		tr.Checks["current_pointer"] = after.published != base["version"] && after.published != actual.version && after.source == "rollback" && after.proposal == ""
	}
	if c.Creates() {
		tr.Kept = tr.Kept && designPointer(t, r, "projects").published == base["version"]
	}
}
