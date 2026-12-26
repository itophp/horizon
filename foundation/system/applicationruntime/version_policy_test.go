package applicationruntime

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/internal/repository/dbgen"
)

func TestFollowPolicySelectsNumericPackageVersion(t *testing.T) {
	candidates := []ar.Candidate{
		{PluginID: "sample", Version: "1.10.0"},
		{PluginID: "unrelated", Version: "3.0.0"},
		{PluginID: "sample", Version: "1.9.9"},
	}
	if got := latestPackage(candidates, "sample"); got.Version != "1.10.0" {
		t.Fatalf("selected %q", got.Version)
	}
	m := Module{DevelopmentTenant: "local", BasePlugins: map[string]bool{"managed": true}}
	row := dbgen.RuntimeInstallationsRow{PluginID: "sample", Status: "installed"}
	if !m.followsDeployment("local", row) || m.followsDeployment("other", row) {
		t.Fatal("development default escaped its tenant")
	}
	row.VersionPolicy = pgtype.Text{String: policyLatest, Valid: true}
	if !m.followsDeployment("other", row) {
		t.Fatal("explicit follow did not apply to a normal deployment")
	}
	row.Status = "uninstalled"
	if m.followsDeployment("local", row) {
		t.Fatal("follow must not reinstall a package")
	}
	row.Status = "enabled"
	for _, id := range []string{"managed", runtimeHost} {
		row.PluginID = id
		if m.followsDeployment("local", row) {
			t.Fatalf("unexpected business upgrade for %s", row.PluginID)
		}
	}
}

func TestDevelopmentSourceChecksCurrentHead(t *testing.T) {
	source := ar.ApplicationV2{ID: "app", Source: "sample", PluginVersion: "1.0.0", Version: "1.0.0"}
	local := developmentDefinition{source: source, digest: "local"}
	m := Module{DevelopmentTenant: "local", development: map[string]developmentDefinition{"app": local}}
	row := dbgen.RuntimePublishedDefinitionsRow{PluginID: "sample", ApplicationID: "app", Source: "deployment",
		Version: "1.0.0.0", Compatibility: "compatible",
		InstalledVersion: pgtype.Text{String: "1.0.0", Valid: true}}
	installed := dbgen.RuntimeInstallationRow{PluginID: row.PluginID, Version: source.PluginVersion}
	head := dbgen.RuntimeDefinitionHeadRow{ApplicationID: row.ApplicationID, PluginID: row.PluginID, PublishedVersion: row.Version, Compatibility: "incompatible"}
	if !m.DevelopmentCompatible("local", installed, head) || m.DevelopmentCompatible("other", installed, head) {
		t.Fatal("gateway compatibility must be limited to the development tenant")
	}
	head.PublishedVersion = "1.0.0.1"
	if m.DevelopmentCompatible("local", installed, head) {
		t.Fatal("the compiled definition cannot authorize a tenant publication")
	}
	head.PublishedVersion, head.ProposalVersion = row.Version, "1.0.0.1"
	if m.DevelopmentCompatible("local", installed, head) {
		t.Fatal("the compiled definition cannot authorize an application with a draft")
	}
	if m.developmentSource("local", row).digest != "local" || m.developmentSource("other", row).digest != "" {
		t.Fatal("invalid tenant selection")
	}
	if got := m.developmentSource("local", row); got.blocked != "" {
		t.Fatalf("unexpected block: %q", got.blocked)
	}
	row.ProposalVersion = "1.0.0.1"
	if got := m.developmentSource("local", row); got.digest != "" || got.blocked != "pending_proposal" {
		t.Fatal("a new draft must suspend the local override")
	}
	row.ProposalVersion, row.Source = "", "user"
	if got := m.developmentSource("local", row); got.digest != "" || got.blocked != "customized" {
		t.Fatal("tenant publication was hidden by the local definition")
	}
	row.Source = "deployment"
	local.blocked = "active_references"
	m.development["app"] = local
	if got := m.developmentSource("local", row); got.digest != "" || got.blocked != "active_references" {
		t.Fatal("in-flight work must keep its original definition")
	}
}
