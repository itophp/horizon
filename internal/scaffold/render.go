package scaffold

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"go/format"
	"io/fs"
	"strings"
	"text/template"

	"gopkg.in/yaml.v3"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/plugin"
)

//go:embed templates/*
var templates embed.FS
var renderer = template.Must(template.New("").Option("missingkey=error").ParseFS(templates, "templates/*"))

type renderInput struct {
	Spec
	New              []contracts.Definition
	Query            *contracts.Definition
	Manifest         plugin.Manifest
	Blockers, Checks []string
}

func execute(name string, data any) ([]byte, error) {
	var out bytes.Buffer
	if err := renderer.ExecuteTemplate(&out, name+".tmpl", data); err != nil {
		return nil, err
	}
	if strings.HasSuffix(name, ".go") {
		return format.Source(out.Bytes())
	}
	return out.Bytes(), nil
}
func addition(name string, raw []byte) File {
	text := strings.TrimSuffix(string(raw), "\n")
	diff := fmt.Sprintf("--- /dev/null\n+++ b/%s\n@@ -0,0 +1,%d @@\n+%s\n", name, strings.Count(text, "\n")+1, strings.ReplaceAll(text, "\n", "\n+"))
	return File{Path: name, Before: "absent", After: sum(raw), Diff: diff}
}
func insertions(tree fs.FS, name string, lines map[string]string) (File, error) {
	before, err := fs.ReadFile(tree, name)
	if err != nil {
		return File{}, err
	}
	var after, diff strings.Builder
	fmt.Fprintf(&diff, "--- a/%s\n+++ b/%s\n", name, name)
	inserted := 0
	for i, line := range strings.SplitAfter(string(before), "\n") {
		if value, ok := lines[strings.TrimSpace(line)]; ok {
			fmt.Fprintf(&diff, "@@ -%d,1 +%d,2 @@\n+%s\n %s", i+1, i+1+inserted, value, line)
			after.WriteString(value + "\n")
			inserted++
			delete(lines, strings.TrimSpace(line))
		}
		after.WriteString(line)
	}
	if len(lines) != 0 {
		return File{}, fmt.Errorf("review insertion point in %s", name)
	}
	return File{Path: name, Before: sum(before), After: sum([]byte(after.String())), Diff: diff.String()}, nil
}
func render(input renderInput, tree fs.FS) (map[string][]byte, []File, error) {
	s := input.Spec
	if s.Mode == "existing-module" {
		raw, err := execute("extension.go", input)
		if err != nil {
			return nil, nil, err
		}
		name := s.target() + "/proposed_actions.go"
		if _, err := fs.Stat(tree, name); !isMissing(err) {
			return nil, nil, fmt.Errorf("cannot add %s", name)
		}
		return nil, []File{addition(name, raw)}, nil
	}
	files := map[string][]byte{}
	for _, name := range []string{"module.go", "entities.go", "plugin.go", "plugin_test.go", "runtime_v3.go", "README.md"} {
		raw, err := execute(name, input)
		if err != nil {
			return nil, nil, fmt.Errorf("render %s: %w", name, err)
		}
		files[name] = raw
	}
	for _, entity := range s.Entities {
		raw, err := execute("entity.go", struct{ Module, Name string }{s.Module, entity.Name})
		if err != nil {
			return nil, nil, err
		}
		files["entity_"+entity.Name+".go"] = raw
	}
	manifest, err := yaml.Marshal(input.Manifest)
	if err != nil {
		return nil, nil, err
	}
	files["plugin.yaml"] = manifest
	registration, err := insertions(tree, "deployment/register.go", map[string]string{
		`"horizon/deployment/generated"`:         "\t\"horizon/applications/" + s.Module + "\"",
		`example.Plugin{Module: exampleModule},`: "\t\t" + s.Module + ".Plugin{Module: " + s.Module + ".New(core.Pool)},",
	})
	if err != nil {
		return nil, nil, err
	}
	web, err := insertions(tree, "apps/web/src/app/plugins/builtins.tsx", map[string]string{
		`import { registerFrontendPlugins } from "./registry";`: "import { " + s.Module + "FrontendPlugin } from \"@/features/" + s.Module + "/plugin\";",
		"projectFrontendPlugin,":                                "  " + s.Module + "FrontendPlugin,",
	})
	if err != nil {
		return nil, nil, err
	}
	frontend, err := execute("frontend.ts", input)
	if err != nil {
		return nil, nil, err
	}
	patches := []File{registration, web, addition("apps/web/src/features/"+s.Module+"/plugin.ts", frontend)}
	for _, lang := range []string{"en", "zh-CN"} {
		messages := map[string]any{"title": ""}
		if v := s.View; v != nil {
			translate := func(l Label) string {
				if lang == "en" {
					return l.En
				}
				return l.ZhCN
			}
			columns := map[string]string{}
			for _, col := range v.Columns {
				columns[col.Field] = translate(col.Label)
			}
			messages = map[string]any{"title": translate(v.Title), "empty": translate(v.Empty), "columns": columns}
		}
		raw, err := json.MarshalIndent(messages, "", "  ")
		if err != nil {
			return nil, nil, err
		}
		patches = append(patches, addition("apps/web/src/i18n/locales/"+lang+"/"+s.Module+".json", append(raw, '\n')))
	}
	return files, patches, nil
}
