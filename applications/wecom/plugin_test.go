package wecom

import (
	"horizon/foundation/kernel/plugin/plugintest"
	"testing"
)

func TestWeComStandalone(t *testing.T) {
	p := Plugin{}
	m := plugintest.Contract(t, p)
	if len(m.Catalog.Applications) != 1 || len(m.Catalog.Entries) != 2 || m.Catalog.Entries[1].Definition.Name != "wecom.directory.check" || m.Catalog.Entries[0].Definition.Name != "wecom.configuration.check" || len(m.Catalog.Settings) != 4 || len(p.Workers()) != 0 {
		t.Fatal("unexpected unconfigured plugin contributions")
	}
	v := m.Catalog.Applications[0]
	if v.ID != "wecom" || v.Source != "builtin:wecom" || v.Version != p.Manifest().Version || p.Manifest().Managed || len(v.Protocol.Navigation) != 0 {
		t.Fatalf("invalid independently managed channel: %+v", v)
	}
}
