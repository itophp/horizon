// Package digitalemployees manages agent-backed posts and their executions.
package digitalemployees

import (
	"context"
	"sync/atomic"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"horizon/foundation/ai/harness"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
)

const (
	version = "1.0.0"
	prefix  = "digitalEmployee."
	manage  = "digitalEmployees:manage"
)

type Module struct {
	Pool *pgxpool.Pool
	gw   atomic.Pointer[gateway.Gateway]
	ai   atomic.Pointer[harness.Service]
}

func New(pool *pgxpool.Pool) *Module { return &Module{Pool: pool} }

func (m *Module) Entries() []registry.Entry {
	var entries []registry.Entry
	for _, d := range postDefinitions() {
		// Removal leaves no live post. Internal progress callbacks can be
		// keyed by either a post or a run and cannot serve as object events.
		switch d.Name {
		case prefix + "post.get", prefix + "post.create", prefix + "post.save", prefix + "post.enable", prefix + "post.pause",
			prefix + "run.get", prefix + "run.start", prefix + "draft.get", prefix + "draft.review", prefix + "task.complete":
			d.ObjectKey = d.Entity
			d.ObjectEvents = d.SuccessEvents
		}
		h := contracts.Handler{}
		if d.Name == prefix+"draft.review" {
			h.Execute = m.review
		} else if d.ReadOnly {
			// Run and draft access rechecks the original source through Gateway
			// as a nested call under the same principal, including post queries.
			d.AllowedOrigins = append(d.AllowedOrigins, contracts.OriginCapability)
			h.Execute = func(ctx context.Context, in contracts.Input) (contracts.Output, error) {
				return m.readPost(ctx, d.Name, in)
			}
		} else {
			h.ExecuteTx = func(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
				return m.writePost(ctx, tx, d, in)
			}
		}
		entries = append(entries, registry.Entry{Definition: d, Handler: h})
	}
	return entries
}

func definition(op, title, entity string, in, out *contracts.Schema) contracts.Definition {
	return contracts.Definition{Name: prefix + op, Version: version, Title: title, Description: title,
		Domain: "digitalEmployees", Layer: contracts.LayerAtomic, Entity: entity,
		AllowedOrigins: []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent}, Permission: manage,
		Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto, ReadOnly: true,
		Tags: []string{"digitalEmployees", "read"}, Executor: "go:" + prefix + op, Input: in, Output: out}
}

func idField() *contracts.Schema { return contracts.Int(1, 1<<53) }
func list(op, title, entity string, row *contracts.Schema, related ...string) contracts.Definition {
	filters := map[string]*contracts.Schema{"page": contracts.Int(1, 1000000), "pageSize": contracts.Int(1, 100)}
	d := definition(op, title, entity, contracts.Object(filters),
		contracts.Object(map[string]*contracts.Schema{"items": contracts.Array(row, 0, 100), "total": contracts.Int(0, 1<<53)}, "items", "total"))
	d.Entities = append([]string{entity}, related...)
	return d
}

func mutation(op, title, entity, event string, in *contracts.Schema, related ...string) contracts.Definition {
	d := definition(op, title, entity, in, contracts.Object(map[string]*contracts.Schema{"id": idField()}, "id"))
	d.ReadOnly = false
	d.Risk = contracts.RiskMedium
	d.Idempotency = contracts.Idempotency{Required: true, Scope: "tenant+operation+key"}
	d.Entities = append([]string{entity}, related...)
	d.SuccessEvents = []string{prefix + event}
	d.Tags = []string{"digitalEmployees", "write"}
	return d
}
