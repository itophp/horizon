package mcp

import (
	"testing"

	gen "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

func TestInvocationHistoryRequiresRemoteCredential(t *testing.T) {
	service := New(nil, nil)
	entries := service.invocationEntries()
	catalog := registry.New(entries)
	if err := catalog.Err(); err != nil {
		t.Fatal(err)
	}
	g := gateway.New(gateway.Options{Registry: catalog})
	p, err := identity.NewPrincipal(&gen.AccountRecord{ID: 7}, "tenant-a", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := identity.WithPrincipal(t.Context(), p)
	if defs, err := g.Definitions(ctx); err != nil || len(defs) != 0 {
		t.Fatalf("browser discovered history tools: %d, %v", len(defs), err)
	}
	if defs, err := g.AgentDefinitions(ctx); err != nil || len(defs) != 0 {
		t.Fatalf("Agent discovered history tools: %d, %v", len(defs), err)
	}
	remote := gateway.WithRemoteMCP(ctx)
	if defs, err := g.AgentDefinitions(remote); err != nil || len(defs) != 2 {
		t.Fatalf("remote discovery returned %d tools: %v", len(defs), err)
	}
	for _, entry := range entries {
		d := entry.Definition
		if defs, err := g.AgentDefinitionsFor(ctx, []string{d.Key()}); err != nil || len(defs) != 0 {
			t.Fatalf("pinned Agent reference exposed %s: %v", d.Key(), err)
		}
		input := contracts.Input{}
		if d.Name == "mcp.invocation.get" {
			input["invocationId"] = "test-id"
		}
		if err := d.Input.Validate(input); err != nil {
			t.Fatal(err)
		}
		if _, err := g.Invoke(ctx, gateway.Request{Name: d.Name, Version: d.Version, Origin: contracts.OriginAgent, Input: input}); contracts.Code(err) != "forbidden" {
			t.Fatalf("direct Agent call to %s: %v", d.Key(), err)
		}
		if _, err := entry.Handler.Execute(remote, input); contracts.Code(err) != "forbidden" {
			t.Fatalf("discovery flag alone allowed %s: %v", d.Key(), err)
		}
		if err := d.Input.Validate(contracts.Input{"tokenId": 7}); err == nil {
			t.Fatalf("%s accepted an untrusted credential selector", d.Key())
		}
	}
}

func TestInvocationHistoryReceiptProjection(t *testing.T) {
	defs := New(nil, nil).invocationEntries()
	row := dbgen.MCPInvocationsRow{
		InvocationID: "test-id", Capability: "test.action", CapabilityVersion: "1.0.0",
		Status: "awaiting_approval", TraceID: "trace", ApprovalID: 9,
	}
	receipt := invocationReceipt(row)
	if err := defs[0].Definition.Output.ValidateValue(receipt); err != nil {
		t.Fatal(err)
	}
	if err := defs[1].Definition.Output.ValidateValue(map[string]any{"items": []any{receipt}}); err != nil {
		t.Fatal(err)
	}
	if receipt["approvalId"] != row.ApprovalID || receipt["status"] != row.Status || receipt["invocationId"] != row.InvocationID {
		t.Fatalf("receipt lost the original operation: %+v", receipt)
	}
	receipt["data"] = "original payload"
	if err := defs[0].Definition.Output.ValidateValue(receipt); err == nil {
		t.Fatal("history must not expose stored business results")
	}
}
