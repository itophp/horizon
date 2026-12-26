package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"

	"horizon/deployment"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/runtime/app"
	"horizon/internal/scaffold"
	"horizon/internal/strictjson"
)

func readScaffold(path string, v any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return strictjson.Decode(raw, v)
}

func (p project) scaffold(args []string) error {
	if len(args) == 0 {
		return errors.New("expected scaffold plan, apply or verify")
	}
	flags := flag.NewFlagSet("scaffold "+args[0], flag.ContinueOnError)
	flags.SetOutput(p.out.stderr)
	var specFile, planFile, out, evidenceFile string
	switch args[0] {
	case "plan":
		flags.StringVar(&specFile, "spec", "", "local JSON specification")
		flags.StringVar(&out, "out", "", "new plan file (default stdout)")
	case "apply", "verify":
		flags.StringVar(&planFile, "plan", "", "reviewed plan file")
		if args[0] == "verify" {
			flags.StringVar(&evidenceFile, "evidence", "", "local test evidence JSON")
		}
	default:
		return errors.New("unknown scaffold action")
	}
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 || specFile == "" && planFile == "" {
		return errors.New("expected --spec for plan or --plan for apply and verify")
	}
	root, err := os.OpenRoot(p.root)
	if err != nil {
		return err
	}
	defer root.Close()
	registration := deployment.Register(nil)
	reg := registry.New((app.CapabilityModules{Registration: registration}).Entries())
	if err = reg.Err(); err != nil {
		return err
	}
	catalog := scaffold.Catalog{Definitions: reg.All(), Entities: app.EntitiesWithRegistration(registration)}
	_, catalog.Applications, err = ar.AssembleDeployment(app.RuntimeContributions(registration), catalog.Entities, catalog.Definitions)
	if err != nil {
		return err
	}
	schemas := map[string]fs.FS{}
	for _, instance := range registration.Plugins.Plugins() {
		m := instance.Manifest()
		catalog.Plugins = append(catalog.Plugins, m)
		if source, ok := instance.(interface{ SchemaSource() fs.FS }); ok {
			schemas[m.ID] = source.SchemaSource()
		}
	}
	if args[0] == "plan" {
		var s scaffold.Spec
		if err = readScaffold(specFile, &s); err != nil {
			return err
		}
		plan, err := scaffold.Build(s, catalog, root.FS())
		if err != nil {
			return err
		}
		if out == "" {
			return p.out.writeJSON(plan)
		}
		var buf bytes.Buffer
		encoder := json.NewEncoder(&buf)
		encoder.SetIndent("", "  ")
		if err = encoder.Encode(plan); err != nil {
			return err
		}
		file, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		_, err = file.Write(buf.Bytes())
		return errors.Join(err, file.Close())
	}
	var plan scaffold.Plan
	if err = readScaffold(planFile, &plan); err != nil {
		return err
	}
	if args[0] == "apply" {
		changed, err := scaffold.Apply(root, plan, catalog)
		if err != nil {
			return err
		}
		return p.out.writeJSON(map[string]any{"changed": changed, "module": plan.Spec.Module, "blockers": plan.Blockers, "patchesApplied": false})
	}
	var evidence scaffold.Evidence
	if evidenceFile != "" {
		if err = readScaffold(evidenceFile, &evidence); err != nil {
			return err
		}
	}
	report, err := p.coverage()
	if err != nil {
		return err
	}
	result, err := scaffold.Verify(root.FS(), plan, catalog, schemas, report, evidence)
	if err != nil {
		return err
	}
	if err = p.out.writeJSON(result); err != nil {
		return err
	}
	if !result.Complete {
		return fmt.Errorf("incomplete integration: %d missing checks", len(result.Missing))
	}
	return nil
}
