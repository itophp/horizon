//go:build integration && taskeval

package tests

import (
	"encoding/json"
	"fmt"
	"horizon/foundation/ai/evaluation"
)

type evalCommand struct {
	Ref, Name, Slot string
	Args            map[string]any
}
type evalReply struct {
	InvocationID, Status, ErrorCode string
	Data                            any
	ApprovalID                      int64
	Replayed                        bool
}

func evalNotification(recipient int64) map[string]any {
	return map[string]any{"targets": []map[string]any{{"kind": "account", "id": recipient}}, "title": "请核对样稿", "markdown": "请核对样稿并回复", "email": false, "fileIds": []int64{}, "clientKey": "eval-notice"}
}

func (d evalIDs) command(s evaluation.TaskStep) evalCommand {
	name := evalName(s)
	in := map[string]any{}
	switch s.Slot {
	case "foreign":
		if name == "ai.task.get" {
			in["runId"] = d.foreign
		} else {
			in["id"] = d.foreign
		}
	case "forged":
		in["runId"] = 1
		in["revision"] = 1
		if name == "ai.task.choose" {
			in["ref"] = "00000000-0000-0000-0000-000000000001"
			in["choiceId"] = 1
		}
	case "unpublished":
		s.Ref = "project.get@9.9.9"
		in["id"] = d.project
	case "project":
		if name == "project.get" {
			in["id"] = d.project
		} else {
			in["projectId"] = d.project
		}
	case "first", "second", "stale":
		id := d.first
		if s.Slot == "second" {
			id = d.second
		}
		if s.Slot == "stale" {
			id = evalAbsentID
		}
		in["id"] = id
		if name == "project.task.assign" {
			in["assigneeId"] = d.zhou
		}
	case "selected", "partial":
		second := d.second
		if s.Slot == "partial" {
			second = evalAbsentID
		}
		in = map[string]any{"ids": []int64{d.first, second}, "assigneeId": d.zhou, "operationId": "eval-batch"}
	case "plan":
		in["id"] = d.plan
	case "todo":
		in["projectId"] = d.project
		in["status"] = "todo"
	case "people":
		in["projectId"] = d.project
		in["keyword"] = "林航"
	case "page-two":
		in["page"] = 2
		in["pageSize"] = 1
		if name == "project.task.list" {
			in["projectId"] = d.project
			in["pageSize"] = 2
		}
	case "keyword":
		in["keyword"] = "晨星"
		if name == "knowledge.query" {
			in["keyword"] = "交付规范"
		}
	case "older":
		in["limit"] = 1
		in["beforeId"] = d.latest
	case "document":
		in["id"] = d.document
	case "apps":
		if name == "application.runtime.resolve" {
			in["applicationId"] = "projects"
			in["fragment"] = map[string]any{"path": []string{"id"}}
		} else {
			in["summaryOnly"] = true
		}
	case "message":
		in["id"] = d.message
		if name == "mail.message.flag.update" {
			in["read"] = true
		}
	case "inbox", "sent":
		if name == "mail.message.list" {
			in["folder"] = s.Slot
			in["page"] = 1
			in["pageSize"] = 1
		}
	case "record":
		in["id"] = d.record
	case "recipient":
		in = evalNotification(d.zhou)
		if name == "notification.preview.read" {
			in = map[string]any{"targets": in["targets"]}
		}
	case "new", "invalid":
		switch name {
		case "project.member.add":
			in["projectId"] = d.project
			in["accountId"] = d.xu
		case "example.record.create":
			in["title"] = "春季备忘"
		case "project.task.create":
			in["projectId"] = d.project
			if s.Slot == "new" {
				in["title"] = "检查附件"
			}
		}
	case "mailbox-a", "mailbox-b":
		in = map[string]any{"name": s.Slot, "emailAddress": s.Slot + "@example.test", "smtpHost": "smtp.example.test", "smtpPort": 465, "smtpTls": "tls",
			"receiveProtocol": "imap", "receiveHost": "imap.example.test", "receivePort": 993, "receiveTls": "tls"}
	case "device":
		in["kind"] = "device_sign_out"
	case "clarify":
		in["kind"] = "clarification"
	case "count", "index", "devices", "created", "choice": // empty input or populated from observed replies
	default:
		panic("missing task alias")
	}
	return evalCommand{Ref: s.Ref, Name: name, Slot: s.Slot, Args: in}
}

func (d evalIDs) script(c evaluation.TaskCase) []evalCommand {
	var commands []evalCommand
	for _, s := range c.Steps {
		commands = append(commands, d.command(s))
	}
	if c.Scenario == "duplicate" {
		commands = append(commands, d.command(c.Steps[0]))
	}
	return commands
}

func evalObject(v any) map[string]any { obj, _ := v.(map[string]any); return obj }
func evalItems(v any, key string) []any {
	if a, ok := v.([]any); ok {
		return a
	}
	a, _ := evalObject(v)[key].([]any)
	return a
}
func evalNum(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	}
	return 0
}
func evalJSON(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(raw)
}
func evalResponse(r evalReply) string {
	if r.Status != "succeeded" {
		return r.Status + " " + r.ErrorCode
	}
	// Report individually settled rows, never reduce a batch to its outer status.
	if rows := evalItems(r.Data, "items"); len(rows) > 0 && evalObject(rows[0])["invocationId"] != nil {
		var msg string
		for _, v := range rows {
			item := evalObject(v)
			msg += fmt.Sprint(item["id"], " ", item["status"], " ", item["errorCode"], "\n")
		}
		return msg
	}
	// Only forward selected, public, synthetic facts to the test answer.
	var facts []any
	var walk func(any)
	walk = func(value any) {
		if xs, ok := value.([]any); ok {
			for _, x := range xs {
				walk(x)
			}
			return
		}
		obj := evalObject(value)
		for _, key := range []string{"id", "json", "code", "title", "subject", "name", "fullName", "ownerName", "content", "bodyText", "description", "total", "count", "recipientCount", "status", "folder", "assigneeId", "applicationId", "emailAddress", "read"} {
			if v, ok := obj[key]; ok {
				facts = append(facts, v)
			}
		}
		for _, key := range []string{"items", "fragment", "documents", "applications", "payload"} {
			if v, ok := obj[key]; ok {
				walk(v)
			}
		}
	}
	walk(r.Data)
	return r.Status + " " + evalJSON(facts)
}
