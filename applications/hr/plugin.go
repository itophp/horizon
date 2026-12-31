// Package hr owns pre-employment records, verified arrivals and provisioning receipts.
package hr

import (
	"context"
	"embed"
	"io/fs"
	"slices"

	"github.com/jackc/pgx/v5"
	"horizon/applications/approval/port"
	hrport "horizon/applications/hr/port"
	directory "horizon/applications/identity/port"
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

func (Plugin) SchemaSource() fs.FS { return SchemaFiles() }

type Plugin struct {
	Core              *governance.Core
	Approvals         port.Directory
	Directory         directory.MemberWriterSource
	ReminderMessenger hrport.ReminderMessenger
	*services
}

type services struct {
	gateway  *gateway.Gateway
	generate modelGenerator
}

func New(core *governance.Core, approvals port.Directory, contacts directory.MemberWriterSource) Plugin {
	return Plugin{Core: core, Approvals: approvals, Directory: contacts, services: &services{}}
}
func (p Plugin) AttachGateway(g *gateway.Gateway) { p.gateway = g }
func (p Plugin) Manifest() plugin.Manifest {
	m, err := plugin.ParseManifest(manifest)
	if err != nil {
		panic(err)
	}
	return m
}

func (p Plugin) Register(_ context.Context, r *plugin.Registrar) error {
	registerContracts()
	entries := p.Entries()
	r.Capabilities(entries)
	r.Entities(entities())
	previous := runtimeApplicationV140()
	previous.PluginVersion = previous.Version
	menu := personnelMenu("1.4.1")
	menu.PluginVersion = menu.Version
	completion := personnelMenu("1.4.2")
	completion.PluginVersion = completion.Version
	dashboard := personnelMenu("1.4.3")
	dashboard.PluginVersion = dashboard.Version
	departure := personnelWithDeparture("1.5.0")
	departure.PluginVersion = departure.Version
	supplement := personnelWithSupplement("1.6.0")
	supplement.PluginVersion = supplement.Version
	workspace := personnelWithSupplement("1.6.1")
	workspace.PluginVersion = workspace.Version
	r.Applications(previous, menu, completion, dashboard, departure, supplement, workspace, RuntimeApplication())
	var events []string
	for _, e := range entries {
		for _, v := range e.Definition.SuccessEvents {
			if !slices.Contains(events, v) {
				events = append(events, v)
			}
		}
	}
	slices.Sort(events)
	r.Events(events...)
	return nil
}

func (p Plugin) Start(ctx context.Context) error {
	f := SchemaFiles()
	names, err := fs.Glob(f, "*.sql")
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, p.Core.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('horizon:hr:' || current_schema(),0))`); err != nil {
			return err
		}
		for _, name := range names {
			data, err := fs.ReadFile(f, name)
			if err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, string(data)); err != nil {
				return err
			}
		}
		return nil
	})
}
func (Plugin) Stop(context.Context) error { return nil }
