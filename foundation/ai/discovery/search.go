package discovery

import (
	"cmp"
	"math/bits"
	"regexp"
	"slices"
	"strings"

	ar "horizon/foundation/kernel/applicationruntime"
)

// Query contains no authority or caller-supplied tool lists. Semantic and
// event hints come from the resolved workspace context, never tool arguments.
type Query struct {
	Text      string
	Semantic  *ar.SemanticContext
	EventType string
	Aggregate string
	Related   map[string]bool
}

var multiple = regexp.MustCompile(`([两二三四五六七八九十多几百]|[2-9]|[0-9]{2,})(条|个|项|份|封|位)`)

// An unresolved standalone reference cannot fall back to a similarly named
// tool. Natural-language requests may still contain an address or a mention.
var qualifiedReference = regexp.MustCompile(`^[a-zA-Z0-9_.-]+@[a-zA-Z0-9_.+-]*$`)

var spokenActions = strings.NewReplacer(
	"看一下", "查看", "读一下", "读取", "查一下", "查询", "列一下", "列表", "测一下", "测试",
	"搜一下", "搜索", "找一下", "查找", "找出来", "查找", "找找", "搜索", "建一个", "新建", "建一条", "新建", "建一项", "新建",
	"发一条", "发送", "根据什么", "来源", "从哪里来", "来源", "恢复旧版", "回滚", "回到上一版", "回滚", "回到前一版", "回滚",
	"跑一次", "执行", "现在就", "立即", "发一封", "发送", "帮我改", "更新", "改一下", "更新",
)

// Search returns a deterministic ranking. Exact references are not fuzzy:
// a different version, or an unavailable tool, cannot resolve by similarity.
func (i *Index) Search(q Query) []Candidate {
	return i.rank(q, false)
}

func (i *Index) rank(q Query, initial bool) []Candidate {
	text := strings.TrimSpace(q.Text)
	if id, ok := i.exact[text]; ok {
		return []Candidate{i.entries[id].Candidate}
	}
	if (!initial && text == "") || qualifiedReference.MatchString(text) {
		return []Candidate{}
	}
	terms := vocabulary{}
	terms.add(1, text)
	// Normalize common verb phrases for both short searches and full
	// requests. Keep the original terms for names and exact translations.
	if normalized := spokenActions.Replace(text); normalized != text {
		terms.add(1, normalized)
	}
	scores := make([]int, len(i.entries))
	for term := range terms {
		hits := i.terms[term]
		if len(hits) == 0 {
			continue
		}
		// Give rare terms more influence than generic actions such as "list".
		weight := 1 + bits.Len(uint(len(i.entries)/len(hits)))
		for _, h := range hits {
			scores[h.id] += h.weight * weight
		}
	}
	many := terms["批量"] > 0 || terms["batch"] > 0 || multiple.MatchString(text)
	if initial {
		contextTerms := vocabulary{}
		contextTerms.add(1, q.EventType, q.Aggregate)
		if q.Semantic != nil {
			contextTerms.add(1, q.Semantic.PageID)
		}
		for term := range contextTerms {
			for _, h := range i.terms[term] {
				scores[h.id] += h.weight
			}
		}
	}
	if q.Semantic != nil && len(q.Semantic.Selection) > 1 {
		many = true
	}
	read := terms.containsAny("查询", "列表", "list", "show", "find", "read", "get", "search", "query")
	write := terms.containsAny("创建", "更新", "删除", "取消", "发送", "发布", "启用", "停用", "提交", "上传", "create", "update", "delete", "cancel", "send", "publish", "enable", "disable", "upload")
	ids := make([]int, 0, len(scores))
	for id, e := range i.entries {
		if text == "*" {
			ids = append(ids, id)
			continue
		}
		if !initial && scores[id] == 0 {
			continue
		}
		scores[id] += e.pageScore(q.Semantic)
		if q.Related[e.entity] {
			scores[id] += 10
		}
		if scores[id] == 0 {
			continue
		}
		if e.batch {
			if many {
				scores[id] += 65
			} else {
				scores[id] -= 45
			}
		}
		if e.ReadOnly != nil && read != write && *e.ReadOnly == read {
			scores[id] += 18
		}
		ids = append(ids, id)
	}
	compare := func(a, b int) int {
		if c := cmp.Compare(scores[b], scores[a]); c != 0 {
			return c
		}
		// A direct action on an object should beat a namesake nested in
		// another domain when neither the question nor the page favors it.
		// Keep wildcard enumeration in tool-name order.
		if text != "*" {
			if c := cmp.Compare(i.entries[a].depth, i.entries[b].depth); c != 0 {
				return c
			}
		}
		return cmp.Compare(i.entries[a].Tool, i.entries[b].Tool)
	}
	slices.SortFunc(ids, compare)
	if len(ids) > 0 && text != "*" {
		// A write often needs an authorized lookup of its inputs. Promote
		// identity and version lookups on its own entity and list tools
		// on related inputs, without outranking the best match.
		top := i.entries[ids[0]]
		if top.ReadOnly != nil && !*top.ReadOnly && len(top.reads) > 0 {
			for id, e := range i.entries {
				if !e.lookupFor(top) {
					continue
				}
				if scores[id] == 0 && !slices.Contains(ids, id) {
					ids = append(ids, id)
				}
				scores[id] = max(scores[id], scores[ids[0]]*2/3)
			}
			slices.SortFunc(ids[1:], compare)
		}
	}
	out := make([]Candidate, 0, len(ids))
	for _, id := range ids {
		out = append(out, i.entries[id].Candidate)
	}
	return out
}

func (e entry) lookupFor(write entry) bool {
	if e.ReadOnly == nil || !*e.ReadOnly || !slices.Contains(write.reads, e.entity) {
		return false
	}
	if strings.HasSuffix(e.Name, ".list") {
		return true
	}
	return e.entity == write.entity && (strings.HasSuffix(e.Name, ".read") || strings.HasSuffix(e.Name, ".get") || strings.HasSuffix(e.Name, ".query"))
}

func (e entry) pageScore(s *ar.SemanticContext) int {
	if s == nil || e.Version == "" {
		return 0
	}
	score := 0
	if s.ApplicationID != "" && e.application == s.ApplicationID {
		score += 9
	}
	for _, action := range s.AvailableActions {
		if action.Capability.Name == e.Name && action.Capability.Version == e.Version {
			score += 32
			break
		}
	}
	if s.EntityRef != "" {
		switch {
		case s.EntityRef == e.entity:
			score += 22
		case slices.Contains(e.related, s.EntityRef) || slices.Contains(e.reads, s.EntityRef):
			score += 8
		}
	}
	if e.entity != "" {
		for _, ref := range s.Selection {
			if ref.EntityRef == e.entity {
				score += 28
				break
			}
		}
		for _, ref := range s.References {
			if ref.EntityRef == e.entity {
				score += 8
				break
			}
		}
	}
	return score
}
