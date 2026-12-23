package approval

import (
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/plugin/plugintest"
	"slices"
	"testing"
)

func TestApprovalDeliveryBoundaries(t *testing.T) {
	p := NewPlugin(nil, nil)
	app := plugintest.Contract(t, p)
	if len(p.Workers()) != 0 {
		t.Fatal("unconfigured channel started workers")
	}
	for _, e := range app.Catalog.Entries {
		if e.Definition.Installation != "builtin:approval" || e.Definition.Application != "approval" {
			t.Fatal(e.Definition.Name)
		}
	}
	background := plugintest.Contract(t, SyncPlugin{Owner: p})
	expected := map[string]bool{"approval.sync.receive": true, "approval.sync.reconcile": true, "approval.sync.apply": true}
	for _, e := range background.Catalog.Entries {
		d := e.Definition
		if !expected[d.Name] || d.Permission != "approval:internal" || !slices.Contains(d.Tags, "system-only") || !slices.Equal(d.AllowedOrigins, []c.Origin{c.OriginEvent}) || d.Installation != "" {
			t.Fatalf("unsafe background action %s", d.Name)
		}
		delete(expected, d.Name)
	}
	if len(expected) != 0 {
		t.Fatalf("missing background actions %v", expected)
	}
}
