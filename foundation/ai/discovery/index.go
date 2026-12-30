// Package discovery ranks the tools that the caller has already authorized.
// Each index belongs to one run. It never looks up a tool in the global registry.
package discovery

import (
	"math"
	"strings"
	"unicode"

	"horizon/foundation/kernel/capability/contracts"
)

// Candidate is the entire projection visible in a search response. Only local
// contracts can claim a version, title, read-only guarantee or risk level.
type Candidate struct {
	Tool     string         `json:"tool"`
	Name     string         `json:"name"`
	Version  string         `json:"version,omitempty"`
	Title    string         `json:"title,omitempty"`
	ReadOnly *bool          `json:"readOnly,omitempty"`
	Risk     contracts.Risk `json:"risk,omitempty"`
}

type entry struct {
	Candidate
	application string
	entity      string
	related     []string
	reads       []string
	batch       bool
	paged       bool
	depth       int
}

type posting struct {
	id, weight int
}

type Index struct {
	entries []entry
	terms   map[string][]posting
	exact   map[string]int
}

// NewIndex accepts only the local definitions from the run's eligible set.
func NewIndex(eligible []contracts.Definition) *Index {
	i := &Index{terms: make(map[string][]posting), exact: make(map[string]int)}
	for _, d := range eligible {
		t := vocabulary{}
		t.add(10, d.Name, d.Title)
		t.add(10, d.Discovery.Keywords...)
		t.add(7, d.Discovery.Examples...)
		t.add(7, d.Entity, d.Application, d.Domain)
		t.add(5, d.Tags...)
		t.add(3, d.Description)
		t.add(2, d.EntityNames()...)
		t.add(2, d.Reads...)
		t.add(2, d.Writes...)
		readOnly := d.ReadOnly
		paged := d.ReadOnly && d.Input != nil && d.Output != nil &&
			d.Input.Properties["page"] != nil && d.Input.Properties["pageSize"] != nil &&
			d.Output.Properties["items"] != nil && d.Output.Properties["items"].Type == "array" && d.Output.Properties["total"] != nil
		i.exact[d.Key()] = len(i.entries)
		i.exact[d.Name] = len(i.entries)
		i.add(entry{
			Candidate:   Candidate{Tool: d.ToolName(), Name: d.Name, Version: d.Version, Title: d.Title, ReadOnly: &readOnly, Risk: d.Risk},
			application: d.Application, entity: d.Entity, related: d.EntityNames(), reads: d.Reads,
			batch: strings.HasSuffix(d.Name, ".batch"), depth: strings.Count(d.Name, "."), paged: paged,
		}, t)
	}
	return i
}

// Descriptions from remote servers and pages are untrusted. Use them only
// as low-weight terms. Do not echo them in search results or instructions.
func (i *Index) addExternal(name, desc string) {
	t := vocabulary{}
	t.add(8, name)
	t.add(2, desc)
	// Remote names do not have a local capability path. On equal scores
	// prefer an explicit local contract. A better remote match still wins.
	i.add(entry{Candidate: Candidate{Tool: name, Name: name}, depth: math.MaxInt}, t)
}

func (i *Index) add(e entry, t vocabulary) {
	id := len(i.entries)
	i.exact[e.Tool] = id
	i.entries = append(i.entries, e)
	for term, weight := range t {
		i.terms[term] = append(i.terms[term], posting{id, weight})
	}
}

// Keep the strongest evidence for a term. Repeated words in descriptions
// and overlapping translations must not amplify an entry's score.
type vocabulary map[string]int

func (v vocabulary) containsAny(words ...string) bool {
	for _, word := range words {
		if v[word] > 0 {
			return true
		}
	}
	return false
}

func (v vocabulary) add(weight int, fields ...string) {
	for _, field := range fields {
		tokenize(field, func(term string) { v[term] = max(v[term], weight) })
	}
}

// These are general action words only. Domain vocabulary belongs to the
// owning app's labels and Discovery metadata.
var actions = map[string]string{
	"新建": "创建", "新增": "创建", "建立": "创建", "添加": "创建", "new": "create", "add": "create",
	"修改": "更新", "编辑": "更新", "更改": "更新", "edit": "update", "modify": "update",
	"查看": "查询", "读取": "查询", "查找": "查询", "搜索": "查询", "看看": "查询", "哪些": "列表",
	"移除": "删除", "删掉": "删除", "remove": "delete",
	"多选": "批量", "多条": "批量", "bulk": "batch",
	"汇总": "摘要", "拷贝": "复制", "暂停": "停用", "停掉": "取消", "列出": "列表",
	"立刻": "立即", "马上": "立即", "做完": "完成", "改成": "更新", "改为": "更新", "改正": "更新", "调整": "更新",
	"加到": "创建", "加个": "创建", "加进": "创建", "发个": "发送", "标成": "标记", "设为": "更新",
	"查查": "查询", "建个": "创建", "回退": "回滚", "用量": "消耗", "走势": "趋势",
}

// Drop conversational filler before scoring. Otherwise incidental bigrams
// from a single example (e.g. "这个") become rare and dominate real nouns.
func filler(prev, r rune, term string) bool {
	if prev == '的' || r == '的' {
		return true
	}
	switch term {
	case "这个", "那个", "这些", "那些", "一个", "这条", "这次", "我的", "帮忙", "帮我", "一下", "还有", "一条", "一份", "已经", "刚才", "可以", "需要", "之前":
		return true
	}
	return false
}

// Split identifiers, including camelCase, and use adjacent Han characters
// so Chinese phrases need neither spaces nor an external segmentation model.
func tokenize(text string, emit func(string)) {
	word := make([]rune, 0, 24)
	var prev rune
	// Keep the literal action in addition to its broader synonym. For
	// example, search and read can both mean query but imply different tools.
	add := func(w string) {
		emit(w)
		if a := actions[w]; a != "" {
			emit(a)
		}
	}
	flush := func() {
		if len(word) < 2 {
			word = word[:0]
			return
		}
		w := string(word)
		word = word[:0]
		switch w {
		case "and", "the", "for", "of", "or", "to", "in", "on", "is", "it", "my", "an", "this", "that", "with", "from", "are", "me", "please", "as", "at", "by", "how", "do", "can", "you", "which", "what", "these", "all", "am", "one", "two":
			return
		}
		if len(w) > 4 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") {
			switch {
			case strings.HasSuffix(w, "ies"):
				w = w[:len(w)-3] + "y"
			case strings.HasSuffix(w, "xes"):
				w = w[:len(w)-2]
			default:
				w = w[:len(w)-1]
			}
		}
		add(w)
	}
	for _, r := range text {
		switch {
		case unicode.Is(unicode.Han, r):
			flush()
			if unicode.Is(unicode.Han, prev) {
				w := string([]rune{prev, r})
				if !filler(prev, r, w) {
					add(w)
				}
			}
		case unicode.IsLetter(r):
			if unicode.IsUpper(r) && unicode.IsLower(prev) {
				flush()
			}
			word = append(word, unicode.ToLower(r))
		default:
			flush()
		}
		prev = r
	}
	flush()
}
