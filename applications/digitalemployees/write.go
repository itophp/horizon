package digitalemployees

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

func postPrincipal(ctx context.Context, name string) (*identity.Principal, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return nil, contracts.Problem("unauthenticated")
	}
	meta, ok := gateway.CurrentInvocation(ctx)
	if !ok || meta.Capability != name {
		return nil, contracts.Problem("forbidden")
	}
	if name == advance {
		if p.Account.ID != 0 || meta.Origin != contracts.OriginEvent || meta.ModelContext {
			return nil, contracts.Problem("forbidden")
		}
		return p, nil
	}
	if p.Account.ID == 0 || !p.Can(name) {
		return nil, contracts.Problem("forbidden")
	}
	if name == prefix+"task.complete" && (meta.Origin != contracts.OriginCapability || meta.ParentCapability != prefix+"draft.review@"+version || !p.Can(prefix+"draft.review")) {
		return nil, contracts.Problem("forbidden")
	}
	if name == prefix+"post.create" && !p.Can(prefix+"post.save") {
		return nil, contracts.Problem("forbidden")
	}
	return p, nil
}

func publicError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return contracts.Problem("not_found")
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return contracts.Problem("conflict")
	}
	return governance.PublicError(err)
}

func timestamp(v pgtype.Timestamptz) string { return v.Time.UTC().Format(time.RFC3339Nano) }
