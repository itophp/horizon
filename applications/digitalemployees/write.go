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

func trialPrincipal(ctx context.Context, name string) (*identity.Principal, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return nil, contracts.Problem("unauthenticated")
	}
	meta, ok := gateway.CurrentInvocation(ctx)
	if !ok || meta.Capability != name || meta.ModelContext {
		return nil, contracts.Problem("forbidden")
	}
	if name == advance {
		if p.Account.ID != 0 || meta.Origin != contracts.OriginEvent {
			return nil, contracts.Problem("forbidden")
		}
	} else if meta.Origin != contracts.OriginHumanUI || p.Account.ID == 0 || p.MachineCredentialID() != "" || !p.Can(name) {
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
