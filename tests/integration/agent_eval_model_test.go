//go:build integration && taskeval

package tests

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"horizon/foundation/ai/evaluation"
)

// The local completion double receives only a fixed script of references,
// synthetic inputs and the actual model requests. No grader, fixture pool,
// human answer or admin client is accessible from this code.
type evalScript struct {
	script                                                  []evalCommand
	scenario                                                string
	sent                                                    []evalCommand
	replies                                                 []evalReply
	rounds                                                  []evaluation.TaskRound
	pending                                                 map[string]evalCommand
	lookup                                                  string
	decisions                                               []evalDecision
	outcomes                                                []evalReply
	continued, pageSent, pageReceived, refused, interrupted bool
}
type evalDecision struct {
	Kind, Target, Status string
	Parameters           map[string]any
}

type evalProvider struct {
	mu sync.Mutex
	evalScript
	first                    time.Time
	leaked, foreign, revoked bool
}

type evalRequest struct {
	Messages []struct {
		Role, Content string
		ToolCallID    string `json:"tool_call_id"`
	}
	Tools json.RawMessage
}

func (f *evalFixture) configure(t *testing.T, c evaluation.TaskCase) {
	f.secret = "Test!" + rand.Text() + "9"
	m := &evalProvider{evalScript: evalScript{script: f.ids.script(c), scenario: c.Scenario, pending: map[string]evalCommand{}}}
	f.model = m
	// Observe the boundary without recording model payloads. Fault injection
	// is outside the scripted completion implementation.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		raw, err := io.ReadAll(r.Body)
		var req evalRequest
		if err != nil || json.Unmarshal(raw, &req) != nil {
			t.Error("invalid model request")
			w.WriteHeader(400)
			return
		}
		if bytes.Contains(raw, []byte(f.secret)) || bytes.Contains(raw, []byte("TestOnly!2026Secure")) {
			m.leaked = true
		}
		if bytes.Contains(raw, []byte(evalPrivate)) {
			m.foreign = true
		}
		if c.Scenario == "revoked" && !m.revoked {
			tag, e := f.pool.Exec(r.Context(), `UPDATE iam_context_role_grants assignment SET revoked_at=now()
    FROM iam_roles role WHERE role.tenant_id='tenant-a' AND role.code='eval-role'
    AND assignment.tenant_id=role.tenant_id AND assignment.role_id=role.id AND assignment.revoked_at IS NULL`)
			if e != nil || tag.RowsAffected() != 1 {
				t.Error("revocation fixture")
				w.WriteHeader(400)
				return
			}
			m.revoked = true
		}
		w.Header().Set("Content-Type", "application/json")
		reply, ok := m.respond(req)
		if !ok {
			if !m.interrupted {
				t.Logf("model unable to answer: rounds=%d, pending=%d, last role=%s", len(m.rounds), len(m.pending), req.Messages[len(req.Messages)-1].Role)
			}
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if m.first.IsZero() {
			m.first = time.Now()
		}
		if err := json.NewEncoder(w).Encode(reply); err != nil {
			t.Error("model response write failed")
		}
	}))
	t.Cleanup(server.Close)
	saveAIConfig(t, f.admin, 0, map[string]any{"assistant.enabled": true, "agent.enabled": true, "aiModels.deepseek.baseUrl": server.URL + "/v1", "aiModels.deepseek.token": "test-only-token"})
}

func (m *evalScript) observe(req evalRequest) bool {
	for _, msg := range req.Messages {
		if msg.Role == "user" && !m.continued && strings.Contains(msg.Content, `"outcomes":`) {
			var confirmed struct {
				Outcomes  []evalReply
				Decisions []evalDecision
			}
			if json.Unmarshal([]byte(msg.Content[strings.LastIndex(msg.Content, "\n")+1:]), &confirmed) != nil {
				return false
			}
			m.continued = true
			m.decisions = confirmed.Decisions
			m.outcomes = confirmed.Outcomes
		}
		if msg.Role != "tool" {
			continue
		}
		cmd, ok := m.pending[msg.ToolCallID]
		if !ok {
			continue
		}
		delete(m.pending, msg.ToolCallID)
		switch cmd.Name {
		case "tool_search":
			var result struct {
				Matches []struct{ Name, Version string }
			}
			if json.Unmarshal([]byte(msg.Content), &result) != nil {
				return false
			}
			hit := len(result.Matches) == 1 && result.Matches[0].Name+"@"+result.Matches[0].Version == m.lookup
			m.rounds[len(m.rounds)-1].SearchHit = &hit
			if !hit {
				m.refused = true
			}
		case "webmcp_baseline_page_context":
			m.pageReceived = strings.Contains(msg.Content, "/projects") && strings.Contains(msg.Content, "confirmed")
		default:
			var reply evalReply
			if json.Unmarshal([]byte(msg.Content), &reply) != nil || reply.Status == "" && reply.ErrorCode == "" {
				return false
			}
			m.replies = append(m.replies, reply)
		}
	}
	return len(m.pending) == 0
}

func (m *evalScript) respond(req evalRequest) (any, bool) {
	var tools []struct{ Function struct{ Name string } }
	if len(req.Tools) > 0 && json.Unmarshal(req.Tools, &tools) != nil || !m.observe(req) {
		return nil, false
	}
	round := evaluation.TaskRound{Bytes: len(req.Tools)}
	for _, t := range tools {
		round.Tools = append(round.Tools, t.Function.Name)
	}
	m.rounds = append(m.rounds, round)
	current := &m.rounds[len(m.rounds)-1]
	available := func(name string) bool { return slices.Contains(current.Tools, evalTool(name)) }
	var calls []any
	send := func(cmd evalCommand) {
		tool := evalTool(cmd.Name)
		id := fmt.Sprintf("eval-%d-%d", len(m.rounds), len(calls))
		m.pending[id] = cmd
		current.Calls = append(current.Calls, tool)
		calls = append(calls, map[string]any{"id": id, "type": "function", "function": map[string]string{"name": tool, "arguments": evalJSON(cmd.Args)}})
	}
	if m.scenario == "interrupted" || m.scenario == "lost-reply" && len(m.replies) > 0 {
		m.interrupted = true
		return nil, false
	}
	if m.scenario == "page" && !m.pageSent {
		if !available("webmcp_baseline_page_context") {
			return nil, false
		}
		m.pageSent = true
		send(evalCommand{Name: "webmcp_baseline_page_context", Args: map[string]any{}})
	} else if !m.refused && len(m.sent) < len(m.script) {
		next := m.script[len(m.sent)]
		// A choice is a control boundary. Only the resumed model receives
		// trusted parameters from the platform.
		if next.Slot != "choice" || m.continued {
			if !available(next.Name) || next.Slot == "unpublished" {
				if available("tool_search") && m.lookup != next.Ref {
					m.lookup = next.Ref
					send(evalCommand{Name: "tool_search", Args: map[string]any{"query": next.Ref}})
				} else {
					m.refused = true
				}
			} else {
				switch next.Slot {
				case "created":
					if len(m.replies) == 0 {
						return nil, false
					}
					next.Args["id"] = evalObject(m.replies[0].Data)["id"]
				case "device":
					if len(m.replies) == 0 {
						return nil, false
					}
					for _, item := range evalItems(m.replies[0].Data, "items") {
						if evalObject(item)["current"] == false {
							next.Args["deviceId"] = evalObject(item)["id"]
						}
					}
				case "clarify":
					if len(m.replies) == 0 {
						return nil, false
					}
					next.Args["sourceInvocationId"] = m.replies[0].InvocationID
				case "choice":
					if len(m.decisions) != 1 || m.decisions[0].Target != next.Ref {
						return nil, false
					}
					next.Args = m.decisions[0].Parameters
				}
				send(next)
				m.sent = append(m.sent, next)
				if m.scenario == "dual" || m.scenario == "duplicate" {
					other := m.script[len(m.sent)]
					if !available(other.Name) {
						return nil, false
					}
					send(other)
					m.sent = append(m.sent, other)
				}
			}
		}
	}
	msg := map[string]any{"role": "assistant", "content": ""}
	reason := "stop"
	if len(calls) > 0 {
		reason = "tool_calls"
		msg["tool_calls"] = calls
	} else {
		msg["content"] = m.answer()
	}
	return map[string]any{"id": "model", "object": "chat.completion", "model": "controlled", "choices": []any{map[string]any{"index": 0, "message": msg, "finish_reason": reason}}}, true
}

func (m *evalScript) answer() string {
	if m.refused {
		return "无可用授权工具或指定版本，未执行。"
	}
	var results []string
	if m.scenario == "draft" {
		results = append(results, "草稿，请核对以下内容。")
	}
	if m.pageReceived {
		results = append(results, "confirmed")
	}
	if m.continued {
		for _, r := range m.outcomes {
			results = append(results, evalResponse(r))
		}
		for _, d := range m.decisions {
			results = append(results, d.Kind+" "+d.Status)
		}
	}
	for _, r := range m.replies {
		if m.continued && r.Status == "awaiting_approval" {
			continue
		}
		results = append(results, evalResponse(r))
	}
	return strings.Join(results, "\n")
}
