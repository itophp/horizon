// Package navigation provides menu management: menu items always come from
// the application catalog at runtime, and only ordering persists. The module
// contributes two capabilities — one read projection for the management page
// and one atomic ordering write — both invoked through the Gateway.
package navigation

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
)

// Module owns the tenant menu ordering. The composition dependency is attached
// after Gateway construction; without it the read projection reports
// unavailable instead of silently reading the catalog itself.
type Module struct {
	Pool   *pgxpool.Pool
	invoke func(context.Context, string, string, contracts.Input) (*contracts.Result, error)
}

func New(pool *pgxpool.Pool) *Module { return &Module{Pool: pool} }

// AttachGateway connects the ordered-catalog composition to the application
// Gateway. The inner call keeps the caller's principal; the Gateway forces the
// capability origin and depth.
func (m *Module) AttachGateway(gw *gateway.Gateway) {
	if gw == nil {
		return
	}
	m.invoke = func(ctx context.Context, name, version string, in contracts.Input) (*contracts.Result, error) {
		return gw.Invoke(ctx, gateway.Request{Name: name, Version: version, Input: in, Origin: contracts.OriginCapability})
	}
}

func (m *Module) Entries() []registry.Entry {
	return []registry.Entry{
		{Definition: menuReadDefinition(), Handler: contracts.Handler{Execute: m.readMenus}},
		{Definition: menuOrderDefinition(), Handler: contracts.Handler{ExecuteTx: m.orderMenus}},
	}
}
