package applicationruntime

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	"slices"
	"strconv"
	"strings"
)

func (m *Module) candidates() []ar.Candidate {
	return ar.MarkBase(ar.DeploymentCandidates(m.contributions()), m.BasePlugins)
}
func (m *Module) candidate(id, version string) (ar.Candidate, bool) {
	for _, c := range m.candidates() {
		if c.PluginID == id && (version == "" || c.Version == version) {
			return c, true
		}
	}
	return ar.Candidate{}, false
}
func (m *Module) lifecycleEntries() []registry.Entry {
	out := []registry.Entry{}
	object := func() *contracts.Schema { return &contracts.Schema{Type: "object", AdditionalProperties: true} }
	for _, action := range []string{"list", "get", "check", "install", "enable", "disable", "upgrade", "rollback", "uninstall", "setVersionPolicy", "application.enable", "application.disable"} {
		application := strings.HasPrefix(action, "application.")
		name := "application.runtime.installation." + action
		if application {
			name = "application.runtime." + action
		}
		read := action == "list" || action == "get" || action == "check"
		props := map[string]*contracts.Schema{"pluginId": contracts.Str(1, 100), "version": contracts.Str(1, 40), "revision": contracts.Int(1, 1<<53), "applicationId": contracts.Str(1, 100)}
		props["definitions"] = &contracts.Schema{Type: "array", Items: contracts.Object(map[string]*contracts.Schema{"applicationId": contracts.Str(1, 100), "version": contracts.Str(1, 50), "digest": contracts.Str(1, 100), "revision": contracts.Int(1, 1<<53)}, "applicationId", "version", "digest", "revision")}
		required := []string{}
		if action != "list" {
			required = append(required, "pluginId")
		}
		if !read && action != "install" {
			required = append(required, "revision")
		}
		if application {
			required = append(required, "applicationId")
		}
		if action == "install" || action == "upgrade" || action == "rollback" || action == "check" {
			required = append(required, "version")
		}
		if action == "list" {
			props = map[string]*contracts.Schema{}
		}
		if action == "setVersionPolicy" {
			props = map[string]*contracts.Schema{"pluginId": props["pluginId"], "revision": props["revision"], "versionPolicy": contracts.Enum(policyFixed, policyLatest)}
			required = append(required, "versionPolicy")
		}
		permission := "applications:manage"
		if read {
			permission = "applications:read"
		}
		d := contracts.Definition{Name: name, Version: "1.0.0", Title: name, Description: "Manage a trusted deployment contribution for the current tenant.", Domain: "runtime", Entity: "runtime_installation", Entities: []string{"runtime_installation", "runtime_application_state", "runtime_installation_history"}, Layer: contracts.LayerAtomic, Permission: permission, Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto, ReadOnly: read, Input: contracts.Object(props, required...), Output: object(), Executor: "go:" + name, Loggable: []string{"pluginId", "version", "revision", "applicationId"}}
		if action == "list" {
			d.Output = contracts.Object(map[string]*contracts.Schema{
				"items":        {Type: "array", Items: installationSchema()},
				"candidates":   {Type: "array", Items: contracts.FreeObject()},
				"applications": {Type: "array", Items: contracts.FreeObject()},
			}, "items", "candidates", "applications")
		}
		if action == "get" {
			d.Output = contracts.Object(map[string]*contracts.Schema{
				"installation": installationSchema(),
				"history":      {Type: "array", Items: contracts.FreeObject()},
			}, "installation", "history")
		}
		if action == "check" {
			d.Output = ar.Schema(ar.CompatibilityReport{})
		}
		if action == "setVersionPolicy" {
			d.Description = "Pin the installed package or follow newer compatible deployment versions for the current tenant."
			d.Loggable = []string{"pluginId", "revision", "versionPolicy"}
			d.Output = installationSchema()
			d.Entities = append(d.Entities, "runtime_application_head", "runtime_application_version", "runtime_application_change", "runtime_deployment_snapshot")
		}
		if !read {
			d.Risk = contracts.RiskMedium
			d.Idempotency = contracts.Idempotency{Required: true, Scope: "tenant+operation+key"}
			d.SuccessEvents = []string{"application.runtime.installation.changed"}
		}

		a := action
		h := contracts.Handler{}
		if read {
			h.Execute = func(ctx context.Context, in contracts.Input) (contracts.Output, error) {
				return m.lifecycleRead(ctx, a, in)
			}
		} else {
			h.ExecuteTx = func(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
				return m.lifecycleWrite(ctx, tx, a, in)
			}
		}
		out = append(out, registry.Entry{Definition: d, Handler: h})
	}
	return out
}
func (m *Module) lifecycleRead(ctx context.Context, action string, in contracts.Input) (contracts.Output, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	q := dbgen.New(m.Pool)
	id, _ := in["pluginId"].(string)
	version, _ := in["version"].(string)
	var developmentRows []dbgen.RuntimePublishedDefinitionsRow
	if p.TenantID == m.DevelopmentTenant && len(m.development) > 0 {
		developmentRows, err = q.RuntimePublishedDefinitions(ctx, p.TenantID)
		if err != nil {
			return contracts.Output{}, err
		}
	}
	if action == "list" {
		rows, err := q.RuntimeInstallations(ctx, p.TenantID)
		if err != nil {
			return contracts.Output{}, err
		}
		result := ar.InstallationCatalog{Items: []ar.Installation{}, Candidates: m.candidates(), Applications: []ar.ApplicationState{}}
		states, e := q.RuntimeApplications(ctx, p.TenantID)
		if e != nil {
			return contracts.Output{}, e
		}
		installed := make(map[string]string, len(rows))
		for _, row := range rows {
			if row.Status != "uninstalled" {
				installed[row.PluginID] = row.Version
			}
		}
		var tenantApps []ar.ApplicationV2
		for _, state := range states {
			if m.RetiredInstallations[state.PluginID] {
				continue
			}
			entry := ar.ApplicationState{ApplicationID: state.ApplicationID, PluginID: state.PluginID, Enabled: state.Enabled, Revision: state.Revision}
			if state.PluginID == runtimeHost {
				entry.TenantCreated = true
				if tenantApps == nil {
					tenantApps, e = m.designCatalog(ctx, q, p.TenantID)
					if e != nil {
						return contracts.Output{}, e
					}
				}
				for _, app := range tenantApps {
					if app.ID != state.ApplicationID {
						continue
					}
					for _, message := range app.Messages {
						if message.Key == app.LabelKey {
							entry.LabelEn, entry.LabelZhCN = message.En, message.ZhCN
						}
					}
				}
			}
			for _, d := range governance.Registry {
				if d.ApplicationID != state.ApplicationID || d.Installation != state.PluginID {
					continue
				}
				entry.Configurable = installed[d.Installation] == d.InstallationVersion
				break
			}
			result.Applications = append(result.Applications, entry)
		}
		for _, r := range rows {
			if m.RetiredInstallations[r.PluginID] {
				continue
			}
			item, err := m.installationView(ctx, q, p.TenantID, dbgen.RuntimeInstallationRow(r), result.Candidates, developmentRows)
			if err != nil {
				return contracts.Output{}, err
			}
			result.Items = append(result.Items, item)
		}
		return projection(result)
	}
	if action == "check" {
		c, ok := m.candidate(id, version)
		issues := []string{}
		if !ok {
			issues = append(issues, "candidate_unavailable")
		}
		for _, dep := range c.DependencyVersions {
			r, e := q.RuntimeInstallation(ctx, dbgen.RuntimeInstallationParams{TenantID: p.TenantID, PluginID: dep.ID})
			if e != nil || r.Status != "enabled" || r.Version != dep.Version {
				issues = append(issues, "dependency_unavailable")
			}
		}
		for _, dep := range c.Dependencies {
			r, e := q.RuntimeInstallation(ctx, dbgen.RuntimeInstallationParams{TenantID: p.TenantID, PluginID: dep})
			if e != nil || r.Status != "enabled" {
				issues = append(issues, "dependency_unavailable")
			}
		}
		names := m.capabilityNames(id)
		active, e := q.RuntimeActiveReferences(ctx, dbgen.RuntimeActiveReferencesParams{TenantID: p.TenantID, Capabilities: names, PluginID: id})
		if e != nil {
			return contracts.Output{}, e
		}
		if active > 0 {
			issues = append(issues, "active_references")
		}
		// Report the same blockers as the management list when checking the
		// deployment target of an installation following the latest version.
		if ok && !c.Base {
			row, e := q.RuntimeInstallation(ctx, dbgen.RuntimeInstallationParams{TenantID: p.TenantID, PluginID: id})
			if e != nil && !errors.Is(e, pgx.ErrNoRows) {
				return contracts.Output{}, e
			}
			candidates := m.candidates()
			if e == nil && latestPackage(candidates, id).Version == version {
				item, e := m.installationView(ctx, q, p.TenantID, row, candidates, developmentRows)
				if e != nil {
					return contracts.Output{}, e
				}
				if issue := item.AutoUpgradeError; issue != "" && !slices.Contains(issues, issue) {
					issues = append(issues, issue)
				}
			}
		}
		return projection(ar.Canonical(ar.CompatibilityReport{Compatible: len(issues) == 0, Issues: issues, Candidate: c}))
	}
	r, err := q.RuntimeInstallation(ctx, dbgen.RuntimeInstallationParams{TenantID: p.TenantID, PluginID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return contracts.Output{}, contracts.Problem("not_found")
	}
	if err != nil {
		return contracts.Output{}, err
	}
	history, err := q.RuntimeHistory(ctx, dbgen.RuntimeHistoryParams{TenantID: p.TenantID, PluginID: id})
	if err != nil {
		return contracts.Output{}, err
	}
	item, err := m.installationView(ctx, q, p.TenantID, r, m.candidates(), developmentRows)
	if err != nil {
		return contracts.Output{}, err
	}
	return contracts.Output{Data: map[string]any{"installation": item, "history": history}}, nil
}
func (m *Module) capabilityNames(id string) []string {
	out := []string{}
	for _, d := range m.Definitions {
		if d.Installation == id {
			out = append(out, d.Name)
		}
	}
	return out
}
func inputInt(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	}
	return 0
}

// lifecycleCapability is the capability name of one installation action.
func lifecycleCapability(action string) string {
	if strings.HasPrefix(action, "application.") {
		return "application.runtime." + action
	}
	return "application.runtime.installation." + action
}

func (m *Module) lifecycleWrite(ctx context.Context, tx pgx.Tx, action string, in contracts.Input) (contracts.Output, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	if !p.CanPermanent(lifecycleCapability(action)) {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	q := dbgen.New(tx)
	id := in["pluginId"].(string)
	if m.isBasePlugin(id) {
		// Base packages are provisioned and upgraded with the deployment.
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	if id == identity.AnalyticsRuntimeSource && (action == "disable" || action == "uninstall" || action == "application.disable") {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	if id == runtimeHost && !strings.HasPrefix(action, "application.") {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	if action == "setVersionPolicy" && in["versionPolicy"] == policyLatest && !p.CanPermanent(lifecycleCapability("upgrade")) {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	return m.applyInstallation(ctx, q, p, action, in)
}

// applyInstallation executes under the caller's Gateway transaction. Only the
// system reconciler and the authorized tenant actions share this write path.
func (m *Module) applyInstallation(ctx context.Context, q *dbgen.Queries, p *identity.Principal, action string, in contracts.Input) (contracts.Output, error) {
	id := in["pluginId"].(string)
	version, _ := in["version"].(string)
	candidate, known := m.candidate(id, version)
	if id == runtimeHost {
		states, e := q.RuntimeApplications(ctx, p.TenantID)
		if e != nil {
			return contracts.Output{}, e
		}
		candidate = ar.Candidate{PluginID: runtimeHost, Version: "1.0.0", Applications: []string{}, Dependencies: []string{}, DependencyVersions: []ar.PluginDependency{}}
		for _, state := range states {
			if state.PluginID == runtimeHost {
				candidate.Applications = append(candidate.Applications, state.ApplicationID)
			}
		}
		known = true
	}
	if !known {
		return contracts.Output{}, contracts.Problem("unavailable")
	}
	// Lock the tenant's installations in a stable order to serialize dependencies and activation.
	if err := q.RuntimeTenantLock(ctx, "runtime-installation:"+p.TenantID); err != nil {
		return contracts.Output{}, err
	}
	old, err := q.RuntimeInstallationLock(ctx, dbgen.RuntimeInstallationLockParams{TenantID: p.TenantID, PluginID: id})
	missing := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !missing {
		return contracts.Output{}, err
	}
	if action != "install" && action != "upgrade" && action != "rollback" && action != "setVersionPolicy" && !missing {
		if id != runtimeHost {
			candidate, known = m.candidate(id, old.Version)
		}
		if !known {
			return contracts.Output{}, contracts.Problem("unavailable")
		}
	}
	revision := int64(1)
	status := "installed"
	previous := ""
	if action == "install" {
		if !missing {
			revision = old.Revision + 1
		}
		if !missing && old.Status != "uninstalled" {
			return contracts.Output{}, contracts.Problem("conflict")
		}
	} else {
		if missing || old.Status == "uninstalled" || old.Revision != inputInt(in["revision"]) {
			return contracts.Output{}, contracts.Problem("conflict")
		}
		revision = old.Revision + 1
		status = old.Status
		previous = old.PreviousVersion
	}
	var policy pgtype.Text
	var issue string
	if action == "setVersionPolicy" {
		policy = pgtype.Text{String: in["versionPolicy"].(string), Valid: true}
		candidate = ar.Candidate{PluginID: id, Version: old.Version, Digest: old.Digest}
		if policy.String == policyLatest {
			next, blocked, e := m.followTarget(ctx, q, p.TenantID, dbgen.RuntimeInstallationRow(old), m.candidates())
			if e != nil {
				return contracts.Output{}, e
			}
			issue = blocked
			if next.Version != "" && issue == "" {
				action, candidate, version = "upgrade", next, next.Version
			}
		}
	} else if action == "rollback" {
		policy = pgtype.Text{String: policyFixed, Valid: true}
	}
	if action == "install" || action == "enable" || action == "upgrade" || action == "rollback" || action == "application.enable" {
		for _, dep := range candidate.DependencyVersions {
			r, e := q.RuntimeInstallation(ctx, dbgen.RuntimeInstallationParams{TenantID: p.TenantID, PluginID: dep.ID})
			if e != nil || r.Status != "enabled" || r.Version != dep.Version {
				return contracts.Output{}, contracts.Problem("conflict")
			}
		}
		for _, dep := range candidate.Dependencies {
			r, e := q.RuntimeInstallation(ctx, dbgen.RuntimeInstallationParams{TenantID: p.TenantID, PluginID: dep})
			if e != nil || r.Status != "enabled" {
				return contracts.Output{}, contracts.Problem("conflict")
			}
		}
	}
	if action == "application.disable" {
		published, e := m.publishedCatalogWith(ctx, q, p.TenantID)
		if e != nil {
			return contracts.Output{}, e
		}
		for _, dependent := range published {
			for _, dep := range dependent.Dependencies {
				if dep != in["applicationId"] {
					continue
				}
				installed, e := q.RuntimeInstallation(ctx, dbgen.RuntimeInstallationParams{TenantID: p.TenantID, PluginID: dependent.Source})
				state, se := q.RuntimeApplication(ctx, dbgen.RuntimeApplicationParams{TenantID: p.TenantID, ApplicationID: dependent.ID})
				if e == nil && se == nil && installed.Status == "enabled" && installed.Version == dependent.PluginVersion && state.Enabled {
					return contracts.Output{}, contracts.Problem("conflict")
				}
			}
		}
	}
	if action == "upgrade" || action == "rollback" {
		for _, dependent := range m.candidates() {
			for _, dep := range dependent.DependencyVersions {
				if dep.ID != id || dep.Version == candidate.Version {
					continue
				}
				installed, e := q.RuntimeInstallation(ctx, dbgen.RuntimeInstallationParams{TenantID: p.TenantID, PluginID: dependent.PluginID})
				if e == nil && installed.Status == "enabled" && installed.Version == dependent.Version {
					return contracts.Output{}, contracts.Problem("conflict")
				}
			}
		}
	}
	switch action {
	case "enable":
		status = "enabled"
	case "disable", "uninstall":
		for _, c := range m.candidates() {
			dependencies := append([]string{}, c.Dependencies...)
			for _, dep := range c.DependencyVersions {
				dependencies = append(dependencies, dep.ID)
			}
			for _, dep := range dependencies {
				if dep == id {
					r, e := q.RuntimeInstallation(ctx, dbgen.RuntimeInstallationParams{TenantID: p.TenantID, PluginID: c.PluginID})
					if e == nil && r.Status == "enabled" && r.Version == c.Version {
						return contracts.Output{}, contracts.Problem("conflict")
					}
				}
			}
		}
		status = "disabled"
		if action == "uninstall" {
			status = "uninstalled"
		}
	case "upgrade", "rollback":
		if version == old.Version || action == "rollback" && version != old.PreviousVersion {
			return contracts.Output{}, contracts.Problem("conflict")
		}
		previous = old.Version
	}
	if action == "upgrade" || action == "rollback" || action == "uninstall" {
		active, e := q.RuntimeActiveReferences(ctx, dbgen.RuntimeActiveReferencesParams{TenantID: p.TenantID, Capabilities: m.capabilityNames(id), PluginID: id})
		if e != nil {
			return contracts.Output{}, e
		}
		if active > 0 {
			return contracts.Output{}, contracts.Problem("conflict")
		}
	}
	if missing {
		err = q.RuntimeInstall(ctx, dbgen.RuntimeInstallParams{TenantID: p.TenantID, PluginID: id, Version: candidate.Version, Digest: candidate.Digest})
	} else {
		var changed int64
		changed, err = q.RuntimeChangeInstallation(ctx, dbgen.RuntimeChangeInstallationParams{TenantID: p.TenantID, PluginID: id, Revision: old.Revision, Version: candidate.Version, Status: status, Digest: candidate.Digest, PreviousVersion: previous, Policy: policy})
		if err == nil && changed != 1 {
			return contracts.Output{}, contracts.Problem("conflict")
		}
	}
	if err != nil {
		return contracts.Output{}, err
	}
	for _, app := range candidate.Applications {
		if strings.HasPrefix(action, "application.") && in["applicationId"] != app {
			continue
		}
		if strings.HasPrefix(action, "application.") || action == "install" || action == "upgrade" || action == "rollback" {
			enabled := action != "application.disable"
			if !strings.HasPrefix(action, "application.") && !missing {
				state, e := q.RuntimeApplication(ctx, dbgen.RuntimeApplicationParams{TenantID: p.TenantID, ApplicationID: app})
				if e != nil && e != pgx.ErrNoRows {
					return contracts.Output{}, e
				}
				if e == nil {
					if action != "install" {
						continue
					}
					enabled = state.Enabled
				}
			}
			if err = q.RuntimeSetApplication(ctx, dbgen.RuntimeSetApplicationParams{TenantID: p.TenantID, ApplicationID: app, PluginID: id, Enabled: enabled}); err != nil {
				return contracts.Output{}, err
			}
		}
	}
	if strings.HasPrefix(action, "application.") {
		found := false
		for _, a := range candidate.Applications {
			if in["applicationId"] == a {
				found = true
			}
		}
		if !found {
			return contracts.Output{}, contracts.Invalid("runtime_plugin_app", "applicationId", "")
		}
	}
	if err = m.lifecycleDefinitions(ctx, q, p, action, candidate, in); err != nil {
		return contracts.Output{}, err
	}
	if policy.Valid {
		old.VersionPolicy = policy
		if action != "rollback" {
			action = "policy." + policy.String
		}
	} else if action == "upgrade" && p.Account.ID == 0 {
		action = "auto_upgrade"
	}
	if err = q.RuntimeRecordHistory(ctx, dbgen.RuntimeRecordHistoryParams{TenantID: p.TenantID, PluginID: id, AccountID: p.Account.ID, Action: action, Version: candidate.Version, Revision: revision}); err != nil {
		return contracts.Output{}, err
	}
	catalogRevision, err := q.RuntimeCatalogRevision(ctx, p.TenantID)
	if err != nil {
		return contracts.Output{}, err
	}
	effective := m.versionPolicy(p.TenantID, id, old.VersionPolicy)
	return contracts.Output{Data: ar.Installation{PluginID: id, Version: candidate.Version, Status: status, Revision: revision, Digest: candidate.Digest, PreviousVersion: previous, VersionPolicy: effective, AutoUpgradeError: issue}, Events: []contracts.Event{{Type: "application.runtime.installation.changed", AggregateType: "runtime_installation", AggregateID: id, Payload: map[string]any{"pluginId": id, "revision": strconv.FormatInt(revision, 10), "action": action, "catalogRevision": catalogRevision, "versionPolicy": effective}}}}, nil
}
