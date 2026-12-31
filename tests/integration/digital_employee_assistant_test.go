//go:build integration

package tests

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	genassistant "horizon/foundation/gen/assistant"
	gencapability "horizon/foundation/gen/capability"
	genidentity "horizon/foundation/gen/identity"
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
					ID, Revision int64
					Enabled      bool
					Name, Source string
					Items        []struct {
						Ref      string
						ReadOnly bool
					}
				}
			}
			if err := json.Unmarshal([]byte(msg.Content), &out); err != nil {
				t.Error(err)
				return
			}
			if out.Data.ID != 0 {
				if out.Status != "succeeded" || out.Data.Name != name || out.Data.Source != read || out.Data.Enabled || out.Data.Revision != 1 {
					t.Errorf("unexpected creation receipt %+v", out)
				}
				taskTestReply(t, w, req, "", nil, "已创建并暂停 "+itoa(out.Data.ID))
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
	if reply.PageCall != nil || len(reply.ApprovalIds) != 0 || !slices.Equal(reply.Tools, []string{"digitalEmployee.agent.list", "digitalEmployee.source.list", create}) {
		t.Fatalf("expected two catalog reads and one direct creation, got %+v", reply)
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(reply.Content, "已创建并暂停 "), 10, 64)
	if err != nil || id <= 0 {
		t.Fatalf("missing creation receipt: %v", reply.Content)
	}
	cards := decodeBody[[]gencapability.CapabilityApproval](t, owner.request(t, "GET", "/api/capabilities/approvals", nil, false))
	if len(cards) != 0 {
		t.Fatalf("extra AI confirmation: %d", len(cards))
	}
	var paused bool
	if err := pool.QueryRow(t.Context(), `SELECT NOT enabled AND revision=1 AND actor_id=0 AND next_poll_at IS NULL
		AND config->'agents'->>0='reader@1' AND config->>'source'=$2 AND config->>'intervalMinutes'='15'
		FROM digital_employee_posts WHERE tenant_id='tenant-a' AND id=$1`, id, read).Scan(&paused); err != nil || !paused {
		t.Fatalf("expected a paused employee without delegation or a scheduled run, error = %v", err)
	}
}

func TestDigitalEmployeeDelegationScope(t *testing.T) {
	type data = map[string]any
	owner, pool, admin := digitalEmployeeFixture(t)
	id := createIAMGovernanceUser(t, owner, "job-operator")
	grants := []*genidentity.PermissionGrant{}
	for _, action := range []string{"digitalEmployee.agent.list", "digitalEmployee.source.list", "digitalEmployee.post.create", "digitalEmployee.post.save", "project.list"} {
		grants = append(grants, &genidentity.PermissionGrant{Permission: action, Effect: "allow", Scope: "ALL"})
	}
	seedTenantRole(t, pool, "tenant-a", "job-operator", admin.ID, id, grants)
	reader := loginTenantIAM(t, owner.handler, "job-operator", "tenant-a")
	publishTeamTestAgent(t, owner, 0, "all-actions", data{"allTools": true, "tools": []string{}})
	const ref = "project.list@1.0.0"
	agents := []string{"all-actions@1"}
	input := data{"name": "Project reader", "role": "Reviewer", "goal": "List my projects", "criteria": "Status", "limits": "Read only", "scope": "Projects",
		"mode": "main", "source": ref, "agents": agents, "allow": []string{ref}, "deny": []string{}, "events": []string{}, "triggers": []string{"manual"}, "enable": true}
	trialReject(t, reader.invoke(t, "digitalEmployee.post.create", input, true), "forbidden")
	input["enable"] = false
	created := decodeData[data](t, reader.invoke(t, "digitalEmployee.post.create", input, true))
	if created["enabled"] != false || created["revision"] != float64(1) {
		t.Fatalf("unexpected human receipt: %v", created)
	}
	var count int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM digital_employee_posts").Scan(&count); err != nil || count != 1 {
		t.Fatalf("unauthorized enable leaked a partial post: %d %v", count, err)
	}

	// The interactive identity may examine its own account for a limited
	// time. A published all-tools profile must not inherit that lease.
	const temporary = "identity.accounts.read"
	const path = "/api/admin/temporary-access"
	grant := []*genidentity.PermissionGrant{{Permission: temporary, Effect: "allow", Scope: "OWN"}}
	request := reader.request(t, "POST", path, &genidentity.RequestTemporaryAccessPayload{Grants: grant, Minutes: 30, Reason: "Inspect own account status"}, true)
	checkStatus(t, request, http.StatusOK)
	lease := decodeBody[genidentity.TemporaryAccessRecord](t, request).ID
	checkStatus(t, owner.request(t, "POST", path+"/"+itoa(lease)+"/review", &genidentity.ReviewTemporaryAccessPayload{Decision: "approve", Minutes: 30, Grants: grant, Note: "Own account only"}, true), http.StatusOK)
	checkSucceeded(t, reader.invoke(t, temporary, data{}, true))
	page := decodeData[data](t, reader.invoke(t, "digitalEmployee.source.list", data{"agents": agents, "keyword": temporary}, true))
	if page["total"] != float64(0) {
		t.Fatal("session-only action advertised as a delegated tool")
	}
	delete(input, "enable")
	input["allow"] = []string{ref, temporary + "@1.0.0"}
	trialReject(t, reader.invoke(t, "digitalEmployee.post.save", input, true), "forbidden")
	checkStatus(t, owner.request(t, "POST", path+"/"+itoa(lease)+"/revoke", nil, true), http.StatusOK)
	trialReject(t, reader.invoke(t, temporary, data{}, true), "forbidden")
}
