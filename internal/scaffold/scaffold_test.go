package scaffold

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"horizon/deployment"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/plugin"
	"horizon/foundation/runtime/app"
	"horizon/internal/capcoverage"
	"horizon/internal/scaffold/testdata/recordview"
	"horizon/internal/strictjson"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func fixture(t *testing.T, which string) (*os.Root, Spec, Catalog) {
	t.Helper()
	dir := t.TempDir()
	for _, d := range []string{"applications", "apps/web/src/features", "apps/web/src/i18n/locales", "apps/web/src/app"} {
		must(t, os.MkdirAll(filepath.Join(dir, d), 0755))
	}
	for _, file := range []string{"foundation/kernel/plugin/manifest.schema.json", "deployment/register.go", "apps/web/src/app/plugins/builtins.tsx"} {
		data, err := os.ReadFile("../../" + file)
		must(t, err)
		target := filepath.Join(dir, file)
		must(t, os.MkdirAll(filepath.Dir(target), 0755))
		must(t, os.WriteFile(target, data, 0644))
	}
	root, err := os.OpenRoot(dir)
	must(t, err)
	t.Cleanup(func() { root.Close() })
	raw, err := os.ReadFile("testdata/" + which + ".json")
	must(t, err)
	var s Spec
	must(t, strictjson.Decode(raw, &s))
	registration := deployment.Register(nil)
	catalog := Catalog{Definitions: registry.New((app.CapabilityModules{Registration: registration}).Entries()).All(), Entities: app.EntitiesWithRegistration(registration)}
	for _, p := range registration.Plugins.Plugins() {
		catalog.Plugins = append(catalog.Plugins, p.Manifest())
	}
	return root, s, catalog
}

func TestReadOnlyGoldenAndDeployment(t *testing.T) {
	root, s, c := fixture(t, "readonly")
	p, err := Build(s, c, root.FS())
	must(t, err)
	again, err := Build(s, c, root.FS())
	if err != nil || !reflect.DeepEqual(p, again) || len(p.Blockers) != 0 {
		t.Fatal(err, p.Blockers)
	}
	raw, err := json.Marshal(p)
	must(t, err)
	var decoded Plan
	must(t, strictjson.Decode(raw, &decoded))
	if changed, err := Apply(root, decoded, c); err != nil || !changed {
		t.Fatal(changed, err)
	}
	if changed, err := Apply(root, decoded, c); err != nil || changed {
		t.Fatal(changed, err)
	}
	for _, file := range p.Files {
		want, err := os.ReadFile("testdata/recordview/" + filepath.Base(file.Path))
		must(t, err)
		got, err := root.ReadFile(file.Path)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatal("review generated source", file.Path, err)
		}
	}
	for _, patch := range p.Patches {
		raw, err := root.ReadFile(patch.Path)
		if patch.Before == "absent" && !isMissing(err) || patch.Before != "absent" && sum(raw) != patch.Before {
			t.Fatal("cross-directory write", patch.Path)
		}
	}
	builtin := deployment.Register(nil)
	manager := plugin.New(append(builtin.Plugins.Plugins(), recordview.Plugin{Module: recordview.New(nil)})...)
	must(t, manager.Register(t.Context()))
	if len(manager.Catalog.Entries) != len(builtin.Plugins.Catalog.Entries) || len(manager.Catalog.Entities) != len(builtin.Plugins.Catalog.Entities) {
		t.Fatal("read-only view re-declared data")
	}
	builtin.Plugins = manager
	sources := app.RuntimeContributions(builtin)
	must(t, deployment.ValidatePageLayouts(sources))
	_, versions, err := ar.AssembleDeployment(sources, c.Entities, c.Definitions)
	must(t, err)
	if !slices.ContainsFunc(versions, func(a ar.ApplicationV2) bool {
		return a.ID == s.Application.ID && a.Permission == "example.record.list"
	}) {
		t.Fatal("view missing")
	}
	var report capcoverage.Report
	if err = report.Analyze(c.Definitions, versions); err != nil || len(report.Findings) > 0 {
		t.Fatal(err, report.Findings)
	}

	c.Applications = versions
	c.Plugins = append(c.Plugins, recordview.Plugin{}.Manifest())
	for _, patch := range p.Patches {
		if !strings.Contains(patch.Path, "/locales/") {
			continue
		}
		_, body, ok := strings.Cut(patch.Diff, "@@\n+")
		if !ok {
			t.Fatal(patch.Path)
		}
		must(t, root.MkdirAll(filepath.Dir(patch.Path), 0755))
		must(t, root.WriteFile(patch.Path, []byte(strings.ReplaceAll(body, "\n+", "\n")), 0644))
	}
	v, err := Verify(root.FS(), p, c, nil, report, Evidence{})
	must(t, err)
	if v.Complete || !slices.Contains(v.Missing, "Web: registered bilingual plugin "+s.Plugin.ID) {
		t.Fatal(v.Missing)
	}
	report.Frontend = []capcoverage.FrontendPlugin{{ID: s.Plugin.ID, Namespaces: []string{s.Module}}}
	evidence := Evidence{ModuleDigest: v.ModuleDigest, Build: report.Build, Tests: map[string]TestResult{}}
	for _, check := range []string{"plugin_contract", "authorized_success", "unauthorized_denial", "cross_tenant_denial", "out_of_scope_denial", "channel_coverage"} {
		evidence.Tests[check] = TestResult{Test: "TestExample", Status: "pass"}
	}
	v, err = Verify(root.FS(), p, c, nil, report, evidence)
	must(t, err)
	if !v.Complete || !v.Registered || len(v.Files) != len(p.Files) {
		t.Fatal(v)
	}
	name := "apps/web/src/i18n/locales/zh-CN/recordview.json"
	must(t, root.WriteFile(name, []byte(`{"title":"记录","empty":"暂无记录","columns":{"title":"标题","status":" "}}`), 0644))
	v, err = Verify(root.FS(), p, c, nil, report, evidence)
	must(t, err)
	if v.Complete || v.ModuleDigest == evidence.ModuleDigest || !slices.Contains(v.Missing, name+" columns.status") {
		t.Fatal(v)
	}
	must(t, root.WriteFile(name, []byte(`{"title":"记录","title":"标题"}`), 0644))
	v, err = Verify(root.FS(), p, c, nil, report, evidence)
	must(t, err)
	if v.Complete || !slices.Contains(v.Missing, name+" invalid or missing resource") {
		t.Fatal(v)
	}
}

func TestStalePlanCannotOverwriteOrEscape(t *testing.T) {
	root, s, c := fixture(t, "followup")
	p, err := Build(s, c, root.FS())
	must(t, err)
	if len(p.Blockers) == 0 {
		t.Fatal("unknown business semantics")
	}
	bad := p
	bad.Files = slices.Clone(p.Files)
	bad.Files[0].Path = "../escaped"
	if _, err = Apply(root, bad, c); err == nil {
		t.Fatal("forged target")
	}
	outside := t.TempDir()
	must(t, os.Symlink(outside, filepath.Join(root.Name(), s.target())))
	if _, err = Apply(root, p, c); err == nil {
		t.Fatal("symlink accepted")
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatal("symlink escape")
	}
	must(t, root.Remove(s.target()))
	must(t, root.WriteFile("deployment/register.go", []byte("package deployment\n"), 0644))
	if _, err = Apply(root, p, c); err == nil {
		t.Fatal("stale deployment accepted")
	}
	if entries, err := fs.ReadDir(root.FS(), "applications"); err != nil || len(entries) != 0 {
		t.Fatal("partial module")
	}
}
func TestConcurrentApplyAndUnwiredMigration(t *testing.T) {
	root, s, c := fixture(t, "followup")
	p, err := Build(s, c, root.FS())
	must(t, err)
	var wg sync.WaitGroup
	results := make(chan bool, 2)
	for range 2 {
		wg.Go(func() { changed, _ := Apply(root, p, c); results <- changed })
	}
	wg.Wait()
	if a, b := <-results, <-results; a == b {
		t.Fatal("expected one exclusive commit")
	}
	must(t, root.Mkdir(s.target()+"/migrations", 0755))
	must(t, root.WriteFile(s.target()+"/migrations/001.sql", []byte("CREATE TABLE sample (id bigint);"), 0644))
	must(t, root.WriteFile(s.target()+"/module.go", []byte("package followup\n"), 0644))
	if _, err = Apply(root, p, c); err == nil {
		t.Fatal("modified target accepted")
	}
	if data, err := root.ReadFile(s.target() + "/module.go"); err != nil || string(data) != "package followup\n" {
		t.Fatal("work lost")
	}
	v, err := Verify(root.FS(), p, c, nil, capcoverage.Report{}, Evidence{})
	if err != nil || v.Complete {
		t.Fatal(err, v)
	}
	for _, need := range []string{"plugin startup migration executor", "sqlc.yaml: migrations/001.sql", "entity checker: SchemaSource", "test: cross_tenant_denial"} {
		if !slices.Contains(v.Missing, need) {
			t.Fatal(need, v.Missing)
		}
	}
}
func TestBadInputsAndExistingPlan(t *testing.T) {
	root, s, c := fixture(t, "followup")
	for _, raw := range []string{`{"mode":"a","mode":"b"}`, `{"Mode":"a"}`, `{"actions":[{"ref":"a","ref":"b"}]}`, `{}{}`, `{"module":null}`} {
		if strictjson.Decode([]byte(raw), new(Spec)) == nil {
			t.Fatal("bad JSON", raw)
		}
	}
	for _, input := range []string{"../x", "func", "name;exit", "$USER", "a/b", "bad\nname"} {
		bad := s
		bad.Module = input
		if _, err := Build(bad, c, root.FS()); err == nil {
			t.Fatal("unsafe module", input)
		}
	}
	must(t, root.Mkdir("applications/other", 0755))
	must(t, root.WriteFile("applications/other/plugin.yaml", []byte("id: com.horizon.followup\nversion: 1.0.0\n"), 0644))
	if _, err := Build(s, c, root.FS()); err == nil || !strings.Contains(err.Error(), "other/plugin.yaml") {
		t.Fatal(err)
	}
	s.Mode = "existing-module"
	s.Module = "other"
	p, err := Build(s, c, root.FS())
	if err != nil || len(p.Files) != 0 || len(p.Patches) == 0 {
		t.Fatal(err)
	}
	if _, err = Apply(root, p, c); err == nil {
		t.Fatal("rewrote existing module")
	}
}

func TestUnassembledDeclarationsAreDifferentFromReferences(t *testing.T) {
	root, s, c := fixture(t, "followup")
	s.Mode = "existing-module"
	must(t, root.Mkdir(s.target(), 0755))
	must(t, root.WriteFile(s.target()+"/plugin.yaml", []byte("id: com.horizon.followup\nversion: 1.0.0\n"), 0644))
	file := s.target() + "/actions.go"
	code := `package followup
import (
  defs "horizon/foundation/kernel/capability/contracts"
  ar "horizon/foundation/kernel/applicationruntime"
)
var a = ar.CapabilityRef{Name:"followup.record.list", Version:"1.0.0"}
var b = []defs.Definition{{Name:"followup.record.list", Version:"0.9.0"}}
var c = defs.Attribute{Name:"followup_record"}`
	must(t, root.WriteFile(file, []byte(code), 0644))
	_, err := Build(s, c, root.FS())
	must(t, err)
	for _, definition := range []string{
		strings.Replace(code, "0.9.0", "1.0.0", 1),
		strings.Replace(code, "defs.Attribute", "defs.Entity", 1),
		strings.Replace(code, "Name:\"followup.record.list\", Version:\"0.9.0\"", "Name:\"followup.record_list\", Version:\"1.0.0\"", 1),
	} {
		must(t, root.WriteFile(file, []byte(definition), 0644))
		if _, err := Build(s, c, root.FS()); err == nil || !strings.Contains(err.Error(), file+":") {
			t.Fatal(err)
		}
	}
}

func TestStagingCleanupPreservesConcurrentChanges(t *testing.T) {
	for _, scenario := range []string{"unchanged", "modified", "replaced", "redirected"} {
		t.Run(scenario, func(t *testing.T) {
			parent, err := os.OpenRoot(t.TempDir())
			must(t, err)
			defer parent.Close()
			const stage = ".scaffold-temporary"
			must(t, parent.Mkdir(stage, 0700))
			work, err := parent.OpenRoot(stage)
			must(t, err)
			defer work.Close()
			must(t, work.WriteFile("module.go", []byte("generated"), 0644))
			info, err := work.Stat("module.go")
			must(t, err)
			switch scenario {
			case "modified":
				must(t, work.WriteFile("module.go", []byte("user changes"), 0644))
			case "replaced":
				must(t, work.Rename("module.go", "moved.go"))
				must(t, work.WriteFile("module.go", []byte("user changes"), 0644))
			case "redirected":
				must(t, parent.Rename(stage, "moved"))
				must(t, parent.Mkdir("other", 0700))
				must(t, parent.WriteFile("other/module.go", []byte("user changes"), 0644))
				must(t, parent.Symlink("other", stage))
			}
			err = removeStaged(parent, stage, work, map[string]fs.FileInfo{"module.go": info})
			if scenario == "unchanged" {
				must(t, err)
				if _, err = parent.Lstat(stage); !isMissing(err) {
					t.Fatal("staging directory survived ordinary failure")
				}
				return
			}
			if err == nil {
				t.Fatal("lost concurrent change warning")
			}
			data, err := parent.ReadFile(stage + "/module.go")
			must(t, err)
			if string(data) != "user changes" {
				t.Fatal("concurrent change was not preserved")
			}
		})
	}
}

func TestVerifyChecksForwardMigrationOrder(t *testing.T) {
	root, s, c := fixture(t, "followup")
	p, err := Build(s, c, root.FS())
	must(t, err)
	_, err = Apply(root, p, c)
	must(t, err)
	dir := s.target() + "/migrations"
	must(t, root.Mkdir(dir, 0755))
	for _, file := range []string{"001.sql", "002.sql"} {
		must(t, root.WriteFile(dir+"/"+file, []byte("-- no data needed"), 0644))
	}
	source, err := fs.Sub(root.FS(), dir)
	must(t, err)
	verify := func(inputs string) Verification {
		t.Helper()
		config := "version: '2'\nsql:\n  - schema: [../../deployment/database/init.sql, " + inputs + "]\n"
		must(t, root.WriteFile(s.target()+"/sqlc.yaml", []byte(config), 0644))
		v, err := Verify(root.FS(), p, c, map[string]fs.FS{s.Plugin.ID: source}, capcoverage.Report{}, Evidence{})
		must(t, err)
		return v
	}
	for _, inputs := range []string{"migrations/002.sql, migrations/001.sql", "migrations/001.sql, migrations/001.sql, migrations/002.sql"} {
		if v := verify(inputs); !slices.Contains(v.Missing, "sqlc.yaml: forward migration order") {
			t.Fatal(v.Missing)
		}
	}
	if v := verify("migrations/001.sql, migrations/002.sql"); slices.Contains(v.Missing, "sqlc.yaml: forward migration order") || slices.Contains(v.Missing, "SchemaSource: forward migration list") {
		t.Fatal(v.Missing)
	}
}
