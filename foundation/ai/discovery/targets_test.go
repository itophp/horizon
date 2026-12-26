package discovery

import (
	"reflect"
	"slices"
	"testing"

	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
)

func TestTargetBudgetAndAmbiguity(t *testing.T) {
	a := capability("task.list", "task", true, "任务列表")
	b := capability("other.list", "task", true, "任务列表")
	b.Application = "another"
	older := a
	older.Version = "0.9.0"
	people := capability("person.list", "person", true, "成员名单")
	index := NewIndex([]contracts.Definition{older, a, b, people})
	groups, order := index.SearchTargets(Query{Text: "任务列表，然后 person.list@1.0.0 以及 person.list@1.0.0；secret.get@1.0.0、task.list@2.0.0", Semantic: &ar.SemanticContext{ApplicationID: "another", AvailableActions: []ar.SemanticAction{{Capability: ar.CapabilityRef{Name: b.Name, Version: b.Version}}}}}, 2)
	if len(groups) != 5 || !slices.Equal(order, []string{b.Key(), people.Key()}) || groups[0].Status != "clarify" || groups[1].Status != "resolved" || !slices.Equal(groups[1].Refs, groups[2].Refs) || groups[3].Status != "unavailable" || groups[4].Status != "unavailable" || len(groups[4].Refs) > 0 {
		t.Fatal(groups, order)
	}
	versions, refs := index.SearchTargets(Query{Text: "task.list AND task.list@1.0.0"}, 3)
	if len(versions) != 2 || versions[0].Status != "clarify" || len(versions[0].Refs) != 2 || len(refs) != 2 || !reflect.DeepEqual(versions[1], TargetMatches{Position: 2, Status: "resolved", Refs: []string{a.Key()}}) {
		t.Fatal(versions, refs)
	}
	missing, found := index.SearchTargets(Query{Text: "task.list@1.0.0，person.list@1.0.0"}, 1)
	if len(found) != 1 || missing[1].Status != "clarify" || len(missing[1].Refs) > 0 {
		t.Fatal(missing, found)
	}
}

func TestDesignSeparatesPlacementFromProvider(t *testing.T) {
	parts := capability("parts.list", "part", true, "配件", "零件", "列表")
	parts.Input = contracts.Object(map[string]*contracts.Schema{"page": contracts.Int(1, 10), "pageSize": contracts.Int(1, 100)})
	parts.Output = contracts.Object(map[string]*contracts.Schema{"items": {Type: "array", Items: contracts.Object(nil)}, "total": contracts.Int(0, 100)})
	export := parts
	export.Name = "parts.export"
	read := capability("equipment.get", "equipment", true, "设备详情", "设备配件", "设备", "查看")
	write := capability("parts.create", "part", false, "新增配件", "组装配件", "新增", "创建")
	i := NewIndex([]contracts.Definition{read, write, export, parts})
	page := &ar.SemanticContext{AvailableActions: []ar.SemanticAction{{Capability: ar.Ref(read.Name)}}}
	for _, tc := range []struct{ question, first string }{
		{"在设备详情页增加配件清单", parts.Key()},
		{"在设备详情页增加手动创建配件表单", write.Key()},
		{"parts.export@1.0.0", export.Key()},
		{"equipment.get@1.0.0", read.Key()},
	} {
		_, refs := i.SearchTargets(Query{Text: tc.question, Semantic: page}, 3)
		if len(refs) == 0 || refs[0] != tc.first {
			t.Errorf("%s produced %v", tc.question, refs)
		}
	}
	_, refs := i.SearchTargets(Query{Text: "在设备详情页新增跨应用零件视图，同时保留 equipment.get"}, 4)
	if !slices.Contains(refs, parts.Key()) || !slices.Contains(refs, read.Key()) {
		t.Fatal(refs)
	}
	for _, query := range []string{"parts.list@9.0.0", "forbidden.get@1.0.0"} {
		_, refs := i.SearchTargets(Query{Text: query, Semantic: page}, 3)
		if len(refs) != 0 {
			t.Fatal(refs)
		}
	}
}

func TestDesignFormRanksSubjectBeforeLayout(t *testing.T) {
	create := capability("equipment.create", "equipment", false, "创建设备", "设备", "创建")
	create.Version = "2.0.0"
	edit := capability("equipment.update", "equipment", false, "更新设备", "设备", "更新")
	repair := capability("equipment.repair.create", "repair", false, "新增设备维修", "新增", "设备维修")
	layout := capability("template.update", "template", false, "修改表单", "放在详情", "录入")
	assign := capability("repair.assign", "repair", false, "维修指派")
	idx := NewIndex([]contracts.Definition{repair, layout, assign, edit, create})
	page := &ar.SemanticContext{AvailableActions: []ar.SemanticAction{{Capability: ar.Ref(repair.Name)}}}
	for _, tc := range []struct{ question, want string }{
		{"新增设备表单要放在详情，保留原维修指派", create.Key()},
		{"修改设备表单放在详情，保留原维修指派", edit.Key()},
		{"新建设备维修表单，保留原维修指派", repair.Key()},
	} {
		groups, refs := idx.SearchTargets(Query{Text: tc.question, Semantic: page}, 2)
		if !slices.Equal(refs, []string{tc.want, assign.Key()}) || len(groups) != 2 || groups[0].Status != "clarify" {
			t.Errorf("%s produced %v and %v", tc.question, refs, groups)
		}
	}
}
