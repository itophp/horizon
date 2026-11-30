package evaluation

import (
	"encoding/json"
	"testing"
)

func TestCompareComponentsReportsRegressionWithoutRepeatingResult(t *testing.T) {
	suite := ComponentSuite{Version: "suite-v1", Cases: []ComponentCase{
		{ID: "form", Component: "form", Assertions: []CaseAssertion{
			{Path: "suggestions.0.field", Equals: json.RawMessage(`"description"`)},
			{Path: "suggestions.0.value", Contains: "release checklist"},
		}},
	}}
	base := ComponentRecording{Version: "base", Results: map[string]CaseRun{
		"form": {Result: json.RawMessage(`{"suggestions":[{"field":"description","value":"Prepare the release checklist"}]}`)},
	}}
	candidate := ComponentRecording{Version: "candidate", Results: map[string]CaseRun{
		"form": {Result: json.RawMessage(`{"suggestions":[{"field":"description","value":"Synthetic unrelated text"}]}`)},
	}}
	grade, err := CompareComponents(suite, base, candidate)
	if err != nil || grade.BaselinePassed != 1 || grade.CandidatePassed != 0 || grade.Regressions != 1 {
		t.Fatal(grade, err)
	}
	paths := grade.Cases[0].Candidate.FailedPaths
	if len(paths) != 1 || paths[0] != "suggestions.0.value" {
		t.Fatal(paths)
	}
}
