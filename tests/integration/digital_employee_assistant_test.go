//go:build integration

package tests

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	genassistant "horizon/foundation/gen/assistant"
	gencapability "horizon/foundation/gen/capability"
)

// Only the employee's reader is published. The standard in-page assistant
// discovers its own creation tool and obtains both pinned refs from the Gateway.
func TestDigitalEmployeeCreateByEmbeddedAssistant(t *testing.T) {
	type data = map[string]any
	owner, pool, _ := digitalEmployeeFixture(t)
	const create = "digitalEmployee.post.create"
	const read = "project.list@1.0.0"
	const name = "项目巡查员"
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req taskTestChat
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		var searched, found bool
		var agent, source string
		for _, msg := range req.Messages {
			if msg.Role != "tool" {
				continue
			}
			var out struct {
				Matches []struct{ Name, Version string }
				Status  string
				Data    struct {
					Items []struct {
						Ref      string
						ReadOnly bool
					}
				}
			}
			if err := json.Unmarshal([]byte(msg.Content), &out); err != nil {
				t.Error(err)
				return
			}
			if out.Status == "awaiting_approval" {
				taskTestReply(t, w, req, "", nil, "等待确认")
				return
			}
			if out.Matches != nil {
				searched = true
				for _, match := range out.Matches {
					if match.Name == create && match.Version == "1.0.0" {
						found = true
					}
				}
			}
			for _, item := range out.Data.Items {
				switch {
				case item.Ref == "reader@1":
					agent = item.Ref
				case item.Ref == read && item.ReadOnly:
					source = item.Ref
				}
			}
		}
		switch {
		case !searched:
			modelSearch(t, w, "find-create", "创建数字员工")
		case !found:
			t.Error("the assistant could not discover the employee creation tool")
			taskTestReply(t, w, req, "", nil, "No creation tool")
		case agent == "":
			taskTestReply(t, w, req, "digitalEmployee.agent.list", data{}, "")
		case source == "":
			taskTestReply(t, w, req, "digitalEmployee.source.list", data{"agents": []string{agent}}, "")
		default:
			taskTestReply(t, w, req, create, data{
				"name": name, "role": "项目巡查", "goal": "汇总项目进度", "scope": "可见的项目",
				"criteria": "项目状态", "limits": "只读", "mode": "main", "agents": []string{agent},
				"source": source, "events": []string{}, "allow": []string{source}, "deny": []string{},
				"triggers": []string{"interval"}, "intervalMinutes": 15, "enable": false,
			}, "")
		}
	}))
	defer model.Close()
	saveAIConfig(t, owner, 0, data{
		"assistant.enabled": true, "agent.enabled": true,
		"aiModels.deepseek.baseUrl": model.URL + "/v1", "aiModels.deepseek.token": "local-test",
	})
	publishTeamTestAgent(t, owner, 1, "reader", data{"tools": []string{read}})
	response := owner.request(t, "POST", "/api/assistant/agent", data{
		"question":  "创建数字员工项目巡查员，每隔 15 分钟汇总项目进度，只允许读取项目清单。",
		"sessionId": t.Name(),
	}, true)
	checkStatus(t, response, http.StatusOK)
	reply := decodeBody[genassistant.AssistantAgentReply](t, response)
	if reply.PageCall != nil || len(reply.ApprovalIds) != 1 || !slices.Equal(reply.Tools, []string{"digitalEmployee.agent.list", "digitalEmployee.source.list", create}) {
		t.Fatalf("expected catalog reads followed by one confirmation, got %+v", reply)
	}
	var count int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM digital_employee_posts").Scan(&count); err != nil || count != 0 {
		t.Fatalf("posts before confirmation = %d, error = %v", count, err)
	}
	cards := decodeBody[[]gencapability.CapabilityApproval](t, owner.request(t, "GET", "/api/capabilities/approvals", nil, false))
	if len(cards) != 1 || cards[0].ID != reply.ApprovalIds[0] || cards[0].Capability != create {
		t.Fatalf("missing assistant confirmation for %s", create)
	}
	result := decodeData[data](t, owner.request(t, "POST", "/api/capabilities/approvals/"+itoa(reply.ApprovalIds[0])+"/decisions", data{"approve": true}, true))
	if result["name"] != name || result["enabled"] != false || result["revision"] != float64(1) || result["source"] != read {
		t.Fatalf("invalid creation receipt %v", result)
	}
	var paused bool
	if err := pool.QueryRow(t.Context(), `SELECT NOT enabled AND actor_id=0 AND next_poll_at IS NULL
		AND config->'agents'->>0='reader@1' AND config->>'source'=$2 AND config->>'intervalMinutes'='15'
		FROM digital_employee_posts WHERE tenant_id='tenant-a' AND id=$1`, result["id"], read).Scan(&paused); err != nil || !paused {
		t.Fatalf("expected a paused employee without delegation or a scheduled run, error = %v", err)
	}
}
