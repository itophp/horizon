package agentrules

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const skillFile = ".agents/skills/baseline-test/SKILL.md"
const agentFile = ".agents/skills/baseline-test/agents/openai.yaml"

func testRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func writeFile(t *testing.T, root, name, content string) {
	t.Helper()
	file := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func git(t *testing.T, root string, args ...string) {
	t.Helper()
	command := exec.Command("git", args...)
	command.Dir = root
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func expectError(t *testing.T, err error, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if err == nil || !strings.Contains(err.Error(), part) {
			t.Fatalf("expected error containing %q, got %v", part, err)
		}
	}
}

func fixture(t *testing.T) (string, inventory) {
	t.Helper()
	root := testRoot(t)
	git(t, root, "init", "-q")
	writeFile(t, root, "AGENTS.md", "记录 Phase 10 的背景。\n\n[规则](docs/reference.md#开发规则)\n")
	writeFile(t, root, "docs/reference.md", "# 开发规则\n")
	writeFile(t, root, skillFile, "---\nname: baseline-test\ndescription: >-\n  A folded description\n  for the test skill.\n---\nDo the work.\n")
	writeFile(t, root, agentFile, "interface:\n  display_name: Tests\n")
	policy := inventory{
		SchemaVersion: 1, Instructions: []string{"AGENTS.md"}, References: []string{"docs/reference.md"},
		Skills: []skill{{"baseline-test", skillFile, "project"}}, Gates: map[string]string{"rules": "check-rules"},
		Tasks: []task{{"feature", []string{"baseline-test"}, []string{"AGENTS.md"}, []string{"git"}, []string{"rules"}}},
	}
	return root, policy
}

func savePolicy(t *testing.T, root string, policy inventory) {
	t.Helper()
	data, err := json.Marshal(policy)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, "docs/agent-policy.json", string(data))
}

func TestRuleInventory(t *testing.T) {
	root, policy := fixture(t)
	savePolicy(t, root, policy)
	counts, err := Check(root, []string{"check-rules"})
	if err != nil || counts != (Counts{1, 1, 1, 1}) {
		t.Fatalf("expected valid repository, got %+v, %v", counts, err)
	}
}

func TestRouteErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*inventory)
		want   string
	}{
		{"missing skill", func(p *inventory) { p.Tasks[0].Skills[0] = "unknown" }, "unknown skill"},
		{"missing gate", func(p *inventory) { p.Tasks[0].Gates[0] = "unknown" }, "unknown gate"},
		{"missing command", func(p *inventory) { p.Gates["rules"] = "unknown" }, "missing Horizon CLI command"},
		{"missing instruction", func(p *inventory) { p.Tasks[0].Instructions[0] = "apps/AGENTS.md" }, "unregistered instructions"},
		{"escaped inventory path", func(p *inventory) { p.Skills[0].File = "../SKILL.md" }, "repository-relative SKILL.md"},
		{"duplicate tool", func(p *inventory) { p.Tasks[0].Tools = []string{"git", "git"} }, "duplicate item"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, policy := fixture(t)
			tc.mutate(&policy)
			expectError(t, policy.checkRoutes([]string{"check-rules"}), tc.want)
		})
	}
}

func TestRejectInvalidPolicyJSON(t *testing.T) {
	for raw, want := range map[string]string{
		`{"schemaVersion":1,"schemaVersion":2}`:         "already defined",
		`{"gates":{"rules":"one","rules":"two"}}`:       "already defined",
		`{"schemaVersion":1,"unexpectedProperty":true}`: "unknown field",
		`{} {}`: "invalid JSON",
	} {
		_, err := decodeInventory([]byte(raw))
		expectError(t, err, want)
	}
}

func TestGitInventoryUsesActualIgnoreRules(t *testing.T) {
	root, policy := fixture(t)
	writeFile(t, root, ".gitignore", "/scratch/\n/force-tracked/\n*.tmp/\n")
	writeFile(t, root, "scratch/AGENTS.md", "Ignored root checkout.\n")
	writeFile(t, root, "apps/ignored.tmp/AGENTS.md", "Ignored glob.\n")
	writeFile(t, root, "apps/.gitignore", "/preview/\n")
	writeFile(t, root, "apps/preview/AGENTS.md", "Ignored below apps.\n")
	writeFile(t, root, "apps/scratch/AGENTS.md", "The root pattern does not match this file.\n")
	writeFile(t, root, "force-tracked/AGENTS.md", "Tracked rules still apply.\n")
	git(t, root, "add", "-f", "force-tracked/AGENTS.md")
	expectError(t, policy.checkFiles(root), "unregistered rule: apps/scratch/AGENTS.md", "unregistered rule: force-tracked/AGENTS.md")
	policy.Instructions = append(policy.Instructions, "apps/scratch/AGENTS.md", "force-tracked/AGENTS.md")
	if err := policy.checkFiles(root); err != nil {
		t.Fatal(err)
	}
	policy.Instructions = append(policy.Instructions[:2], "scratch/AGENTS.md")
	if err := os.Remove(filepath.Join(root, "force-tracked", "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	err := policy.checkFiles(root)
	expectError(t, err, "registered rule is absent from the Git-visible working tree: scratch/AGENTS.md")
	if strings.Contains(err.Error(), "force-tracked") {
		t.Fatalf("deleted tracked rule should not be rediscovered: %v", err)
	}
}

func TestInstructionChainCountsOnlyItsAncestors(t *testing.T) {
	root, policy := fixture(t)
	policy.Instructions = append(policy.Instructions, "apps/AGENTS.md", "other/AGENTS.md", "apps/nested/AGENTS.md")
	writeFile(t, root, "apps/AGENTS.md", strings.Repeat("父", 8000))
	writeFile(t, root, "other/AGENTS.md", strings.Repeat("另", 8000))
	writeFile(t, root, "apps/nested/AGENTS.md", "Scoped rules.")
	savePolicy(t, root, policy)
	if _, err := Check(root, []string{"check-rules"}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, "apps/nested/AGENTS.md", strings.Repeat("子", 4000))
	_, err := Check(root, []string{"check-rules"})
	expectError(t, err, "instruction chain exceeds 32 KiB: apps/nested/AGENTS.md")
}

func TestRejectMalformedSkillMetadata(t *testing.T) {
	root, policy := fixture(t)
	entry := policy.Skills[0]
	writeFile(t, root, agentFile, "interface: [\n")
	_, err := validateSkill(root, entry)
	expectError(t, err, "invalid skill agent metadata")
	writeFile(t, root, agentFile, "interface: {}\n")
	writeFile(t, root, skillFile, "---\nname: baseline-test\ndescription: first\ndescription: second\n---\nDo the work.\n")
	_, err = validateSkill(root, entry)
	expectError(t, err, "invalid skill frontmatter", "already defined")
}
