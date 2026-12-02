package knowledge

import (
	"context"
	_ "embed"
	"sync"

	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/plugin"
)

//go:embed plugin.yaml
var manifestYAML []byte

var registerComponents = sync.OnceFunc(func() {
	ar.RegisterUIContracts(
		componentContract("knowledge-search", "Keyword search and index rebuild controls.", "search", "reindex"),
		componentContract("knowledge-pagination", "Cursor navigation for a knowledge query result.", "page"),
		componentContract("knowledge-document-text", "Displays the original document text with line breaks preserved."),
	)
})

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
	prior.Version = "1.0.0"
	r.Applications(runtimeApplication(prior), runtimeApplication(current))
	return nil
}

func (Plugin) Start(context.Context) error { return nil }
func (Plugin) Stop(context.Context) error  { return nil }

func componentContract(name, description string, events ...string) ar.UIContract {
	return ar.UIContract{
		Name: name, Version: "1.0", Category: "element", Description: description,
		PropsSchema: `{"type":"object","additionalProperties":false}`,
		Slots:       []string{}, Events: events, Binding: "data",
		ReadOnly: "Disable actions in read-only preview.",
		Example:  `{"type":"component","component":{"id":"` + name + `","kind":"` + name + `","version":"1.0","props":{}}}`,
	}
}
