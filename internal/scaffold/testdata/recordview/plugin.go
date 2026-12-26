package recordview

import (
	"context"
	_ "embed"

	"horizon/foundation/kernel/plugin"
)

//go:embed plugin.yaml
var manifest []byte

type Plugin struct{ Module *Module }

func (Plugin) Manifest() plugin.Manifest {
	m, err := plugin.ParseManifest(manifest)
	if err != nil {
		panic(err)
	}
	return m
}

func (p Plugin) Register(_ context.Context, r *plugin.Registrar) error {

	r.Applications(RuntimeApplication())
	return nil

}
func (Plugin) Start(context.Context) error { return nil }
func (Plugin) Stop(context.Context) error  { return nil }
