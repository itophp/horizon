package approval

import (
	"context"
	"github.com/jackc/pgx/v5"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

// The user-facing approval actions already pass the approval installation gate
// at the Gateway. Verify the independently managed channel before delivery.
func (p Plugin) channelEnabled(ctx context.Context, q dbgen.DBTX, tenant string) (bool, error) {
	if p.Config == nil {
		return false, nil
	}
	rows, err := dbgen.New(q).RuntimeScopeStamp(ctx, tenant)
	if err != nil {
		return false, err
	}
	for _, r := range rows {
		if r.PluginID == p.Config.Installation() && r.ApplicationID == p.Config.ApplicationID() {
			return r.Status == "enabled" && r.Enabled && r.PublishedVersion != "" && r.DefinitionCompatibility == "compatible", nil
		}
	}
	return false, nil
}

// Disabled applications keep their issued orders. Missing and uninstalled
// packages must not continue to exchange tenant data with the remote service.
func (p Plugin) canSync(ctx context.Context, q dbgen.DBTX, tenant string) (bool, error) {
	if p.Config == nil {
		return false, nil
	}
	rows, err := dbgen.New(q).RuntimeScopeStamp(ctx, tenant)
	if err != nil {
		return false, err
	}
	var owner, channel bool
	for _, r := range rows {
		if r.Status != "enabled" && r.Status != "disabled" {
			continue
		}
		if r.ApplicationID == "approval" && r.PluginID == "builtin:approval" {
			owner = true
		}
		if r.PluginID == p.Config.Installation() && r.ApplicationID == p.Config.ApplicationID() {
			channel = true
		}
	}
	return owner && channel, nil
}

func (p Plugin) backgroundActor(ctx context.Context, tx pgx.Tx, name string) (*identity.Principal, error) {
	actor, err := identity.Current(ctx)
	if err != nil {
		return nil, err
	}
	meta, ok := gateway.CurrentInvocation(ctx)
	if !ok || meta.Origin != contracts.OriginEvent || actor.Account.ID != 0 || !actor.Can("approval."+name) {
		return nil, contracts.Problem("forbidden")
	}
	ok, err = p.canSync(ctx, tx, actor.TenantID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, contracts.Problem("unavailable")
	}
	return actor, nil
}
