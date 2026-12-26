package scaffold

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/plugin"
	"horizon/internal/capcoverage"
)

type File struct {
	Path   string `json:"path"`
	Before string `json:"before"`
	After  string `json:"after"`
	Diff   string `json:"diff"`
}
type Plan struct {
	Template      string   `json:"template"`
	Spec          Spec     `json:"spec"`
	InputDigest   string   `json:"inputDigest"`
	CatalogDigest string   `json:"catalogDigest"`
	TreeDigest    string   `json:"treeDigest"`
	Files         []File   `json:"files,omitempty"`
	Patches       []File   `json:"patches"`
	Candidates    []string `json:"reuseCandidates,omitempty"`
	Blockers      []string `json:"blockers,omitempty"`
	Checks        []string `json:"checks"`
}
type inventory struct {
	ids    map[string]string
	tools  map[string]string
	hashes map[string]string
}

func sum(data []byte) string  { hash := sha256.Sum256(data); return hex.EncodeToString(hash[:]) }
func (s Spec) target() string { return "applications/" + s.Module }

func scan(tree fs.FS, s Spec, c Catalog) (inventory, error) {
	inv := inventory{map[string]string{}, map[string]string{}, map[string]string{}}
	for _, d := range c.Definitions {
		inv.ids["action:"+d.Key()] = "compiled " + d.Key()
		inv.ids["name:"+d.Name] = "compiled " + d.Key()
		inv.tools[d.ToolName()] = d.Name
	}
	for _, e := range c.Entities {
		inv.ids["entity:"+e.Name] = "compiled " + e.Domain
	}
	for _, p := range c.Plugins {
		if s.Mode == "new-module" || p.ID != s.Plugin.ID {
			inv.ids["plugin:"+p.ID] = "compiled " + p.ID
		}
	}
	for _, app := range c.Applications {
		if s.Mode == "existing-module" && app.Source == s.Plugin.ID {
			continue
		}
		loc := "compiled " + app.ID + "@" + app.Version
		inv.ids["app:"+app.ID] = loc
		inv.ids["route:"+app.Route] = loc
		if app.Protocol != nil {
			for _, page := range app.Protocol.Pages {
				inv.ids["route:"+page.Route] = loc + "/" + page.ID
			}
		}
	}
	for _, dir := range []string{"applications", "apps/web/src/features", "apps/web/src/i18n/locales", "apps/web/src/app", "deployment/register.go", "foundation/kernel/plugin/manifest.schema.json"} {
		err := fs.WalkDir(tree, dir, func(file string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.Type()&fs.ModeSymlink != 0 {
				return fmt.Errorf("symlink in scaffold input: %s", file)
			}
			if entry.IsDir() {
				if (s.Mode == "new-module" && file == s.target()) || strings.HasPrefix(path.Base(file), ".") {
					return fs.SkipDir
				}
				if s.Mode == "new-module" && file == "apps/web/src/features/"+s.Module {
					return fmt.Errorf("Web module already exists: %s", file)
				}
				return nil
			}
			if !entry.Type().IsRegular() {
				return fmt.Errorf("unexpected input: %s", file)
			}
			if strings.HasPrefix(file, "apps/web/src/features/") && path.Base(file) != "plugin.tsx" && path.Base(file) != "plugin.ts" && path.Base(file) != "translations.ts" {
				return nil
			}
			raw, err := fs.ReadFile(tree, file)
			if err != nil {
				return err
			}
			inv.hashes[file] = sum(raw)
			if strings.HasPrefix(file, "apps/web/src/i18n/locales/") && s.Mode == "new-module" && path.Base(file) == s.Module+".json" {
				return fmt.Errorf("translation namespace already exists: %s", file)
			}
			if file == s.target()+"/plugin.yaml" && s.Mode == "existing-module" {
				m, err := plugin.ParseManifest(raw)
				if err != nil {
					return err
				}
				if m.ID != s.Plugin.ID || m.Version != s.Plugin.Version {
					return fmt.Errorf("manifest mismatch at %s", file)
				}
			} else if path.Base(file) == "plugin.yaml" {
				m, err := plugin.ParseManifest(raw)
				if err != nil {
					return fmt.Errorf("%s: %w", file, err)
				}
				inv.ids["plugin:"+m.ID] = file
			}
			if !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go") || !strings.HasPrefix(file, "applications/") {
				return nil
			}
			return inv.scanGo(file, raw, strings.HasPrefix(file, s.target()+"/"))
		})
		if err != nil {
			return inv, err
		}
	}
	if s.Mode == "existing-module" && inv.hashes[s.target()+"/plugin.yaml"] == "" {
		return inv, fmt.Errorf("missing existing manifest at %s", s.target())
	}
	return inv, nil
}

func Build(s Spec, c Catalog, tree fs.FS) (Plan, error) {
	if err := s.validate(); err != nil {
		return Plan{}, err
	}
	if s.Mode == "new-module" {
		if _, err := fs.Stat(tree, s.target()); err == nil {
			return Plan{}, fmt.Errorf("target exists: %s", s.target())
		} else if !isMissing(err) {
			return Plan{}, err
		}
	}
	plan, _, err := prepare(s, c, tree)
	return plan, err
}

func prepare(s Spec, c Catalog, tree fs.FS) (Plan, map[string][]byte, error) {
	var p Plan
	if err := s.validate(); err != nil {
		return p, nil, err
	}
	inv, err := scan(tree, s, c)
	if err != nil {
		return p, nil, err
	}
	for _, key := range []string{"plugin:" + s.Plugin.ID, "app:" + s.Application.ID, "route:" + s.Application.Route} {
		if loc := inv.ids[key]; loc != "" {
			return p, nil, fmt.Errorf("%s already at %s", key, loc)
		}
	}
	for _, e := range s.Entities {
		if loc := inv.ids["entity:"+e.Name]; loc != "" {
			return p, nil, fmt.Errorf("entity %s already at %s", e.Name, loc)
		}
	}
	p.Template = TemplateVersion
	p.Spec = s
	if p.InputDigest, err = capcoverage.Digest(s); err != nil {
		return p, nil, err
	}
	if p.CatalogDigest, err = capcoverage.Digest(c); err != nil {
		return p, nil, err
	}
	if p.TreeDigest, err = treeDigest(inv); err != nil {
		return p, nil, err
	}
	p.Checks = []string{"plugin_contract", "registered_versions", "runtime_slots", "bilingual_labels", "authorized_success", "unauthorized_denial", "cross_tenant_denial", "out_of_scope_denial", "channel_coverage"}
	context := renderInput{Spec: s}
	var deps []plugin.Dependency
	for i, a := range s.Actions {
		name, version, _ := strings.Cut(a.Ref, "@")
		tool := (contracts.Definition{Name: name}).ToolName()
		if other := inv.tools[tool]; other != "" && other != name {
			return p, nil, fmt.Errorf("actions[%d] tool %s conflicts with %s at %s", i, tool, other, inv.ids["name:"+other])
		}
		inv.tools[tool] = name
		if a.Reuse {
			n := slices.IndexFunc(c.Definitions, func(d contracts.Definition) bool { return d.Key() == a.Ref })
			if n < 0 || a.Kind != "query" || !c.Definitions[n].ReadOnly || !slices.Contains(c.Definitions[n].EntityNames(), a.Entity) {
				return p, nil, fmt.Errorf("actions[%d]: incompatible reuse %s", i, a.Ref)
			}
			if s.View == nil || s.View.Ref != a.Ref {
				return p, nil, fmt.Errorf("actions[%d]: specify the view binding for %s", i, a.Ref)
			}
			d := c.Definitions[n]
			if err := s.View.validate(d); err != nil {
				return p, nil, err
			}
			context.Query = &d
			for _, m := range c.Plugins {
				if m.ID == d.Installation || m.Installation != "" && m.Installation == d.Installation {
					deps = append(deps, plugin.Dependency{ID: m.ID, Version: m.Version})
				}
			}
			if d.Installation != "" && len(deps) == 0 {
				return p, nil, fmt.Errorf("unresolved plugin for %s", a.Ref)
			}
			continue
		}
		if loc := inv.ids["action:"+a.Ref]; loc != "" {
			return p, nil, fmt.Errorf("actions[%d]: %s already at %s, review reuse", i, a.Ref, loc)
		}
		if loc := inv.ids["name:"+name]; loc != "" && s.Mode == "new-module" {
			return p, nil, fmt.Errorf("%s already at %s", name, loc)
		}
		for _, d := range c.Definitions {
			if d.Name == name || d.Entity == a.Entity && d.ReadOnly == (a.Kind == "query") {
				p.Candidates = append(p.Candidates, d.Key())
			}
		}
		context.New = append(context.New, contracts.Definition{Name: name, Version: version, Entity: a.Entity, ReadOnly: a.Kind == "query"})
		p.Blockers = append(p.Blockers, a.Ref+": confirm authority, scope, schemas, sensitive fields, audit and executor")
		if a.Kind == "command" {
			p.Blockers = append(p.Blockers, a.Ref+": confirm state, approval, idempotency, transaction and Outbox")
			p.Checks = append(p.Checks, "replay", "approval", "outbox", "rollback")
		}
	}
	if s.View != nil && context.Query == nil {
		return p, nil, fmt.Errorf("view requires an explicit reused query")
	}
	if len(s.Entities) > 0 {
		p.Blockers = append(p.Blockers, "confirm storage, migration entry, sqlc inputs and entity schema")
		p.Checks = append(p.Checks, "empty_install", "upgrade", "repeat_start", "migration_failure")
	}
	if s.View == nil {
		p.Blockers = append(p.Blockers, "confirm Runtime provider, form and list bindings")
	}
	if s.Mode == "existing-module" {
		p.Blockers = append(p.Blockers, "existing module: review patch only")
	}
	slices.Sort(p.Candidates)
	p.Candidates = slices.Compact(p.Candidates)
	slices.Sort(p.Checks)
	p.Checks = slices.Compact(p.Checks)
	m, err := s.manifest(tree, deps)
	if err != nil {
		return p, nil, err
	}
	context.Manifest = m
	context.Blockers = p.Blockers
	context.Checks = p.Checks
	files, patches, err := render(context, tree)
	if err != nil {
		return p, nil, err
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		p.Files = append(p.Files, addition(s.target()+"/"+name, files[name]))
	}
	p.Patches = patches
	return p, files, nil
}

func treeDigest(inv inventory) (string, error) { return capcoverage.Digest(inv.hashes) }
