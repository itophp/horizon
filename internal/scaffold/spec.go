// Package scaffold plans and applies local, reviewable builtin plugin sources.
// Plans are untrusted data. Neither file names nor executable bytes come from a plan.
package scaffold

import (
	"encoding/json"
	"fmt"
	"go/token"
	"io/fs"
	"regexp"
	"slices"
	"strings"

	js "github.com/google/jsonschema-go/jsonschema"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/plugin"
)

const TemplateVersion = "builtin-v1"

type Spec struct {
	SchemaVersion int    `json:"schemaVersion"`
	Mode          string `json:"mode"`
	Module        string `json:"module"`
	Plugin        struct {
		ID      string `json:"id"`
		Version string `json:"version"`
	} `json:"plugin"`
	Application struct {
		ID    string `json:"id"`
		Route string `json:"route"`
	} `json:"application"`
	Entities []Entity `json:"entities,omitempty"`
	Actions  []Action `json:"actions"`
	Locales  []string `json:"locales"`
	View     *View    `json:"view,omitempty"`
}

type Entity struct {
	Name string `json:"name"`
}
type Action struct {
	Ref    string `json:"ref"`
	Entity string `json:"entity"`
	Kind   string `json:"kind"`
	Reuse  bool   `json:"reuse,omitempty"`
}

type View struct {
	Ref     string   `json:"ref"`
	Rows    string   `json:"rows"`
	Key     string   `json:"key"`
	Title   Label    `json:"title"`
	Empty   Label    `json:"empty"`
	Columns []Column `json:"columns"`
}
type Label struct {
	En   string `json:"en"`
	ZhCN string `json:"zhCN"`
}
type Column struct {
	Field string `json:"field"`
	Label Label  `json:"label"`
}
type Catalog struct {
	Definitions  []contracts.Definition
	Applications []ar.ApplicationV2
	Entities     []contracts.Entity
	Plugins      []plugin.Manifest
}

var moduleName = regexp.MustCompile("^[a-z][a-z0-9_]*$")
var appName = regexp.MustCompile("^[a-z][a-z0-9_-]*$")
var route = regexp.MustCompile("^(/[a-z][a-z0-9_-]*)+$")
var refName = regexp.MustCompile(`^[a-z][a-zA-Z0-9_-]*(\.[a-zA-Z][a-zA-Z0-9_-]*)+@(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
var fieldName = regexp.MustCompile("^[a-zA-Z][a-zA-Z0-9_]*$")

func (s Spec) validate() error {
	if s.SchemaVersion != 1 || !slices.Contains([]string{"new-module", "existing-module"}, s.Mode) {
		return fmt.Errorf("unsupported schemaVersion or mode")
	}
	if !moduleName.MatchString(s.Module) || token.Lookup(s.Module).IsKeyword() || s.Module == "main" || s.Module == "init" {
		return fmt.Errorf("module: expected a Go library package name")
	}
	if !appName.MatchString(s.Application.ID) || !route.MatchString(s.Application.Route) {
		return fmt.Errorf("invalid application id or route")
	}
	if len(s.Actions) == 0 {
		return fmt.Errorf("actions: at least one fixed reference is required")
	}
	if len(s.Locales) != 2 || !slices.Contains(s.Locales, "zh-CN") || !slices.Contains(s.Locales, "en") {
		return fmt.Errorf("locales must contain en and zh-CN")
	}
	entities := map[string]int{}
	for i, e := range s.Entities {
		if !moduleName.MatchString(e.Name) {
			return fmt.Errorf("entities[%d].name invalid", i)
		}
		if j, ok := entities[e.Name]; ok {
			return fmt.Errorf("entities[%d] repeats entities[%d]", i, j)
		}
		entities[e.Name] = i
	}
	refs := map[string]int{}
	for i, a := range s.Actions {
		if !refName.MatchString(a.Ref) || !moduleName.MatchString(a.Entity) || !(a.Kind == "query" || a.Kind == "command") {
			return fmt.Errorf("actions[%d]: invalid action", i)
		}
		if j, ok := refs[a.Ref]; ok {
			return fmt.Errorf("actions[%d] repeats actions[%d]", i, j)
		}
		refs[a.Ref] = i
		if _, ok := entities[a.Entity]; !ok && !a.Reuse && s.Mode == "new-module" {
			return fmt.Errorf("actions[%d]: unknown entity %s", i, a.Entity)
		}
	}
	return nil
}

func (s Spec) manifest(tree fs.FS, deps []plugin.Dependency) (plugin.Manifest, error) {
	m := plugin.Manifest{ID: s.Plugin.ID, Version: s.Plugin.Version, APIVersion: plugin.APIVersion, Mode: "builtin", Extensions: []string{"application"}, Dependencies: deps}
	if len(s.Entities) > 0 {
		m.Extensions = append(m.Extensions, "entity")
	}
	for _, a := range s.Actions {
		if a.Reuse {
			continue
		}
		if !slices.Contains(m.Extensions, "capability") {
			m.Extensions = append(m.Extensions, "capability", "permission")
		}
		if a.Kind == "command" && !slices.Contains(m.Extensions, "event") {
			m.Extensions = append(m.Extensions, "event")
		}
	}
	raw, err := fs.ReadFile(tree, "foundation/kernel/plugin/manifest.schema.json")
	if err != nil {
		return m, err
	}
	var schema js.Schema
	if err = json.Unmarshal(raw, &schema); err != nil {
		return m, err
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		return m, err
	}
	body, err := json.Marshal(m)
	if err != nil {
		return m, err
	}
	var obj any
	if err = json.Unmarshal(body, &obj); err != nil {
		return m, err
	}
	if err = resolved.Validate(obj); err != nil {
		return m, fmt.Errorf("plugin manifest: %w", err)
	}
	return m, nil
}

func (v View) validate(d contracts.Definition) error {
	if !registry.Discoverable(d, contracts.OriginHumanUI) || !d.ReadOnly || d.Authority() == "" || d.Risk != contracts.RiskLow || d.Approval != contracts.ApprovalAuto || d.Input == nil || len(d.Input.Required) > 0 || d.Output == nil || d.Output.HasConfidentialFields() {
		return fmt.Errorf("view requires a public projection of a low-risk authorized query without mandatory inputs")
	}
	rows := d.Output.Properties[v.Rows]
	if rows == nil || rows.Type != "array" || rows.Items == nil || rows.Items.Type != "object" || !slices.Contains(rows.Items.Required, v.Key) || len(v.Columns) == 0 {
		return fmt.Errorf("view requires a typed result array, required key and columns")
	}
	labels := []Label{v.Title, v.Empty}
	seen := map[string]bool{}
	for i, col := range v.Columns {
		f := rows.Items.Properties[col.Field]
		if seen[col.Field] || !fieldName.MatchString(col.Field) || f == nil || f.UIOnly || !slices.Contains([]string{"integer", "number", "boolean", "string"}, f.Type) {
			return fmt.Errorf("view.columns[%d]: duplicate or unavailable field", i)
		}
		seen[col.Field] = true
		labels = append(labels, col.Label)
	}
	for _, l := range labels {
		if strings.TrimSpace(l.En) == "" || strings.TrimSpace(l.ZhCN) == "" {
			return fmt.Errorf("view requires paired translations")
		}
	}
	return nil
}
