package sample

import (
	"context"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen/sampledb"
)

func (p Plugin) Entries() []registry.Entry {
	id := contracts.Int(1, 9007199254740991)
	title := contracts.Str(1, 120)
	item := contracts.Object(map[string]*contracts.Schema{"id": id, "title": title}, "id", "title")
	action := func(verb string, in, out *contracts.Schema) contracts.Definition {
		name := "scaffoldsample.record." + verb
		return contracts.Definition{Layer: contracts.LayerAtomic, Domain: "scaffoldsample", Entity: "scaffold_record", Name: name, Version: "1.0.0", Title: verb + " synthetic record", Description: "Owner-only synthetic fixture.", Permission: "scaffoldsample:read", ReadOnly: true, Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto, Input: in, Output: out, Executor: "go:" + name}
	}
	list := action("list", contracts.Object(map[string]*contracts.Schema{"limit": contracts.Int(1, 100)}, "limit"), contracts.Object(map[string]*contracts.Schema{"items": {Type: "array", Items: item}}, "items"))
	get := action("get", contracts.Object(map[string]*contracts.Schema{"id": id}, "id"), item)
	create := action("create", contracts.Object(map[string]*contracts.Schema{"title": title}, "title"), contracts.Object(map[string]*contracts.Schema{"id": id}, "id"))
	create.ReadOnly = false
	create.Risk = contracts.RiskMedium
	create.Permission = "scaffoldsample:create"
	create.SuccessEvents = []string{"scaffoldsample.record.created"}
	create.Idempotency = contracts.Idempotency{Required: true, Scope: "tenant+operation+key"}
	return []registry.Entry{{Definition: list, Handler: contracts.Handler{Execute: p.list}}, {Definition: get, Handler: contracts.Handler{Execute: p.get}}, {Definition: create, Handler: contracts.Handler{ExecuteTx: p.create}}}
}
func (p Plugin) list(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	actor, err := identity.Current(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	var input struct{ Limit int32 }
	if err = contracts.Bind(in, &input); err != nil {
		return contracts.Output{}, err
	}
	rows, err := sampledb.New(p.Pool).ListRecords(ctx, sampledb.ListRecordsParams{TenantID: actor.TenantID, OwnerID: actor.Account.ID, MaxRows: input.Limit})
	if err != nil {
		return contracts.Output{}, err
	}
	return contracts.Output{Data: map[string]any{"items": rows}}, nil
}
func (p Plugin) get(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	actor, err := identity.Current(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	var input struct{ ID int64 }
	if err = contracts.Bind(in, &input); err != nil {
		return contracts.Output{}, err
	}
	row, err := sampledb.New(p.Pool).ReadRecord(ctx, sampledb.ReadRecordParams{TenantID: actor.TenantID, OwnerID: actor.Account.ID, ID: input.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return contracts.Output{}, contracts.Problem("not_found")
	}
	if err != nil {
		return contracts.Output{}, err
	}
	return contracts.Output{Data: row}, nil
}
func (p Plugin) create(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	actor, err := identity.Current(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	id, err := sampledb.New(tx).CreateRecord(ctx, sampledb.CreateRecordParams{TenantID: actor.TenantID, OwnerID: actor.Account.ID, Title: in["title"].(string)})
	if err != nil {
		return contracts.Output{}, err
	}
	data := map[string]any{"id": id}
	return contracts.Output{Data: data, Events: []contracts.Event{{Type: "scaffoldsample.record.created", AggregateType: "scaffold_record", AggregateID: strconv.FormatInt(id, 10), Payload: data}}}, nil
}
