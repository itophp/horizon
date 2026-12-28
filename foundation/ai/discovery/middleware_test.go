package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"horizon/foundation/kernel/capability/contracts"
)

type counted struct {
	d            contracts.Definition
	infos, calls atomic.Int32
}

func (c *counted) Definition() contracts.Definition { return c.d }
func (c *counted) Info(context.Context) (*schema.ToolInfo, error) {
	c.infos.Add(1)
	return &schema.ToolInfo{Name: c.d.ToolName(), Desc: "private schema detail", ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{})}, nil
}
func (c *counted) InvokableRun(context.Context, string, ...tool.Option) (string, error) {
	c.calls.Add(1)
	return `{"ok":true}`, nil
}
func catalog(n int) []tool.BaseTool {
	var all []tool.BaseTool
	for i := 0; i < n; i++ {
		all = append(all, &counted{d: capability(fmt.Sprintf("record.read%03d", i), "record", true, "查阅")})
	}
	return all
}

func setup(t *testing.T, available []tool.BaseTool, opts Options) (*session, map[string]tool.InvokableTool) {
	t.Helper()
	cfg := &adk.ChatModelAgentConfig{ToolsConfig: adk.ToolsConfig{ToolsNodeConfig: compose.ToolsNodeConfig{Tools: available}}}
	if err := Configure(t.Context(), cfg, opts); err != nil {
		t.Fatal(err)
	}
	dispatch := make(map[string]tool.InvokableTool)
	for _, item := range cfg.ToolsConfig.Tools {
		info, err := item.Info(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		dispatch[info.Name] = item.(tool.InvokableTool)
	}
	return cfg.Handlers[0].(*session), dispatch
}

func nextRound(t *testing.T, s *session) []string {
	t.Helper()
	_, st, err := s.BeforeModelRewriteState(t.Context(), &adk.ChatModelAgentState{ToolInfos: []*schema.ToolInfo{{Name: "not_in_catalog"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, info := range st.ToolInfos {
		if info.ParamsOneOf == nil || slices.Contains(names, info.Name) || info.Name == "not_in_catalog" {
			t.Errorf("invalid projection: %+v", info)
		}
		names = append(names, info.Name)
	}
	if len(names) > roundSize {
		t.Fatalf("unbounded request: %v", names)
	}
	return names
}

func invoke(t *testing.T, inv tool.InvokableTool, raw string) string {
	t.Helper()
	out, err := inv.InvokableRun(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSearchPagesActivateOnNextRoundAndEvict(t *testing.T) {
	all := catalog(43)
	s, table := setup(t, all, Options{})
	if names := nextRound(t, s); !slices.Equal(names, []string{searchName}) {
		t.Fatal(names)
	}
	for _, inv := range all {
		if inv.(*counted).infos.Load() != 0 {
			t.Fatal("hidden local schema materialized")
		}
	}
	seen := map[string]bool{}
	offset := 0
	for {
		raw := invoke(t, table[searchName], fmt.Sprintf(`{"query":"*","offset":%d}`, offset))
		if strings.Contains(raw, "private schema detail") {
			t.Fatal("search leaked tool descriptions")
		}
		var page result
		if err := json.Unmarshal([]byte(raw), &page); err != nil || len(page.Matches) == 0 || len(page.Matches) > pageSize {
			t.Fatalf("bad page: %v %s", err, raw)
		}
		for _, hit := range page.Matches {
			if seen[hit.Tool] || invoke(t, table[hit.Tool], "{}") != notLoaded {
				t.Fatal("new or duplicate tool ran in the search turn", hit.Tool)
			}
			seen[hit.Tool] = true
		}
		names := nextRound(t, s)
		for _, hit := range page.Matches {
			if !slices.Contains(names, hit.Tool) || invoke(t, table[hit.Tool], "{}") != `{"ok":true}` {
				t.Fatal("missing match", hit.Tool)
			}
		}
		if page.NextOffset == 0 {
			break
		}
		if page.NextOffset <= offset {
			t.Fatal("cursor did not advance")
		}
		offset = page.NextOffset
	}
	if len(seen) != len(all) {
		t.Fatalf("reached %d of %d", len(seen), len(all))
	}
	original := all[0].(*counted)
	if invoke(t, table[original.d.ToolName()], "{}") != notLoaded || original.calls.Load() != 1 {
		t.Fatal("evicted tool ran")
	}
	invoke(t, table[searchName], `{"query":"record.read000@1.0.0"}`)
	if !slices.Contains(nextRound(t, s), original.d.ToolName()) || original.infos.Load() != 1 {
		t.Fatal("reloading lost authorized schema")
	}
	// A second session must not inherit the first session's active set.
	fresh, other := setup(t, all, Options{})
	nextRound(t, fresh)
	if invoke(t, other[original.d.ToolName()], "{}") != notLoaded {
		t.Fatal("run state leaked")
	}
}

func TestUnavailableReferenceCannotLoadAnotherVersion(t *testing.T) {
	s, table := setup(t, catalog(21), Options{Query: Query{Text: "record.read000@2.0.0"}})
	if names := nextRound(t, s); !slices.Equal(names, []string{searchName}) {
		t.Fatalf("unexpected substitution for a pinned version: %v", names)
	}
	if out := invoke(t, table[searchName], `{"query":"record.read000@2.0.0"}`); out != `{"matches":[]}` {
		t.Fatalf("unexpected search result %s", out)
	}
	if names := nextRound(t, s); len(names) != 1 || invoke(t, table["record_read000"], "{}") != notLoaded {
		t.Fatal("another version was activated after an exact miss")
	}
}

func TestSearchRejectsInvalidParametersAndRevokedAuthority(t *testing.T) {
	revoked := false
	s, table := setup(t, catalog(21), Options{Check: func(ctx context.Context) error {
		if revoked {
			return contracts.Problem("context_changed")
		}
		return ctx.Err()
	}})
	nextRound(t, s)
	for _, raw := range []string{"null", "{}", `{"query":"a","roles":["admin"]}`, `{"query":"a","tenant":"other"}`, `{"query":"a","offset":-1}`, `{"query":"a","offset":1.5}`, `{"query":" "}`, `{"query":"a"}{}`, `{"query":"` + strings.Repeat("字", 257) + `"}`} {
		if out := invoke(t, table[searchName], raw); !strings.Contains(out, `"errorCode":"invalid"`) {
			t.Errorf("accepted %q", raw)
		}
	}
	if out := invoke(t, table[searchName], `{"query":"record.read777@1.0.0"}`); out != `{"matches":[]}` {
		t.Errorf("metadata leak: %s", out)
	}
	if len(nextRound(t, s)) != 1 {
		t.Fatal("invalid input activated tools")
	}
	invoke(t, table[searchName], `{"query":"查阅"}`)
	revoked = true
	if out, err := table[searchName].InvokableRun(t.Context(), `{"query":"*"}`); err == nil || out != "" {
		t.Fatalf("revoked search: %q %v", out, err)
	}
	if _, st, err := s.BeforeModelRewriteState(t.Context(), &adk.ChatModelAgentState{}, nil); err == nil || st != nil {
		t.Fatal("revoked tool activated")
	}
}

func TestConcurrentSearchBudgetAndDispatch(t *testing.T) {
	all := catalog(64)
	s, table := setup(t, all, Options{})
	nextRound(t, s)
	var wg sync.WaitGroup
	var accepted atomic.Int32
	for _, item := range all {
		name := item.(*counted).d.ToolName()
		wg.Go(func() {
			out, err := table[searchName].InvokableRun(t.Context(), fmt.Sprintf(`{"query":%q}`, name))
			if err != nil {
				t.Error(err)
			}
			if strings.Contains(out, name) {
				accepted.Add(1)
			} else if !strings.Contains(out, "search_budget") {
				t.Error(out)
			}
			if got, err := table[name].InvokableRun(t.Context(), "{}"); err != nil || got != notLoaded {
				t.Error("same-turn call was not blocked")
			}
		})
	}
	wg.Wait()
	if names := nextRound(t, s); len(names) != roundSize || int(accepted.Load()) != len(names)-1 {
		t.Fatalf("promised %d matches, loaded %v", accepted.Load(), names)
	}
}

func TestCheckpointIsBoundToVersionsAndSmallCatalogIsExact(t *testing.T) {
	all := catalog(24)
	for _, n := range []int{0, 1, smallCatalog} {
		s, table := setup(t, all[:n], Options{})
		if names := nextRound(t, s); len(names) != n || table[searchName] != nil {
			t.Fatal("small catalog widened", names)
		}
	}
	state := State{}
	s, table := setup(t, all, Options{Checkpoint: &state})
	nextRound(t, s)
	invoke(t, table[searchName], `{"query":"record.read022"}`)
	raw, err := json.Marshal(state)
	if err != nil || strings.Contains(string(raw), "record.read022") {
		t.Fatalf("checkpoint retained query: %s", raw)
	}
	var resumed State
	if err = json.Unmarshal(raw, &resumed); err != nil {
		t.Fatal(err)
	}
	s, table = setup(t, all, Options{Checkpoint: &resumed})
	if !slices.Contains(nextRound(t, s), "record_read022") || invoke(t, table["record_read022"], "{}") == notLoaded {
		t.Fatal("lost pending search")
	}
	all[22].(*counted).d.Version = "2.0.0"
	cfg := &adk.ChatModelAgentConfig{}
	cfg.ToolsConfig.Tools = all
	if err = Configure(t.Context(), cfg, Options{Checkpoint: &resumed}); err == nil {
		t.Fatal("resumed with new tool version")
	}
	for _, bad := range [][]tool.BaseTool{{all[1], all[1]}, {&counted{d: capability("tool.search", "", true)}}} {
		cfg.ToolsConfig.Tools = bad
		if err = Configure(t.Context(), cfg, Options{}); err == nil {
			t.Fatal("accepted duplicate or reserved tool")
		}
	}
}

func TestStaticProjectionRestoresOnlyTheWholeCatalog(t *testing.T) {
	names := make([]string, roundSize+1)
	for i := range names {
		names[i] = fmt.Sprintf("read_%d", i)
	}
	session := &session{state: &State{Active: slices.Clone(names)}}
	slices.Reverse(session.state.Active)
	if !session.validProjection(names) {
		t.Fatal("static projection could not resume")
	}
	session.dynamic = true
	if session.validProjection(names) {
		t.Fatal("bounded projection exceeded its budget")
	}
	session.dynamic = false
	session.state.Active[0] = session.state.Active[1]
	if session.validProjection(names) {
		t.Fatal("changed or repeated tool accepted")
	}
	session.state.Active = slices.Clone(names)
	session.state.Pending = []string{names[0]}
	if session.validProjection(names) {
		t.Fatal("unexpected static pending search accepted")
	}
}

func TestDelegatesKeepBoundedFirstRoundSlots(t *testing.T) {
	eligible := catalog(40)
	var pinned []string
	for _, item := range eligible[34:] {
		pinned = append(pinned, item.(*counted).d.ToolName())
	}
	state, _ := setup(t, eligible, Options{Delegates: pinned})
	first := nextRound(t, state)
	if len(first) > initialSize+1 || len(first) < 5 || first[0] != searchName || !slices.Equal(first[1:5], pinned[:4]) {
		t.Fatalf("invalid initial team projection %v", first)
	}
	cfg := &adk.ChatModelAgentConfig{ToolsConfig: adk.ToolsConfig{ToolsNodeConfig: compose.ToolsNodeConfig{Tools: eligible}}}
	if err := Configure(t.Context(), cfg, Options{Delegates: []string{"not_in_catalog"}}); err == nil {
		t.Fatal("an unregistered delegate was accepted")
	}
}
