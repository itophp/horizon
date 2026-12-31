package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"horizon/deployment"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/runtime/app"
	"horizon/internal/capcoverage"
	"horizon/internal/runtimelabels"
)

func (p project) coverage() (capcoverage.Report, error) {
	var report capcoverage.Report
	registration := deployment.Register(nil)
	entries := (app.CapabilityModules{Registration: registration}).Entries()
	reg := registry.New(entries)
	entities := app.EntitiesWithRegistration(registration)
	reg.RegisterEntities(entities)
	sources := app.RuntimeContributions(registration)
	defs := reg.All()
	if reg.Err() != nil {
		// Preserve slot-level diagnostics even when the catalog cannot start.
		for _, entry := range entries {
			defs = append(defs, entry.Definition.Normalized())
		}
	}
	_, versions, assemblyErr := ar.AssembleDeployment(sources, entities, defs)
	if assemblyErr != nil {
		versions = sources
	}
	if err := report.Analyze(defs, versions); err != nil {
		return report, err
	}
	if reg.Err() != nil {
		report.Fail("registry", "", "catalog_invalid")
	}
	if assemblyErr != nil {
		report.Fail("runtime", "", "assembly_invalid")
	}
	if err := (runtimelabels.Catalog{}).Validate(p.root, versions); err != nil {
		report.Fail("i18n", "", "missing_label")
		fmt.Fprintln(p.out.stderr, err)
	}
	if reg.Err() == nil {
		// Metadata, parsing and diagnostic projections have no persisted result
		// entity. Each exception is a fixed, read-only contract under review.
		report.CheckRegistry(reg, deployment.SharedEntityReason, map[string]string{
			"application.runtime.list@1.0.0":         "runtime_metadata",
			"application.runtime.resolve@1.0.0":      "runtime_metadata",
			"application.runtime.page.resolve@1.0.0": "runtime_metadata",
			"document.excel.parse@1.0.0":             "workbook_projection",
			// Local validation of published settings returns only validity and a failing field.
			"wecom.configuration.check@1.0.0": "published_wecom_settings_validation",
			// The remote directory probe reports counts and field availability without importing members.
			"wecom.directory.check@1.0.0": "wecom_directory_access_probe",
		})
		cmd := p.command("", "node", "scripts/capability-coverage.mjs")
		cmd.Stdout = nil
		data, err := cmd.Output()
		if err != nil {
			return report, fmt.Errorf("TypeScript coverage: %w", err)
		}
		var web struct {
			Calls    []capcoverage.WebCall        `json:"calls"`
			Frontend []capcoverage.FrontendPlugin `json:"frontend"`
		}
		if err := json.Unmarshal(data, &web); err != nil {
			return report, err
		}
		if len(web.Calls) == 0 {
			return report, errors.New("empty Web analysis")
		}
		report.Frontend = web.Frontend
		report.CheckWeb(reg, web.Calls)
	}
	file, err := os.Open(filepath.Join(p.root, "tests/integration/testdata/channels-v1.tsv"))
	if err != nil {
		return report, err
	}
	defer file.Close()
	f, err := capcoverage.ReadFixture(file)
	if err != nil {
		return report, err
	}
	report.CheckFixture(f)
	return report, errors.Join(reg.Err(), assemblyErr)
}

func (p project) checkCoverage() error {
	report, err := p.coverage()
	if p.out.json {
		if encodeErr := p.out.writeJSON(report); encodeErr != nil {
			return encodeErr
		}
	} else {
		fmt.Fprintf(p.out.stdout, "Static coverage: %d versions, %d/%d Runtime slots mapped, %d Web calls, %d findings. Execution not tested.\n", len(report.Actions), report.Mapped, len(report.Slots), len(report.Web), len(report.Findings))
		for _, f := range report.Findings {
			fmt.Fprintln(p.out.stdout, f.Where, f.Ref, f.Reason)
		}
	}
	if err != nil {
		return err
	}
	if len(report.Findings) != 0 {
		return fmt.Errorf("capability coverage: %d blocking findings", len(report.Findings))
	}
	return nil
}
