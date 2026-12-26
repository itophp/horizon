package recordview

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"horizon/foundation/kernel/capability/registry"
)

type Module struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *Module { return &Module{pool: pool} }

// Reused queries stay registered by their owning modules.
func (m *Module) Entries() []registry.Entry { return nil }
