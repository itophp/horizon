package wecom

import (
	"context"

	"github.com/jackc/pgx/v5"
	"horizon/applications/wecom/channel"
	"horizon/internal/repository/dbgen"
)

// Login uses the same published application as the directory reader. A changed
// enterprise or agent invalidates an outstanding flow, unlike a secret rotation.
type Login struct{ Plugin }

func (p Login) connection(ctx context.Context, db dbgen.DBTX, tenant string) (*channel.Connection, error) {
	if err := directoryEnabled(ctx, db, tenant); err != nil {
		return nil, err
	}
	cfg, err := p.Store.Resolve(ctx, db, tenant)
	if err != nil {
		return nil, err
	}
	return cfg.Directory(), nil
}
func (p Login) Start(ctx context.Context, tenant, state string) (string, string, error) {
	conn, err := p.connection(ctx, p.Store.Core.Pool, tenant)
	if err != nil {
		return "", "", err
	}
	redirect, err := conn.AuthorizationURL(p.Store.Core.Options.PublicURL, state)
	return conn.Key(), redirect, err
}
func (p Login) Exchange(ctx context.Context, tenant, issuer, code string) (string, error) {
	conn, err := p.connection(ctx, p.Store.Core.Pool, tenant)
	if err != nil {
		return "", err
	}
	if issuer != conn.Key() {
		return "", channel.ErrConnection
	}
	return conn.LoginSubject(ctx, code)
}
func (p Login) Account(ctx context.Context, tx pgx.Tx, tenant, issuer, subject string) (int64, error) {
	conn, err := p.connection(ctx, tx, tenant)
	if err != nil {
		return 0, err
	}
	if conn.Key() != issuer {
		return 0, channel.ErrConnection
	}
	var id int64
	err = tx.QueryRow(ctx, `SELECT account_id FROM identity_wecom_accounts WHERE tenant_id=$1 AND corp_key=$2 AND lower(wecom_userid)=$3 FOR SHARE`, tenant, conn.CorpKey(), subject).Scan(&id)
	return id, err
}
