package discovery

import (
	"slices"
	"testing"

	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
)

func capability(name, entity string, read bool, words ...string) contracts.Definition {
	return contracts.Definition{Name: name, Version: "1.0.0", Application: "workspace", Entity: entity, ReadOnly: read, Risk: contracts.RiskLow, Discovery: contracts.Discovery{Keywords: words}}
}

func TestContextualRankingAndExactVersions(t *testing.T) {
	one := capability("item.assign", "item", false, "指派任务", "交给", "改派")
	one.Reads = []string{"item", "person"}
	many := one
	many.Name += ".batch"
	many.Discovery.Examples = []string{"把多条任务交给同事"}
	other := capability("other.assign", "other", false, "指派任务")
	other.Application = "elsewhere"
	local := []contracts.Definition{one, many, other, capability("item.list", "item", true, "任务列表"), capability("person.list", "person", true, "人员名单")}
	i := NewIndex(local)
	page := &ar.SemanticContext{ApplicationID: "workspace", EntityRef: "item", AvailableActions: []ar.SemanticAction{
		{Capability: ar.CapabilityRef{Name: many.Name, Version: many.Version}},
		{Capability: ar.CapabilityRef{Name: "absent.delete", Version: "1.0.0"}},
	}, Selection: []ar.RecordReference{{EntityRef: "item", RecordID: "41"}, {EntityRef: "item", RecordID: "42"}}}
	for _, tc := range []struct {
		text, want string
		page       *ar.SemanticContext
	}{
		{"item assign", "item.assign", nil}, {"item assign batch", "item.assign.batch", nil},
		{"给这条任务改派负责人", "item.assign", nil}, {"把这三条任务交给同事", "item.assign.batch", nil},
		{"指派任务", "item.assign.batch", page}, {"指派任务", "other.assign", &ar.SemanticContext{EntityRef: "other"}},
		{"查询任务列表", "item.list", nil}, {"item.assign", "item.assign", page},
		{many.Key(), many.Name, nil}, {many.ToolName(), many.Name, nil},
	} {
		result := i.Search(Query{Text: tc.text, Semantic: tc.page})
		if len(result) == 0 || result[0].Name != tc.want {
			t.Errorf("%q want %s, got %+v", tc.text, tc.want, result)
		}
	}
	for _, text := range []string{"", "item.assign@2.0.0", "absent.delete@1.0.0", "未知内容"} {
		if hits := i.Search(Query{Text: text, Semantic: page}); len(hits) != 0 {
			t.Errorf("unexpected results for %q: %v", text, hits)
		}
	}
	for _, text := range []string{"item.assign@2.0.0", "absent.assign@1.0.0"} {
		if hits := i.rank(Query{Text: text, Semantic: page}, true); len(hits) != 0 {
			t.Errorf("first turn substituted an unavailable reference %q: %+v", text, hits)
		}
	}
	for _, initial := range []bool{true, false} {
		for text, want := range map[string]string{"给test@example.test指派任务": one.Name, "test@example.test的任务列表": "item.list"} {
			if hits := i.rank(Query{Text: text}, initial); len(hits) == 0 || hits[0].Name != want {
				t.Errorf("wrong matches for %q, want %s first: %+v", text, want, hits)
			}
		}
	}
	if hits := i.rank(Query{Text: "处理一下", Semantic: page}, true); len(hits) == 0 || hits[0].Name != many.Name {
		t.Errorf("missing context preselection: %+v", hits)
	}
	if hits := i.rank(Query{Aggregate: "person"}, true); len(hits) == 0 || hits[0].Name != "person.list" {
		t.Errorf("missing event hints: %+v", hits)
	}
	hits := i.Search(Query{Text: "把这三条任务交给同事"})
	for _, name := range []string{"item.assign", "item.assign.batch", "item.list", "person.list"} {
		if !slices.ContainsFunc(hits, func(c Candidate) bool { return c.Name == name }) {
			t.Errorf("missing %s in %+v", name, hits)
		}
	}
	// Shuffling registration must not change retrieval or pagination.
	slices.Reverse(local)
	reversed := NewIndex(local)
	for _, text := range []string{"*", "指派任务", "item", "person"} {
		a, b := i.Search(Query{Text: text}), reversed.Search(Query{Text: text})
		if !slices.EqualFunc(a, b, func(a, b Candidate) bool { return a.Tool == b.Tool }) {
			t.Errorf("unstable ordering for %q", text)
		}
	}
}

func TestLiteralActionRanksBeforeBroaderSynonym(t *testing.T) {
	index := NewIndex([]contracts.Definition{
		capability("item.query", "item", true, "查询条目"),
		capability("item.search", "item", true, "搜索条目"),
		capability("item.read", "item", true, "读取条目"),
	})
	for text, want := range map[string]string{"帮我搜索条目": "item.search", "读一下条目": "item.read"} {
		results := index.Search(Query{Text: text})
		if len(results) != 3 || results[0].Name != want {
			t.Errorf("expected %s first, with related actions still reachable for %q: %+v", want, text, results)
		}
	}
}

func TestDirectActionAndNestedNamesake(t *testing.T) {
	direct := capability("item.create", "item", false, "新建对象")
	nested := capability("archive.item.create", "archive_item", false, "创建对象", "归档")
	index := NewIndex([]contracts.Definition{nested, direct})
	for query, want := range map[string]string{"创建对象": direct.Name, "创建归档对象": nested.Name} {
		hits := index.Search(Query{Text: query})
		if len(hits) != 2 || hits[0].Name != want {
			t.Errorf("wrong order for %q: %+v", query, hits)
		}
	}
	if hits := index.Search(Query{Text: "*"}); hits[0].Name != nested.Name {
		t.Errorf("wildcard enumeration must remain alphabetical: %+v", hits)
	}
}

func TestWriteIncludesAuthorizedLookupsOnly(t *testing.T) {
	write := capability("item.update", "item", false, "修改原文")
	write.Reads = []string{"item", "owner"}
	i := NewIndex([]contracts.Definition{write, capability("item.query", "item", true), capability("item.read", "item", true), capability("owner.list", "owner", true), capability("owner.update", "owner", false), capability("other.read", "other", true)})
	hits := i.Search(Query{Text: "修改原文"})
	var names []string
	for _, c := range hits {
		names = append(names, c.Name)
	}
	if !slices.Equal(names, []string{"item.update", "item.query", "item.read", "owner.list"}) {
		t.Fatalf("wrong input lookups: %v", names)
	}
}
