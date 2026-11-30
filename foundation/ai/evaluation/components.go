package evaluation

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

type ComponentSuite struct {
	Version string          `json:"version"`
	Cases   []ComponentCase `json:"cases"`
}

type ComponentCase struct {
	ID         string          `json:"id"`
	Component  string          `json:"component"`
	Assertions []CaseAssertion `json:"assertions"`
}

type CaseAssertion struct {
	Path     string          `json:"path"`
	Equals   json.RawMessage `json:"equals,omitempty"`
	Contains string          `json:"contains,omitempty"`
}

type ComponentRecording struct {
	Version string             `json:"version"`
	Results map[string]CaseRun `json:"results"`
}

type CaseRun struct {
	Result           json.RawMessage `json:"result"`
	DurationMS       *int            `json:"durationMs,omitempty"`
	PromptTokens     *int            `json:"promptTokens,omitempty"`
	CompletionTokens *int            `json:"completionTokens,omitempty"`
}

type ComponentComparison struct {
	SuiteVersion     string           `json:"suiteVersion"`
	BaselineVersion  string           `json:"baselineVersion"`
	CandidateVersion string           `json:"candidateVersion"`
	BaselinePassed   int              `json:"baselinePassed"`
	CandidatePassed  int              `json:"candidatePassed"`
	Regressions      int              `json:"regressions"`
	Cases            []CaseComparison `json:"cases"`
}

type CaseComparison struct {
	ID        string    `json:"id"`
	Component string    `json:"component"`
	Baseline  CaseGrade `json:"baseline"`
	Candidate CaseGrade `json:"candidate"`
}

type CaseGrade struct {
	Passed           bool     `json:"passed"`
	FailedPaths      []string `json:"failedPaths,omitempty"`
	DurationMS       *int     `json:"durationMs,omitempty"`
	PromptTokens     *int     `json:"promptTokens,omitempty"`
	CompletionTokens *int     `json:"completionTokens,omitempty"`
}

// CompareComponents grades authorized test recordings against the same suite.
// The report carries assertion paths and metrics, without copying result content.
func CompareComponents(suite ComponentSuite, baseline, candidate ComponentRecording) (ComponentComparison, error) {
	report := ComponentComparison{
		SuiteVersion: suite.Version, BaselineVersion: baseline.Version, CandidateVersion: candidate.Version,
		Cases: make([]CaseComparison, 0, len(suite.Cases)),
	}
	if suite.Version == "" || baseline.Version == "" || candidate.Version == "" || len(suite.Cases) == 0 {
		return report, fmt.Errorf("a versioned suite and two versioned recordings are required")
	}
	seen := make(map[string]bool, len(suite.Cases))
	for _, test := range suite.Cases {
		if test.ID == "" || test.Component == "" || seen[test.ID] || len(test.Assertions) == 0 {
			return report, fmt.Errorf("invalid or repeated case %q", test.ID)
		}
		seen[test.ID] = true
		a, err := gradeComponentCase(test, baseline.Results)
		if err != nil {
			return report, fmt.Errorf("%s baseline: %w", test.ID, err)
		}
		b, err := gradeComponentCase(test, candidate.Results)
		if err != nil {
			return report, fmt.Errorf("%s candidate: %w", test.ID, err)
		}
		if a.Passed {
			report.BaselinePassed++
		}
		if b.Passed {
			report.CandidatePassed++
		}
		if a.Passed && !b.Passed {
			report.Regressions++
		}
		report.Cases = append(report.Cases, CaseComparison{ID: test.ID, Component: test.Component, Baseline: a, Candidate: b})
	}
	return report, nil
}

func gradeComponentCase(test ComponentCase, runs map[string]CaseRun) (CaseGrade, error) {
	run, ok := runs[test.ID]
	if !ok {
		return CaseGrade{}, fmt.Errorf("missing result")
	}
	grade := CaseGrade{DurationMS: run.DurationMS, PromptTokens: run.PromptTokens, CompletionTokens: run.CompletionTokens}
	var root map[string]any
	if err := json.Unmarshal(run.Result, &root); err != nil || root == nil {
		grade.FailedPaths = []string{"$"}
		return grade, nil
	}
	for _, assertion := range test.Assertions {
		if assertion.Path == "" || (len(assertion.Equals) == 0) == (assertion.Contains == "") {
			return grade, fmt.Errorf("invalid assertion at %q", assertion.Path)
		}
		actual, err := componentPath(root, assertion.Path)
		if err != nil {
			grade.FailedPaths = append(grade.FailedPaths, assertion.Path)
			continue
		}
		if len(assertion.Equals) != 0 {
			var expected any
			if err := json.Unmarshal(assertion.Equals, &expected); err != nil {
				return grade, fmt.Errorf("invalid expected result at %q", assertion.Path)
			}
			if !reflect.DeepEqual(actual, expected) {
				grade.FailedPaths = append(grade.FailedPaths, assertion.Path)
			}
		} else if text, ok := actual.(string); !ok || !strings.Contains(text, assertion.Contains) {
			grade.FailedPaths = append(grade.FailedPaths, assertion.Path)
		}
	}
	grade.Passed = len(grade.FailedPaths) == 0
	return grade, nil
}

func componentPath(root map[string]any, path string) (any, error) {
	var value any = root
	for _, key := range strings.Split(path, ".") {
		switch container := value.(type) {
		case map[string]any:
			child, ok := container[key]
			if !ok {
				return nil, fmt.Errorf("missing field")
			}
			value = child
		case []any:
			index, err := strconv.Atoi(key)
			if err != nil || index < 0 || index >= len(container) {
				return nil, fmt.Errorf("invalid array index")
			}
			value = container[index]
		default:
			return nil, fmt.Errorf("missing path")
		}
	}
	return value, nil
}
