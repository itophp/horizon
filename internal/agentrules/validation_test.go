package agentrules

import (
	"testing"
)

func TestValidationGateChecksTrackedAndUntrackedProductionSources(t *testing.T) {
	root := testRoot(t)
	git(t, root, "init", "-q")
	writeFile(t, root, "applications/demo/handler.go", "package demo\nfunc handler()error {return contracts.Problem(\"invalid\")}\n")
	git(t, root, "add", "applications")
	writeFile(t, root, "apps/web/src/i18n/locales/en/admin.json", `{"errors":{"issue":{"required":"Enter a value."}}}`)
	writeFile(t, root, "apps/web/src/i18n/locales/zh-CN/admin.json", `{"message":"请检查输入内容和数据关联关系。"}`)
	writeFile(t, root, "apps/web/src/i18n/locales/en/governance.json", `{"invalid":"Check the values and try again."}`)
	writeFile(t, root, "apps/web/src/i18n/locales/zh-CN/governance.json", `{"invalid":"请检查输入后重试。"}`)
	writeFile(t, root, "foundation/gen/ignored.go", "generated fixture")
	err := CheckValidationErrors(root)
	expectError(t, err, "applications/demo/handler.go:2", "apps/web/src/i18n/locales/zh-CN/admin.json:1",
		"apps/web/src/i18n/locales/en/governance.json:1", "apps/web/src/i18n/locales/zh-CN/governance.json:1")
	writeFile(t, root, "apps/web/src/i18n/locales/en/governance.json", "{}")
	writeFile(t, root, "apps/web/src/i18n/locales/zh-CN/governance.json", "{}")
	writeFile(t, root, "applications/demo/handler.go", "package demo\nfunc handler()error {return contracts.Invalid(\"required\",\"name\",\"\")}\n")
	writeFile(t, root, "apps/web/src/i18n/locales/zh-CN/admin.json", `{"errors":{"issue":{"required":"请输入名称。"}}}`)
	if err := CheckValidationErrors(root); err != nil {
		t.Fatal(err)
	}
}

func TestValidationGateRejectsEmptyIssuesAndAllowsForwarding(t *testing.T) {
	for _, tc := range []struct {
		expression string
		reject     bool
	}{
		{`&contracts.ValidationIssue{}`, true},
		{`&contracts.ValidationIssue{Field:"name"}`, true},
		{`contracts.ValidationIssue{Reason:"  "}`, true},
		{`contracts.ValidationIssue{"", "name", ""}`, true},
		{`contracts.Invalid("", "name", "")`, true},
		{`map[string]any{"code":"invalid","issue":map[string]any{}}`, true},
		{`map[string]any{"code":"invalid","issue":map[string]any{"reason":" "}}`, true},
		{`contracts.ValidationIssue{Reason: previous.Reason}`, false},
		{`contracts.ValidationIssue{"required", "name", ""}`, false},
		{`map[string]any{"code":"invalid","issue":previous}`, false},
		{`map[string]any{"code":"invalid","issue":map[string]any{"reason": reason}}`, false},
	} {
		t.Run(tc.expression, func(t *testing.T) {
			source := []byte("package sample\nvar issue = " + tc.expression)
			sites, err := bareValidationSites("applications/sample.go", source, map[string]int{"required": 2})
			if err != nil || (len(sites) > 0) != tc.reject {
				t.Fatalf("got %v, %v", sites, err)
			}
		})
	}
}

func TestValidationGateRecognizesSyntaxAndKeepsStructuredIssues(t *testing.T) {
	const code = `package sample
func validate() {
	_ = Problem(
		"invalid",
	)
	_ = problem("invalid")
	_ = errors.New("invalid")
	_ = IAMProblem{Code: "invalid"}
	deny(w, 400, "invalid")
	_ = Invalid("required", "input.name", "")
	_ = Error{Code: "invalid", Issue: issue}
	_ = Problem("forbidden")
	// return Problem("invalid")
}`
	sites, err := bareValidationSites("applications/sample.go", []byte(code), map[string]int{"required": 2})
	if err != nil || len(sites) != 5 {
		t.Fatalf("got %v, %v", sites, err)
	}
}

func TestValidationGateRequiresTranslatedReasons(t *testing.T) {
	sites, err := bareValidationSites("applications/sample.go", []byte(`package sample
func validate() {
_ = contracts.Invalid("missingOwner", "owner", "")
_ = invalid("missingOwner", "owner", "")
_ = contracts.ValidationIssue{Reason:"missingOwner"}
}`), map[string]int{"missingOwner": 1})
	if err != nil || len(sites) != 3 || sites[0].line != 3 {
		t.Fatalf("%v: %v", sites, err)
	}
}
