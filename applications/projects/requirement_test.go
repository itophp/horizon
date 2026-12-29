package projects

import (
	"strings"
	"testing"

	"horizon/foundation/kernel/capability/contracts"
)

const exampleRequirements = `{
  "schemaVersion":1,
  "features":[{"id":"F","name":"接待","version":"1","status":"add"}],
  "flows":[{"id":"F","name":"访客","version":"v1","featureIds":["F"]},
           {"id":"H","name":"入职","version":"v2","featureIds":["F"]}],
  "apps":[{"id":"OA","name":"OA","version":"1","group":"内部"},{"id":"HR","name":"HR","version":"2","group":"人事"}],
  "stories":[{"id":"S1","name":"查询","version":"1","description":"## 访客说明","source":"Excel","acceptance":"限本人"},
             {"id":"S2","name":"通知","version":"2","description":"","source":"","acceptance":""}],
  "steps":[{"id":"D1","name":"接待","version":"1","flowId":"F","role":"访客","appId":"OA","storyIds":["S1","S2"],
            "pageIds":["P1"],"fieldIds":["A"],"edges":[{"id":"e1","to":"D2","condition":"允许"},{"id":"e2","to":"D2","condition":"转交"}]},
           {"id":"D2","name":"复核","version":"1","flowId":"H","role":"人事","appId":"HR","storyIds":["S2"],
            "pageIds":[],"fieldIds":[],"edges":[{"id":"e3","to":"D1","condition":""}]}],
  "pages":[{"id":"P1","name":"详情","version":"1","appId":"OA","parentId":"","role":"申请人","kind":"detail","rule":"","source":"","fieldIds":["A"],
            "jumps":[{"id":"j","to":"P2","condition":""}]},
           {"id":"P2","name":"详情","version":"2","appId":"HR","parentId":"","role":"审批人","kind":"detail","rule":"","source":"","fieldIds":["A"],
            "jumps":[{"id":"back","to":"P1","condition":""}]}],
  "fields":[{"id":"A","name":"姓名","version":"1","objectId":"O","kind":"text","rule":"","source":"","refObjectId":""}],
  "objects":[{"id":"O","name":"访客","version":"1"}]
}`

func TestRequirementDocument(t *testing.T) {
	for _, doc := range []string{
		exampleRequirements,
		strings.Replace(exampleRequirements, "## 访客说明", strings.Repeat("正文 ", 100000), 1),
		`{"schemaVersion":1,"features":[],"flows":[],"apps":[],"stories":[],"steps":[],"pages":[],"fields":[],"objects":[]}`,
	} {
		if err := validateRequirementDocument([]byte(doc)); err != nil {
			t.Fatalf("valid document refused: %v %+v", err, contracts.IssueOf(err))
		}
	}
	for _, tc := range []struct{ name, from, to, reason string }{
		{"malformed", `"schemaVersion":1`, `"schemaVersion":`, "format"},
		{"duplicate key", `"schemaVersion":1`, `"schemaVersion":1,"schemaVersion":1`, "format"},
		{"future version", `"schemaVersion":1`, `"schemaVersion":2`, "maximum"},
		{"unknown key", `"name":"接待"`, `"name":"接待","secret":"private"`, "additionalProperties"},
		{"missing description", `"description":"## 访客说明",`, "", "required"},
		{"null", `"description":"## 访客说明"`, `"description":null`, "type"},
		{"duplicate item", `"id":"S2"`, `"id":"S1"`, "duplicate"},
		{"blank title", `"name":"入职"`, `"name":"  "`, "required"},
		{"unknown status", `"status":"add"`, `"status":"published"`, "enum"},
		{"missing feature", `"featureIds":["F"]`, `"featureIds":["H"]`, "format"},
		{"wrong object", `"objectId":"O"`, `"objectId":"OA"`, "format"},
		{"bad reference", `"refObjectId":""`, `"refObjectId":"missing"`, "format"},
		{"missing app", `"appId":"OA"`, `"appId":""`, "format"},
		{"unknown flow", `"flowId":"F"`, `"flowId":"x"`, "format"},
		{"unknown story", `["S1","S2"]`, `["private"]`, "format"},
		{"library story module", `"name":"查询"`, `"name":"查询","appId":"OA"`, "additionalProperties"},
		{"duplicate story", `["S1","S2"]`, `["S1","S1"]`, "duplicate"},
		{"invalid link", `"to":"D1"`, `"to":"P1"`, "format"},
		{"duplicate branch", `"id":"e2"`, `"id":"e1"`, "duplicate"},
		{"invalid jump", `"to":"P1"`, `"to":""`, "format"},
		{"directory loop", `"parentId":""`, `"parentId":"P1"`, "format"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := strings.Replace(exampleRequirements, tc.from, tc.to, 1)
			err := validateRequirementDocument([]byte(doc))
			issue := contracts.IssueOf(err)
			if contracts.Code(err) != "invalid" || issue == nil || issue.Reason != tc.reason ||
				!strings.Contains(issue.Field, "document") || strings.Contains(issue.Field+issue.Constraint, "private") {
				t.Fatalf("expected %s without submitted values; got %v %+v", tc.reason, err, issue)
			}
		})
	}
}

func TestLibraryAnalysisDocument(t *testing.T) {
	storiesOnly := `{"schemaVersion":1,"features":[],"flows":[],"apps":[],"steps":[],"pages":[],"fields":[],"objects":[],
		"stories":[{"id":"S1","name":"查询预约","role":"访客","version":"1","description":"想核对到访时间","source":"","acceptance":""}]}`
	old := strings.Replace(exampleRequirements, `"status":"add"`, `"description":"","acceptance":"","storyIds":["S1"]`, 1)
	current := strings.NewReplacer(
		`"flows":[`, `"flows":[{"id":"V","name":"预约","version":"1","featureIds":[],"appId":"OA","storyIds":["S1","S2"],"pageIds":["P1","P2"],"objectIds":["O"]},`,
		`"name":"查询"`, `"name":"查询","role":"门岗","appId":"HR"`,
		`"id":"D1"`, `"id":"D1","description":"第一步\n核对访客信息","objectIds":["O"]`,
		`"id":"O"`, `"id":"O","description":"访客档案"`,
	).Replace(old)
	for _, status := range []string{"pending", "developing", "ready_for_test", "testing", "completed", "released"} {
		example := strings.NewReplacer(`"id":"V"`, `"id":"V","developmentStatus":"`+status+`"`, `"role":"门岗"`, `"role":"门岗","developmentStatus":"`+status+`"`).Replace(current)
		if err := validateWorkspace([]byte(example), libraryDocumentSchema); err != nil {
			t.Fatalf("%s: %v", status, err)
		}
	}
	for _, doc := range []string{storiesOnly, old, current, strings.Replace(current, "第一步", strings.Repeat("核对 ", 100000), 1)} {
		if err := validateWorkspace([]byte(doc), libraryDocumentSchema); err != nil {
			t.Fatalf("valid library refused: %v %+v", err, contracts.IssueOf(err))
		}
	}
	for _, tc := range []struct{ name, from, to, reason string }{
		{"module", `"appId":"OA"`, `"appId":"missing"`, "format"},
		{"flow story", `"storyIds":["S1","S2"]`, `"storyIds":["missing"]`, "format"},
		{"flow page", `"pageIds":["P1","P2"]`, `"pageIds":["missing"]`, "format"},
		{"flow object", `"objectIds":["O"]`, `"objectIds":["missing"]`, "format"},
		{"duplicate object", `"objectIds":["O"]`, `"objectIds":["O","O"]`, "duplicate"},
		{"step object", `"objectIds":["O"],"name":"接待"`, `"objectIds":["missing"],"name":"接待"`, "format"},
		{"story role", `"role":"门岗"`, `"role":null`, "type"},
		{"story development", `"role":"门岗"`, `"developmentStatus":"unknown"`, "enum"},
		{"flow development", `"id":"V"`, `"id":"V","developmentStatus":""`, "enum"},
		{"unknown story module", `"appId":"HR"`, `"appId":"missing"`, "format"},
		{"empty story module", `"appId":"HR"`, `"appId":""`, "format"},
		{"multiple story modules", `"appId":"HR"`, `"appId":["HR","OA"]`, "type"},
		{"step description", `"description":"第一步\n核对访客信息"`, `"description":[]`, "type"},
		{"object description", `"description":"访客档案"`, `"description":false`, "type"},
		{"undeclared", `"role":"门岗"`, `"unknown":"门岗"`, "additionalProperties"},
		{"required list", `"featureIds":[],`, "", "required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := strings.Replace(current, tc.from, tc.to, 1)
			err := validateWorkspace([]byte(doc), libraryDocumentSchema)
			if issue := contracts.IssueOf(err); issue == nil || issue.Reason != tc.reason {
				t.Fatalf("expected %s, got %v %+v", tc.reason, err, issue)
			}
		})
	}
	plan := strings.Replace(exampleRequirements, `"name":"查询"`, `"name":"查询","role":"门岗"`, 1)
	if issue := contracts.IssueOf(validateRequirementDocument([]byte(plan))); issue == nil || issue.Reason != "additionalProperties" {
		t.Fatalf("plan should reject library-only attributes: %+v", issue)
	}
}

func TestRequirementCapabilityContracts(t *testing.T) {
	names := map[string]bool{
		libraryRead: true, librarySave: false,
		"project.requirement.planSearch": true, "project.requirement.workspaceGet": true,
		"project.requirement.batchApply": false, "project.requirement.baselineConfirm": false,
	}
	for _, entry := range New(nil).Entries() {
		d := entry.Definition
		if !strings.HasPrefix(d.Name, "project.requirement.") {
			continue
		}
		read, ok := names[d.Name]
		if !ok || d.Key() != d.Name+"@1.0.0" || d.Authority() != d.Name || d.ReadOnly != read {
			t.Fatalf("invalid or duplicate registration: %s", d.Key())
		}
		delete(names, d.Name)
		if err := d.Validate(); err != nil {
			t.Fatal(err)
		}
		if read {
			if !d.TransientResult || entry.Handler.Execute == nil || d.Permission != ReadPermission {
				t.Errorf("read must check permissions without persisting the result: %s", d.Key())
			}
		} else if entry.Handler.ExecuteTx == nil || d.Permission != WritePermission || !d.Idempotency.Required || len(d.SuccessEvents) != 1 {
			t.Errorf("write must be transactional with an event and replay key: %s", d.Key())
		}
		logged := d.Redact(contracts.Input{"projectId": 1, "planId": 2, "expectedRevision": 0, "document": exampleRequirements, "query": "private"})
		if logged["document"] != nil || logged["query"] != nil || logged["projectId"] != 1 {
			t.Errorf("invalid audit projection: %s", d.Key())
		}
	}
	if len(names) != 0 {
		t.Errorf("missing requirement actions: %v", names)
	}
}
