package main

import (
	"bytes"
	"encoding/json"
	"io"
	"reflect"
	"strings"
	"testing"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/workflow/spec"
)

func queryCatalog() catalog {
	return catalog{
		SchemaVersion: 1, Source: "compiled", Revision: "abc", Modified: "true",
		Items: []item{
			{Kind: "capability", ID: "record.create", Version: "1", Title: "Create\na record", Tags: []string{"sample", "write"},
				Definition: contracts.Definition{Domain: "records", Layer: contracts.LayerAtomic, Risk: contracts.RiskMedium, Executor: "go:create"}},
			{Kind: "capability", ID: "record.create", Version: "2", Description: "New implementation",
				Definition: contracts.Definition{Domain: "records", Layer: contracts.LayerOrchestration, Risk: contracts.RiskHigh, Executor: "workflow:create@1"}},
			{Kind: "capability", ID: "record.create.check", Version: "1",
				Definition: contracts.Definition{Domain: "records", Layer: contracts.LayerAtomic, Risk: contracts.RiskLow, ReadOnly: true}},
		},
	}
}

func renderQuery(t *testing.T, out output, args ...string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	out.stdout, out.stderr = &stdout, &stderr
	q, err := parseQuery("capability", args, out)
	if err != nil {
		t.Fatal(err)
	}
	if err := q.writeCatalog(out, queryCatalog()); err != nil {
		t.Fatal(err)
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected diagnostics: %q", stderr.String())
	}
	return stdout.String()
}

func TestQueryJSONLinesKeepVersionsAndFieldTypes(t *testing.T) {
	raw := renderQuery(t, output{piped: true}, "--id", "record.create", "--fields", "id, version,layer,executor,readOnly", "--jsonl")
	lines := strings.Split(strings.TrimSuffix(raw, "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected two records: %s", raw)
	}
	for i, line := range lines {
		var row map[string]any
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatal(err)
		}
		want := map[string]any{
			"kind": "capability", "id": "record.create", "version": []string{"1", "2"}[i],
			"layer": []string{"atomic", "orchestration"}[i], "executor": []string{"go:create", "workflow:create@1"}[i],
			"readOnly": false,
		}
		if !reflect.DeepEqual(row, want) {
			t.Fatalf("got %v, want %v", row, want)
		}
	}
	raw = renderQuery(t, output{}, "--jsonl", "--search", "SAMPLE")
	var row struct {
		Title      string
		Tags       []string
		Definition json.RawMessage
	}
	if err := json.Unmarshal([]byte(raw), &row); err != nil || strings.Count(raw, "\n") != 1 || row.Title != "Create\na record" || len(row.Tags) != 2 || row.Definition != nil {
		t.Fatalf("invalid summary %s: %v", raw, err)
	}
}

func TestQueryFiltersBeforeProjection(t *testing.T) {
	for _, tc := range []struct {
		filters string
		version string
	}{
		{"--search RECORD.CREATE --domain records --layer orchestration --risk high", "2"},
		{"--search=implementation", "2"},
		{"--search=sample", "1"},
		{"--read-only --layer atomic --risk low", "1"},
		{"--id record.create --read-only", ""},
		{"--domain other", ""},
		{"--layer orchestration --risk medium", ""},
	} {
		t.Run(tc.filters, func(t *testing.T) {
			args := append(strings.Fields(tc.filters), "--fields", "version")
			raw := renderQuery(t, output{json: true}, args...)
			var got struct {
				SchemaVersion              int
				Source, Revision, Modified string
				Items                      []map[string]any
			}
			if err := json.Unmarshal([]byte(raw), &got); err != nil {
				t.Fatal(err)
			}
			if got.SchemaVersion != 1 || got.Source != "compiled" || got.Revision != "abc" || got.Modified != "true" || got.Items == nil {
				t.Fatalf("catalog metadata or items lost: %s", raw)
			}
			if tc.version == "" {
				if len(got.Items) != 0 || renderQuery(t, output{}, append(args, "--jsonl")...) != "" {
					t.Fatalf("expected no matches: %s", raw)
				}
			} else if len(got.Items) != 1 || len(got.Items[0]) != 3 || got.Items[0]["version"] != tc.version {
				t.Fatalf("unexpected projection: %s", raw)
			}
		})
	}
}

func TestQueryOutputSelection(t *testing.T) {
	legacy := renderQuery(t, output{piped: true})
	if !json.Valid([]byte(legacy)) || strings.Contains(legacy, "definition") || strings.Contains(legacy, "executor") || legacy != renderQuery(t, output{json: true}) {
		t.Fatalf("unexpected JSON summary: %s", legacy)
	}
	table := renderQuery(t, output{})
	if !strings.HasPrefix(table, "ID ") || strings.Count(table, "\n") != 4 || !strings.Contains(table, "Create a record") || table != renderQuery(t, output{piped: true}, "--table") {
		t.Fatalf("unexpected table: %s", table)
	}
	full := renderQuery(t, output{}, "--full")
	if !json.Valid([]byte(full)) || !strings.Contains(full, `"definition"`) {
		t.Fatalf("lost full definitions: %s", full)
	}
	raw := renderQuery(t, output{}, "--jsonl", "--full", "--risk", "high")
	var row item
	if err := json.Unmarshal([]byte(raw), &row); err != nil || row.Definition == nil || row.Version != "2" || strings.Count(raw, "\n") != 1 {
		t.Fatalf("invalid full JSONL: %s: %v", raw, err)
	}
}

func TestQuerySearchAndReferences(t *testing.T) {
	q, err := parseQuery("search", []string{"--verbose", "--jsonl"}, output{})
	if err != nil || !q.matches(item{Kind: "page", Route: "/test/--VERBOSE"}) {
		t.Fatalf("literal query did not match route: %v", err)
	}
	ref := reference{"workflow", "build@1", "create", "record.create@2"}
	for _, format := range []string{"json", "jsonl", "table"} {
		var buf bytes.Buffer
		args := []string{"capability:record.create@2"}
		if format != "json" {
			args = append(args, "--"+format)
		}
		out := output{stdout: &buf, piped: true}
		q, err := parseQuery("refs", args, out)
		if err != nil || q.target != ref.Target {
			t.Fatalf("refs target %q: %v", q.target, err)
		}
		if err = q.writeReferences(out, []reference{ref}); err != nil {
			t.Fatal(err)
		}
		switch format {
		case "json":
			var rows []reference
			if err = json.Unmarshal(buf.Bytes(), &rows); err != nil || len(rows) != 1 || rows[0] != ref {
				t.Fatalf("unexpected refs array %s: %v", buf.String(), err)
			}
		case "jsonl":
			var row reference
			if err = json.Unmarshal(buf.Bytes(), &row); err != nil || row != ref || bytes.Count(buf.Bytes(), []byte("\n")) != 1 {
				t.Fatalf("unexpected refs line %s: %v", buf.String(), err)
			}
		case "table":
			if !strings.Contains(buf.String(), "OWNER") || !strings.Contains(buf.String(), ref.Target) {
				t.Fatalf("unexpected refs table: %s", buf.String())
			}
		}
	}
}

func TestQuerySectionsPreserveSchemasAndMappings(t *testing.T) {
	d := contracts.Definition{
		Name: "record.create", Permission: "records:admin", Risk: contracts.RiskHigh, Approval: contracts.ApprovalConfirm,
		MachineCallable: true, DelegationResourceID: "id",
		Input: &contracts.Schema{Type: "object", Required: []string{"name"}},
	}
	e := item{Kind: "capability", ID: d.Name, Version: "2", Definition: d}
	row := e.sections([]string{"--input", "--output", "--policy"})
	policy := row["policy"].(map[string]any)
	if len(row) != 6 || row["input"] != d.Input || row["output"] != d.Output {
		t.Fatalf("unexpected capability projection: %v", row)
	}
	if policy["authorization"] != contracts.AuthorizationAuthorized || policy["permission"] != d.Permission || policy["authority"] != d.Authority() ||
		policy["risk"] != d.Risk || policy["approval"] != d.Approval || policy["readOnly"] != false ||
		policy["machineCallable"] != true || policy["delegationResourceId"] != "id" || policy["retrySafe"] != false {
		t.Fatalf("unexpected policy projection: %v", policy)
	}
	steps := []spec.Step{{
		ID: "create", Capability: d.Name, Version: "2", DependsOn: []string{"validate"},
		Input:        map[string]spec.Mapping{"code": {From: "validate", Field: "code"}},
		Compensation: &spec.Compensation{Capability: "record.reverse", Version: "1"},
	}}
	e = item{Kind: "workflow", ID: "create", Version: "1", Definition: spec.Definition{Steps: steps}}
	if got := e.sections([]string{"--steps"}); len(got) != 4 || !reflect.DeepEqual(got["steps"], steps) {
		t.Fatalf("workflow projection lost step details: %v", got)
	}
}

func TestQueryRejectsInvalidOptionsBeforeLoading(t *testing.T) {
	for _, tc := range []struct{ command, reason string }{
		{"capability --fields id,madeUp", "madeUp"},
		{"capability --fields definition", "definition"},
		{"workflow --fields layer", "layer"},
		{"workflow --domain records", "domain"},
		{"page --read-only", "read-only"},
		{"capability --domain --layer atomic", "domain"},
		{"capability --search", "search"},
		{"capability --fields id --full", "--full"},
		{"catalog --table --full", "--full"},
		{"catalog --table --jsonl", "--table"},
		{"workflow get example@1 --output", "--output"},
		{"capability get example@1 --steps", "--steps"},
		{"graph schema --table", "schema"},
		{"refs workflow:build", "capability:"},
		{"search --jsonl", "query"},
	} {
		t.Run(tc.command, func(t *testing.T) {
			args := strings.Fields(tc.command)
			var stdout bytes.Buffer
			err := inspect(args[0], args[1:], output{stdout: &stdout})
			if err == nil || !strings.Contains(err.Error(), tc.reason) || stdout.Len() != 0 {
				t.Fatalf("expected %q with empty stdout, got %v, %q", tc.reason, err, stdout.String())
			}
		})
	}
	if _, err := parseQuery("catalog", []string{"--jsonl"}, output{json: true}); err == nil {
		t.Fatal("accepted conflicting JSON and JSONL")
	}
}

func TestQueryMultipleVersionsNeedExplicitSelection(t *testing.T) {
	items := queryCatalog().Items
	if _, err := findItem(items, "capability", "record.create"); err == nil || !strings.Contains(err.Error(), "id@version") {
		t.Fatalf("ambiguous lookup: %v", err)
	}
	if got, err := findItem(items, "capability", "record.create@2"); err != nil || got.Version != "2" {
		t.Fatalf("pinned lookup: %v, %v", got, err)
	}
}

func TestQueryCapabilityFiltersScopeCrossTypeDiscovery(t *testing.T) {
	for _, name := range []string{"search", "catalog"} {
		args := []string{"--domain", "records", "--read-only", "--jsonl"}
		if name == "search" {
			args = append([]string{"record"}, args...)
		}
		q, err := parseQuery(name, args, output{})
		if err != nil {
			t.Fatal(err)
		}
		if q.kind != "capability" || !q.matches(queryCatalog().Items[2]) || q.matches(item{Kind: "workflow", ID: "record"}) {
			t.Errorf("%s did not scope the query to read-only capabilities", name)
		}
	}
}

func TestQueryListFormatsStayOnDiscoveryCommands(t *testing.T) {
	for _, tc := range []struct{ command, reason string }{
		{"--jsonl commands", "--jsonl"},
		{"--table logs", "--table"},
		{"--jsonl graph --json", "--json"},
		{"--json --table workflow", "--table"},
		{"--jsonl workflow get example@1", "--jsonl"},
		{"--table graph schema", "schema"},
	} {
		t.Run(tc.command, func(t *testing.T) {
			err := run(strings.Fields(tc.command))
			if err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("expected error mentioning %q, got %v", tc.reason, err)
			}
		})
	}
}

func TestValidateWorkflowWithDeployedGraph(t *testing.T) {
	if err := validateWorkflow("../../docs/generated/workflows/example-archive-graph-plan.workflow.json", output{json: true, stdout: io.Discard}); err != nil {
		t.Fatal(err)
	}
}
