package approval

import (
	"encoding/json"
	"horizon/applications/approval/port"
	"strings"
	"testing"
	"time"
)

func TestWorkflowFactsProjection(t *testing.T) {
	var f workflowFacts
	err := json.Unmarshal([]byte(`{"comments":[{"text":"private-comment"}],"attachments":[{"contentBase64":"secret"}],"ccAccountIds":[8001],"nodes":[{"mode":"any","names":["private-name"],"participants":[{"accountId":8002,"opinion":"private-opinion","status":"approved"}]}],"values":{"file":"private-file"},"externalNo":"private-no"}`), &f)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(f.projection())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"private", "secret", "8001", "8002", "opinion", "attachments", "comments"} {
		if strings.Contains(string(b), s) {
			t.Fatalf("disclosed %q", s)
		}
	}
	if !strings.Contains(string(b), "approved") || !strings.Contains(string(b), `"ccCount":1`) {
		t.Fatal(string(b))
	}
}

type fillConnection struct{ port.Connection }

func (fillConnection) Timezone() *time.Location { return time.UTC }

func TestAIFillUsesAllowedControls(t *testing.T) {
	type obj = map[string]any
	form := liveTemplate{connection: fillConnection{}, Version: 1, FieldIDs: map[string]string{"lines": "Table-1", "lines.price": "Money-1", "lines.quote": "File-1"}, Design: obj{"templateCode": "purchase", "fields": []any{obj{"key": "lines", "type": "table", "children": []any{obj{"type": "money", "key": "price"}, obj{"type": "file", "key": "quote"}}}}}}
	p := Plugin{}
	row := obj{"price": "6800.00"}
	result := obj{"templateCode": "purchase", "version": float64(1), "values": obj{"lines": []any{row}}}
	if _, err := p.checkedFill([]liveTemplate{form}, result); err != nil || row["rowId"] == nil {
		t.Fatalf("suggestion: %v", err)
	}
	for _, key := range []string{"quote", "total", "approvers"} {
		row[key] = []any{float64(5)}
		if _, err := p.checkedFill([]liveTemplate{form}, result); err == nil {
			t.Fatal("accepted " + key)
		}
		delete(row, key)
	}
	result["version"] = float64(2)
	if _, err := p.checkedFill([]liveTemplate{form}, result); err == nil {
		t.Fatal("accepted stale form")
	}
}
