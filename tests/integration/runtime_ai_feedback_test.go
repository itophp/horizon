//go:build integration

package tests

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"horizon/deployment"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/audit"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/runtime/app"
	runtimeModule "horizon/foundation/system/applicationruntime"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

func TestRuntimeAIComponentFeedbackScopesAndAdoption(t *testing.T) {
	handler, pool, rootAccount := iamFixture(t)
	root := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	call := func(name string, input map[string]any, key string) map[string]any {
		t.Helper()
		result := invokeCapability(t, root, name, map[string]any{"input": input, "idempotencyKey": key})
		if result.Status != "succeeded" {
			t.Fatal(name, result)
		}
		return result.Data.(map[string]any)
	}
	const plugin = "com.horizon.projects"
	installation := call("application.runtime.installation.get", map[string]any{"pluginId": plugin}, "")["installation"].(map[string]any)
	if installation["version"] != "2.0.4" {
		call("application.runtime.installation.upgrade", map[string]any{
			"pluginId": plugin, "version": "2.0.4", "revision": installation["revision"],
		}, "ai-component-observation-upgrade")
	}
	project := call("project.create", map[string]any{"code": "AI-OBS", "name": "Observation fixture"}, "ai-observation-project")
	published := call("application.runtime.resolve", map[string]any{"applicationId": "projects"}, "")
	ref := &contracts.RuntimeReference{
		ApplicationID: "projects", PageID: "project.detail",
		ApplicationVersion: published["applicationVersion"].(string), DefinitionDigest: published["definitionDigest"].(string),
		MetadataVersion: published["metadataVersion"].(string), InstallationRevision: int64(published["installationRevision"].(float64)),
		CatalogRevision: int64(published["catalogRevision"].(float64)),
	}
	iam := identity.New(pool, false)
	core := governance.New(pool, iam, governance.Options{EncryptionKey: []byte("01234567890123456789012345678901")})
	registration := deployment.WithPlugins(core, deployment.BuiltinPlugins(core))
	const modelName = "component-evaluation-fixture"
	const privateDraft = "Prepare the synthetic release checklist"
	runtime := &runtimeModule.Module{GenerateAI: func(ctx context.Context, instruction, data string) (string, error) {
		gateway.ObserveAIModel(ctx, modelName, "fixture-policy-v1")
		input, output := 19, 7
		gateway.ObserveAIModelResult(ctx, 12*time.Millisecond, &input, &output, true)
		if strings.Contains(instruction, "suggestions") && strings.Contains(data, privateDraft) {
			return `{"suggestions":[{"field":"description","value":"Prepare the synthetic release checklist."}]}`, nil
		}
		return `{"summary":"The available inputs do not establish a risk.","label":"insufficient"}`, nil
	}}
	catalog := registry.New((app.CapabilityModules{Core: core, Runtime: runtime, Registration: registration}).Entries())
	if err := catalog.Err(); err != nil {
		t.Fatal(err)
	}
	iam.BindAuthorizationCatalog(catalog)
	g := gateway.New(gateway.Options{
		Registry: catalog, Identity: iam, Pool: pool, Audit: audit.NewStore(pool), RuntimeCheck: runtime.ValidateInvocation,
	})
	runtime.Invoke = func(ctx context.Context, name, version string, input contracts.Input, key string) (*contracts.Result, error) {
		return g.Invoke(ctx, gateway.Request{Name: name, Version: version, Input: input, IdempotencyKey: key})
	}
	principal, err := iam.PrincipalForTask(t.Context(), "tenant-a", rootAccount.ID)
	if err != nil {
		t.Fatal(err)
	}
	ctx := identity.WithPrincipal(t.Context(), principal)
	invoke := func(ctx context.Context, name string, input contracts.Input, key string, runtime *contracts.RuntimeReference) *contracts.Result {
		t.Helper()
		result, err := g.Invoke(ctx, gateway.Request{
			Name: name, Version: "1.0.0", Origin: contracts.OriginHumanUI,
			Input: input, Runtime: runtime, IdempotencyKey: key, CorrelationID: "component-evaluation-trace",
		})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return result
	}
	requireStatus := func(result *contracts.Result, status contracts.Status, code string) {
		t.Helper()
		if result.Status != status || result.ErrorCode != code {
			t.Fatalf("status=%s code=%s, want %s %s", result.Status, result.ErrorCode, status, code)
		}
	}
	inlineRef := map[string]any{
		"applicationId": ref.ApplicationID, "pageId": ref.PageID,
		"applicationVersion": ref.ApplicationVersion, "definitionDigest": ref.DefinitionDigest,
		"metadataVersion": ref.MetadataVersion, "installationRevision": ref.InstallationRevision, "catalogRevision": ref.CatalogRevision,
	}
	request := gateway.Request{Name: ar.AnalyzeCapability, Version: "1.0.0", Origin: contracts.OriginAgent,
		Input: contracts.Input{"runtime": inlineRef, "componentId": "project-ai-analysis", "sceneId": "schedule-risk", "recordId": project["id"]},
	}
	fromAgent, err := g.Invoke(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	requireStatus(fromAgent, contracts.StatusSucceeded, "")
	recorded := invoke(ctx, "application.runtime.ai.observations.list", contracts.Input{"componentKind": "detail"}, "", nil)
	requireStatus(recorded, contracts.StatusSucceeded, "")
	agentObservations := recorded.Data.(map[string]any)["items"].([]any)
	if len(agentObservations) != 1 || agentObservations[0].(map[string]any)["invocationId"] != fromAgent.InvocationID {
		t.Fatalf("the agent call did not attach its validated page information: %+v", agentObservations)
	}
	inlineRef["definitionDigest"] = strings.Repeat("0", 64)
	stale, err := g.Invoke(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	requireStatus(stale, contracts.StatusFailed, "conflict")
	form := invoke(ctx, ar.SuggestCapability, contracts.Input{
		"componentId": "project-tasks", "sceneId": "task.form", "recordId": project["id"], "mode": "create",
		"draft": map[string]any{"title": privateDraft},
	}, "", ref)
	requireStatus(form, contracts.StatusSucceeded, "")
	detail := invoke(ctx, ar.AnalyzeCapability, contracts.Input{
		"componentId": "project-ai-analysis", "sceneId": "schedule-risk", "recordId": project["id"],
	}, "", ref)
	requireStatus(detail, contracts.StatusSucceeded, "")
	const feedback = "application.runtime.ai.feedback.record"
	const observations = "application.runtime.ai.observations.list"
	applied := contracts.Input{"invocationId": form.InvocationID, "signal": "applied",
		"fields": []any{map[string]any{"field": "description", "outcome": "manual"}}}
	first := invoke(ctx, feedback, applied, "component-feedback-apply", nil)
	requireStatus(first, contracts.StatusSucceeded, "")
	repeated := invoke(ctx, feedback, applied, "component-feedback-apply", nil)
	if repeated.InvocationID != first.InvocationID {
		t.Fatal("feedback replay returned a different invocation")
	}
	requireStatus(invoke(ctx, feedback, contracts.Input{
		"invocationId": form.InvocationID, "signal": "applied",
		"fields": []any{map[string]any{"field": "title", "outcome": "manual"}},
	}, "component-feedback-unknown-field", nil), contracts.StatusFailed, "not_found")
	submitted := contracts.Input{"invocationId": form.InvocationID, "signal": "submitted",
		"submissionId": detail.InvocationID, "fields": []any{map[string]any{"field": "description", "outcome": "edited"}}}
	requireStatus(invoke(ctx, feedback, submitted, "component-feedback-unsaved", nil), contracts.StatusFailed, "not_found")
	task := invoke(ctx, "project.task.create", contracts.Input{
		"projectId": project["id"], "title": privateDraft, "description": "Edited release checklist",
	}, "component-evaluation-created", ref)
	requireStatus(task, contracts.StatusSucceeded, "")
	submitted["submissionId"] = task.InvocationID
	requireStatus(invoke(ctx, feedback, submitted, "component-feedback-saved", nil), contracts.StatusSucceeded, "")
	rating := contracts.Input{"invocationId": detail.InvocationID, "signal": "rating", "rating": "issue", "reason": "insufficient"}
	requireStatus(invoke(ctx, feedback, rating, "component-detail-rating", nil), contracts.StatusSucceeded, "")

	runs := invoke(ctx, observations, contracts.Input{"componentKind": "form", "applicationId": "projects"}, "", nil)
	requireStatus(runs, contracts.StatusSucceeded, "")
	items := runs.Data.(map[string]any)["items"].([]any)
	if len(items) != 1 {
		t.Fatal(items)
	}
	item := items[0].(map[string]any)
	if item["invocationId"] != form.InvocationID || item["model"] != modelName || item["manual"] != 1 || item["edited"] != 1 || item["completionTokens"] != int32(7) {
		t.Fatal(item)
	}
	raw, err := json.Marshal(runs.Data)
	if err != nil || strings.Contains(string(raw), privateDraft) {
		t.Fatal("raw AI content was returned in observability", err)
	}
	runs = invoke(ctx, observations, contracts.Input{"componentKind": "detail"}, "", nil)
	item = runs.Data.(map[string]any)["items"].([]any)[0].(map[string]any)
	if item["outcome"] != "insufficient" || item["rating"] != "issue" {
		t.Fatal(item)
	}
	if _, err := identity.Bootstrap(t.Context(), pool, "tenant-ai-feedback-other", "other-feedback-admin", "TestOnly!2026Secure"); err != nil {
		t.Fatal(err)
	}
	otherClient := loginTenantIAM(t, handler, "other-feedback-admin", "tenant-ai-feedback-other")
	other := invokeCapability(t, otherClient, observations, map[string]any{"input": map[string]any{}})
	if other.Status != "succeeded" || len(other.Data.(map[string]any)["items"].([]any)) != 0 {
		t.Fatal(other)
	}
	outside := invokeCapability(t, otherClient, feedback, map[string]any{"input": rating, "idempotencyKey": "component-other-feedback"})
	if outside.Status != "failed" || outside.ErrorCode != "not_found" {
		t.Fatal(outside)
	}

}
