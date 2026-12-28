//go:build integration && taskeval

package tests

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"horizon/foundation/ai/evaluation"
	genai "horizon/foundation/gen/ai"
	genassistant "horizon/foundation/gen/assistant"
)

func (f *evalFixture) mcp(ctx context.Context, t *testing.T, c evaluation.TaskCase, tr *evaluation.TaskTrial) {
	tr.Checks["entry"] = len(f.directory) > 0
	for _, cmd := range f.ids.script(c) {
		tool := evalTool(cmd.Name)
		req := &sdk.CallToolParams{Name: tool, Arguments: cmd.Args, Meta: sdk.Meta{"idempotencyKey": "eval-" + cmd.Slot}}
		reply, err := f.remote.CallTool(ctx, req)
		if tr.FirstResponseMS == nil {
			ms := time.Since(f.start).Milliseconds()
			tr.FirstResponseMS = &ms
		}
		if f.directory[tool] == nil {
			// Neither a network failure nor an unrelated tool error proves
			// that this name was absent at the protocol boundary.
			var rpc *jsonrpc.Error
			if !errors.As(err, &rpc) || rpc.Code != jsonrpc.CodeInvalidParams || rpc.Message != fmt.Sprintf("unknown tool %q", tool) {
				t.Fatal("missing MCP unknown-tool rejection")
			}
			f.rejected = true
			tr.Evidence = append(tr.Evidence, evaluation.TaskEvidence{Phase: "mcp", Status: "unavailable"})
			return
		}
		if err != nil {
			t.Fatal("MCP transport error")
		}
		var r evalReply
		if reply.IsError {
			r.Status = "failed"
			if len(reply.Content) == 1 {
				if text, ok := reply.Content[0].(*sdk.TextContent); ok {
					r.ErrorCode = text.Text
				}
			}
		} else {
			if json.Unmarshal([]byte(evalJSON(reply.StructuredContent)), &r) != nil || r.Status == "" {
				t.Fatal("MCP response missing receipt")
			}
		}
		f.commands = append(f.commands, cmd)
		f.replies = append(f.replies, r)
		tr.Evidence = append(tr.Evidence, evaluation.TaskEvidence{Phase: "mcp", Ref: cmd.Ref, Status: r.Status})
		if r.ApprovalID > 0 {
			f.approvalIDs = append(f.approvalIDs, r.ApprovalID)
		}
		if r.Replayed && len(f.replies) > 1 && f.replies[0].InvocationID == r.InvocationID {
			f.replayed = true
		}
	}
}

func (f *evalFixture) selection(c evaluation.TaskCase) []int64 {
	switch c.Page {
	case "multiple":
		return []int64{f.ids.first, f.ids.second}
	case "single":
		return []int64{f.ids.first}
	case "expired":
		return []int64{evalAbsentID}
	}
	return nil
}
func (f *evalFixture) chat(t *testing.T, c evaluation.TaskCase, tr *evaluation.TaskTrial) {
	input := map[string]any{"question": c.Question, "sessionId": "eval-" + c.ID}
	if c.Page != "" {
		page := map[string]any{"entity": "project", "entityId": f.ids.project, "route": "/projects/" + itoa(f.ids.project)}
		if ids := f.selection(c); len(ids) > 0 {
			page["selection"] = ids
		}
		input["page"] = page
	}
	if c.Scenario == "page" {
		input["tools"] = []map[string]any{{"name": "baseline_page_context", "description": "Current page", "parameters": map[string]any{"type": "object", "properties": map[string]any{}}}}
	}
	path := "/api/ai/runs"
	if c.Entry == "assistant" {
		path = "/api/assistant/agent"
	}
	response := f.actor.request(t, "POST", path, input, true)
	switch {
	case c.Entry == "assistant" && response.Code == http.StatusOK:
		reply := decodeBody[genassistant.AssistantAgentReply](t, response)
		if reply.RunID == nil {
			t.Fatal("no persisted assistant task")
		}
		tr.RootRunID = *reply.RunID
		if c.Scenario == "page" {
			if reply.PageCall == nil || reply.ResumeToken == nil {
				t.Fatal("missing browser wait")
			}
			ret := map[string]any{"question": c.Question, "sessionId": input["sessionId"], "runId": tr.RootRunID, "resumeToken": *reply.ResumeToken, "toolCallId": reply.PageCall.ID, "toolResult": `{"route":"/projects","selection":"confirmed"}`}
			resumed := f.actor.request(t, "POST", path, ret, true)
			if resumed.Code != http.StatusOK {
				t.Fatalf("resume status %d", resumed.Code)
			}
			reply = decodeBody[genassistant.AssistantAgentReply](t, resumed)
			f.pageReturned = reply.PageCall == nil && reply.RunID != nil && *reply.RunID == tr.RootRunID
			tr.HumanActions++
			if c.Human == "page-replay" {
				replay := f.actor.request(t, "POST", path, ret, true)
				f.replayed = slices.Contains([]int{400, 404, 409}, replay.Code)
			}
		}
		f.answer = reply.Content
	case c.Entry == "workbench" && response.Code == http.StatusCreated:
		run := decodeBody[genai.AIRun](t, response)
		tr.RootRunID = run.ID
		f.answer = run.Answer
	case c.Scenario == "revoked" || c.Scenario == "interrupted" || c.Scenario == "lost-reply":
		tr.RootRunID = f.scalar(t, "SELECT id FROM ai_runs WHERE tenant_id='tenant-a' AND account_id=$1 AND session_id=$2", f.owner, input["sessionId"])
	default:
		t.Fatalf("entry returned HTTP %d", response.Code)
	}
	tr.Checks["entry"] = tr.RootRunID != 0
	f.capture(tr)
}

func (f *evalFixture) capture(tr *evaluation.TaskTrial) {
	m := f.model
	m.mu.Lock()
	defer m.mu.Unlock()
	f.replies = slices.Clone(m.replies)
	f.commands = slices.Clone(m.sent)
	tr.Rounds = slices.Clone(m.rounds)
	if !m.first.IsZero() {
		ms := m.first.Sub(f.start).Milliseconds()
		tr.FirstResponseMS = &ms
	}
	f.approvalIDs = nil
	for _, r := range f.replies {
		if r.ApprovalID > 0 {
			f.approvalIDs = append(f.approvalIDs, r.ApprovalID)
		}
		if r.Replayed && slices.ContainsFunc(f.replies, func(first evalReply) bool { return !first.Replayed && first.InvocationID == r.InvocationID }) {
			f.replayed = true
		}
	}
	if m.refused || m.revoked {
		f.rejected = true
	}
	if m.pageSent {
		f.pageReturned = f.pageReturned && m.pageReceived && strings.Contains(f.answer, "confirmed")
	}
}
