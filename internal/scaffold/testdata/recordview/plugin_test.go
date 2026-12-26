package recordview

import (
	"testing"

	ar "horizon/foundation/kernel/applicationruntime"
)

func TestScaffoldContract(t *testing.T) {
	p := Plugin{Module: New(nil)}
	if m := p.Manifest(); m.ID != "com.horizon.recordview" || m.Version != "1.0.0" {
		t.Fatal("manifest mismatch")
	}

	if len(p.Module.Entries()) != 0 || len(Entities()) != 0 {
		t.Fatal("read-only composition must not duplicate ownership")
	}
	app := RuntimeApplication()
	if err := ar.ValidateProtocol(*app.Protocol); err != nil {
		t.Fatal(err)
	}
	refs := ar.ProtocolCapabilityRefs(*app.Protocol)
	if len(refs) != 1 || refs[0].Name+"@"+refs[0].Version != "example.record.list@1.0.0" {
		t.Fatal("query not pinned")
	}

}
