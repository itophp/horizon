// Package aiusage contributes the managed Agent usage reporting page.
package aiusage

import (
	"context"
	_ "embed"
	"sync"

	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/plugin"
)

//go:embed plugin.yaml
var manifestYAML []byte

type Plugin struct{}

func (Plugin) Manifest() plugin.Manifest {
	manifest, err := plugin.ParseManifest(manifestYAML)
	if err != nil {
		panic(err)
	}
	return manifest
}

func (p Plugin) Register(_ context.Context, r *plugin.Registrar) error {
	registerComponents()
	current := p.Manifest()
	prior := current
	prior.Version = "1.0.1"
	r.Applications(runtimeApplication(prior), runtimeApplication(current))
	return nil
}

func (Plugin) Start(context.Context) error { return nil }
func (Plugin) Stop(context.Context) error  { return nil }

var registerComponents = sync.OnceFunc(func() {
	for _, component := range []struct {
		kind, description string
		events            []string
	}{
		{"ai-usage-filters", "Usage period, identity scope, dimensions and CSV export.", []string{"change", "export"}},
		{"ai-usage-metrics", "Current and previous usage totals, measurement coverage and historical usage.", nil},
		{"ai-usage-trend", "Time buckets with selectable measures and time-range drill-down.", nil},
		{"ai-usage-top-agents", "Leading agents, with drill-down to their measured runs.", nil},
		{"ai-usage-distribution", "Usage grouped by origin or model, with request drill-down.", nil},
		{"ai-usage-rankings", "Agent or version rankings with measured, missing and previous totals.", nil},
		{"ai-usage-runs", "Paginated run breakdown and links to constituent requests.", nil},
		{"ai-usage-requests", "Cursor-based model request records and authorized request details.", nil},
	} {
		ar.RegisterUIContracts(ar.UIContract{
			Name: component.kind, Version: "1.0", Category: "element", Description: component.description,
			PropsSchema: `{"type":"object","additionalProperties":false}`, Slots: []string{}, Events: append([]string{}, component.events...),
			Binding: "data", ReadOnly: "Display the reporting section without issuing actions.",
			Example: `{"type":"component","component":{"id":"` + component.kind + `","kind":"` + component.kind + `","version":"1.0","props":{}}}`,
		})
	}
})
