//go:build integration

package tests

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"horizon/applications/projects"
	"horizon/deployment"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/approval"
	"horizon/foundation/kernel/audit"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/eventhub"
	"horizon/foundation/runtime/app"
	runtimeModule "horizon/foundation/system/applicationruntime"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

const policyPluginID = "com.horizon.projects"

type versionPolicyFixture struct {
	t       *testing.T
	ctx     context.Context
	module  *runtimeModule.Module
	sources []ar.ApplicationV2
	g       *gateway.Gateway
}

func newVersionPolicyFixture(t *testing.T, developmentTenant string) versionPolicyFixture {
	t.Helper()
	_, pool, root := iamFixture(t)
	iam := identity.New(pool, false)
	core := governance.New(pool, iam, governance.Options{EncryptionKey: []byte("01234567890123456789012345678901")})
	manager := deployment.BuiltinPlugins(core)
	if err := iam.ConfigurePluginPermissions(manager.Catalog); err != nil {
		t.Fatal(err)
	}
	module := &runtimeModule.Module{DevelopmentTenant: developmentTenant}
	registration := deployment.WithPlugins(core, manager)
	catalog := registry.New((app.CapabilityModules{Core: core, Runtime: module, Registration: registration}).Entries())
	if err := catalog.Err(); err != nil {
		t.Fatal(err)
	}
	iam.BindAuthorizationCatalog(catalog)
	g := gateway.New(gateway.Options{
		Registry: catalog, Identity: iam, Pool: pool, Approvals: approval.NewStore(pool),
		Audit: audit.NewStore(pool), Events: eventhub.NewStore(pool), RuntimeCheck: module.ValidateInvocation,
		DevelopmentCompatible: module.DevelopmentCompatible,
	})
	if err := module.Reconcile(t.Context(), g); err != nil {
		t.Fatal(err)
	}
	p, err := iam.PrincipalForTask(t.Context(), "tenant-a", root.ID)
	if err != nil {
		t.Fatal(err)
	}
	return versionPolicyFixture{t: t, ctx: identity.WithPrincipal(t.Context(), p), module: module, sources: app.RuntimeContributions(registration), g: g}
}

func (f versionPolicyFixture) invoke(name string, input contracts.Input, key string) (*contracts.Result, error) {
	f.t.Helper()
	return f.g.Invoke(f.ctx, gateway.Request{Name: "application.runtime." + name, Version: "1.0.0",
		Input: input, IdempotencyKey: key, Origin: contracts.OriginHumanUI})
}

func (f versionPolicyFixture) call(name string, input contracts.Input, key string) any {
	f.t.Helper()
	result, err := f.invoke(name, input, key)
	if err != nil || result.Status != contracts.StatusSucceeded {
		f.t.Fatalf("%s: %+v, %v", name, result, err)
	}
	return result.Data
}

func (f versionPolicyFixture) installation() ar.Installation {
	f.t.Helper()
	view := f.call("installation.get", contracts.Input{"pluginId": policyPluginID}, "")
	return decodePayload[struct{ Installation ar.Installation }](f.t, view).Installation
}

func (f versionPolicyFixture) resolve() ar.ApplicationV2 {
	f.t.Helper()
	return decodePayload[ar.ApplicationV2](f.t, f.call("resolve", contracts.Input{"applicationId": "projects"}, ""))
}

// Rebuild the same package after a source edit, or retain it alongside a newer release.
func (f versionPolicyFixture) deploy(version, icon string) {
	f.t.Helper()
	sources := ar.Canonical(f.sources)
	release := projects.RuntimeApplication().Version
	for i, source := range sources {
		if source.ID != "projects" || source.Version != release {
			continue
		}
		next := ar.Canonical(source)
		next.PluginVersion, next.Version, next.Protocol.Version = version, version, version
		next.Protocol.Navigation[0].Icon = icon
		if version == source.Version {
			sources[i] = next
		} else {
			sources = append(sources, next)
		}
		break
	}
	f.reconcile(sources)
}

func (f versionPolicyFixture) reconcile(sources []ar.ApplicationV2) {
	f.t.Helper()
	definitions := make([]contracts.Definition, 0, len(f.module.Definitions))
	for _, d := range f.module.Definitions {
		definitions = append(definitions, d)
	}
	active, retained, err := ar.AssembleDeployment(sources, f.module.Entities, definitions)
	if err != nil {
		f.t.Fatal(err)
	}
	f.module.Applications, f.module.Versions = active, retained
	if err = f.module.Reconcile(f.t.Context(), f.g); err != nil {
		f.t.Fatal(err)
	}
}

func TestRuntimeVersionPolicyPermissions(t *testing.T) {
	h := newProjectHarness(t)
	const setPolicy = "application.runtime.installation.setVersionPolicy"
	const upgrade = "application.runtime.installation.upgrade"
	upgrader := h.account(t, "upgrade-only", upgrade)
	editor := h.account(t, "policy-only", setPolicy)
	follow := map[string]any{"pluginId": policyPluginID, "revision": 1, "versionPolicy": "latest"}
	res, err := h.call(t, upgrader, setPolicy, follow)
	rejected(t, res, err, "forbidden")
	res, err = h.call(t, editor, setPolicy, follow)
	rejected(t, res, err, "forbidden")
	res, err = h.call(t, editor, upgrade, map[string]any{"pluginId": policyPluginID, "revision": 1, "version": "2.0.4"})
	rejected(t, res, err, "forbidden")
	pin := h.ok(t, editor, setPolicy, map[string]any{"pluginId": policyPluginID, "revision": 1, "versionPolicy": "fixed"})
	if item := decodePayload[ar.Installation](t, pin.Data); item.VersionPolicy != "fixed" || item.Revision != 2 {
		t.Fatalf("only the authorized pin should change the revision: %+v", item)
	}
}

func TestRuntimeVersionPolicySelectionAndRollback(t *testing.T) {
	f := newVersionPolicyFixture(t, "")
	_, err := f.module.Pool.Exec(t.Context(), `UPDATE runtime_installations SET version_policy='invalid' WHERE tenant_id='tenant-a' AND plugin_id=$1`, policyPluginID)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		t.Fatalf("expected the installation policy CHECK constraint to reject invalid data: %v", err)
	}
	denied, err := f.invoke("installation.setVersionPolicy", contracts.Input{"pluginId": "builtin:system-settings", "revision": 1, "versionPolicy": "fixed"}, "pin-base")
	rejected(t, denied, err, "forbidden")
	before := f.installation()
	f.deploy("2.1.0", "boxes")
	if current := f.installation(); current.VersionPolicy != "fixed" || current.Version != before.Version || current.Revision != before.Revision {
		t.Fatalf("ordinary deployment changed the pinned installation: %+v", current)
	}
	change := contracts.Input{"pluginId": policyPluginID, "revision": before.Revision, "versionPolicy": "latest"}
	f.call("installation.setVersionPolicy", change, "follow")
	if replay, err := f.invoke("installation.setVersionPolicy", change, "follow"); err != nil || !replay.Replayed || replay.Status != contracts.StatusSucceeded {
		t.Fatal(replay, err)
	}
	latest := f.installation()
	if latest.Version != "2.1.0" || latest.VersionPolicy != "latest" || latest.Revision != before.Revision+1 ||
		latest.PreviousVersion != before.Version || latest.AutoUpgradeError != "" || f.resolve().ApplicationVersion != "2.1.0.0" {
		t.Fatalf("selecting latest must upgrade immediately and exactly once: %+v", latest)
	}
	stale, err := f.invoke("installation.setVersionPolicy", contracts.Input{"pluginId": policyPluginID, "revision": before.Revision, "versionPolicy": "fixed"}, "stale")
	rejected(t, stale, err, "conflict")
	if f.installation() != latest {
		t.Fatalf("stale policy change: %+v", stale)
	}
	f.call("installation.rollback", contracts.Input{"pluginId": policyPluginID, "revision": latest.Revision, "version": before.Version}, "rollback")
	if err := f.module.Reconcile(t.Context(), f.g); err != nil {
		t.Fatal(err)
	}
	if current := f.installation(); current.Version != before.Version || current.VersionPolicy != "fixed" || current.Revision != latest.Revision+1 ||
		f.resolve().PluginVersion != before.Version {
		t.Fatalf("rollback must pin the previous package across restart: %+v", current)
	}
}

func TestRuntimeVersionPolicyDevelopmentTenant(t *testing.T) {
	f := newVersionPolicyFixture(t, "tenant-a")
	if _, err := identity.Bootstrap(t.Context(), f.module.Pool, "tenant-b", "second-admin", "TestOnly!2026Secure"); err != nil {
		t.Fatal(err)
	}
	before := f.installation()
	f.deploy("2.1.0", "boxes")
	if err := f.module.Reconcile(t.Context(), f.g); err != nil {
		t.Fatal(err)
	}
	if current := f.installation(); current.VersionPolicy != "latest" || current.Version != "2.1.0" || current.Revision != before.Revision+1 {
		t.Fatalf("development tenant did not follow the package exactly once: %+v", current)
	}
	var autoUpgrades, unchanged int
	err := f.module.Pool.QueryRow(t.Context(), `SELECT
		(SELECT count(*) FROM runtime_installation_history WHERE tenant_id='tenant-a' AND plugin_id=$1 AND version='2.1.0' AND account_id=0 AND action='auto_upgrade'),
		(SELECT count(*) FROM runtime_installations WHERE tenant_id='tenant-b' AND plugin_id=$1 AND version=$2 AND version_policy IS NULL)`,
		policyPluginID, before.Version).Scan(&autoUpgrades, &unchanged)
	if err != nil || autoUpgrades != 1 || unchanged != 1 {
		t.Fatalf("system upgrades=%d, untouched tenant-b=%d: %v", autoUpgrades, unchanged, err)
	}
}

func TestRuntimeVersionPolicyReinstall(t *testing.T) {
	f := newVersionPolicyFixture(t, "tenant-a")
	before := f.installation()
	f.call("installation.uninstall", contracts.Input{"pluginId": policyPluginID, "revision": before.Revision}, "uninstall")
	f.deploy("2.1.0", "boxes")
	if old := f.installation(); old.Status != "uninstalled" || old.Version != before.Version {
		t.Fatalf("latest reinstalled a removed package: %+v", old)
	}
	f.call("installation.install", contracts.Input{"pluginId": policyPluginID, "version": "2.1.0"}, "reinstall")
	f.call("installation.enable", contracts.Input{"pluginId": policyPluginID, "revision": f.installation().Revision}, "enable")
	if f.resolve().ApplicationVersion != "2.1.0.0" {
		t.Fatal("reinstall did not switch the retained published head")
	}
}

func TestRuntimeVersionPolicySameVersionEdit(t *testing.T) {
	f := newVersionPolicyFixture(t, "tenant-a")
	before := f.resolve()
	f.deploy(before.PluginVersion, "boxes")
	edited := f.resolve()
	if edited.DefinitionDigest == before.DefinitionDigest || edited.Protocol.Navigation[0].Icon != "boxes" || edited.PluginVersion != before.PluginVersion {
		t.Fatalf("same-version edit did not invalidate the served definition: %s -> %s", before.DefinitionDigest, edited.DefinitionDigest)
	}
	ref := &contracts.RuntimeReference{ApplicationID: edited.ID, PageID: "project.detail", MetadataVersion: edited.MetadataVersion,
		ApplicationVersion: edited.ApplicationVersion, DefinitionDigest: edited.DefinitionDigest,
		InstallationRevision: edited.InstallationRevision, CatalogRevision: edited.CatalogRevision}
	def := f.module.Definitions["project.status.change@1.0.0"]
	q := dbgen.New(f.module.Pool)
	if err := f.module.ValidateInvocation(f.ctx, ref, def, q); err != nil {
		t.Fatalf("current development reference rejected: %v", err)
	}
	ref.DefinitionDigest = before.DefinitionDigest
	if err := f.module.ValidateInvocation(f.ctx, ref, def, q); contracts.Code(err) != "conflict" {
		t.Fatalf("stale development reference was not rejected: %v", err)
	}
	var count int
	var digest, icon string
	err := f.module.Pool.QueryRow(t.Context(), `SELECT count(*), min(digest), min(definition#>>'{protocol,navigation,0,icon}')
		FROM runtime_application_versions WHERE tenant_id='tenant-a' AND application_id='projects'`).Scan(&count, &digest, &icon)
	if err != nil || count != 1 || digest != before.DefinitionDigest || icon != before.Protocol.Navigation[0].Icon {
		t.Fatalf("development edit altered published history: count=%d digest=%s icon=%s err=%v", count, digest, icon, err)
	}
	f.call("installation.setVersionPolicy", contracts.Input{"pluginId": policyPluginID, "versionPolicy": "fixed", "revision": f.installation().Revision}, "pin")
	if pinned := f.resolve(); pinned.DefinitionDigest != before.DefinitionDigest || pinned.Protocol.Navigation[0].Icon != before.Protocol.Navigation[0].Icon {
		t.Fatal("fixed policy must serve the immutable published definition")
	}
}

func TestRuntimeVersionPolicyDevelopmentAvailability(t *testing.T) {
	f := newVersionPolicyFixture(t, "tenant-a")
	f.deploy(f.installation().Version, "boxes")
	// Simulate a stored snapshot referencing fields no longer in the compiled
	// catalog. The newly assembled local definition is valid.
	q := dbgen.New(f.module.Pool)
	changed, err := q.RuntimeDefinitionSetCompatibility(t.Context(), dbgen.RuntimeDefinitionSetCompatibilityParams{
		TenantID: "tenant-a", ApplicationID: "projects", Compatibility: "incompatible",
	})
	if err != nil || changed != 1 {
		t.Fatal("set incompatible deployment head", changed, err)
	}
	if f.resolve().Protocol.Navigation[0].Icon != "boxes" {
		t.Fatal("expected the assembled local definition")
	}
	request := gateway.Request{Name: "project.list", Version: "1.0.0", Input: contracts.Input{}, Origin: contracts.OriginHumanUI}
	if res, err := f.g.Invoke(f.ctx, request); err != nil || res.Status != contracts.StatusSucceeded {
		t.Fatalf("local provider rejected: %+v, %v", res, err)
	}
	f.call("installation.setVersionPolicy", contracts.Input{"pluginId": policyPluginID, "versionPolicy": "fixed", "revision": f.installation().Revision}, "pin")
	res, err := f.g.Invoke(f.ctx, request)
	rejected(t, res, err, "unavailable")
}

func (f versionPolicyFixture) draftNavigation() ar.DefinitionView {
	f.t.Helper()
	input := contracts.Input{"applicationId": "projects"}
	base := decodePayload[ar.DefinitionView](f.t, f.call("definition.get", input, ""))
	f.call("definition.propose", contracts.Input{"applicationId": "projects", "baseVersion": base.Version, "revision": base.Revision,
		"changes": []any{map[string]any{"section": "navigation", "id": "project.list", "operation": "upsert",
			"value": `{"pageId":"project.list","labelKey":"projects:heading","icon":"boxes"}`}}}, "draft")
	return decodePayload[ar.DefinitionView](f.t, f.call("definition.get", input, ""))
}

func TestRuntimeVersionPolicyPreservesTenantChanges(t *testing.T) {
	f := newVersionPolicyFixture(t, "")
	base := f.resolve()
	draft := f.draftNavigation()
	f.deploy("2.1.0", "grid")
	current := f.installation()
	f.call("installation.setVersionPolicy", contracts.Input{"pluginId": policyPluginID, "versionPolicy": "latest", "revision": current.Revision}, "follow")
	blocked := f.installation()
	if blocked.Version != current.Version || blocked.VersionPolicy != "latest" || blocked.AutoUpgradeError != "pending_proposal" || f.resolve().ApplicationVersion != base.ApplicationVersion {
		t.Fatalf("draft must block automatic upgrade: %+v", blocked)
	}
	check := decodePayload[ar.CompatibilityReport](t, f.call("installation.check", contracts.Input{"pluginId": policyPluginID, "version": "2.1.0"}, ""))
	if check.Compatible || !slices.Contains(check.Issues, "pending_proposal") {
		t.Fatalf("compatibility and policy disagree: %+v", check)
	}
	f.call("definition.publish", contracts.Input{"applicationId": "projects", "version": draft.Version, "revision": draft.Revision, "digest": draft.Digest}, "publish")
	if err := f.module.Reconcile(t.Context(), f.g); err != nil {
		t.Fatal(err)
	}
	view := f.installation()
	if view.Version != current.Version || view.AutoUpgradeError != "customized" || f.resolve().ApplicationVersion != draft.Version {
		t.Fatalf("published customization must be preserved: %+v", view)
	}
	list := decodePayload[ar.InstallationCatalog](t, f.call("installation.list", contracts.Input{}, ""))
	for _, item := range list.Items {
		if item.PluginID == policyPluginID && item == view {
			return
		}
	}
	t.Fatal("installation.list and installation.get disagree about the blocked upgrade")
}

func TestRuntimeVersionPolicyMissingAgent(t *testing.T) {
	f := newVersionPolicyFixture(t, "tenant-a")
	before := f.installation()
	published := f.resolve()
	next := projects.RuntimeApplication()
	next.PluginVersion, next.Version, next.Protocol.Version = "2.1.0", "2.1.0", "2.1.0"
	const missing = "unpublished-project-agent@1"
	bound := false
	for _, page := range next.Protocol.Pages {
		component, _ := ar.FindAIComponent(page.Root, "project-ai-analysis")
		if component == nil {
			continue
		}
		scenarios, err := ar.AIAnalyses(component)
		if err != nil {
			t.Fatal(err)
		}
		scenarios[0].Analysis.AgentSlot = ""
		scenarios[0].Analysis.AgentRef = missing
		component.Props["scenarios"] = scenarios
		bound = slices.Contains(ar.AIAgentReferences(page.Root), missing)
		break
	}
	if !bound {
		t.Fatal("the new deployment must reference an agent not published in this tenant")
	}
	f.reconcile(append(ar.Canonical(f.sources), next))
	current := f.installation()
	if current.AutoUpgradeError != "incompatible" || current.Version != before.Version || current.Revision != before.Revision ||
		f.resolve().DefinitionDigest != published.DefinitionDigest {
		t.Fatalf("missing agent must block only this package without changing its installation or published version: %+v", current)
	}
}

func TestRuntimeVersionPolicyRemovedCustomizedApplication(t *testing.T) {
	f := newVersionPolicyFixture(t, "tenant-a")
	before := f.installation()
	draft := f.draftNavigation()
	f.call("definition.publish", contracts.Input{"applicationId": "projects", "version": draft.Version, "revision": draft.Revision, "digest": draft.Digest}, "publish")

	// Only a different application ships in this package's new version.
	// The previous package is still deployed and can serve the tenant's customization.
	next := projects.RuntimeApplication()
	next.PluginVersion, next.Version, next.Protocol.Version = "2.1.0", "2.1.0", "2.1.0"
	next.ID, next.Protocol.ID = "project-hub", "project-hub"
	next.Route, next.Protocol.Route = "/project-hub", "/project-hub"
	for i := range next.Protocol.Pages {
		page := &next.Protocol.Pages[i]
		page.Route = strings.Replace(page.Route, "/projects", next.Route, 1)
	}
	f.reconcile(append(ar.Canonical(f.sources), next))
	current := f.installation()
	if current.AutoUpgradeError != "customized" || current.Version != before.Version || current.Revision != before.Revision ||
		f.resolve().ApplicationVersion != draft.Version {
		t.Fatalf("the new package would hide a customized application missing from its candidate list: %+v", current)
	}
}
