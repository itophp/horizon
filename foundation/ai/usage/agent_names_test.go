package usage

import (
	"slices"
	"strings"
	"testing"
	"time"

	"horizon/foundation/ai/configuration"
	"horizon/internal/repository/dbgen"
)

func TestUsageNamesAreVersionAndScopeSpecific(t *testing.T) {
	names := usageNames{versions: map[string]configuration.PublishedAgentOption{
		"support@1": {Ref: "support@1", Name: "Initial service"},
		"support@2": {Ref: "support@2", Name: "Private workflow", SceneOnly: true},
		"old@1":     {Ref: "old@1", Name: "old"},
	}}
	for _, tc := range []struct{ id, version, origin, source, name, status string }{
		{"support", "1", "component", "", "Initial service", "published"},
		{"support", "1.0.0", "component", "", "", "unverified"},
		{"support", "2", "workflow", "binding", "", "restricted"},
		{"old", "1", "component", "", "", "unverified"},
		{"workspace_agent", "2026-11-18.2", "workbench", "", "", "builtin"},
		{"analysis/check", "1.0.0", "workflow", "", "", "workflow"},
		{"", "", "knowledge", "", "", "unrecorded"},
		{"", "", "knowledge", "direct", "", "direct"},
	} {
		out := names.rowOutput(dbgen.AiModelUsage{Agent: tc.id, AgentVersion: tc.version, Origin: tc.origin, AgentSource: tc.source})
		name, _ := out["agentName"].(string)
		if name != tc.name || out["agentNameStatus"] != tc.status {
			t.Fatalf("%+v resolved as %v", tc, out)
		}
		if tc.source == "" && out["agentSource"] != nil || out["purpose"] != nil {
			t.Fatalf("inferred unrecorded attribution: %v", out)
		}
		if tc.status == "restricted" && out["agent"] != "" {
			t.Fatal("restricted agent ID exposed")
		}
	}
	exclusions := names.excludedRefs()
	if !slices.Contains(exclusions, "support@1") || !slices.Contains(exclusions, "support@2") || slices.Contains(exclusions, "old@1") {
		t.Fatalf("verified and restricted versions must be excluded before pagination: %+v", exclusions)
	}
	private := dbgen.AiModelUsage{Agent: "support", AgentVersion: "2", Origin: "workflow", AgentSource: "binding"}
	csv, err := names.exportRows([]dbgen.AiModelUsage{private}, time.UTC)
	if err != nil || strings.Contains(csv["csv"].(string), "support") || strings.Contains(csv["csv"].(string), "Private workflow") {
		t.Fatalf("private Agent identifier or name leaked in export: %v", err)
	}
	run := map[string]any{"dimension": "workflow:7", "runAgent": "support"}
	names.bucket(run, dbgen.AIModelUsageBucketsRow{RunAgent: "support", AgentCount: 1, VersionCount: 2, Requests: 3, LabelVersion: "2"}, "run")
	if run["agentNameStatus"] != "multiple" || run["runAgent"] != nil || run["agentName"] != nil || run["dimension"] != "workflow:7" {
		t.Fatalf("mixed-version run incorrectly projected a private identity: %+v", run)
	}
	names.admin = true
	if name, status := names.label("support", "2", "workflow", "binding"); name != "Private workflow" || status != "published" {
		t.Fatalf("administrator did not receive the exact version label: %s %s", name, status)
	}
}
