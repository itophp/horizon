package attendance

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

type access struct {
	tenant     string
	org, actor int64
}

func (p Plugin) self(ctx context.Context) (access, error) {
	a, err := identity.Current(ctx)
	if err != nil {
		return access{}, err
	}
	if !a.IsAuthenticatedMember() || a.Account == nil || a.Account.ID <= 0 || a.TenantID == "" {
		return access{}, c.Problem("forbidden")
	}
	return p.organization(ctx, access{tenant: a.TenantID, actor: a.Account.ID, org: a.ActingOrganization.OrganizationID})
}
func (p Plugin) organization(ctx context.Context, s access) (access, error) {
	err := p.Core.Pool.QueryRow(ctx, `SELECT id FROM identity_organizations WHERE tenant_id=$1 AND status='active' AND ($2::bigint=0 OR id=$2)`, s.tenant, s.org).Scan(&s.org)
	if errors.Is(err, pgx.ErrNoRows) {
		return access{}, c.Problem("forbidden")
	}
	return s, err
}

// Management capabilities apply to organization-wide reconciliations. Do
// not silently replace a partial data scope with the entire organization.
func (p Plugin) authorize(ctx context.Context, action string) (access, error) {
	a, scope, err := p.Core.Identity.Authorize(ctx, action, true)
	if err != nil {
		return access{}, err
	}
	if a.Account == nil || a.Account.ID <= 0 || a.TenantID == "" {
		return access{}, c.Problem("forbidden")
	}
	full := scope.All
	if scope.ActingOrganizationID != 0 {
		for _, g := range a.PermanentGrants {
			if g.Permission == action && g.Effect == "allow" && g.Scope == "ALL" {
				full = true
			}
		}
	}
	if !full {
		return access{}, c.Problem("forbidden")
	}
	return p.organization(ctx, access{tenant: a.TenantID, actor: a.Account.ID, org: scope.ActingOrganizationID})
}
func (p Plugin) location(ctx context.Context, tenant string) (*time.Location, error) {
	return p.zone(ctx, p.Core.Pool, tenant)
}
func (p Plugin) zone(ctx context.Context, db dbgen.DBTX, tenant string) (*time.Location, error) {
	v, err := p.Core.ValuesWith(ctx, dbgen.New(db), tenant, []string{"workspace:0"})
	if err != nil {
		return nil, err
	}
	name, err := governance.String(v["display.timezone"].Raw)
	if err != nil {
		return nil, err
	}
	return time.LoadLocation(name)
}
func lockOrg(ctx context.Context, tx pgx.Tx, s access) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('attendance:'||$1::text,$2::bigint))`, s.tenant, s.org)
	return err
}
func (p Plugin) invoke(ctx context.Context, name string, input c.Input, key string) (object, error) {
	if p.gateway == nil {
		return nil, c.Problem("unavailable")
	}
	result, err := p.gateway.Invoke(ctx, gateway.Request{Name: name, Version: version, Input: input, IdempotencyKey: key})
	if err != nil {
		return nil, err
	}
	if result.Status != c.StatusSucceeded {
		return nil, result.Problem()
	}
	data, err := json.Marshal(result.Data)
	if err != nil {
		return nil, err
	}
	var out object
	err = json.Unmarshal(data, &out)
	return out, err
}
func (p Plugin) child(ctx context.Context, name string, in object) (object, error) {
	return p.invoke(ctx, name, in, gateway.ChildKey(ctx, name))
}
func str(m object, key string) string { v, _ := m[key].(string); return strings.TrimSpace(v) }
func integer(m object, key string) int64 {
	switch v := m[key].(type) {
	case int64:
		return v
	case int:
		return int64(v)
	case float64:
		return int64(v)
	case json.Number:
		n, _ := v.Int64()
		return n
	}
	return 0
}
