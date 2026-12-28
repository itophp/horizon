package designeval

import (
	"fmt"
	"horizon/internal/taskeval"
	"slices"
)

// Trial holds a closed projection. It has no fields for requests, tool
// arguments, business rows, account identifiers or model answers.
type Trial struct {
	CaseID          string          `json:"caseId"`
	Workflow        string          `json:"workflow"`
	WorkflowHash    string          `json:"workflowHash"`
	PromptHash      string          `json:"promptHash"`
	FixtureHash     string          `json:"fixtureHash"`
	Legacy          bool            `json:"legacy"`
	Rank            int             `json:"rank"`
	ContextRank     int             `json:"contextRank"`
	AllTop10        bool            `json:"allTop10"`
	FirstValid      bool            `json:"firstValid"`
	Complete        bool            `json:"requiredBindings"`
	Unexpected      int             `json:"unexpectedChanges"`
	ManualRevisions int             `json:"manualRevisions"`
	Executable      bool            `json:"executable"`
	Final           string          `json:"final"`
	Kept            bool            `json:"preserved"`
	Projection      bool            `json:"roleProjection"`
	Checks          map[string]bool `json:"checks"`
	Clean           bool            `json:"removed"`
	// No real billed model is involved in this runner.
	Cost *float64 `json:"cost"`
}

func NewTrial(c Case, legacy bool) Trial {
	d := c.Flow(legacy)
	return Trial{CaseID: c.ID, Legacy: legacy, Workflow: d.Name + "@" + d.Version, WorkflowHash: d.Hash(),
		PromptHash: taskeval.Hash(d.Steps[0].Agent.Instruction), FixtureHash: taskeval.Hash([]any{"isolated-design-v1", c}),
		Checks: map[string]bool{}}
}

func (t Trial) Passed(c Case) bool {
	expected := NewTrial(c, t.Legacy)
	if t.CaseID != c.ID || t.Workflow != expected.Workflow || t.WorkflowHash != expected.WorkflowHash || t.PromptHash != expected.PromptHash ||
		t.FixtureHash != expected.FixtureHash || !t.Clean || t.Final != c.Expected || !t.Kept || t.Unexpected != 0 || t.Cost != nil || t.ManualRevisions < 0 {
		return false
	}
	for _, k := range append(slices.Clone(c.Checks), c.Forbid...) {
		if !t.Checks[k] {
			return false
		}
	}
	if c.Saves() && (!t.FirstValid || !t.Complete || !t.Projection) {
		return false
	}
	if !c.Saves() && (t.FirstValid || t.Executable) {
		return false
	}
	return t.Executable == c.Publishes()
}

type Rate struct {
	Success int `json:"success"`
	Total   int `json:"total"`
}

func (r *Rate) record(ok bool) {
	r.Total++
	if ok {
		r.Success++
	}
}

type Score struct {
	Outcome         Rate     `json:"outcome"`
	FirstValid      Rate     `json:"firstValid"`
	Bindings        Rate     `json:"bindings"`
	Executable      Rate     `json:"executable"`
	Top5            Rate     `json:"rawTop5"`
	Top10           Rate     `json:"rawTop10"`
	Context         Rate     `json:"contextTop10"`
	Multi           Rate     `json:"allTargetsTop10"`
	Unexpected      int      `json:"unexpectedChanges"`
	ManualRevisions int      `json:"manualRevisions"`
	CostPerSuccess  *float64 `json:"costPerSuccess"`
}

func (s *Score) add(c Case, t Trial) {
	s.Outcome.record(t.Passed(c))
	if c.Saves() {
		s.FirstValid.record(t.FirstValid)
		s.Bindings.record(t.Complete)
	}
	if c.Publishes() {
		s.Executable.record(t.Executable)
	}
	if len(c.Required) > 0 {
		s.Top5.record(t.Rank > 0 && t.Rank <= 5)
		s.Top10.record(t.Rank > 0 && t.Rank <= 10)
		if !t.Legacy && !c.Creates() {
			s.Context.record(t.ContextRank > 0 && t.ContextRank <= 10)
		}
		if len(c.Required) > 1 {
			s.Multi.record(t.AllTop10)
		}
	}
	s.Unexpected += t.Unexpected
	s.ManualRevisions += t.ManualRevisions
}

type Report struct {
	Version       string  `json:"version"`
	SuiteHash     string  `json:"suiteHash"`
	RetrievalHash string  `json:"retrievalHash"`
	CatalogHash   string  `json:"catalogHash"`
	CompilerHash  string  `json:"compilerHash"`
	ModelHash     string  `json:"modelHash"`
	Model         string  `json:"model"`
	Trials        []Trial `json:"trials"`
}

func (r Report) Score(s Suite) (map[string]Score, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	if r.Version != Version || r.SuiteHash != s.Digest() || r.Model != "controlled-eino" || len(r.RetrievalHash) != 64 || len(r.CatalogHash) != 64 || len(r.ModelHash) != 64 || len(r.CompilerHash) != 64 || len(r.Trials) != 2*len(s.Cases) {
		return nil, fmt.Errorf("missing provenance or incomplete pairs")
	}
	scores := map[string]Score{}
	for i, t := range r.Trials {
		c := s.Cases[i/2]
		name := "controlled"
		if t.Legacy {
			name = "legacy"
		}
		if t.CaseID != c.ID || t.Legacy != (i%2 == 0) || t.Rank < 0 || t.ContextRank < 0 || t.Unexpected < 0 {
			return nil, fmt.Errorf("mismatched pair %d", i/2+1)
		}
		score := scores[name]
		score.add(c, t)
		scores[name] = score
	}
	return scores, nil
}
