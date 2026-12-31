// Package accessreview compares test observations with the two deployment inventories.
// It does not register capabilities or grant access.
package accessreview

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"horizon/foundation/kernel/capability/contracts"
)

// InteractionOrigin is the exact set of controls that transport a request,
// record a person's decision or prove the original design session. A tag or
// an inventory row alone must never turn a business action into a protocol.
func InteractionOrigin(ref string) contracts.Origin {
	switch ref {
	case "ai.task.request@1.0.0":
		return contracts.OriginAgent
	case "ai.task.choose@1.0.0":
		return contracts.OriginHumanUI
	}
	return ""
}

// Check requires an exact match. The root is relative to the test package.
func Check(t testing.TB, root, kind string, got map[string]string) {
	t.Helper()
	target := "master"
	if _, err := os.Stat(filepath.Join(root, "applications", "hr")); err == nil {
		target = "hr"
	} else if !os.IsNotExist(err) {
		t.Fatal(err)
	}
	file, err := os.Open(filepath.Join(root, "docs", "ai-access-"+kind+".tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	r := csv.NewReader(file)
	r.Comma = '\t'
	records, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) < 2 || len(records[0]) < 3 || records[0][0] != "build" || records[0][1] != "ref" {
		t.Fatal("invalid access review")
	}
	want := map[string]string{}
	for _, row := range records[1:] {
		switch row[0] {
		case "master", "hr":
			if row[0] != target {
				continue
			}
		case "both":
		default:
			t.Fatalf("unknown build %q", row[0])
		}
		if _, ok := want[row[1]]; ok {
			t.Fatalf("duplicate review %s", row[1])
		}
		if kind == "runtime" {
			origin := InteractionOrigin(row[1])
			if origin == "" || (origin == contracts.OriginAgent && row[2] != "agent-only") ||
				(origin == contracts.OriginHumanUI && row[2] != "human-only") {
				t.Errorf("a reviewed snapshot cannot authorize a business directory gap: %s %s", row[1], row[2])
			}
		}
		want[row[1]] = strings.Join(row[2:], "\t")
	}
	for key, value := range got {
		if old, ok := want[key]; !ok || old != value {
			t.Errorf("review human/AI authority, scope and approval for %s before changing docs/ai-access-%s.tsv\nreviewed: %s\ncurrent:  %s", key, kind, old, value)
		}
		delete(want, key)
	}
	for key := range want {
		t.Errorf("missing %s review subject: %s", kind, key)
	}
	t.Logf("%s %s: compared %d entries", target, kind, len(got))
}
