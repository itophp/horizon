package gateway

import (
	"context"
	"slices"
	"testing"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/outbox"
)

func TestSourceEventsRequireAnObjectKey(t *testing.T) {
	const created = "example.record.created"
	write := contracts.Definition{
		Name: "example.record.create", Version: "1.0.0", Domain: "example", Title: "Create",
		Description: "Create record", Entity: "example_record", Application: "example", Installation: "primary",
		Permission: "example:write", Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto,
		Layer: contracts.LayerAtomic, Idempotency: contracts.Idempotency{Required: true, Scope: "tenant"},
		Executor: "go:create", Input: contracts.Object(nil), Output: contracts.Object(nil),
		SuccessEvents: []string{created, "example.template.created", "example.batch.completed"},
		ObjectEvents:  []string{created},
	}
	r := registry.New([]registry.Entry{{Definition: write, Handler: contracts.Handler{
		Execute: func(context.Context, contracts.Input) (contracts.Output, error) {
			t.Fatal("subscription discovery must not execute the producer")
			return contracts.Output{}, nil
		},
	}}})
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	g := &Gateway{registry: r}
	source := contracts.Definition{ReadOnly: true, Entity: write.Entity, Application: write.Application, Installation: write.Installation}
	if got := g.SourceEvents(source); !slices.Equal(got, []string{created}) {
		t.Fatalf("object subscriptions: %v", got)
	}
	for _, change := range []func(*contracts.Definition){
		func(d *contracts.Definition) { d.Installation = "other" },
		func(d *contracts.Definition) { d.Entity = "example_template" },
		func(d *contracts.Definition) { d.Application = "other" },
		func(d *contracts.Definition) { d.ReadOnly = false },
	} {
		other := source
		change(&other)
		if got := g.SourceEvents(other); len(got) != 0 {
			t.Fatalf("unrelated subscription: %v", got)
		}
	}
	events := []contracts.Event{{Type: created, AggregateType: "example_template", AggregateID: "42"}}
	_, err := appendEvents(t.Context(), nil, write, events, "tenant-a", outbox.Meta{})
	if issue := contracts.IssueOf(err); issue == nil || issue.Reason != "eventAggregate" {
		t.Fatalf("producer emitted an incompatible object before outbox append: %v", err)
	}
}
