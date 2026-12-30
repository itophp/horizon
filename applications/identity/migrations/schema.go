// Package migrations supplies identity migrations to bootstrap and metadata checks.
package migrations

import (
	"context"
	"embed"
	"fmt"

	"github.com/jackc/pgx/v5"
)

//go:embed *.sql
var Files embed.FS

// Apply runs inside the deployment initialization transaction on new and existing schemas.
func Apply(ctx context.Context, tx pgx.Tx) error {
	for _, name := range []string{"wecom_department.sql", "wecom_directory.sql", "wecom_snapshot.sql", "wecom_import.sql", "wecom_hr.sql"} {
		sql, err := Files.ReadFile(name)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(sql)); err != nil {
			return fmt.Errorf("apply identity migration %s: %w", name, err)
		}
	}
	return nil
}
