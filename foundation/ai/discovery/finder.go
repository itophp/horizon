package discovery

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"horizon/foundation/kernel/capability/contracts"
)

const pageSize = 8

type finder struct{ session *session }
type result struct {
	Matches    []Candidate `json:"matches"`
	NextOffset int         `json:"nextOffset,omitempty"`
}

func (f *finder) input() *contracts.Schema {
	return contracts.Object(map[string]*contracts.Schema{
		"query":  contracts.Str(1, 256),
		"offset": contracts.Int(0, float64(len(f.session.index.entries))),
	}, "query")
}
func (f *finder) Info(context.Context) (*schema.ToolInfo, error) {
	doc, err := f.input().Document()
	if err != nil {
		return nil, err
	}
	return &schema.ToolInfo{Name: searchName, Desc: "Find authorized tools by keywords, exact tool name, name@version, or * to browse. Repeat the query with offset set to nextOffset to see more. Matches load next turn. No business action.", ParamsOneOf: schema.NewParamsOneOfByJSONSchema(doc)}, nil
}
func (f *finder) InvokableRun(ctx context.Context, raw string, _ ...tool.Option) (string, error) {
	var input contracts.Input
	var args struct {
		Query  string `json:"query"`
		Offset int    `json:"offset"`
	}
	if len(raw) > 4096 || json.Unmarshal([]byte(raw), &input) != nil || f.input().Validate(input) != nil || contracts.Bind(input, &args) != nil || strings.TrimSpace(args.Query) == "" {
		return `{"ok":false,"errorCode":"invalid","hint":"Use only a short query and an optional nonnegative offset."}`, nil
	}
	s := f.session
	if s.check != nil {
		if err := s.check(ctx); err != nil {
			return "", err
		}
	}
	q := s.query
	q.Text = args.Query
	matches := s.index.Search(q)
	start := min(len(matches), args.Offset)
	end := min(start+pageSize, len(matches))
	out := result{Matches: matches[start:end]}
	if end < len(matches) {
		out.NextOffset = end
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Keep search and activation in different turns. Never report more
	// matches than can actually be loaded, even for parallel searches.
	names := make([]string, 0, len(out.Matches))
	for _, match := range out.Matches {
		names = append(names, match.Tool)
	}
	next := merge(s.state.Pending, names, roundSize)
	if len(next) >= roundSize {
		return `{"ok":false,"errorCode":"search_budget","hint":"Retry this search next turn."}`, nil
	}
	s.state.Pending = next
	data, err := json.Marshal(out)
	return string(data), err
}
