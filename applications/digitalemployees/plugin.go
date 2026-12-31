package digitalemployees

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"slices"

	"github.com/jackc/pgx/v5"

	"horizon/foundation/ai/harness"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/plugin"
	"horizon/foundation/runtime/app"
	"horizon/foundation/system/navigation"
)

//go:embed plugin.yaml
var manifestYAML []byte

//go:embed migrations/*.sql
var migrations embed.FS

type Plugin struct{ Module *Module }

func (p Plugin) AttachGateway(gw *gateway.Gateway) { p.Module.gw.Store(gw) }

func (Plugin) Manifest() plugin.Manifest {
	manifest, err := plugin.ParseManifest(manifestYAML)
	if err != nil {
		panic(err)
	}
	return manifest
}

func (p Plugin) Register(_ context.Context, r *plugin.Registrar) error {
	registerWorkspace()
	entries := p.Module.Entries()
	r.Capabilities(entries)
	r.Entities(Entities())
	// 1.1 and 1.2 share the same four pages. Keep the installed 1.1
	// protocol available for upgrades, without restoring the trial app.
	previous := RuntimeApplication()
	previous.PluginVersion, previous.Version, previous.Protocol.Version = "1.1.0", "1.1.0", "1.1.0"
	r.Applications(previous, RuntimeApplication())
	var events []string
	for _, entry := range entries {
		events = append(events, entry.Definition.SuccessEvents...)
	}
	slices.Sort(events)
	r.Events(slices.Compact(events)...)
	return nil
}

func (Plugin) SchemaSource() fs.FS {
	source, err := fs.Sub(migrations, "migrations")
	if err != nil {
		panic(err)
	}
	return source
}

func (p Plugin) Start(ctx context.Context) error {
	source := p.SchemaSource()
	return pgx.BeginFunc(ctx, p.Module.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('horizon:digitalemployees:' || current_schema(), 0))"); err != nil {
			return err
		}
		// Keep foreign keys and indexes local even with a shared search path.
		if _, err := tx.Exec(ctx, "SELECT set_config('search_path', quote_ident(current_schema()) || ', pg_temp', true)"); err != nil {
			return err
		}
		for _, name := range []string{"00001_digital_employees.sql", "00002_trial_handling.sql", "00003_agent_work.sql", "00004_live_sources.sql"} {
			raw, err := fs.ReadFile(source, name)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, string(raw)); err != nil {
				return fmt.Errorf("initialize digital employees %s: %w", name, err)
			}
		}
		return nil
	})
}

func (p Plugin) Workers() []app.Worker {
	return []app.Worker{func(ctx context.Context, gw *gateway.Gateway, ai *harness.Service) {
		p.Module.ai.Store(ai)
		p.AttachGateway(gw)
		p.Module.runPosts(ctx, gw)
	}}
}

func (Plugin) MenuPositions() map[string]navigation.MenuPosition {
	domain := navigation.Domain{ID: "collaboration", ZhCN: "办公协同", En: "Collaboration", Icon: "boxes", Workspace: "applications", Order: 10}
	return map[string]navigation.MenuPosition{
		"digitalemployees/post.list": domain.Group("digitalemployees", "数字员工", "Digital employees", 30, true),
		"digitalemployees/run.list":  domain.Group("digitalemployees", "数字员工", "Digital employees", 30, false),
	}
}

func (Plugin) Stop(context.Context) error { return nil }
