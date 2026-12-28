package navigation

import (
	"fmt"
	"testing"

	"horizon/foundation/kernel/capability/contracts"
)

func TestMenuPlacementProjection(t *testing.T) {
	cfg := placementConfig{Orders: map[string]placedMenu{}, Domains: map[string]domainEdit{}, Groups: map[string]map[string]groupEdit{}}
	source := SystemDomain().Group("original", "原始", "Original", 4, true)
	items := []MenuItem{{Key: "test/list", Position: &source}, {Key: "test/other", Position: &source}}
	const domain = "custom-00000000-0000-0000-0000-000000000001"
	const group = "custom-00000000-0000-0000-0000-000000000002"
	in := contracts.Input{
		"revision": "0",
		"orders":   []any{map[string]any{"key": "test/list", "domain": domain, "group": group, "sort": 10}},
		"domains":  []any{map[string]any{"id": domain, "order": 2, "icon": "mail", "en": "Office", "zhCN": "办公"}},
		"groups":   []any{map[string]any{"domain": domain, "id": group, "order": 5, "en": "Mail", "zhCN": "邮件"}},
	}
	if err := menuPlacementDefinition().Input.Validate(in); err != nil {
		t.Fatal(err)
	}
	var patch placementPatch
	if err := contracts.Bind(in, &patch); err != nil {
		t.Fatal(err)
	}
	if err := cfg.edit(items, patch); err != nil {
		t.Fatal(err)
	}
	cfg.project(items)
	moved := items[0].Position
	if moved.DomainLabel.En != "Office" || moved.DomainLabel.ZhCN != "办公" || moved.GroupLabel.En != "Mail" || moved.DomainIcon != "mail" ||
		moved.DomainOrder != 2 || moved.GroupOrder != 5 || moved.Workspace != "system" || !moved.Recommended || *items[1].Position != source {
		t.Fatalf("unexpected placement: %+v / %+v", moved, items[1])
	}
	// Updates must never create a route or overwrite a hidden group by ID.
	other := items[1:]
	patch.Orders[0].Key = "test/other"
	if err := cfg.edit(other, patch); err == nil {
		t.Fatal("edited an inaccessible domain")
	}
	patch.Domains, patch.Groups = nil, nil
	if err := cfg.edit(other, patch); err == nil {
		t.Fatal("moved into a hidden group")
	}
	patch.Orders[0].Group, patch.Orders[0].Domain = "original", "system"
	patch.Orders = append(patch.Orders, patch.Orders[0])
	if err := cfg.edit(other, patch); err == nil {
		t.Fatal("accepted a duplicate menu key")
	}
}

func TestMenuPlacementIsNotLimitedByLegacyReplaceAllBatch(t *testing.T) {
	rows := make([]any, 0, 250)
	for i := range 250 {
		rows = append(rows, map[string]any{"key": fmt.Sprintf("app-%d/list", i), "domain": "system", "group": "visible", "sort": i + 1})
	}
	if err := menuPlacementDefinition().Input.Validate(contracts.Input{"revision": "0", "orders": rows, "groups": []any{}, "domains": []any{}}); err != nil {
		t.Fatal(err)
	}
}
