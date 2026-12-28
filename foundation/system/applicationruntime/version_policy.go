package applicationruntime

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

const (
	policyLatest = "latest"
	policyFixed  = "fixed"
)

func installationSchema() *contracts.Schema {
	return contracts.Object(map[string]*contracts.Schema{
		"pluginId": contracts.Text(), "version": contracts.Text(), "previousVersion": contracts.Text(),
		"revision": contracts.Int(1, 1<<53), "digest": contracts.Text(),
		"status":        contracts.Enum("enabled", "installed", "disabled", "uninstalled"),
		"versionPolicy": contracts.Enum(policyFixed, policyLatest), "autoUpgradeError": contracts.Text(),
		"developmentDigest": contracts.Text(),
	}, "pluginId", "version", "previousVersion", "revision", "digest", "status", "versionPolicy")
}

func (m *Module) versionPolicy(tenant, id string, configured pgtype.Text) string {
	if m.isBasePlugin(id) {
		return policyLatest
	}
	if configured.Valid {
		return configured.String
	}
	if tenant != "" && tenant == m.DevelopmentTenant && id != runtimeHost {
		return policyLatest
	}
	return policyFixed
}

func latestPackage(candidates []ar.Candidate, id string) ar.Candidate {
	var latest ar.Candidate
	for _, c := range candidates {
		if c.PluginID == id && (latest.Version == "" || ar.NewerVersion(c.Version, latest.Version)) {
			latest = c
		}
	}
	return latest
}

type developmentDefinition struct {
	source          ar.ApplicationV2
	digest, blocked string
}

// Validation failures discovered inside a savepoint belong only to this
// deployment and installation revision. Reconcile populates this before serving.
type installationRevision struct {
	tenant, plugin string
	revision       int64
}

// Build once before serving. Do not rehash every application per request or
// replace a definition still needed by an in-flight task at startup.
func (m *Module) prepareDevelopment(ctx context.Context, q *dbgen.Queries) error {
	if m.DevelopmentTenant == "" {
		return nil
	}
	rows, err := q.RuntimePublishedDefinitions(ctx, m.DevelopmentTenant)
	if err != nil {
		return err
	}
	installed := make(map[string]dbgen.RuntimePublishedDefinitionsRow, len(rows))
	for _, row := range rows {
		installed[row.ApplicationID] = row
	}
	m.development = make(map[string]developmentDefinition)
	for _, source := range m.contributions() {
		row, ok := installed[source.ID]
		if !ok || source.Source != row.PluginID || source.PluginVersion != row.InstalledVersion.String ||
			!strings.HasPrefix(row.Version, source.Version+".") {
			continue
		}
		digest := deploymentDigest(source)
		if digest == row.BaseDigest {
			continue
		}
		local := developmentDefinition{source: source, digest: digest}
		active, err := q.RuntimeActiveReferences(ctx, dbgen.RuntimeActiveReferencesParams{
			TenantID: m.DevelopmentTenant, PluginID: source.Source, Capabilities: m.capabilityNames(source.Source),
		})
		if err != nil {
			return err
		}
		if active != 0 {
			local.blocked = "active_references"
		} else if err := validateDefinitionAgents(ctx, q, m.DevelopmentTenant, source); err != nil {
			if contracts.Code(err) != "not_found" {
				return err
			}
			local.blocked = "incompatible"
		}
		m.development[source.ID] = local
	}
	return nil
}

func (m *Module) developmentPackage(tenant, application, plugin, version string, policy pgtype.Text) developmentDefinition {
	local, ok := m.development[application]
	if !ok || tenant != m.DevelopmentTenant || plugin != local.source.Source ||
		version != local.source.PluginVersion || m.versionPolicy(tenant, plugin, policy) != policyLatest {
		return developmentDefinition{}
	}
	return local
}

// DevelopmentCompatible lets Gateway use the compiled definition when an
// obsolete .0 snapshot no longer validates against the current capabilities.
// The installation and head are read under Gateway's normal transaction.
func (m *Module) DevelopmentCompatible(tenant string, installed dbgen.RuntimeInstallationRow, head dbgen.RuntimeDefinitionHeadRow) bool {
	local := m.developmentPackage(tenant, head.ApplicationID, installed.PluginID, installed.Version, installed.VersionPolicy)
	return local.digest != "" && local.blocked == "" && installed.PluginID == head.PluginID &&
		head.Compatibility == "incompatible" && head.ProposalVersion == "" && head.PublishedVersion == local.source.Version+".0"
}

// Policy changes, proposals and publishes take effect without restarting.
func (m *Module) developmentSource(tenant string, row dbgen.RuntimePublishedDefinitionsRow) developmentDefinition {
	local := m.developmentPackage(tenant, row.ApplicationID, row.PluginID, row.InstalledVersion.String, row.VersionPolicy)
	return local.forHead(row.ProposalVersion, row.Source, row.Version, row.Compatibility)
}

func (local developmentDefinition) forHead(proposal, source, version, compatibility string) developmentDefinition {
	if local.digest == "" {
		return developmentDefinition{}
	}
	if proposal != "" {
		local.blocked = "pending_proposal"
	} else if source != "deployment" || version != local.source.Version+".0" {
		local.blocked = "customized"
	} else if compatibility != "compatible" && compatibility != "incompatible" {
		local.blocked = "incompatible"
	}
	if local.blocked != "" {
		return developmentDefinition{blocked: local.blocked}
	}
	return local
}

func (m *Module) installationView(ctx context.Context, q *dbgen.Queries, tenant string, r dbgen.RuntimeInstallationRow, candidates []ar.Candidate, rows []dbgen.RuntimePublishedDefinitionsRow) (ar.Installation, error) {
	item := ar.Installation{PluginID: r.PluginID, Version: r.Version, Status: r.Status, Revision: r.Revision, Digest: r.Digest, PreviousVersion: r.PreviousVersion, VersionPolicy: m.versionPolicy(tenant, r.PluginID, r.VersionPolicy)}
	if item.VersionPolicy != policyLatest || r.Status == "uninstalled" {
		return item, nil
	}
	if !m.isBasePlugin(r.PluginID) {
		_, issue, err := m.followTarget(ctx, q, tenant, r, candidates)
		if err != nil {
			return item, err
		}
		item.AutoUpgradeError = issue
		if issue == "" && m.incompatible[installationRevision{tenant, r.PluginID, r.Revision}] {
			item.AutoUpgradeError = "incompatible"
		}
	}
	if tenant == m.DevelopmentTenant {
		for _, row := range rows {
			if row.PluginID == r.PluginID {
				local := m.developmentSource(tenant, row)
				if local.blocked != "" {
					item.AutoUpgradeError = local.blocked
				} else if local.digest != "" {
					item.DevelopmentDigest = local.digest
				}
			}
		}
	}
	return item, nil
}

// followTarget is a read-only preflight. The transactional lifecycle still
// takes the tenant lock and checks dependencies, active references and heads.
func (m *Module) followTarget(ctx context.Context, q *dbgen.Queries, tenant string, r dbgen.RuntimeInstallationRow, candidates []ar.Candidate) (ar.Candidate, string, error) {
	next := latestPackage(candidates, r.PluginID)
	if next.Version == "" {
		return next, "candidate_unavailable", nil
	}
	if !ar.NewerVersion(next.Version, r.Version) {
		return ar.Candidate{}, "", nil
	}
	// A package upgrade can also remove an application. Inspect the installed
	// heads even when the new deployment no longer contributes that app.
	states, err := q.RuntimeApplications(ctx, tenant)
	if err != nil {
		return next, "", err
	}
	ids := slices.Clone(next.Applications)
	for _, state := range states {
		if state.PluginID == r.PluginID && !slices.Contains(ids, state.ApplicationID) {
			ids = append(ids, state.ApplicationID)
		}
	}
	for _, id := range ids {
		head, err := q.RuntimeDefinitionHead(ctx, dbgen.RuntimeDefinitionHeadParams{TenantID: tenant, ApplicationID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return next, "", err
		}
		if head.ProposalVersion != "" {
			return next, "pending_proposal", nil
		}
		if head.PublishedVersion != "" && !strings.HasSuffix(head.PublishedVersion, ".0") {
			return next, "customized", nil
		}
	}
	active, err := q.RuntimeActiveReferences(ctx, dbgen.RuntimeActiveReferencesParams{TenantID: tenant, PluginID: r.PluginID, Capabilities: m.capabilityNames(r.PluginID)})
	if err != nil {
		return next, "", err
	}
	if active != 0 {
		return next, "active_references", nil
	}
	rows, err := q.RuntimeInstallations(ctx, tenant)
	if err != nil {
		return next, "", err
	}
	enabled := map[string]string{}
	for _, row := range rows {
		if row.Status == "enabled" {
			enabled[row.PluginID] = row.Version
		}
	}
	for _, dep := range next.Dependencies {
		if enabled[dep] == "" {
			return next, "dependency_unavailable", nil
		}
	}
	for _, dep := range next.DependencyVersions {
		if enabled[dep.ID] != dep.Version {
			return next, "dependency_unavailable", nil
		}
	}
	for _, c := range candidates {
		if enabled[c.PluginID] != c.Version {
			continue
		}
		for _, dep := range c.DependencyVersions {
			if dep.ID == next.PluginID && dep.Version != next.Version {
				return next, "dependency_unavailable", nil
			}
		}
	}
	return next, "", nil
}

func (m *Module) followsDeployment(tenant string, r dbgen.RuntimeInstallationsRow) bool {
	return r.Status != "uninstalled" && !m.isBasePlugin(r.PluginID) && !m.RetiredInstallations[r.PluginID] &&
		r.PluginID != runtimeHost && m.versionPolicy(tenant, r.PluginID, r.VersionPolicy) == policyLatest
}

// A savepoint confines an incompatible package to its own installation. SQL
// and infrastructure errors must still fail reconciliation and API startup.
func (m *Module) followDeployments(ctx context.Context, tx pgx.Tx, p *identity.Principal) ([]contracts.Event, error) {
	q := dbgen.New(tx)
	rows, err := q.RuntimeInstallations(ctx, p.TenantID)
	if err != nil {
		return nil, err
	}
	var events []contracts.Event
	candidates := m.candidates()
	for _, r := range rows {
		if !m.followsDeployment(p.TenantID, r) {
			continue
		}
		next, issue, err := m.followTarget(ctx, q, p.TenantID, dbgen.RuntimeInstallationRow(r), candidates)
		if err != nil {
			return nil, err
		}
		if issue == "" && next.Version == "" {
			continue
		}
		if issue == "" {
			var out contracts.Output
			err = pgx.BeginFunc(ctx, tx, func(savepoint pgx.Tx) error {
				var e error
				out, e = m.applyInstallation(ctx, dbgen.New(savepoint), p, "upgrade", contracts.Input{
					"pluginId": r.PluginID, "revision": r.Revision, "version": next.Version,
				})
				return e
			})
			if err == nil {
				events = append(events, out.Events...)
				continue
			}
			switch contracts.Code(err) {
			case "conflict", "invalid", "forbidden", "not_found", "schema_version_unsupported":
				issue = "incompatible"
				m.incompatible[installationRevision{p.TenantID, r.PluginID, r.Revision}] = true
			default:
				return nil, err
			}
		}
		slog.WarnContext(ctx, "runtime automatic upgrade blocked", "tenant", p.TenantID, "plugin", r.PluginID, "version", next.Version, "reason", issue)
	}
	return events, nil
}
