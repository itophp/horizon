package scaffold

import (
	"fmt"
	"io/fs"
	"path"
	"reflect"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/metadata"
	"horizon/foundation/kernel/plugin"
	"horizon/internal/capcoverage"
	"horizon/internal/runtimelabels"
	"horizon/internal/strictjson"
)

// Evidence describes results supplied by the developer, not commands to run.
// A missing or stale attestation cannot turn the offline inventory green.
type Evidence struct {
	ModuleDigest string                `json:"moduleDigest"`
	Build        string                `json:"build"`
	Tests        map[string]TestResult `json:"tests"`
}
type TestResult struct {
	Test   string `json:"test"`
	Status string `json:"status"`
}
type Verification struct {
	ModuleDigest string            `json:"moduleDigest"`
	Build        string            `json:"build"`
	Files        map[string]string `json:"files"`
	Registered   bool              `json:"registered"`
	Missing      []string          `json:"missing"`
	Complete     bool              `json:"complete"`
}

func Verify(tree fs.FS, p Plan, c Catalog, schemas map[string]fs.FS, report capcoverage.Report, evidence Evidence) (Verification, error) {
	v := Verification{Files: map[string]string{}, Missing: []string{}, Build: report.Build}
	s := p.Spec
	if err := s.validate(); err != nil {
		return v, err
	}
	digest, err := capcoverage.Digest(s)
	if err != nil || p.InputDigest != digest || p.Template != TemplateVersion {
		return v, fmt.Errorf("invalid plan metadata")
	}
	module, err := fs.Sub(tree, s.target())
	if err != nil {
		return v, err
	}
	files := map[string]string{}
	startup := false
	if err = fs.WalkDir(module, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("unsafe file %s", name)
		}
		raw, err := fs.ReadFile(module, name)
		if err != nil {
			return err
		}
		if path.Dir(name) == "." && strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
			found, err := hasStartupCall(name, raw)
			if err != nil {
				return err
			}
			startup = startup || found
		}
		files[name] = sum(raw)
		v.Files[name] = "source"
		return nil
	}); err != nil {
		return v, err
	}
	need := func(ok bool, item string) {
		if !ok {
			v.Missing = append(v.Missing, item)
		}
	}
	raw, err := fs.ReadFile(module, "plugin.yaml")
	if err != nil {
		return v, err
	}
	manifest, err := plugin.ParseManifest(raw)
	if err != nil {
		return v, err
	}
	need(manifest.ID == s.Plugin.ID && manifest.Version == s.Plugin.Version, "plugin.yaml: id/version")
	v.Registered = slices.ContainsFunc(c.Plugins, func(m plugin.Manifest) bool { return reflect.DeepEqual(m, manifest) })
	need(v.Registered, "deployment: plugin registration")
	for _, file := range p.Files {
		name := path.Base(file.Path)
		if files[name] == "" {
			v.Files[name] = "missing"
			need(false, name)
		} else if files[name] == file.After {
			v.Files[name] = "scaffold"
			if len(p.Blockers) > 0 && name == "plugin.go" {
				need(false, "registration still blocked")
			}
		}
	}
	installation := manifest.Installation
	if installation == "" {
		installation = manifest.ID
	}
	var app *ar.ApplicationV2
	for i := range c.Applications {
		a := &c.Applications[i]
		if a.Source == installation && a.ID == s.Application.ID && a.Route == s.Application.Route && a.PluginVersion == s.Plugin.Version {
			app = a
			break
		}
	}
	need(app != nil && app.Protocol != nil, "deployment: Runtime application/version/route")
	defs := map[string]contracts.Definition{}
	for _, d := range c.Definitions {
		defs[d.Key()] = d
	}
	checks := []string{"plugin_contract", "authorized_success", "unauthorized_denial", "cross_tenant_denial", "out_of_scope_denial", "channel_coverage"}
	for _, a := range s.Actions {
		d, ok := defs[a.Ref]
		need(ok && (a.Reuse || d.Installation == installation) && slices.Contains(d.EntityNames(), a.Entity) && d.ReadOnly == (a.Kind == "query"), "registry: "+a.Ref)
		if a.Kind == "command" {
			checks = append(checks, "replay", "approval", "outbox", "rollback")
		}
		if a.Reuse && ok && s.View != nil && s.View.Ref == a.Ref {
			need(s.View.validate(d) == nil, "incompatible view "+a.Ref)
		}
		if app != nil && app.Protocol != nil && a.Reuse {
			need(slices.ContainsFunc(ar.ProtocolCapabilityRefs(*app.Protocol), func(r ar.CapabilityRef) bool { return r.Name+"@"+r.Version == a.Ref }), "missing binding "+a.Ref)
		}
	}
	for _, e := range s.Entities {
		need(slices.ContainsFunc(c.Entities, func(d contracts.Entity) bool { return d.Name == e.Name && d.Table != "" && len(d.Problems()) == 0 }), "entity: "+e.Name)
	}
	if s.Mode == "new-module" {
		need(slices.ContainsFunc(report.Frontend, func(p capcoverage.FrontendPlugin) bool {
			return p.ID == manifest.ID && slices.Contains(p.Namespaces, s.Module)
		}), "Web: registered bilingual plugin "+manifest.ID)
	}
	for _, locale := range s.Locales {
		labelPath := "apps/web/src/i18n/locales/" + locale + "/" + s.Module + ".json"
		text, err := fs.ReadFile(tree, labelPath)
		var labels map[string]any
		if err != nil || strictjson.Decode(text, &labels) != nil {
			need(false, labelPath+" invalid or missing resource")
			continue
		}
		files["web/"+labelPath] = sum(text)
		catalog := runtimelabels.Catalog{locale + "/" + s.Module: labels}
		checkLabel := func(key string) {
			value, _ := catalog.Lookup(locale, s.Module+":"+key)
			text, _ := value.(string)
			need(strings.TrimSpace(text) != "", labelPath+" "+key)
		}
		checkLabel("title")
		if s.View != nil {
			checkLabel("empty")
			for _, column := range s.View.Columns {
				checkLabel("columns." + column.Field)
			}
		}
	}
	v.ModuleDigest, err = capcoverage.Digest(files)
	if err != nil {
		return v, err
	}
	need(report.Stage == "static" && report.Build != "" && len(report.Findings) == 0, "check-capability-coverage")
	migrations, err := fs.Glob(module, "migrations/*.sql")
	if err != nil {
		return v, err
	}
	if len(s.Entities) > 0 || len(migrations) > 0 {
		checks = append(checks, "empty_install", "upgrade", "repeat_start", "migration_failure")
		need(len(migrations) > 0, "migrations: forward SQL")
		sql, err := fs.ReadFile(module, "sqlc.yaml")
		var config struct {
			SQL []struct {
				Schema any `yaml:"schema"`
			} `yaml:"sql"`
		}
		if err != nil || yaml.Unmarshal(sql, &config) != nil {
			need(false, "sqlc.yaml: schema inputs")
		}
		var inputs []string
		for _, cfg := range config.SQL {
			local := migrationInputs(cfg.Schema)
			if len(local) > 0 {
				need(slices.Equal(local, migrations), "sqlc.yaml: forward migration order")
				inputs = append(inputs, local...)
			}
		}
		source := schemas[s.Plugin.ID]
		need(source != nil, "entity checker: SchemaSource")
		for _, m := range migrations {
			need(slices.Contains(inputs, m), "sqlc.yaml: "+m)
			if source != nil {
				sql, err := fs.ReadFile(source, path.Base(m))
				need(err == nil && files[m] == sum(sql), "SchemaSource: "+m)
			}
		}
		if source != nil {
			names, err := fs.Glob(source, "*.sql")
			if err != nil {
				return v, err
			}
			for j, name := range names {
				names[j] = "migrations/" + name
			}
			need(slices.Equal(names, migrations), "SchemaSource: forward migration list")
			var ordered []fs.FS
			for _, plugin := range c.Plugins {
				if source := schemas[plugin.ID]; source != nil {
					ordered = append(ordered, source)
				}
			}
			tables, err := metadata.Load(ordered...)
			need(err == nil && len(metadata.Errors(metadata.Validate(tables, c.Entities))) == 0, "entity checker: schema")
		}
		need(startup, "plugin startup migration executor")
	}
	need(evidence.Build == report.Build && evidence.ModuleDigest == v.ModuleDigest, "evidence: current source and catalog")
	for _, check := range checks {
		e := evidence.Tests[check]
		need(e.Status == "pass" && strings.HasPrefix(e.Test, "Test"), "test: "+check)
	}
	slices.Sort(v.Missing)
	v.Missing = slices.Compact(v.Missing)
	v.Complete = len(v.Missing) == 0
	if v.Complete {
		for name := range v.Files {
			v.Files[name] = "integrated"
		}
	}
	return v, nil
}

// Preserve the order in each sqlc compilation unit. Platform SQL may precede
// application migrations but must not change their forward execution order.
func migrationInputs(schema any) []string {
	var inputs []string
	add := func(name string) {
		if path.Dir(name) == "migrations" && path.Ext(name) == ".sql" {
			inputs = append(inputs, name)
		}
	}
	switch items := schema.(type) {
	case string:
		add(items)
	case []any:
		for _, v := range items {
			if name, ok := v.(string); ok {
				add(name)
			}
		}
	}
	return inputs
}
