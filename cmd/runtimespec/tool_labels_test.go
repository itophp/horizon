package main

import (
	"slices"
	"testing"

	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
)

func TestToolLabelsBindOnlyExactDiscoverableReferences(t *testing.T) {
	catalog := labelCatalog{
		"en/entity":    {"demo_task": map[string]any{"label": "Demo task"}},
		"zh-CN/entity": {"demo_task": map[string]any{"label": "示范任务"}},
		"en/demo":      {"title": "Assign owner", "template": "Change {{name}}"},
		"zh-CN/demo":   {"title": "调整负责人", "template": "修改{{name}}"},
		"en/admin":     {"permissions": map[string]any{"modules": map[string]any{"task": "Other platform module"}, "actions": map[string]any{"assign": "Assign"}}},
	}
	d := contracts.Definition{Name: "demo.task.assign", Version: "1.0.0", Entity: "demo_task", Installation: "demo", Domain: "demo"}
	old := d
	old.Version = "0.9.0"
	private := d
	private.Name = "demo.task.internal"
	private.Tags = []string{"system-only"}
	ref := ar.CapabilityRef{Name: d.Name, Version: d.Version}
	page := ar.PageV2{
		Actions: []ar.Action{
			{Capability: ref, LabelKey: "demo:title"},
			{Capability: ref, LabelKey: "demo:template"},
			{Capability: ar.CapabilityRef{Name: private.Name, Version: private.Version}, LabelKey: "demo:title"},
			{Capability: ar.CapabilityRef{Name: "missing", Version: "1.0.0"}, LabelKey: "demo:title"},
		},
		Forms: []ar.FormV2{{Create: ar.Command{Capability: ref}, LabelKey: "demo:title"}},
	}
	got := catalog.toolLabels([]contracts.Definition{old, d, private}, []ar.ApplicationV2{{Pages: []ar.PageV2{page}}})
	want := []string{"Demo task", "示范任务", "Assign", "Assign owner", "调整负责人"}
	slices.Sort(want)
	if len(got) != 2 || !slices.Equal(got[d.Key()], want) || slices.Contains(got[old.Key()], "Assign owner") {
		t.Fatalf("unsafe or misbound labels: %v", got)
	}
}
