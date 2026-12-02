package agentrules

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

type inventory struct {
	SchemaVersion int               `json:"schemaVersion"`
	Instructions  []string          `json:"instructions"`
	References    []string          `json:"references"`
	Skills        []skill           `json:"skills"`
	Gates         map[string]string `json:"gates"`
	Tasks         []task            `json:"tasks"`
}

type skill struct {
	Name string `json:"name"`
	File string `json:"file"`
	Kind string `json:"kind"`
}

type task struct {
	ID           string   `json:"id"`
	Skills       []string `json:"skills"`
	Instructions []string `json:"instructions"`
	Tools        []string `json:"tools"`
	Gates        []string `json:"gates"`
}

type Counts struct {
	Instructions int
	Skills       int
	Tasks        int
	Gates        int
}

var skillName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Check validates the rules in the working tree against the executable's command table.
func Check(root string, commands []string) (Counts, error) {
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return Counts{}, err
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return Counts{}, err
	}
	data, err := readRule(root, "docs/agent-policy.json")
	if err != nil {
		return Counts{}, err
	}
	policy, err := decodeInventory(data)
	if err != nil {
		return Counts{}, fmt.Errorf("docs/agent-policy.json: %w", err)
	}
	if err := policy.checkRoutes(commands); err != nil {
		return Counts{}, err
	}

	documents := newDocuments(root)
	var failures []error
	for _, entry := range policy.Skills {
		body, err := validateSkill(root, entry)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		failures = append(failures, documents.checkLinks(entry.File, body))
	}
	budgets := make(map[string]int, len(policy.Instructions))
	for _, name := range policy.Instructions {
		body, err := readRule(root, name)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		budgets[path.Dir(name)] = len(body)
		failures = append(failures, documents.checkLinks(name, body))
	}
	for _, name := range policy.References {
		body, err := readRule(root, name)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		failures = append(failures, documents.checkLinks(name, body))
	}
	for _, name := range policy.Instructions {
		const limit = 32 * 1024
		bytes := 0
		for dir := path.Dir(name); ; dir = path.Dir(dir) {
			bytes += budgets[dir]
			if dir == "." {
				break
			}
		}
		if bytes > limit {
			failures = append(failures, fmt.Errorf("instruction chain exceeds 32 KiB: %s (%d bytes, limit %d)", name, bytes, limit))
		}
	}
	if err := policy.checkFiles(root); err != nil {
		failures = append(failures, err)
	}
	return Counts{len(policy.Instructions), len(policy.Skills), len(policy.Tasks), len(policy.Gates)}, errors.Join(failures...)
}

func decodeInventory(data []byte) (inventory, error) {
	var policy inventory
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if !json.Valid(data) {
		return policy, errors.New("invalid JSON")
	}
	if err := decoder.Decode(&policy); err != nil {
		return policy, err
	}
	// JSON is a subset of YAML. The existing YAML decoder rejects repeated mapping keys.
	var uniqueKeys map[string]any
	if err := yaml.Unmarshal(data, &uniqueKeys); err != nil {
		return policy, err
	}
	return policy, nil
}

func (p inventory) checkRoutes(commands []string) error {
	if p.SchemaVersion != 1 {
		return fmt.Errorf("unsupported agent policy schema: %d", p.SchemaVersion)
	}
	if !slices.Contains(p.Instructions, "AGENTS.md") {
		return errors.New("root AGENTS.md is required")
	}
	if len(p.Gates) == 0 {
		return errors.New("gate routing is required")
	}
	for _, name := range p.Instructions {
		if err := validRulePath(name, "AGENTS.md"); err != nil {
			return err
		}
	}
	var names, files, taskIDs []string
	for _, entry := range p.Skills {
		if err := validRulePath(entry.File, "SKILL.md"); err != nil {
			return err
		}
		if !strings.HasPrefix(entry.File, ".agents/skills/") {
			return fmt.Errorf("skill must be under .agents/skills: %s", entry.File)
		}
		names = append(names, entry.Name)
		files = append(files, entry.File)
	}
	for _, entry := range p.Tasks {
		taskIDs = append(taskIDs, entry.ID)
	}
	for _, list := range []struct {
		label  string
		values []string
	}{
		{"instructions", p.Instructions}, {"references", p.References}, {"skill names", names}, {"skill files", files}, {"task ids", taskIDs},
	} {
		if err := checkList(list.label, list.values); err != nil {
			return err
		}
	}
	for gate, target := range p.Gates {
		if strings.TrimSpace(gate) == "" || !slices.Contains(commands, target) {
			return fmt.Errorf("gate %q references missing Horizon CLI command: %q", gate, target)
		}
	}
	for _, entry := range p.Tasks {
		for _, list := range []struct {
			label  string
			values []string
		}{
			{"skills", entry.Skills}, {"instructions", entry.Instructions}, {"tools", entry.Tools}, {"gates", entry.Gates},
		} {
			if err := checkList(entry.ID+"."+list.label, list.values); err != nil {
				return err
			}
		}
		for _, name := range entry.Skills {
			if !slices.Contains(names, name) {
				return fmt.Errorf("task %s references unknown skill: %s", entry.ID, name)
			}
		}
		for _, name := range entry.Instructions {
			if !slices.Contains(p.Instructions, name) {
				return fmt.Errorf("task %s references unregistered instructions: %s", entry.ID, name)
			}
		}
		for _, name := range entry.Gates {
			if _, ok := p.Gates[name]; !ok {
				return fmt.Errorf("task %s references unknown gate: %s", entry.ID, name)
			}
		}
	}
	return nil
}

func checkList(label string, values []string) error {
	if len(values) == 0 {
		return fmt.Errorf("expected non-empty list: %s", label)
	}
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		if value == "" || strings.TrimSpace(value) != value || seen[value] {
			return fmt.Errorf("invalid or duplicate item in %s: %q", label, value)
		}
		seen[value] = true
	}
	return nil
}

func validRulePath(name, base string) error {
	if !fs.ValidPath(name) || path.Base(name) != base {
		return fmt.Errorf("expected a repository-relative %s path: %q", base, name)
	}
	return nil
}

func (p inventory) checkFiles(root string) error {
	command := exec.Command("git", "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--",
		":(top,glob)**/AGENTS.md", ":(top,glob).agents/skills/**/SKILL.md")
	command.Dir = root
	output, err := command.Output()
	if err != nil {
		var child *exec.ExitError
		if errors.As(err, &child) {
			return fmt.Errorf("list repository rules with Git: %w: %s", err, strings.TrimSpace(string(child.Stderr)))
		}
		return fmt.Errorf("list repository rules with Git: %w", err)
	}
	expected := make(map[string]bool, len(p.Instructions)+len(p.Skills))
	for _, name := range p.Instructions {
		expected[name] = true
	}
	for _, entry := range p.Skills {
		expected[entry.File] = true
	}
	seen := make(map[string]bool)
	var failures []error
	for name := range strings.SplitSeq(strings.TrimSuffix(string(output), "\x00"), "\x00") {
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		if expected[name] {
			continue
		}
		_, err := os.Lstat(filepath.Join(root, filepath.FromSlash(name)))
		if errors.Is(err, fs.ErrNotExist) {
			continue // A tracked rule deleted in the working tree can be removed from the inventory.
		}
		if err != nil {
			failures = append(failures, err)
			continue
		}
		failures = append(failures, fmt.Errorf("unregistered rule: %s", name))
	}
	var missing []string
	for name := range expected {
		if !seen[name] {
			missing = append(missing, name)
		}
	}
	slices.Sort(missing)
	for _, name := range missing {
		failures = append(failures, fmt.Errorf("registered rule is absent from the Git-visible working tree: %s", name))
	}
	return errors.Join(failures...)
}

func validateSkill(root string, entry skill) ([]byte, error) {
	if entry.Kind != "project" && entry.Kind != "upstream" {
		return nil, fmt.Errorf("unknown skill ownership: %s", entry.Name)
	}
	if !skillName.MatchString(entry.Name) || len(entry.Name) > 64 ||
		(entry.Kind == "project" && (!strings.HasPrefix(entry.Name, "baseline-") || path.Base(path.Dir(entry.File)) != entry.Name)) {
		return nil, fmt.Errorf("invalid skill name or directory: %s", entry.File)
	}
	data, err := readRule(root, entry.File)
	if err != nil {
		return nil, err
	}
	content := strings.ReplaceAll(strings.TrimPrefix(string(data), "\uFEFF"), "\r\n", "\n")
	if !strings.HasPrefix(content, "---\n") {
		return nil, fmt.Errorf("missing skill frontmatter: %s", entry.File)
	}
	frontmatter, body, ok := strings.Cut(strings.TrimPrefix(content, "---\n")+"\n", "\n---\n")
	if !ok {
		return nil, fmt.Errorf("missing closing skill frontmatter delimiter: %s", entry.File)
	}
	meta, err := yamlMapping([]byte(frontmatter))
	if err != nil {
		return nil, fmt.Errorf("invalid skill frontmatter %s: %w", entry.File, err)
	}
	if meta["name"] != entry.Name {
		return nil, fmt.Errorf("invalid or mismatched skill name: %s", entry.File)
	}
	description, _ := meta["description"].(string)
	if strings.TrimSpace(description) == "" || utf8.RuneCountInString(description) > 1100 || strings.Contains(description, "[TODO:") {
		return nil, fmt.Errorf("missing or unfinished skill description: %s", entry.File)
	}
	if strings.TrimSpace(body) == "" {
		return nil, fmt.Errorf("empty skill instructions: %s", entry.File)
	}
	if entry.Kind == "project" {
		name := path.Join(path.Dir(entry.File), "agents/openai.yaml")
		data, err := readRule(root, name)
		if err != nil {
			return nil, err
		}
		if _, err := yamlMapping(data); err != nil {
			return nil, fmt.Errorf("invalid skill agent metadata %s: %w", name, err)
		}
	}
	return []byte(body), nil
}

func yamlMapping(data []byte) (map[string]any, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var fields map[string]any
	if err := decoder.Decode(&fields); err != nil {
		return nil, err
	}
	if len(fields) == 0 {
		return nil, errors.New("expected a non-empty YAML mapping")
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, errors.New("YAML must contain exactly one document")
	}
	return fields, nil
}

func localPath(root, name string) (string, error) {
	localized, err := filepath.Localize(name)
	if err != nil {
		return "", fmt.Errorf("expected repository-relative path: %q", name)
	}
	actual, err := filepath.EvalSymlinks(filepath.Join(root, localized))
	if err != nil {
		return "", err
	}
	relative, err := filepath.Rel(root, actual)
	if err != nil || !filepath.IsLocal(relative) {
		return "", fmt.Errorf("path escapes repository: %q", name)
	}
	return actual, nil
}

func readRule(root, name string) ([]byte, error) {
	file, err := localPath(root, name)
	if err != nil {
		return nil, fmt.Errorf("rule %s: %w", name, err)
	}
	info, err := os.Stat(file)
	if err != nil {
		return nil, fmt.Errorf("rule %s: %w", name, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected regular file: %s", name)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("rule %s: %w", name, err)
	}
	if strings.TrimSpace(string(data)) == "" {
		return nil, fmt.Errorf("empty rule/reference: %s", name)
	}
	return data, nil
}
