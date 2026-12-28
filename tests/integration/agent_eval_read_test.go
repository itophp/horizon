//go:build integration && taskeval

package tests

import (
	"slices"
	"strings"
	"testing"

	"horizon/foundation/ai/evaluation"
)

// Compare returned business facts with known synthetic resources. Tool
// success alone cannot satisfy a list, page, content or scope assertion.
func (f *evalFixture) results(t *testing.T, c evaluation.TaskCase) bool {
	d := f.ids
	reads := 0
	for i, cmd := range f.commands {
		if i >= len(f.replies) {
			return false
		}
		reply := f.replies[i]
		if reply.Status != "succeeded" {
			return false
		}
		value := reply.Data
		item := evalObject(value)
		rows := evalItems(value, "items")
		contains := func(s string) bool { return strings.Contains(evalJSON(value), s) }
		ids := func(key string, expected ...int64) bool {
			if len(expected) != len(rows) {
				return false
			}
			for _, id := range expected {
				if !slices.ContainsFunc(rows, func(v any) bool { return evalNum(evalObject(v)[key]) == id }) {
					return false
				}
			}
			return true
		}
		ok := false
		switch cmd.Name {
		case "project.list":
			ok = ids("id", d.project) && evalNum(item["page"]) == evalNumDefault(cmd.Args["page"], 1) && evalNum(item["total"]) == evalNumDefault(cmd.Args["page"], 1)
		case "project.get":
			ok = evalNum(item["id"]) == d.project && item["code"] == "STAR" && item["name"] == "晨星" && evalNum(item["ownerId"]) == f.owner
		case "project.task.get":
			title := "校对样稿"
			if cmd.Slot == "second" {
				title = "排版确认"
			}
			ok = evalNum(item["id"]) == evalNum(cmd.Args["id"]) && item["title"] == title && item["description"] == title+"说明"
		case "project.task.list":
			if cmd.Slot == "todo" {
				ok = ids("id", d.first, d.second, d.third) && evalNum(item["total"]) == 3 && !contains("已完成检查")
			} else {
				ok = ids("id", d.first, d.second) && evalNum(item["page"]) == 2 && evalNum(item["total"]) == 4
			}
		case "project.plan.get":
			ok = evalNum(item["id"]) == d.plan && item["title"] == "发布检查"
		case "project.plan.list":
			ok = ids("id", d.plan) && contains("发布检查")
		case "project.member.list":
			members := []int64{f.owner, d.zhou}
			if c.Actor == "reader" {
				members = append(members, f.adminID)
			}
			ok = ids("accountId", members...) && contains("小周")
		case "project.member.search":
			ok = ids("accountId", d.linA, d.linB) && contains("林航")
		case "knowledge.list":
			ok = contains("交付规范") && contains("目录说明") && !contains("交付前需要双人复核")
		case "knowledge.query":
			rows = evalItems(value, "documents")
			ok = ids("id", d.document) && contains("交付规范")
		case "knowledge.read":
			ok = evalNum(item["id"]) == d.document && item["content"] == "交付前需要双人复核"
		case "mail.message.unread.count":
			ok = evalNum(item["count"]) == 1
		case "mail.message.get":
			ok = evalNum(item["id"]) == d.message && item["bodyText"] == "请周五校对样稿"
		case "mail.message.list":
			id, title := d.message, "对版安排"
			if cmd.Slot == "sent" {
				id, title = d.sent, "印刷须知"
			}
			ok = ids("id", id) && contains(title) && evalNum(item["total"]) == 1
		case "mail.mailbox.list":
			ok = ids("id", d.mailbox) && contains("收发邮箱")
		case "application.runtime.list", "application.runtime.resolve":
			ok = contains("projects")
		case "notification.inbox.read":
			ok = contains("请核对样稿")
		case "notification.preview.read":
			ok = evalNum(item["recipientCount"]) == 1
		case "example.record.get":
			ok = evalNum(item["id"]) == evalNum(cmd.Args["id"]) && item["title"] == "春季备忘"
		default:
			continue
		}
		if !ok {
			if slices.Contains(c.Expect.Checks, "read-result") {
				var keys []string
				for k := range item {
					keys = append(keys, k)
				}
				var fields []string
				if len(rows) > 0 {
					for k := range evalObject(rows[0]) {
						fields = append(fields, k)
					}
				}
				t.Logf("unexpected %s facts, fields=%v rows=%d keys=%v", cmd.Name, keys, len(rows), fields)
			}
			return false
		}
		reads++
	}
	return reads > 0
}
func evalNumDefault(v any, fallback int64) int64 {
	if v == nil {
		return fallback
	}
	return evalNum(v)
}
