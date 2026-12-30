package plugin

import (
	"context"
	"slices"
	"strings"
	"testing"

	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

// declPlugin drives the declarative manifest features: permissions and file
// purposes live in the manifest, capabilities and applications stay in Go.
type declPlugin struct {
	manifest  Manifest
	entries   []registry.Entry
	apps      []ar.ApplicationV2
	events    []string
	permCodes []string
}

func (p declPlugin) Manifest() Manifest { return p.manifest }
func (p declPlugin) Register(_ context.Context, r *Registrar) error {
	if len(p.entries) > 0 {
		r.Capabilities(p.entries)
	}
	if len(p.apps) > 0 {
		r.Applications(p.apps...)
	}
	r.Events(p.events...)
	for _, code := range p.permCodes {
		function, action := code, ""
		if split := strings.Split(code, ":"); len(split) == 2 {
			function, action = split[0], split[1]
		}
		r.Permissions(Permission{Code: code, Module: function, Function: function, Action: action})
	}
	return nil
}
func (declPlugin) Start(context.Context) error { return nil }
func (declPlugin) Stop(context.Context) error  { return nil }

func declaredManifest(extra Manifest) Manifest {
	manifest := extra
	if manifest.ID == "" {
		manifest.ID = "test.plugin"
	}
	manifest.Version, manifest.APIVersion, manifest.Mode = "1.0.0", APIVersion, "builtin"
	if manifest.Extensions == nil {
		manifest.Extensions = []string{"event"}
	}
	return manifest
}

func readOnlyEntry(name, permission string) registry.Entry {
	return registry.Entry{
		Definition: contracts.Definition{
			Layer: contracts.LayerAtomic, Name: name, Version: "1.0.0",
			Title: name, Description: "Declarative manifest test capability.",
			Domain: "test", Entity: "widget", Permission: permission,
			Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto, ReadOnly: true,
			Executor: "go:" + name,
			Input:    contracts.Object(map[string]*contracts.Schema{}),
			Output:   contracts.Object(map[string]*contracts.Schema{"id": {Type: "integer"}}, "id"),
		},
		Handler: contracts.Handler{Execute: func(context.Context, contracts.Input) (contracts.Output, error) {
			return contracts.Output{}, nil
		}},
	}
}

func TestMemberCapabilitiesRequireExplicitAuthorizationAndNoGrant(t *testing.T) {
	manifest := declaredManifest(Manifest{Extensions: []string{"capability", "event"}})
	read := readOnlyEntry("widget.mine", "")
	if err := New(declPlugin{manifest: manifest, entries: []registry.Entry{read}}).Register(context.Background()); err == nil || !strings.Contains(err.Error(), "missing authorization") {
		t.Fatalf("missing authorization must fail registration: %v", err)
	}
	read.Definition.Authorization = contracts.AuthorizationAuthenticated
	write := readOnlyEntry("widget.updateMine", "")
	write.Definition.Authorization = contracts.AuthorizationAuthenticated
	write.Definition.ReadOnly = false
	write.Definition.Idempotency.Required = true
	write.Definition.SuccessEvents = []string{"widget.updated"}
	m := New(declPlugin{manifest: manifest, entries: []registry.Entry{read, write}, events: []string{"widget.updated"}})
	if err := m.Register(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(m.Catalog.Entries) != 2 || len(m.Catalog.Permissions) != 0 {
		t.Fatal("member capabilities must register without a grant")
	}
	for i, tag := range []string{contracts.AuthenticatedProviderTag, contracts.AuthenticatedActionTag} {
		d := m.Catalog.Entries[i].Definition
		if d.Authority() != "" || !slices.Contains(d.Tags, tag) {
			t.Fatalf("wrong member binding: %+v", d)
		}
	}
}

func TestManifestPermissionSatisfiesCapabilityReference(t *testing.T) {
	manifest := declaredManifest(Manifest{
		Extensions:  []string{"capability", "permission"},
		Permissions: []Permission{{Code: "widget:read", Module: "test", Function: "widget", Action: "read"}},
	})
	plugin := declPlugin{manifest: manifest, entries: []registry.Entry{readOnlyEntry("widget.read", "widget:read")}}
	manager := New(plugin)
	if err := manager.Register(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(manager.Catalog.Permissions) != 1 || manager.Catalog.Permissions[0].Code != "widget:read" {
		t.Fatalf("manifest permission missing from catalog: %v", manager.Catalog.Permissions)
	}
}

func TestManifestPermissionWithoutCapabilityIsRejected(t *testing.T) {
	manifest := declaredManifest(Manifest{
		Extensions:  []string{"permission"},
		Permissions: []Permission{{Code: "widget:read", Module: "test", Function: "widget", Action: "read"}},
	})
	if err := New(declPlugin{manifest: manifest}).Register(context.Background()); err == nil {
		t.Fatal("accepted a manifest permission no capability references")
	}
}

func TestCapabilityPermissionRequiresDeclaration(t *testing.T) {
	manifest := declaredManifest(Manifest{Extensions: []string{"capability"}})
	err := New(declPlugin{manifest: manifest, entries: []registry.Entry{readOnlyEntry("widget.read", "widget:read")}}).Register(context.Background())
	if err == nil || !strings.Contains(err.Error(), "permission:widget:read") {
		t.Fatalf("expected missing permission reference, got %v", err)
	}
}

func TestPermissionDeclaredTwiceIsRejected(t *testing.T) {
	manifest := declaredManifest(Manifest{
		Extensions:  []string{"permission"},
		Permissions: []Permission{{Code: "widget:read", Module: "test", Function: "widget", Action: "read"}},
	})
	plugin := declPlugin{manifest: manifest, permCodes: []string{"widget:read"}}
	if err := New(plugin).Register(context.Background()); err == nil {
		t.Fatal("accepted the same permission from manifest and registrar")
	}
}

func TestPermissionClashAcrossPluginsIsRejected(t *testing.T) {
	manifest := declaredManifest(Manifest{
		Extensions:  []string{"permission"},
		Permissions: []Permission{{Code: "widget:read", Module: "test", Function: "widget", Action: "read"}},
	})
	if err := New(declPlugin{manifest: manifest}, declPlugin{manifest: manifest}).Register(context.Background()); err == nil {
		t.Fatal("accepted the same permission from two plugins")
	}
}

func TestFilePurposesMergeIntoCatalog(t *testing.T) {
	manifest := declaredManifest(Manifest{Extensions: []string{"file-purpose"}, FilePurposes: []string{"widget_export"}})
	manager := New(declPlugin{manifest: manifest})
	if err := manager.Register(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(manager.Catalog.FilePurposes) != 1 || manager.Catalog.FilePurposes[0] != "widget_export" {
		t.Fatalf("file purpose missing from catalog: %v", manager.Catalog.FilePurposes)
	}
}

func TestFilePurposeValidation(t *testing.T) {
	for _, tc := range []struct {
		name     string
		purposes []string
		wantErr  bool
	}{
		{"valid", []string{"widget_export"}, false},
		{"invalid pattern", []string{"Widget-Export"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manifest := declaredManifest(Manifest{Extensions: []string{"file-purpose"}, FilePurposes: tc.purposes})
			err := New(declPlugin{manifest: manifest}).Register(context.Background())
			if tc.wantErr != (err != nil) {
				t.Fatalf("purpose %v: unexpected error %v", tc.purposes, err)
			}
		})
	}
	manifest := declaredManifest(Manifest{FilePurposes: []string{"widget_export"}})
	if err := New(declPlugin{manifest: manifest}).Register(context.Background()); err == nil {
		t.Fatal("accepted file purposes without the file-purpose extension")
	}
	first := declaredManifest(Manifest{Extensions: []string{"file-purpose"}, FilePurposes: []string{"widget_export"}})
	if err := New(declPlugin{manifest: first}, declPlugin{manifest: first}).Register(context.Background()); err == nil {
		t.Fatal("accepted the same file purpose from two plugins")
	}
}

func TestInstallationKeyAndManagedClassification(t *testing.T) {
	manifest := declaredManifest(Manifest{
		Extensions:   []string{"capability", "application", "permission"},
		Installation: "legacy:widget",
		Managed:      true,
		Permissions:  []Permission{{Code: "widget:read", Module: "test", Function: "widget", Action: "read"}},
	})
	plugin := declPlugin{
		manifest: manifest,
		entries:  []registry.Entry{readOnlyEntry("widget.read", "widget:read")},
		apps:     []ar.ApplicationV2{{ID: "widget", Version: "1.0.0", Source: "legacy:widget"}},
	}
	manager := New(plugin)
	if err := manager.Register(context.Background()); err != nil {
		t.Fatal(err)
	}
	entry := manager.Catalog.Entries[0]
	if entry.Definition.Installation != "legacy:widget" || entry.Definition.Application != "widget" {
		t.Fatalf("installation derivation failed: %+v", entry.Definition)
	}
	if len(manager.Catalog.Managed) != 1 || manager.Catalog.Managed[0] != "legacy:widget" {
		t.Fatalf("managed classification missing: %v", manager.Catalog.Managed)
	}

	manifest.Installation = "other:key"
	if err := New(declPlugin{
		manifest: manifest,
		entries:  []registry.Entry{readOnlyEntry("widget.read", "widget:read")},
		apps:     []ar.ApplicationV2{{ID: "widget", Version: "1.0.0", Source: "legacy:widget"}},
	}).Register(context.Background()); err == nil {
		t.Fatal("accepted an application published under a foreign installation key")
	}
}

func TestSettingApplicationOwnership(t *testing.T) {
	apps := []ar.ApplicationV2{{ID: "one", Version: "1.0.1", Source: "legacy:widget"}, {ID: "two", Version: "1.0.2", Source: "legacy:widget"}}
	for _, tc := range []struct {
		name, owner, want string
		count             int
	}{
		{"sole application", "", "one", 1},
		{"explicit owner", "two", "two", 2},
		{"ambiguous", "", "", 2},
		{"foreign", "other", "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manifest := declaredManifest(Manifest{
				Extensions:   []string{"permission", "application", "settings", "capability"},
				Installation: "legacy:widget",
				Permissions:  []Permission{{Code: "widget:read", Module: "test", Function: "widget", Action: "read"}},
				Settings:     []Setting{{ApplicationID: tc.owner, Key: "test.limit", Kind: "integer", Group: "test", Scopes: []string{"workspace"}, Default: "5"}},
			})
			manager := New(declPlugin{manifest: manifest, apps: apps[:tc.count], entries: []registry.Entry{readOnlyEntry("widget.read", "widget:read")}})
			err := manager.Register(context.Background())
			if tc.want == "" {
				if err == nil || !strings.Contains(err.Error(), "registered application owner") {
					t.Fatalf("expected ownership error, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got := manager.Catalog.Settings[0]
			if got.ApplicationID != tc.want || got.Installation != manifest.Installation || got.InstallationVersion != manifest.Version {
				t.Fatalf("wrong setting owner: %+v", got)
			}
		})
	}
}

func TestAuthenticatedProviderIsLimitedToManagedTransientReads(t *testing.T) {
	manifest := declaredManifest(Manifest{Extensions: []string{"capability"}, Managed: true, Installation: "builtin:widget"})
	entry := readOnlyEntry("widget.options", "")
	entry.Definition.Authorization = contracts.AuthorizationAuthenticated
	entry.Definition.Tags = []string{contracts.AuthenticatedProviderTag}
	entry.Definition.TransientResult = true
	check := func(m Manifest, e registry.Entry) error {
		return New(declPlugin{manifest: m, entries: []registry.Entry{e}}).Register(t.Context())
	}
	if err := check(manifest, entry); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		want   string
		change func(*Manifest, *contracts.Definition)
	}{
		{"invalid authenticated provider permission:", func(m *Manifest, d *contracts.Definition) { m.Managed = false }},
		{"invalid authenticated provider permission:", func(m *Manifest, d *contracts.Definition) { d.TransientResult = false }},
		{"missing authorization", func(m *Manifest, d *contracts.Definition) { d.Tags = nil; d.Authorization = "" }},
		{"missing authorization", func(m *Manifest, d *contracts.Definition) { d.Authorization = "" }},
		{"authenticated requires", func(m *Manifest, d *contracts.Definition) { d.Permission = "widget:read" }},
	} {
		m, e := manifest, entry
		tc.change(&m, &e.Definition)
		if err := check(m, e); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("invalid provider permission: want %q, got %v", tc.want, err)
		}
	}
}
