// Package applicationruntime projects immutable definitions for the trusted principal.
package applicationruntime

import (
	"context"
	"encoding/json"

	"github.com/cloudwego/eino/components/tool"
	"github.com/jackc/pgx/v5/pgxpool"
	"horizon/foundation/ai/attachment"
	"horizon/foundation/ai/configuration"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

// NativeTableProvider describes the authenticated list used by a plugin-rendered
// table outside the Runtime data resolver. Only the owning plugin selects the capability.
type NativeTableProvider interface {
	NativeTableProvider(appID, pageID, componentID string, input map[string]any) (ar.Provider, bool)
}

type Module struct {
	// DevelopmentTenant is the interactive tenant of the local development API.
	DevelopmentTenant    string
	development          map[string]developmentDefinition
	incompatible         map[installationRevision]bool
	RetiredInstallations map[string]bool
	NativeTables         map[string]NativeTableProvider
	Entities             []contracts.Entity
	Applications         []ar.ApplicationV2
	Versions             []ar.ApplicationV2
	BasePlugins          map[string]bool
	Pool                 *pgxpool.Pool
	Invoke               func(context.Context, string, string, contracts.Input, string) (*contracts.Result, error)
	Definitions          map[string]contracts.Definition
	AgentTools           func(context.Context, []string) ([]contracts.Definition, error)
	ResolveAgent         func(context.Context, string, string) (configuration.Agent, bool, error)
	GenerateAgent        func(context.Context, configuration.Agent, string, string, *attachment.Image, []tool.BaseTool) (string, error)
}

// isBasePlugin reports a platform-managed application package. The set comes
// from deployment composition, never from tenant input.
func (m *Module) isBasePlugin(pluginID string) bool {
	return m.BasePlugins[pluginID]
}

func (m *Module) Entries() []registry.Entry {
	entries := []registry.Entry{}
	entities := []string{}
	seen := map[string]bool{}
	for _, application := range m.Applications {
		for _, page := range application.Pages {
			if !seen[page.EntityRef] {
				entities = append(entities, page.EntityRef)
				seen[page.EntityRef] = true
			}
		}
	}
	primary := ""
	if len(entities) > 0 {
		primary = entities[0]
	}

	for _, name := range []string{"application.runtime.resolve", "application.runtime.page.resolve", "application.runtime.list"} {
		props := map[string]*contracts.Schema{}
		required := []string{}
		if name != "application.runtime.list" {
			props["applicationId"] = contracts.Str(1, 80)
			required = append(required, "applicationId")
		}
		if name == "application.runtime.page.resolve" {
			props["pageId"] = contracts.Str(1, 100)
			required = append(required, "pageId")
		}
		d := contracts.Definition{Name: name, Version: "1.0.0", Title: name, Description: "Authorized runtime definition projection; contains no business records.", Domain: "runtime", Entity: primary, Entities: entities, Layer: contracts.LayerAtomic, Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto, ReadOnly: true, TransientResult: true, Executor: "go:" + name, Input: contracts.Object(props, required...), Output: ar.Schema(ar.ApplicationV2{})}
		d.Authorization = contracts.AuthorizationAuthenticated
		d.Tags = append(d.Tags, contracts.OrganizationScopedTag)
		if name == "application.runtime.page.resolve" {
			d.Output = ar.Schema(ar.PageV3{})
		}
		if name == "application.runtime.list" {
			d.Output = contracts.Object(map[string]*contracts.Schema{"items": {Type: "array", Items: ar.Schema(ar.ApplicationV2{})}}, "items")
		}
		entries = append(entries, registry.Entry{Definition: d, Handler: contracts.Handler{Execute: func(ctx context.Context, in contracts.Input) (contracts.Output, error) {
			p, err := identity.Current(ctx)
			if err != nil {
				return contracts.Output{}, err
			}
			apps := []ar.ApplicationV2{}
			sources, err := m.publishedCatalog(ctx)
			if err != nil {
				return contracts.Output{}, err
			}
			for _, source := range sources {
				if name != "application.runtime.list" && source.ID != in["applicationId"] {
					continue
				}
				if !canOpenRuntime(p, source.Permission) {
					continue
				}
				if m.Pool != nil {
					row, e := dbgen.New(m.Pool).RuntimeInstallation(ctx, dbgen.RuntimeInstallationParams{TenantID: p.TenantID, PluginID: source.Source})
					state, se := dbgen.New(m.Pool).RuntimeApplication(ctx, dbgen.RuntimeApplicationParams{TenantID: p.TenantID, ApplicationID: source.ID})
					if e != nil || se != nil || row.Status != "enabled" || row.Version != source.PluginVersion || !state.Enabled {
						continue
					}
				}
				app := ar.Canonical(source)
				if m.Pool != nil {
					r, e := dbgen.New(m.Pool).RuntimeInstallation(ctx, dbgen.RuntimeInstallationParams{TenantID: p.TenantID, PluginID: source.Source})
					if e != nil {
						return contracts.Output{}, e
					}
					app.InstallationRevision = r.Revision
					state, e := dbgen.New(m.Pool).RuntimeApplication(ctx, dbgen.RuntimeApplicationParams{TenantID: p.TenantID, ApplicationID: source.ID})
					if e != nil {
						return contracts.Output{}, e
					}
					app.ApplicationRevision = state.Revision
				}
				if app.Protocol == nil {
					continue
				}
				app.Protocol = m.projectProtocol(*app.Protocol, p)
				if p.ActingOrganization.OrganizationID != 0 && len(app.Protocol.Pages) == 0 {
					continue
				}
				app.Navigation = app.Protocol.Navigation
				app.Pages = []ar.PageV2{}
				app.Providers = []ar.Provider{}
				app.Extensions = []ar.ExtensionV2{}
				app = ar.Canonical(ar.WithPageGrid(app))
				if name == "application.runtime.list" {
					apps = append(apps, app)
					continue
				}
				var value any = app
				if name == "application.runtime.page.resolve" {
					found := false
					for _, page := range app.Protocol.Pages {
						if page.ID == in["pageId"] {
							value = page
							found = true
						}
					}
					if !found {
						return contracts.Output{}, contracts.Problem("not_found")
					}
				}
				return projection(value)
			}
			if name == "application.runtime.list" {
				return projection(map[string]any{"items": apps})
			}
			return contracts.Output{}, contracts.Problem("not_found")
		}}})
	}
	entries = append(entries, m.tableColumnEntries()...)
	entries = append(entries, m.aiObservationEntries()...)
	return append(append(append(append(entries, m.lifecycleEntries()...), m.dataEntries()...), m.reconcileEntry()), append(m.definitionEntries(), m.createDefinitionEntry())...)
}
func projection(value any) (contracts.Output, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return contracts.Output{}, err
	}
	var data map[string]any
	if err = json.Unmarshal(raw, &data); err != nil {
		return contracts.Output{}, err
	}
	return contracts.Output{Data: data}, nil
}

func (m *Module) contributions() []ar.ApplicationV2 {
	if len(m.Versions) > 0 {
		return m.Versions
	}
	return m.Applications
}
