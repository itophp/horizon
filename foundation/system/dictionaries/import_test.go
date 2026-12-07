package dictionaries

import (
	"strings"
	"testing"

	"horizon/foundation/kernel/capability/contracts"
)

func TestCSVFormulaProtectionRoundTripsLabels(t *testing.T) {
	for _, label := range []string{"=SUM(1,1)", "  =HYPERLINK(1)", "\n@command", "-1", "\tlabel", "'literal", "ordinary", "中文"} {
		encoded := formulaEscape(label)
		if formulaUnescape(encoded) != label {
			t.Fatal("label changed", label)
		}
		if strings.ContainsAny(strings.TrimLeft(label, " \t\r\n")[:1], "=+-@") && !strings.HasPrefix(encoded, "'") {
			t.Fatal("formula not escaped", label)
		}
	}
}

func TestImportDraftKeepsParserAndItemIssues(t *testing.T) {
	_, problems := parseImport("csv", "code,labelEn,sort\na,A,not-a-number\n")
	if len(problems) != 1 {
		t.Fatalf("expected one parser diagnostic, got %v", problems)
	}
	for _, tc := range []struct{ diagnostic, field, reason, constraint string }{
		{problems[0], "content.rows[1].sort", "type", "integer"},
		{"3:labelEn:maxLength:200", "content.rows[2].labelEn", "maxLength", "200"},
	} {
		err := importPreviewError(tc.diagnostic)
		apiError(&err)
		issue := contracts.IssueOf(err)
		if contracts.Code(err) != "invalid" || issue == nil || issue.Field != tc.field || issue.Reason != tc.reason || issue.Constraint != tc.constraint {
			t.Errorf("unexpected public error for %s: %+v", tc.diagnostic, issue)
		}
	}
}
func TestImportRejectsDuplicateColumnsAndMalformedRows(t *testing.T) {
	for _, content := range []string{"code,code,labelEn\na,a,A\n", "code,labelEn\na,A,extra\n", "code,labelEn,sort\na,A,not-number\n"} {
		_, errors := parseImport("csv", content)
		if len(errors) == 0 {
			t.Fatal("invalid CSV accepted")
		}
	}
	_, errors := parseImport("json", `{"items":[]} {"items":[]}`)
	if len(errors) == 0 {
		t.Fatal("multiple JSON documents accepted")
	}
}
