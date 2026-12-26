// Package sample is an isolated, owner-only acceptance fixture. Never installed
// by deployment.BuiltinPlugins.
package sample

import (
	"context"
	"embed"
	"io/fs"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/plugin"
)

//go:embed plugin.yaml migrations/001_records.sql
var files embed.FS

type Plugin struct{ Pool *pgxpool.Pool }

func (Plugin) Manifest() plugin.Manifest {
	raw, err := files.ReadFile("plugin.yaml")
	if err != nil {
		panic(err)
	}
	m, err := plugin.ParseManifest(raw)
	if err != nil {
		panic(err)
	}
	return m
}
func (p Plugin) Register(_ context.Context, r *plugin.Registrar) error {
	r.Capabilities(p.Entries())
	r.Entities([]contracts.Entity{{Name: "scaffold_record", Table: "scaffold_records", Key: "id", Domain: "scaffoldsample", Attributes: []contracts.Attribute{
		{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
		{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
		{Name: "ownerId", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
		{Name: "title", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
	}}})
	r.Events("scaffoldsample.record.created")
	r.Applications(RuntimeApplication())
	return nil
}
func (Plugin) SchemaSource() fs.FS {
	source, err := fs.Sub(files, "migrations")
	if err != nil {
		panic(err)
	}
	return source
}
func (p Plugin) Start(ctx context.Context) error {
	raw, err := fs.ReadFile(p.SchemaSource(), "001_records.sql")
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, p.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('scaffoldsample:' || current_schema(),0))`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SELECT set_config('search_path', quote_ident(current_schema()) || ', pg_temp', true)"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, string(raw))
		return err
	})
}
func (Plugin) Stop(context.Context) error { return nil }
