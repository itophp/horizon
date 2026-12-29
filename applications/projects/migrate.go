package projects

import (
	"context"
	"embed"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5"
)

//go:embed migrations/00001_assignment_revision.sql migrations/00002_requirements.sql migrations/00003_story_library.sql
var migrations embed.FS

func (Plugin) SchemaSource() fs.FS {
	source, err := fs.Sub(migrations, "migrations")
	if err != nil {
		panic(err)
	}
	return source
}

// Start runs the same forward migrations used by sqlc and the entity checker.
// A failed migration rolls back the whole upgrade before accepting traffic.
func (p Plugin) Start(ctx context.Context) error {
	files, err := migrations.ReadDir("migrations")
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, p.Module.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('horizon:projects:assignment:' || current_schema(),0))"); err != nil {
			return err
		}
		// Extension schemas may also contain tables from a different installation.
		// An absent local table must fail the migration, never resolve downstream.
		if _, err := tx.Exec(ctx, "SELECT set_config('search_path', quote_ident(current_schema()) || ', pg_temp', true)"); err != nil {
			return err
		}
		for _, file := range files {
			raw, err := migrations.ReadFile("migrations/" + file.Name())
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, string(raw)); err != nil {
				return fmt.Errorf("upgrade projects (%s): %w", file.Name(), err)
			}
		}
		return nil
	})
}
