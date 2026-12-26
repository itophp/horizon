package approval

import (
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/plugin/plugintest"
	"slices"
	"strings"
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

func TestApprovalAccessModes(t *testing.T) {
	app := plugintest.Contract(t, NewPlugin(nil, nil))
	members := []string{
		"approval.template.available", uploadAction, "approval.attachment.get",
		draftSave, draftGet, "approval.draft.evaluate", "approval.draft.suggest",
		previewAction, submitAction, "approval.instance.explain", "approval.instance.summarize",
		"approval.instance.list", "approval.instance.get", "approval.instance.refresh",
		"approval.inbox.list", "approval.inbox.get",
	}
	for _, entry := range app.Catalog.Entries {
		d := entry.Definition
		switch {
		case slices.Contains(members, d.Name):
			if d.AuthorizationMode() != c.AuthorizationAuthenticated || d.Permission != "" || d.Authority() != "" || d.AllowsAnonymous() {
				t.Errorf("%s must be available only to authenticated members without a grant", d.Name)
			}
			members = slices.DeleteFunc(members, func(name string) bool { return name == d.Name })
		case d.Name == claimAction || d.Name == receiptAction || d.Name == reserveAction || d.Name == activateAction:
			if !slices.Contains(d.Tags, "internal-only") || !slices.Equal(d.AllowedOrigins, []c.Origin{c.OriginCapability}) || d.AuthorizationMode() != "" {
				t.Errorf("%s must require its parent invocation", d.Name)
			}
		default:
			if !strings.HasPrefix(d.Name, "approval.template.") || d.AuthorizationMode() != c.AuthorizationAuthorized || d.Authority() != d.Name {
				t.Errorf("%s must retain template management authorization", d.Name)
			}
		}
	}
	if len(members) != 0 {
		t.Fatalf("missing member actions: %v", members)
	}
}
