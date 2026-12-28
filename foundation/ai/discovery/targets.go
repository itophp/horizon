package discovery

import (
	"regexp"
	"strings"
)

// TargetMatches only describes lookup. A match is never a binding or a grant.
// Position refers to the request's clause without echoing its content.
type TargetMatches struct {
	Position int      `json:"position"`
	Status   string   `json:"status"`
	Refs     []string `json:"refs"`
}

var targetSplit = regexp.MustCompile(`(?i:[，,。;；、\n]+|以及|并且|同时|然后|\s+and\s+)`)

var (
	placement   = regexp.MustCompile(`^(?:在|给|为).{1,32}?(?:详情页?|页面|工作台|列表页)[里中上内]?`)
	addition    = regexp.MustCompile(`^(?:增加|添加|附加|新增)(?:一个|一项)?(?:跨应用)?`)
	formSubject = regexp.MustCompile(`^(..)(?:一个|一项)?(.+?)表单`)
	formRequest = regexp.MustCompile(`(?i:表单|录入|填写|\bform\b)`)
	viewRequest = regexp.MustCompile(`(?i:视图|只读|列表|目录|清单|一览|汇总|面板|标签页|查询|新应用|展示|显示|查看|\b(?:view|list|table|dashboard)\b)`)
)

// In a design request "on the detail page" describes placement. Keep the
// original matches for existing actions, and surface a compatible provider or
// command for the thing being added. This never extends the authorized index.
func (i *Index) designMatches(q Query) []Candidate {
	raw := i.Search(q)
	if _, fixed := i.exact[q.Text]; fixed || len(raw) < 2 || q.Text == "*" || qualifiedReference.MatchString(q.Text) {
		return raw
	}
	focus := strings.TrimSpace(placement.ReplaceAllString(q.Text, ""))
	form := formRequest.MatchString(focus)
	list := viewRequest.MatchString(focus)
	if parts := formSubject.FindStringSubmatch(focus); parts != nil {
		// Separate the verb from the subject. Overlapping bigrams and
		// placement after “表单” can favor unrelated commands. Keep the
		// original ranking as well, including matches for nested subjects.
		verb := parts[1]
		if canonical := actions[verb]; canonical != "" {
			verb = canonical
		}
		if verb == "创建" || verb == "更新" {
			focus = verb + " " + strings.TrimSpace(parts[2])
		}
	} else if !form {
		// Adding a view is not necessarily a request to create a record.
		focus = strings.TrimSpace(addition.ReplaceAllString(focus, ""))
	}
	if focus == "" {
		return raw
	}
	// Retain a context-free lane. For a cross-application request the
	// current page often has more matching actions than the target entity.
	choices := raw
	if focus != q.Text || q.Semantic != nil {
		choices = i.Search(Query{Text: focus})
	}
	var boost []Candidate
	if !form && !list {
		boost = append(boost, raw[0])
	}
	// Keep one provider per entity before considering alternatives such as
	// export and search. Avoid spending the whole budget on one subject.
	chosen := map[string]int{}
	for _, v := range choices {
		if v.Version == "" {
			continue
		}
		e := i.entries[i.exact[v.Name+"@"+v.Version]]
		if form && *v.ReadOnly || !form && !e.paged {
			continue
		}
		if at, ok := chosen[e.entity]; ok {
			if !form && strings.HasSuffix(v.Name, ".list") && !strings.HasSuffix(boost[at].Name, ".list") {
				boost[at] = v
			}
		} else if len(chosen) < 2 {
			chosen[e.entity] = len(boost)
			boost = append(boost, v)
		}
	}
	seen := map[string]bool{}
	out := make([]Candidate, 0, len(raw))
	for _, v := range append(boost, raw...) {
		key := v.Name + "@" + v.Version
		if !seen[key] {
			seen[key] = true
			out = append(out, v)
		}
	}
	return out
}

// SearchTargets interleaves independent rankings, then de-duplicates pinned
// versions. One popular clause cannot consume the entire candidate budget.
func (i *Index) SearchTargets(q Query, budget int) ([]TargetMatches, []string) {
	clauses := targetSplit.Split(q.Text, -1)
	out := []TargetMatches{}
	ranks := [][]Candidate{}
	// A bare name is ambiguous when the design catalog exposes several
	// versions. The execution index normally has only one selected version.
	byName := map[string][]Candidate{}
	for _, entry := range i.entries {
		if entry.Version != "" {
			byName[entry.Name] = append(byName[entry.Name], entry.Candidate)
		}
	}
	cache := map[string][]Candidate{}
	for _, clause := range clauses {
		clause = strings.TrimSpace(clause)
		if clause == "" {
			continue
		}
		candidates, found := cache[clause]
		if !found {
			if named := byName[clause]; len(named) > 0 {
				candidates = named
			} else {
				part := q
				part.Text = clause
				candidates = i.designMatches(part)
			}
			cache[clause] = candidates
		}
		state := "clarify"
		if len(candidates) == 0 {
			state = "unavailable"
		} else if len(candidates) == 1 || candidates[0].Name+"@"+candidates[0].Version == clause {
			state = "resolved"
		}
		out = append(out, TargetMatches{Position: len(out) + 1, Status: state, Refs: []string{}})
		ranks = append(ranks, candidates)
	}
	seen := map[string]bool{}
	order := []string{}
	for rank := 0; len(order) < budget; rank++ {
		found := false
		for n, candidates := range ranks {
			if len(candidates) <= rank {
				continue
			}
			found = true
			candidate := candidates[rank]
			ref := candidate.Name + "@" + candidate.Version
			if !seen[ref] {
				if len(order) == budget {
					continue
				}
				order = append(order, ref)
				seen[ref] = true
			}
			out[n].Refs = append(out[n].Refs, ref)
		}
		if !found {
			break
		}
	}
	for n := range out {
		if len(out[n].Refs) == 0 && len(ranks[n]) > 0 {
			out[n].Status = "clarify"
		}
	}
	return out, order
}
