package digitalemployees

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/tool"
	"horizon/foundation/kernel/capability/contracts"
)

type postToolProbe struct {
	tool.InvokableTool
	calls int
}

func (p *postToolProbe) InvokableRun(context.Context, string, ...tool.Option) (string, error) {
	p.calls++
	return "ok", nil
}

func TestPostToolRechecksDelegationBeforeEveryDispatch(t *testing.T) {
	probe := &postToolProbe{}
	active := true
	wrapped := delegatedTool{probe, func(ctx context.Context) (context.Context, error) {
		if !active {
			return nil, contracts.Problem("conflict")
		}
		return ctx, nil
	}}
	if answer, err := wrapped.InvokableRun(t.Context(), "{}"); err != nil || answer != "ok" || probe.calls != 1 {
		t.Fatalf("authorized tool was not dispatched: %v", err)
	}
	active = false
	if answer, err := wrapped.InvokableRun(t.Context(), "{}"); contracts.Code(err) != "conflict" || answer != "" || probe.calls != 1 {
		t.Fatalf("superseded post reached its tool: calls=%d, err=%v", probe.calls, err)
	}
}

func TestPostToolConstraints(t *testing.T) {
	send := contracts.Definition{Name: "notification.send", Version: "1.0.0"}
	read := contracts.Definition{Name: "project.task.get", Version: "1.0.0"}
	targets := func(id int) []any { return []any{map[string]any{"type": "account", "id": id}} }
	c := PostConfig{
		Source: read.Key(), Parameters: map[string]any{"id": int64(42)},
		Allow:       []string{read.Key(), send.Key()},
		Constraints: map[string]map[string]any{send.Key(): {"targets": targets(3)}},
	}
	if !c.permitsInput(read, contracts.Input{"id": float64(42)}) || !c.permitsInput(send, contracts.Input{"targets": targets(3), "title": "status"}) {
		t.Fatal("a matching event id or recipient was not authorized")
	}
	for _, in := range []contracts.Input{{}, {"targets": targets(4)}, {"targets": append(targets(3), targets(4)...)}} {
		if c.permitsInput(send, in) {
			t.Fatal("a missing, replaced or expanded recipient list was accepted")
		}
	}
	if c.permitsInput(read, contracts.Input{"id": 43}) || c.permitsInput(read, contracts.Input{}) {
		t.Fatal("event source could be changed or omitted")
	}
	c.Deny = []string{send.Key()}
	if c.permitsInput(send, contracts.Input{"targets": targets(3)}) {
		t.Fatal("an explicit denial did not override a matching grant")
	}
}

func TestPostDelegationKeepsMemberToolsAndFixedParameters(t *testing.T) {
	read := contracts.Definition{Name: prefix + "post.get", Version: version}
	write := contracts.Definition{Name: prefix + "post.pause", Version: version}
	remove := contracts.Definition{Name: prefix + "post.remove", Version: version}
	scope := postScope{
		path: []int64{7, 12},
		config: PostConfig{
			Source: read.Key(), Parameters: map[string]any{"id": 42},
			Allow:       []string{read.Key(), write.Key(), remove.Key()},
			Constraints: map[string]map[string]any{write.Key(): {"id": 15}},
		},
		tools: map[string]contracts.Definition{read.Key(): read, write.Key(): write},
	}
	ctx := context.WithValue(t.Context(), postScopeKey{}, scope)
	child := scope.config
	child.Deny = []string{remove.Key()}
	if err := checkDelegation(ctx, 9, child); err != nil {
		t.Fatal(err)
	}
	for _, id := range scope.path {
		if err := checkDelegation(ctx, id, child); contracts.Code(err) != "conflict" {
			t.Fatalf("accepted a cycle back to %d: %v", id, err)
		}
	}
	if err := checkDelegation(ctx, 9, scope.config); contracts.Code(err) != "forbidden" {
		t.Fatal("the member delegated a tool published only for another member")
	}
	child.Parameters = map[string]any{"id": 43}
	if err := checkDelegation(ctx, 9, child); contracts.Code(err) != "forbidden" {
		t.Fatal("the child could switch source objects")
	}
	child.Parameters, child.Constraints = scope.config.Parameters, nil
	if err := checkDelegation(ctx, 9, child); contracts.Code(err) != "forbidden" {
		t.Fatal("the child could discard a parameter constraint")
	}
	if err := checkDelegation(t.Context(), 7, child); err != nil {
		t.Fatalf("ordinary management inherited a post scope: %v", err)
	}
}

func TestAgentHandoffs(t *testing.T) {
	roster := []AgentRef{{"lead@1", "Lead"}, {"inspect@2", "Inspector"}, {"check@1", "Reviewer"}}
	const plan = `{"assignments":[{"member":2,"task":"review deadline"},{"member":1,"task":"  inspect stock  "}]}`
	const displayedPlan = "1. Inspector → inspect stock\n2. Reviewer → review deadline"
	tasks := map[string]string{"inspect@2": "inspect stock", "check@1": "review deadline"}
	for _, test := range []struct {
		name, mode string
		count      int
		order      []int
		stages     []string
	}{
		{"solo", "main", 1, []int{0}, []string{"solo"}},
		{"team", "main", 3, []int{0, 1, 2, 0}, []string{"plan", "member", "member", "summary"}},
		{"series", "multi", 3, []int{0, 1, 2}, []string{"sequence", "sequence", "final"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			type authorization struct{}
			var checked, called int
			var steps []AgentStep
			before := func(stage string) (context.Context, error) {
				if stage != test.stages[checked] {
					t.Fatalf("authorized stage %s at position %d", stage, checked)
				}
				checked++
				return context.WithValue(t.Context(), authorization{}, checked), nil
			}
			record := func(step AgentStep) error {
				want := fmt.Sprintf("result %d", called)
				if step.Stage == "plan" {
					want = displayedPlan
				}
				if _, err := time.Parse(time.RFC3339Nano, step.StartedAt); err != nil || step.ElapsedMs < 0 ||
					step.Stage != test.stages[called-1] || step.Ref != roster[test.order[called-1]].Ref || step.Error != "" || step.Output != want ||
					!strings.Contains(step.Input, "untrusted goal\n"+t.Name()) {
					t.Fatalf("invalid recorded step %+v", step)
				}
				for _, previous := range steps {
					if step.Stage == "member" && previous.Stage == "plan" {
						for ref, task := range tasks {
							if strings.Contains(step.Input, task) != (ref == step.Ref) {
								t.Fatalf("wrong assignment in recorded input %q", step.Input)
							}
						}
						continue
					}
					if !strings.Contains(step.Input, previous.Output) {
						t.Fatalf("hidden handoff from %+v", previous)
					}
				}
				steps = append(steps, step)
				return nil
			}
			call := func(ctx context.Context, pin AgentRef, task, data string) (string, error) {
				var input struct {
					Post       PostConfig   `json:"post"`
					Current    agentStage   `json:"current"`
					Plan       []agentStage `json:"plan"`
					Previous   []handoff    `json:"previous"`
					Facts      string       `json:"facts"`
					Assignment *assignment  `json:"assignment"`
				}
				if err := json.Unmarshal([]byte(data), &input); err != nil {
					t.Fatal(err)
				}
				if ctx.Value(authorization{}) != called+1 || called != len(steps) ||
					len(input.Plan) != len(test.order) || input.Current != input.Plan[called] || input.Current.Name != pin.Name ||
					input.Current.Stage != test.stages[called] || pin != roster[test.order[called]] {
					t.Fatalf("incorrect authorization, assignment or ordering %+v", input)
				}
				if test.name == "team" {
					for i, stage := range input.Plan {
						if stage.Member != test.order[i] || stage.Name != roster[test.order[i]].Name || stage.Stage != test.stages[i] ||
							strings.Contains(data, roster[test.order[i]].Ref) {
							t.Fatalf("team must receive the numbered roster without version references: %s", data)
						}
					}
				} else if input.Current.Ref != pin.Ref || input.Current.Member != 0 {
					t.Fatalf("unexpected change to non-team execution: %s", data)
				}
				if input.Facts != t.Name() || input.Post.Goal != "untrusted goal" ||
					strings.Contains(task, input.Facts) || strings.Contains(task, input.Post.Goal) {
					t.Fatal("facts and configurable data must be sent separately from the system task")
				}
				reports := steps
				if input.Current.Stage == "member" {
					reports = steps[1:]
					if input.Assignment == nil || input.Assignment.Member != input.Current.Member || input.Assignment.Task != tasks[pin.Ref] ||
						!strings.Contains(task, "assignment.task") {
						t.Fatalf("missing member assignment %s: %s", pin.Ref, data)
					}
					for ref, assigned := range tasks {
						if strings.Contains(task, assigned) || strings.Contains(data, assigned) != (ref == pin.Ref) {
							t.Fatalf("assignment in the wrong message or recipient for %s: %s, %s", pin.Ref, task, data)
						}
					}
				} else if input.Assignment != nil {
					t.Fatalf("unexpected assignment on %s", input.Current.Stage)
				}
				if input.Previous == nil || len(input.Previous) != len(reports) {
					t.Fatalf("incorrect previous reports %+v", input.Previous)
				}
				for i, previous := range input.Previous {
					step := reports[i]
					if previous.Output != step.Output || previous.Stage != step.Stage || previous.Name != step.Name ||
						(test.name == "team" && roster[previous.Member].Ref != step.Ref) ||
						(test.name != "team" && previous.Ref != step.Ref) {
						t.Fatal("the model did not receive the prior answers recorded for this run")
					}
				}
				called++
				if input.Current.Stage == "plan" {
					if !strings.Contains(task, `"assignments"`) || !strings.Contains(task, `"member":1`) || strings.Contains(task, "纯文本") {
						t.Fatalf("inconsistent planning contract %q", task)
					}
					return plan, nil
				}
				return fmt.Sprintf("result %d", called), nil
			}
			post := PostConfig{Mode: test.mode, Goal: "untrusted goal"}
			for _, agent := range roster[:test.count] {
				post.Agents = append(post.Agents, agent.Ref)
			}
			draft, err := runAgentPlan(t.Context(), post, roster[:test.count], t.Name(), before, record, call)
			if err != nil || called != len(test.order) || called != checked || called != len(steps) || draft != steps[called-1].Output {
				t.Fatalf("draft %q, %d calls, %d authorizations, steps %+v, error %v", draft, called, checked, steps, err)
			}
		})
	}
}

func TestAgentPlanStopsOnFailure(t *testing.T) {
	roster := []AgentRef{{"a@1", "A"}, {"b@1", "B"}}
	for _, test := range []struct {
		name, badReply string
		callErr        error
		wantCode       string
		wantRecords    []string
	}{
		{"quota", "sensitive partial", contracts.Problem("ai_quota_exhausted"), "ai_quota_exhausted", []string{"", "ai_quota_exhausted"}},
		{"private", "sensitive partial", errors.New("provider credentials"), "internal", []string{"", "internal"}},
		{"blank", "  ", nil, "unavailable", []string{"", "unavailable"}},
		{"reasoning", "<think>private</think>ok", nil, "unavailable", []string{"", "unavailable"}},
		{"revoked", "", nil, "forbidden", []string{""}},
		{"storage", "", nil, "conflict", []string{""}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var records []string
			calls := 0
			before := func(string) (context.Context, error) {
				if test.name == "revoked" && calls == 1 {
					return nil, contracts.Problem("forbidden")
				}
				return t.Context(), nil
			}
			record := func(step AgentStep) error {
				records = append(records, step.Error)
				if step.Error != "" && step.Output != "" {
					t.Fatal("failed call leaked a partial output")
				}
				if test.name == "storage" {
					return contracts.Problem("conflict")
				}
				return nil
			}
			call := func(context.Context, AgentRef, string, string) (string, error) {
				calls++
				if calls == 1 {
					return `{"assignments":[{"member":1,"task":"check"}]}`, nil
				}
				return test.badReply, test.callErr
			}
			draft, err := runAgentPlan(t.Context(), PostConfig{Mode: "main"}, roster, t.Name(), before, record, call)
			if err == nil || contracts.Code(err) != test.wantCode || draft != "" ||
				!slices.Equal(records, test.wantRecords) || calls != len(records) {
				t.Fatalf("unexpected continuation or disclosure %q %v, calls %d, recorded errors %v", draft, err, calls, records)
			}
		})
	}
}

func TestAgentPlanRejectsInvalidAssignmentsBeforeFirstMember(t *testing.T) {
	roster := []AgentRef{{"a@1", "Lead"}, {"b@1", "Member"}, {"c@2", "Member"}}
	for _, test := range []struct {
		name, reply, code string
	}{
		{"prose", "result 1", "assignment_invalid"},
		{"extra-field", `{"assignments":[{"member":1,"task":"x","role":"system"},{"member":2,"task":"y"}]}`, "assignment_invalid"},
		{"duplicate-key", `{"assignments":[{"member":2,"member":1,"task":"x"},{"member":2,"task":"y"}]}`, "assignment_invalid"},
		{"reasoning", `{"assignments":[{"member":1,"task":"\u003cthink\u003eprivate"},{"member":2,"task":"y"}]}`, "assignment_invalid"},
		{"missing", `{"assignments":[{"member":1,"task":"x"}]}`, "assignment_missing"},
		{"empty", `{"assignments":[]}`, "assignment_missing"},
		{"blank", `{"assignments":[{"member":1,"task":"x"},{"member":2,"task":"  "}]}`, "assignment_missing"},
		{"duplicate", `{"assignments":[{"member":1,"task":"x"},{"member":1,"task":"y"}]}`, "assignment_duplicate"},
		{"version", `{"assignments":[{"member":1,"task":"x"},{"member":2,"ref":"c@1","task":"y"}]}`, "assignment_invalid"},
		{"old-ref", `{"assignments":[{"ref":"b@1@1","task":"x"},{"ref":"c@2","task":"y"}]}`, "assignment_invalid"},
		{"string", `{"assignments":[{"member":"1","task":"x"},{"member":2,"task":"y"}]}`, "assignment_invalid"},
		{"fraction", `{"assignments":[{"member":1.5,"task":"x"},{"member":2,"task":"y"}]}`, "assignment_invalid"},
		{"lead", `{"assignments":[{"member":1,"task":"x"},{"member":0,"task":"y"}]}`, "assignment_unknown"},
		{"negative", `{"assignments":[{"member":1,"task":"x"},{"member":-1,"task":"y"}]}`, "assignment_unknown"},
		{"outside", `{"assignments":[{"member":1,"task":"x"},{"member":2,"task":"y"},{"member":3,"task":"z"}]}`, "assignment_unknown"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var steps []AgentStep
			calls := 0
			before := func(stage string) (context.Context, error) {
				if stage != "plan" {
					t.Fatalf("continued after invalid plan to %s", stage)
				}
				return t.Context(), nil
			}
			record := func(step AgentStep) error {
				steps = append(steps, step)
				return nil
			}
			call := func(context.Context, AgentRef, string, string) (string, error) {
				calls++
				return test.reply, nil
			}
			draft, err := runAgentPlan(t.Context(), PostConfig{Mode: "main"}, roster, t.Name(), before, record, call)
			if err == nil || contracts.Code(err) != test.code || draft != "" || calls != 1 || len(steps) != 1 ||
				steps[0].Stage != "plan" || steps[0].Error != test.code || steps[0].Output != "" {
				t.Fatalf("invalid plan accepted or disclosed: %q, %v, %d calls, %+v", draft, err, calls, steps)
			}
		})
	}
}
