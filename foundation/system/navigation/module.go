// Package navigation projects authorized menus, tenant placement and personal shortcuts.
package navigation

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

// Module owns tenant menu ordering and the console navigation read.
type Module struct {
	Pool              *pgxpool.Pool
	invoke            func(context.Context, string, string, contracts.Input) (*contracts.Result, error)
	positions         map[string]MenuPosition
	widgets           map[string]registeredWidget
	homeSources       homeSources
	GenerateProposal  func(context.Context, string, string) (string, error)
	AdditionalMenus   []PlatformMenu
	runtimeNavigation func(context.Context, *identity.Principal, dbgen.DBTX) (Bootstrap, error)
}

func New(pool *pgxpool.Pool) *Module { return &Module{Pool: pool, positions: platformPositions()} }

func (m *Module) AttachRuntimeNavigation(read func(context.Context, *identity.Principal, dbgen.DBTX) (Bootstrap, error)) {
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
		{Definition: homeReadDefinition(), Handler: contracts.Handler{Execute: m.readHome}},
		{Definition: homeSaveDefinition(), Handler: contracts.Handler{ExecuteTx: m.saveHome}},
		{Definition: homeWidgetDefinition(), Handler: contracts.Handler{Execute: m.readWidget}},
		{Definition: homeProposalDefinition(), Handler: contracts.Handler{Execute: m.proposeHome}},
		{Definition: menuReadDefinition(), Handler: contracts.Handler{Execute: m.readMenus}},
		{Definition: bootstrapDefinition(), Handler: contracts.Handler{Execute: m.readBootstrap}},
		{Definition: directoryDefinition(), Handler: contracts.Handler{Execute: m.readDirectory}},
		{Definition: menuVisitDefinition(), Handler: contracts.Handler{ExecuteTx: m.visitMenu}},
		{Definition: menuPlacementDefinition(), Handler: contracts.Handler{ExecuteTx: m.placeMenus}},
		{Definition: menuOrderDefinition(), Handler: contracts.Handler{ExecuteTx: m.orderMenus}},
	}
}
