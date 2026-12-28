package mail

import (
	"context"
	"embed"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5"
)

//go:embed migrations/00001_imap.sql
var imapMigration string

// New databases already include IMAP. Only the forward changes below are
// additional inputs for the deployment schema checker and sqlc.
//
//go:embed migrations/00002_shared.sql migrations/00003_message_access.sql migrations/00004_application_mailboxes.sql migrations/00005_application_access.sql
var sharedMigrations embed.FS

func (Plugin) SchemaSource() fs.FS {
	source, err := fs.Sub(sharedMigrations, "migrations")
	if err != nil {
		panic(err)
	}
	return source
}

func (p Plugin) Start(ctx context.Context) error {
	return pgx.BeginFunc(ctx, p.Module.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('horizon:mail:imap:' || current_schema(), 0))"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SELECT set_config('search_path', quote_ident(current_schema()) || ', pg_temp', true)"); err != nil {
			return err
		}
		var imap, shared, applications bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (
            SELECT 1 FROM pg_attribute
            WHERE attrelid = 'mail_channels'::regclass AND attname = 'imap_uid_validity' AND NOT attisdropped
        ), to_regclass('mail_message_access') IS NOT NULL, to_regclass('mail_application_bindings') IS NOT NULL`).Scan(&imap, &shared, &applications); err != nil {
			return err
		}
		if !imap {
			if _, err := tx.Exec(ctx, imapMigration); err != nil {
				return fmt.Errorf("upgrade mail receive channels: %w", err)
			}
		}
		var changes []string
		if !shared {
			changes = append(changes, "00002_shared.sql", "00003_message_access.sql")
		}
		if !applications {
			if p.LegacyOwner != nil {
				if _, err := tx.Exec(ctx, "SELECT set_config('horizon.mail_legacy_owner', $1, true),set_config('horizon.mail_legacy_purpose', $2, true)", p.LegacyOwner.Installation, p.LegacyOwner.Purpose); err != nil {
					return err
				}
			}
			changes = append(changes, "00004_application_mailboxes.sql", "00005_application_access.sql")
		}
		for _, name := range changes {
			raw, err := fs.ReadFile(p.SchemaSource(), name)
			if err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, string(raw)); err != nil {
				return fmt.Errorf("apply mail %s: %w", name, err)
			}
		}
		return nil
	})
}
