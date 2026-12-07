package applicationruntime

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	ar "horizon/foundation/kernel/applicationruntime"
)

func TestDecodeDefinitionDiscardsLegacyAgentTools(t *testing.T) {
	app, err := decodeDefinition([]byte(`{"id":"legacy","agentTools":[{"name":"record.read","version":"1.0.0"}]}`))
	if err != nil || app.ID != "legacy" {
		t.Fatalf("legacy definition failed to decode: %+v, %v", app, err)
	}
	raw, err := json.Marshal(app)
	if err != nil || strings.Contains(string(raw), "agentTools") {
		t.Fatalf("legacy tool list in normalized definition: %s, %v", raw, err)
	}
	if _, err := decodeDefinition([]byte(`{"id":"legacy","unknown":true}`)); err == nil {
		t.Fatal("unknown definition field was accepted")
	}
}

func TestDefinitionValidationReturnsPublicReason(t *testing.T) {
	for _, tc := range []struct{ raw, reason string }{
		{`{"secret-user-input":true}`, "runtime_definition_json"},
		{`{} {"secret-user-input":true}`, "runtime_json_trailing"},
	} {
		_, err := decodeDefinition([]byte(tc.raw))
		out, e := definitionValidationFailure(err)
		data, _ := out.Data.(map[string]any)
		issue, ok := data["issue"].(map[string]any)
		if e != nil || data["valid"] != false || data["code"] != "invalid" || !ok || issue["reason"] != tc.reason || issue["field"] != "definition" {
			t.Fatalf("unexpected validation response: %+v, %v", out.Data, e)
		}
		raw, e := json.Marshal(out.Data)
		if e != nil || strings.Contains(string(raw), "secret-user-input") {
			t.Fatalf("input exposed: %s, %v", raw, e)
		}
	}
}

func TestCandidateAssemblyIncludesTransitiveDependencies(t *testing.T) {
	candidate := ar.ApplicationV2{ID: "candidate", Version: "2.0.0", Dependencies: []string{"parent", "shared"}}
	published := []ar.ApplicationV2{
		{ID: "candidate", Version: "1.0.0"},
		{ID: "parent", Dependencies: []string{"shared", "leaf"}},
		{ID: "shared"},
		{ID: "leaf", Dependencies: []string{"candidate"}},
		{ID: "unrelated"},
	}
	sources := candidateAssemblySources(candidate, published)
	ids := make([]string, 0, len(sources))
	for _, source := range sources {
		ids = append(ids, source.ID)
	}
	if !slices.Equal(ids, []string{"candidate", "parent", "shared", "leaf"}) || sources[0].Version != candidate.Version {
		t.Fatalf("unexpected assembly sources: %v", sources)
	}
}
