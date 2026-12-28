package applicationruntime

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	gen "horizon/foundation/gen/identity"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/system/identity"
	"horizon/foundation/system/navigation"
	"horizon/internal/repository/dbgen"
)

func TestCatalogReusesOnlyMatchingImmutableDocument(t *testing.T) {
	m, reader := protocolProjectionFixture(t)
	source := m.Applications[0]
	raw, err := json.Marshal(source)
	if err != nil {
		t.Fatal(err)
	}
	row := dbgen.RuntimeReadCatalogRow{
		ApplicationID: source.ID, PluginID: source.Source, Version: "1.0.0.0", Digest: "abc", Definition: raw,
		Compatibility: "compatible", Revision: 1, ApplicationRevision: 2, CatalogRevision: 3, Enabled: true,
		InstallationStatus: "enabled", InstallationVersion: source.PluginVersion, InstallationRevision: 1,
	}
	first, err := m.catalogApplications("one", nil, []dbgen.RuntimeReadCatalogRow{row})
	if err != nil || len(first) != 1 || !first[0].installed || !first[0].enabled {
		t.Fatal(first, err)
	}
	cache := m.documents.snapshot("one", source.ID)
	if len(cache) != 1 || len(m.documents.snapshot("two", source.ID)) != 0 || len(m.documents.snapshot("one", "other")) != 0 {
		t.Fatal("cache did not isolate tenants or application keys")
	}
	before, err := json.Marshal(cache[source.ID].app)
	if err != nil {
		t.Fatal(err)
	}
	noAccess, err := identity.NewPrincipal(&gen.AccountRecord{ID: 99}, "one", nil)
	if err != nil {
		t.Fatal(err)
	}
	projected := m.projectProtocol(*first[0].app.Protocol, noAccess)
	if len(projected.Pages) != 0 {
		t.Fatal("private page exposed")
	}
	row.Definition = nil
	row.Enabled = false
	row.CatalogRevision++
	row.Revision++
	row.InstallationRevision++
	row.InstallationStatus = "installed"
	second, err := m.catalogApplications("one", cache, []dbgen.RuntimeReadCatalogRow{row})
	if err != nil || len(second) != 1 || second[0].installed || second[0].enabled || second[0].app.CatalogRevision != row.CatalogRevision || second[0].app.DefinitionRevision != row.Revision || second[0].app.InstallationRevision != row.InstallationRevision {
		t.Fatal("stale state", second, err)
	}
	visible := m.projectProtocol(*second[0].app.Protocol, reader)
	if len(visible.Pages) != 1 {
		t.Fatal("previous projection mutated shared pages")
	}
	visible.Pages[0].Root.Layout.Children = nil
	var menu navigation.Bootstrap
	m.appendNavigation(&menu, first[0].app, reader)
	if len(menu.Routes) == 0 {
		t.Fatal("expected a visible menu route")
	}
	if title := menu.Routes[0].Title; title != nil {
		title.En = "changed"
	}
	after, err := json.Marshal(cache[source.ID].app)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("a projection or a mutable revision changed the cached definition", err)
	}
	if _, err = m.catalogApplications("two", m.documents.snapshot("two", ""), []dbgen.RuntimeReadCatalogRow{row}); err == nil {
		t.Fatal("missing document reused across tenants")
	}
	row.Digest = "changed"
	if _, err = m.catalogApplications("one", cache, []dbgen.RuntimeReadCatalogRow{row}); err == nil {
		t.Fatal("digest mismatch accepted")
	}
	row.Digest = "abc"
	row.Version = "1.0.0.1"
	if _, err = m.catalogApplications("one", cache, []dbgen.RuntimeReadCatalogRow{row}); err == nil {
		t.Fatal("publication change ignored")
	}
	row.Compatibility = "incompatible"
	if apps, err := m.catalogApplications("one", cache, []dbgen.RuntimeReadCatalogRow{row}); err != nil || len(apps) != 0 {
		t.Fatal("incompatible definition reused", err)
	}
}

func TestCachedDocumentStillRequiresCurrentInstallationAndState(t *testing.T) {
	m, _ := protocolProjectionFixture(t)
	app := m.Applications[0]
	app.ApplicationVersion, app.DefinitionDigest = "1.0.0.0", "abc"
	m.documents.put("tenant", app, 1)
	cached := m.documents.snapshot("tenant", app.ID)
	for _, tc := range []struct {
		status, version, plugin string
		enabled, installed      bool
	}{
		{"disabled", app.PluginVersion, app.Source, true, false},
		{"enabled", "different", app.Source, true, false},
		{"enabled", app.PluginVersion, "different", true, false},
		{"enabled", app.PluginVersion, app.Source, false, true},
		{"enabled", app.PluginVersion, app.Source, true, true},
	} {
		rows, err := m.catalogApplications("tenant", cached, []dbgen.RuntimeReadCatalogRow{{
			ApplicationID: app.ID, Version: app.ApplicationVersion, Digest: app.DefinitionDigest, Compatibility: "compatible",
			InstallationStatus: tc.status, InstallationVersion: tc.version, PluginID: tc.plugin, Enabled: tc.enabled,
		}})
		if err != nil || len(rows) != 1 || rows[0].enabled != tc.enabled || rows[0].installed != tc.installed {
			t.Fatalf("current visibility ignored for %+v: %v", tc, err)
		}
	}
	if rows, err := m.catalogApplications("tenant", cached, nil); err != nil || len(rows) != 0 {
		t.Fatal("missing rows must not be supplied by the cache", err)
	}
}

func TestCatalogSnapshotRetainedDuringPublicationAndEviction(t *testing.T) {
	var cache definitionCache
	app := ar.ApplicationV2{ID: "widgets", ApplicationVersion: "1.0.0.0"}
	cache.put("tenant", app, 1)
	snapshot := cache.snapshot("tenant", "")
	app.ApplicationVersion = "1.0.0.1"
	cache.put("tenant", app, definitionCacheBytes)
	if cache.bytes != definitionCacheBytes || snapshot[app.ID].app.ApplicationVersion != "1.0.0.0" || cache.snapshot("tenant", "")[app.ID].app.ApplicationVersion != app.ApplicationVersion {
		t.Fatal("publication damaged an in-flight snapshot or leaked cache budget")
	}
	cache.put("another", app, 1)
	if cache.bytes > definitionCacheBytes {
		t.Fatal("unbounded cache")
	}
}

func TestCatalogDevelopmentOverrideHonorsFreshPolicyAndHead(t *testing.T) {
	m, _ := protocolProjectionFixture(t)
	app := m.Applications[0]
	app.ApplicationVersion, app.DefinitionDigest = app.Version+".0", "published"
	m.documents.put("local", app, 1)
	cached := m.documents.snapshot("local", app.ID)
	m.DevelopmentTenant = "local"
	m.development = map[string]developmentDefinition{app.ID: {source: app, digest: "development"}}
	row := dbgen.RuntimeReadCatalogRow{
		ApplicationID: app.ID, PluginID: app.Source, Version: app.ApplicationVersion, Digest: "published", Source: "deployment",
		InstallationStatus: "enabled", InstallationVersion: app.PluginVersion, Enabled: true, Compatibility: "incompatible",
	}
	check := func(want string) {
		t.Helper()
		rows, err := m.catalogApplications("local", cached, []dbgen.RuntimeReadCatalogRow{row})
		if err != nil || len(rows) != 1 || rows[0].app.DefinitionDigest != want || !rows[0].installed {
			t.Fatalf("expected %s, got %v, %v", want, rows, err)
		}
	}
	check("development")
	row.Compatibility, row.ProposalVersion = "compatible", app.Version+".1"
	check("published")
	row.ProposalVersion, row.VersionPolicy = "", pgtype.Text{String: policyFixed, Valid: true}
	check("published")
	row.VersionPolicy.String = policyLatest
	check("development")
	if m.documents.snapshot("local", app.ID)[app.ID].app.DefinitionDigest != "published" {
		t.Fatal("development override replaced immutable document")
	}
}
