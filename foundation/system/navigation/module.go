// Package navigation provides menu management: menu items always come from
// the application catalog at runtime, and only ordering persists. The module
// contributes reads for management and console navigation, plus the atomic
// ordering write. Each entry is invoked through the Gateway.
package navigation

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/identity"
)

// Module owns tenant menu ordering and the console navigation read.
type Module struct {
	Pool              *pgxpool.Pool
	invoke            func(context.Context, string, string, contracts.Input) (*contracts.Result, error)
	runtimeNavigation func(context.Context, *identity.Principal) (Bootstrap, error)
}

func New(pool *pgxpool.Pool) *Module { return &Module{Pool: pool} }

func (m *Module) AttachRuntimeNavigation(read func(context.Context, *identity.Principal) (Bootstrap, error)) {
	m.runtimeNavigation = read
}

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
		{Definition: bootstrapDefinition(), Handler: contracts.Handler{Execute: m.readBootstrap}},
		{Definition: menuOrderDefinition(), Handler: contracts.Handler{ExecuteTx: m.orderMenus}},
	}
}
