package hr

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"horizon/foundation/ai/attachment"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
)

func TestResumeJoinsDutiesWithinEachJobAndKeepsProjectsSeparate(t *testing.T) {
	source := []string{
		"甲厂 计划员", "排产", "检查进度",
		"乙厂 检验员", "核对首件", "登记结果",
		"产线改造 组长", "设计工装", "检验自动化", "优化取样",
	}
	out, err := decodeResume(`{"items":[
		{"group":"experience","values":{"employer":"甲厂","position":"计划员"},"lines":[1]},
		{"group":"experience","values":{"responsibility":"排产"},"lines":[2]},
		{"group":"experience","values":{"responsibility":"检查进度"},"lines":[3]},
		{"group":"experience","values":{"employer":"乙厂","position":"检验员"},"lines":[4]},
		{"group":"experience","values":{"responsibility":"核对首件"},"lines":[5]},
		{"group":"experience","values":{"responsibility":"登记结果"},"lines":[6]},
		{"group":"projects","values":{"projectName":"产线改造","role":"组长"},"lines":[7]},
		{"group":"projects","values":{"description":"设计工装"},"lines":[8]},
		{"group":"projects","values":{"projectName":"检验自动化"},"lines":[9]},
		{"group":"projects","values":{"description":"优化取样"},"lines":[10]}
	]}`, source, "content")
	if err != nil {
		t.Fatal(err)
	}
	items := array(out.Data.(object), "items")
	want := []object{
		{"employer": "甲厂", "position": "计划员", "responsibility": "排产\n检查进度"},
		{"employer": "乙厂", "position": "检验员", "responsibility": "核对首件\n登记结果"},
		{"projectName": "产线改造", "role": "组长", "description": "设计工装"},
		{"projectName": "检验自动化", "description": "优化取样"},
	}
	if len(items) != len(want) {
		t.Fatal(items)
	}
	offset := 0
	for i, row := range want {
		item := items[i].(object)
		n := []int{3, 3, 2, 2}[i]
		if !reflect.DeepEqual(item["values"], row) || item["evidence"] != strings.Join(source[offset:offset+n], "\n") ||
			len(array(item, "lines")) != n {
			t.Fatal(item)
		}
		offset += n
	}
}

func TestResumeRepeatedHeadingSeparatesRolesAndTenures(t *testing.T) {
	out, err := decodeResume(`{"items":[
		{"group":"experience","values":{"employer":"甲厂","position":"计划员","start":"2020/1","responsibility":"排产"},"lines":[1]},
		{"group":"experience","values":{"employer":"甲厂","position":"计划员","start":"2020.01","responsibility":"核料"},"lines":[2]},
		{"group":"experience","values":{"employer":"甲厂","position":"组长","start":"2020.01","responsibility":"调度"},"lines":[3]},
		{"group":"experience","values":{"employer":"甲厂","position":"组长","start":"2024.01","responsibility":"培训\n巡检"},"lines":[4,5,6]}
	]}`, []string{"甲厂 计划员 2020/1 排产", "甲厂 计划员 2020.01 核料", "甲厂 组长 2020.01 调度", "甲厂 组长 2024.01", "1. 培训", "2. 巡检"}, "fileId")
	if err != nil {
		t.Fatal(err)
	}
	rows := array(out.Data.(object), "items")
	if len(rows) != 3 || rows[0].(object)["values"].(object)["responsibility"] != "排产\n核料" ||
		rows[2].(object)["values"].(object)["responsibility"] != "培训\n巡检" {
		t.Fatal(rows)
	}
}

func TestResumeRejectsOrphansAndInvalidDutyEvidence(t *testing.T) {
	const job = `{"group":"experience","values":{"employer":"甲厂"},"lines":[1]}`
	const project = `{"group":"projects","values":{"projectName":"排产"},"lines":[2]}`
	const orphan = `{"group":"experience","values":{"responsibility":"核料"},"lines":[3]}`
	for _, rows := range []string{
		orphan, job + "," + project + "," + orphan, job + "," + orphan,
		`{"group":"projects","values":{"description":"核料"},"lines":[3]}`,
		`{"group":"experience","values":{"employer":"甲厂","responsibility":"排产\n调度"},"lines":[1,2,3]}`,
		`{"group":"experience","values":{"employer":"甲厂","responsibility":"核料\n排产"},"lines":[1,2,3]}`,
	} {
		_, err := decodeResume(`{"items":[`+rows+`]}`, []string{"甲厂", "排产", "核料"}, "content")
		if issue := c.IssueOf(err); issue == nil || issue.Reason != "hrModelEvidence" || issue.Field != "content" {
			t.Fatal(rows, err)
		}
	}
}

func TestPDFResumeKeepsContinuationEvidenceOnConsecutivePages(t *testing.T) {
	const header = `{"group":"experience","page":1,"values":{"employer":"甲厂","responsibility":"核料"},"evidence":"甲厂 核料"}`
	const duty = `{"group":"experience","page":2,"values":{"responsibility":"巡检"},"evidence":"巡检"}`
	p := New(nil, nil, nil)
	response := `{"items":[` + header + "," + duty + `]}`
	p.generate = func(_ context.Context, _ *identity.Principal, _, prompt string, _ object, _ *c.Schema, _ []attachment.Image) (string, error) {
		if !strings.Contains(prompt, "projects") || !strings.Contains(prompt, "responsibility") {
			t.Fatal("missing grouping instructions")
		}
		return response, nil
	}
	source := resumeSource{pages: make([]attachment.Image, 3)}
	out, err := p.extractSelected(t.Context(), nil, source, []int{1, 2})
	if err != nil {
		t.Fatal(err)
	}
	items := array(out.Data.(object), "items")
	if len(items) != 1 {
		t.Fatal(items)
	}
	row := items[0].(object)
	if integer(row, "page") != 1 || integer(row, "endPage") != 2 || row["evidence"] != "甲厂 核料\n巡检" ||
		row["values"].(object)["responsibility"] != "核料\n巡检" {
		t.Fatal(row)
	}
	for _, bad := range []string{
		strings.Replace(response, `"page":2`, `"page":3`, 1),
		strings.Replace(response, `"evidence":"巡检"`, `"evidence":"核料"`, 1),
		strings.ReplaceAll(response, "巡检", strings.Repeat("验", profileTextLimit)),
	} {
		response = bad
		_, err = p.extractSelected(t.Context(), nil, source, []int{1, 2, 3})
		if issue := c.IssueOf(err); issue == nil || issue.Reason != "hrModelEvidence" {
			t.Fatal("accepted a gap, inconsistent evidence or oversized merged duties", err)
		}
	}
}
