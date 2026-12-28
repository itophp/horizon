// Package approval contributes the approval editor and external approval integration.
package approval

import (
	"context"
	"embed"
	"horizon/applications/approval/routing"
	"io/fs"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"

	"horizon/applications/approval/port"
	"horizon/foundation/ai/harness"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/plugin"
	"horizon/foundation/runtime/app"
	"horizon/foundation/system/governance"
)

//go:embed plugin.yaml
var manifestYAML []byte

//go:embed migrations/*.sql
var migrations embed.FS

func SchemaFiles() fs.FS {
	files, err := fs.Sub(migrations, "migrations")
	if err != nil {
		panic(err)
	}
	return files
}

type Plugin struct {
	Core      *governance.Core
	Config    port.Directory
	Directory routing.Directory
	Timezone  *time.Location
	link      *gatewayLink
}

func (Plugin) SchemaSource() fs.FS { return SchemaFiles() }

type gatewayLink struct{ gw *gateway.Gateway }

func NewPlugin(core *governance.Core, cfg port.Directory) Plugin {
	p := Plugin{Core: core, Config: cfg, link: &gatewayLink{}}
	if cfg != nil {
		p.Timezone = cfg.Timezone()
	}
	return p
}
func (p Plugin) AttachGateway(g *gateway.Gateway) { p.link.gw = g }
func (p Plugin) Gateway() *gateway.Gateway {
	if p.link == nil {
		return nil
	}
	return p.link.gw
}
func (p Plugin) Manifest() plugin.Manifest {
	manifest, err := plugin.ParseManifest(manifestYAML)
	if err != nil {
		panic(err)
	}
	return manifest
}

func (p Plugin) Register(_ context.Context, r *plugin.Registrar) error {
	RegisterUIContract()
	entries := p.Entries()
	r.Capabilities(entries)
	r.Entities(Entities())
	r.Applications(RuntimeApplication())
	return registerEvents(r, entries)
}
func registerEvents(r *plugin.Registrar, entries []registry.Entry) error {
	names := map[string]bool{}
	var events []string
	for _, entry := range entries {
		for _, name := range entry.Definition.SuccessEvents {
			if !names[name] {
				events = append(events, name)
				names[name] = true
			}
		}
	}
	sort.Strings(events)
	r.Events(events...)
	return nil
}

func (p Plugin) Start(ctx context.Context) error {
	files, err := fs.Glob(SchemaFiles(), "*.sql")
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, p.Core.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('horizon:approval:' || current_schema(), 0))"); err != nil {
			return err
		}
		for _, name := range files {
			sql, err := fs.ReadFile(SchemaFiles(), name)
			if err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, string(sql)); err != nil {
				return err
			}
		}
		return nil
	})
}

func (p Plugin) Workers() []app.Worker {
	if p.Config == nil {
		return nil
	}
	return []app.Worker{func(ctx context.Context, gw *gateway.Gateway, _ *harness.Service) { p.runApprovalSync(ctx, gw) }}
}
func (p Plugin) Stop(context.Context) error { return nil }

// SyncPlugin has no user application surface. Its three system-only actions
// continue to process issued orders on disable, but never after uninstall.
//
//go:embed sync_plugin.yaml
var syncManifest []byte

type SyncPlugin struct{ Owner Plugin }

func (SyncPlugin) Manifest() plugin.Manifest {
	m, err := plugin.ParseManifest(syncManifest)
	if err != nil {
		panic(err)
	}
	return m
}
func (s SyncPlugin) Register(_ context.Context, r *plugin.Registrar) error {
	entries := s.Entries()
	r.Capabilities(entries)
	return registerEvents(r, entries)
}
func (SyncPlugin) Start(context.Context) error { return nil }
func (SyncPlugin) Stop(context.Context) error  { return nil }
