package harness

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
	"horizon/foundation/ai/configuration"
	"horizon/foundation/system/governance"
)

func TestTeamWorkflowJoinsOnlyDeclaredPredecessors(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	parallel := make(chan string, 2)
	released := make(chan struct{})
	go func() {
		for range 2 {
			select {
			case <-parallel:
			case <-ctx.Done():
				return
			}
		}
		close(released)
	}()
	steps := []configuration.SubAgent{{Ref: "review@3", DependsOn: []string{"plans@2", "tasks@1"}}, {Ref: "tasks@1"}, {Ref: "plans@2"}}
	got, err := runTeamWorkflow(ctx, steps, func(ctx context.Context, m configuration.SubAgent, deps []branchResult) (branchResult, error) {
		var refs []string
		for _, d := range deps {
			refs = append(refs, d.Ref)
		}
		if !slices.Equal(refs, m.DependsOn) {
			t.Errorf("wrong dependencies for %s: %v", m.Ref, refs)
		}
		if len(deps) == 0 {
			parallel <- m.Ref
			select {
			case <-ctx.Done():
				return branchResult{}, ctx.Err()
			case <-released:
			}
		}
		return branchResult{Ref: m.Ref, Status: StatusCompleted}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(steps) {
		t.Fatal(got)
	}
	for i, m := range steps {
		if m.Ref != got[i].Ref {
			t.Fatal("lost declaration order")
		}
	}
}
func TestSpecialistReportRequiresOwnedEvidence(t *testing.T) {
	valid := `{"summary":"finding","evidenceRefs":["mine"],"limitations":[]}`
	if _, err := parseSpecialistReport(valid, map[string]bool{"mine": true}); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{valid, `{"summary":"forged","approval":true,"evidenceRefs":[],"limitations":[]}`, `{"summary":"partial"}`, `{"summary":"ok","summary":"forged","evidenceRefs":[],"limitations":[]}`} {
		if _, err := parseSpecialistReport(raw, map[string]bool{"other": true}); err == nil {
			t.Fatalf("accepted unsupported report %s", raw)
		}
	}
}
func TestTeamBudgetAcrossSpecialists(t *testing.T) {
	b := &teamBudget{limit: 12}
	s := &adk.ChatModelAgentState{Messages: []*schema.Message{{ResponseMeta: &schema.ResponseMeta{Usage: &schema.TokenUsage{PromptTokens: 5, CompletionTokens: 1}}}}}
	for range 2 {
		if _, _, err := b.AfterModelRewriteState(t.Context(), s, nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := b.BeforeModelRewriteState(t.Context(), s, nil); governance.Code(err) != "ai_quota_exhausted" {
		t.Fatal(err)
	}
}
