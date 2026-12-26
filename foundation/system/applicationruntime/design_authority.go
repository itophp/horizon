package applicationruntime

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	orchestration "horizon/foundation/kernel/workflow"
	"horizon/foundation/kernel/workflow/spec"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

const definitionPrefix = "application.runtime.definition."

func designAction(operation, description string, origin contracts.Origin, in, out *contracts.Schema, execute func(context.Context, contracts.Input) (contracts.Output, error)) registry.Entry {
	name := definitionPrefix + operation
	return registry.Entry{Definition: contracts.Definition{
		Name: name, Version: "1.0.0", Title: "Runtime definition " + operation, Description: description, Domain: "runtime",
		Entity: "runtime_application_head", Entities: []string{"runtime_application_head", "runtime_application_version", "runtime_application_state", "runtime_installation"},
		Layer: contracts.LayerAtomic, Permission: "applications:design", Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto,
		ReadOnly: true, TransientResult: true, AllowedOrigins: []contracts.Origin{origin}, Tags: []string{contracts.ExplicitGrantTag},
		Executor: "go:" + name, Input: in, Output: out,
	}, Handler: contracts.Handler{Execute: execute}}
}

func mayReviewDesign(can func(string) bool) bool {
	return can(definitionPrefix+"receipt") && can(definitionPrefix+"get") && can(definitionPrefix+"list") &&
		can(definitionPrefix+"preview") && can(definitionPrefix+"validate") && (can(proposalAuthority) || can(publishAuthority))
}

// AuthorizeDesign runs before accepting a task, again at compile time and
// inside the existing candidate write transaction. It never executes a tool.
func (m *Module) AuthorizeDesign(ctx context.Context, q *dbgen.Queries, p *identity.Principal, target string, in contracts.Input) error {
	_, err := m.designBase(ctx, q, p, target, in)
	return err
}

func (m *Module) designBase(ctx context.Context, q *dbgen.Queries, p *identity.Principal, target string, in contracts.Input) (ar.ApplicationV2, error) {
	var empty ar.ApplicationV2
	can, err := p.PermanentAccess()
	if err != nil {
		return empty, err
	}
	if !mayReviewDesign(can) || !can("assistant:use") || !can("orchestration.workflow.run") ||
		!can(definitionPrefix+"compile") || !can(definitionPrefix+"contracts") || !can(definitionPrefix+target) {
		return empty, contracts.Problem("forbidden")
	}
	if target == "create" {
		slug, _ := in["slug"].(string)
		if !slugPattern.MatchString(slug) {
			return empty, contracts.Invalid("runtime_slug", "slug", "")
		}
		used, err := q.RuntimeRouteExists(ctx, dbgen.RuntimeRouteExistsParams{TenantID: p.TenantID, RouteRoot: "/apps/" + slug})
		if err != nil {
			return empty, err
		}
		if used {
			return empty, contracts.Problem("conflict")
		}
		return empty, nil
	}
	if target != "propose" || !can(definitionPrefix+"inspect") {
		return empty, contracts.Problem("forbidden")
	}
	id, _ := in["applicationId"].(string)
	head, err := q.RuntimeDefinitionHead(ctx, dbgen.RuntimeDefinitionHeadParams{TenantID: p.TenantID, ApplicationID: id})
	if errors.Is(err, pgx.ErrNoRows) || m.isBasePlugin(head.PluginID) {
		return empty, contracts.Problem("not_found")
	}
	if err != nil {
		return empty, err
	}
	version := head.ProposalVersion
	if version == "" {
		version = head.PublishedVersion
	}
	row, err := q.RuntimeDefinitionGet(ctx, dbgen.RuntimeDefinitionGetParams{TenantID: p.TenantID, ApplicationID: id, Version: version})
	if err != nil {
		return empty, err
	}
	app, err := decodeDefinition(row.Definition)
	if err != nil {
		return empty, err
	}
	if !can(app.Permission) || app.Protocol == nil || !can(app.Protocol.Permission) || head.PublishedVersion != "" && !can(definitionPrefix+"diff") {
		return empty, contracts.Problem("forbidden")
	}
	if head.Revision != inputInt(in["revision"]) || version != in["baseVersion"] || head.Compatibility != "compatible" ||
		app.ID != id || app.Source != head.PluginID || app.ApplicationVersion != version {
		return empty, contracts.Problem("conflict")
	}
	installed, err := q.RuntimeInstallation(ctx, dbgen.RuntimeInstallationParams{TenantID: p.TenantID, PluginID: head.PluginID})
	if err != nil {
		return empty, err
	}
	if installed.Status != "enabled" || installed.Version != app.PluginVersion {
		return empty, contracts.Problem("conflict")
	}
	return app, nil
}

func (m *Module) checkDesignWrite(ctx context.Context, q *dbgen.Queries, p *identity.Principal, op string, in contracts.Input) error {
	if _, active := orchestration.CurrentDesign(ctx); !active {
		return nil
	}
	target, err := orchestration.CheckDesignStep(ctx, q, p, "save")
	if err != nil {
		return err
	}
	if op != target {
		return contracts.Problem("forbidden")
	}
	return m.AuthorizeDesign(ctx, q, p, target, in)
}

// Recheck referenced installations under the same tenant lock as the write.
// The publisher may be a different person. No prompts or checkpoint bodies
// are read, and the publisher does not need the original author's run grant.
func (m *Module) verifyDesignBindings(ctx context.Context, q *dbgen.Queries, p *identity.Principal, app ar.ApplicationV2, stored *dbgen.RuntimeDefinitionGetRow) error {
	if stored == nil {
		if _, active := orchestration.CurrentDesign(ctx); !active {
			return nil
		}
	} else {
		if !stored.AgentRunID.Valid {
			return m.checkExternalBindings(ctx, q, p.TenantID, app)
		}
		run, err := q.AIGetRun(ctx, dbgen.AIGetRunParams{TenantID: p.TenantID, AccountID: stored.CreatedBy, ID: stored.AgentRunID.Int64})
		if err != nil {
			return err
		}
		if run.Agent != "orchestration" || (run.InstructionVersion != spec.ControlledRuntimeDesigner().Hash() && run.InstructionVersion != spec.RuntimeCreator().Hash()) {
			return m.checkExternalBindings(ctx, q, p.TenantID, app)
		}
		installation, err := q.RuntimeInstallation(ctx, dbgen.RuntimeInstallationParams{TenantID: p.TenantID, PluginID: app.Source})
		if err != nil {
			return err
		}
		if installation.Status != "enabled" || installation.Version != app.PluginVersion {
			return contracts.Problem("conflict")
		}
	}
	if app.Protocol == nil {
		return contracts.Problem("schema_version_unsupported")
	}
	available, err := m.designBindings(ctx, q, p)
	if err != nil {
		return err
	}
	return m.checkDesignSlots(app, available)
}

// Existing pins, including older versions, can be retained. A reference to
// another application still needs that installation to be usable at review.
func (m *Module) checkExternalBindings(ctx context.Context, q *dbgen.Queries, tenant string, app ar.ApplicationV2) error {
	if app.Protocol == nil {
		return contracts.Problem("schema_version_unsupported")
	}
	var active map[string]bool
	for _, ref := range ar.ProtocolCapabilityRefs(*app.Protocol) {
		d := m.Definitions[refKey(ref)]
		if d.Installation == "" || d.Application == "" || d.Application == app.ID && d.Installation == app.Source {
			continue
		}
		if active == nil {
			var err error
			active, err = m.activeDesignSources(ctx, q, tenant)
			if err != nil {
				return err
			}
		}
		if !active[d.Installation+"/"+d.Application] {
			return contracts.Problem("conflict")
		}
	}
	return nil
}

// designBindings is the UI binding catalog, independent of model tool search.
// Filter before indexing so a miss and an inaccessible reference look alike.
func (m *Module) designBindings(ctx context.Context, q *dbgen.Queries, p *identity.Principal) (map[string]contracts.Definition, error) {
	can, err := p.PermanentAccess()
	if err != nil {
		return nil, err
	}
	active, err := m.activeDesignSources(ctx, q, p.TenantID)
	if err != nil {
		return nil, err
	}
	disabled, err := q.IAMDisabledResources(ctx, p.TenantID)
	if err != nil {
		return nil, err
	}
	return m.filterDesignBindings(p, can, active, disabled), nil
}

func (m *Module) activeDesignSources(ctx context.Context, q *dbgen.Queries, tenant string) (map[string]bool, error) {
	rows, err := q.RuntimeScopeStamp(ctx, tenant)
	if err != nil {
		return nil, err
	}
	active := map[string]bool{}
	for _, row := range rows {
		if !row.Enabled || row.Status != "enabled" || row.DefinitionCompatibility != "compatible" {
			continue
		}
		for _, app := range m.contributions() {
			if app.Source == row.PluginID && app.ID == row.ApplicationID && app.PluginVersion == row.Version {
				active[row.PluginID+"/"+row.ApplicationID] = true
				break
			}
		}
	}
	return active, nil
}
func (m *Module) filterDesignBindings(p *identity.Principal, can func(string) bool, active map[string]bool, disabled []string) map[string]contracts.Definition {
	// As in Registry.Discover, select by source before applying grants. A
	// denied current action must never make a superseded executor bindable.
	current := map[string]contracts.Definition{}
	for _, d := range m.Definitions {
		if !registry.Discoverable(d, contracts.OriginHumanUI) {
			continue
		}
		if previous, ok := current[d.Name]; !ok || registry.NewerVersion(d.Version, previous.Version) {
			current[d.Name] = d
		}
	}
	allowed := map[string]contracts.Definition{}
	for _, d := range current {
		if !active[d.Installation+"/"+d.Application] || slices.Contains(disabled, d.Entity) ||
			d.Approval == contracts.ApprovalForbidden || slices.Contains(d.Tags, identity.PlatformOperatorTag) ||
			slices.Contains(d.Tags, contracts.TagAssistantRequired) && !can("assistant:use") ||
			d.Authority() == "" || !can(d.Authority()) || d.Input == nil || d.Output == nil ||
			d.Input.HasConfidentialFields() || d.Output.HasConfidentialFields() || len(d.SecureInputFields) > 0 ||
			p.ActingOrganization.OrganizationID != 0 && !slices.Contains(d.Tags, contracts.OrganizationScopedTag) {
			continue
		}
		denied := func(a contracts.FieldAccess) bool { return !can(a.Permission) }
		if slices.ContainsFunc(d.InputAccess, denied) || slices.ContainsFunc(d.OutputAccess, denied) {
			continue
		}
		allowed[d.Key()] = d
	}
	return allowed
}
