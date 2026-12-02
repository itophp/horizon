package documents

import (
	"context"
	_ "embed"

	"horizon/foundation/kernel/plugin"
	"horizon/foundation/system/governance"
)

//go:embed plugin.yaml
var manifestYAML []byte

type Plugin struct{ Core *governance.Core }

func (Plugin) Manifest() plugin.Manifest {
	manifest, err := plugin.ParseManifest(manifestYAML)
	if err != nil {
		panic(err)
	}
	return manifest
}

func (p Plugin) Register(_ context.Context, registrar *plugin.Registrar) error {
	registrar.Capabilities((&Module{core: p.Core}).Entries())
	registrar.Events(artifactGenerated)
	return nil
}

func (Plugin) Start(context.Context) error { return nil }
func (Plugin) Stop(context.Context) error  { return nil }
