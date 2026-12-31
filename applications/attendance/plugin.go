// Package attendance owns punch evidence, separate day/hour determinations
// and versioned settlement. HR is authoritative for the effective pay type.
package attendance

import (
	"context"
	"embed"
	"io/fs"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"horizon/applications/attendance/port"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/plugin"
	"horizon/foundation/system/governance"
)

//go:embed plugin.yaml
var manifest []byte

//go:embed migrations/*.sql
var migrations embed.FS

func SchemaFiles() fs.FS {
	f, err := fs.Sub(migrations, "migrations")
	if err != nil {
		panic(err)
	}
	return f
}

type services struct{ gateway *gateway.Gateway }

func (Plugin) SchemaSource() fs.FS { return SchemaFiles() }

type Plugin struct {
	Core     *governance.Core
	People   port.People
	Checkins port.Checkins
	*services
}

func New(core *governance.Core, people port.People, checkins port.Checkins) Plugin {
	return Plugin{Core: core, People: people, Checkins: checkins, services: &services{}}
}

func (p Plugin) AttachGateway(g *gateway.Gateway) { p.gateway = g }

func (Plugin) Manifest() plugin.Manifest {
	m, err := plugin.ParseManifest(manifest)
	if err != nil {
		panic(err)
	}
	return m
}

func (p Plugin) Register(_ context.Context, r *plugin.Registrar) error {
	registerRuleUI()
	entries := p.Entries()
	r.Capabilities(entries)
	r.Entities(entities())
	// The manager resolves manifest IDs, while the runtime catalog resolves
	// installation IDs against the exact version contributed by each app.
	for _, app := range []ar.ApplicationV2{LegacyRuntimeApplication(), RuntimeApplication(), splitRuleRuntimeApplication(), RuleRuntimeApplication()} {
		app.PluginVersion = app.Version
		for _, dep := range p.Manifest().Dependencies {
			// Preserve the published dependency of the two pre-rule releases.
			if dep.ID == "com.horizon.hr" && (app.Version == "1.0.0" || app.Version == "1.1.0") {
				dep.Version = "1.6.0"
			}
			app.PluginDependencies = append(app.PluginDependencies, ar.PluginDependency{
				ID: "builtin:" + strings.TrimPrefix(dep.ID, "com.horizon."), Version: dep.Version,
			})
		}
		r.Applications(app)
	}
	var events []string
	for _, e := range entries {
		events = append(events, e.Definition.SuccessEvents...)
	}
	slices.Sort(events)
	r.Events(slices.Compact(events)...)
	return nil
}

func (p Plugin) Start(ctx context.Context) error {
	schema := SchemaFiles()
	names, err := fs.Glob(schema, "*.sql")
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, p.Core.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('horizon:attendance:'||current_schema(),0))`); err != nil {
			return err
		}
		for _, name := range names {
			b, err := fs.ReadFile(schema, name)
			if err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, string(b)); err != nil {
				return err
			}
		}
		return nil
	})
}
func (Plugin) Stop(context.Context) error { return nil }
