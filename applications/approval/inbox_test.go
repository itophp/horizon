package approval

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	db "horizon/internal/repository/dbgen/approvaldb"
)

func TestApprovalInboxObservations(t *testing.T) {
	node := func(id string, account int64, status string) map[string]any {
		return map[string]any{"id": id, "mode": "single", "participants": []any{map[string]any{"accountId": account, "status": status}}}
	}
	const first = "2026-01-02T07:00:00Z"
	old := syncDetail{BusinessStatus: "pending", Nodes: []map[string]any{node("n1", 7, "pending")}}
	current := syncDetail{BusinessStatus: "pending", SyncedAt: first, Copies: []int64{7},
		Nodes: []map[string]any{node("n1", 7, "approved"), node("n2", 7, "pending"), node("n3", 0, "pending"), node("n4", 8, "not_acted")}}
	seen, err := observeInbox(instanceSnapshot{Detail: old}, current)
	if err != nil || len(seen) != 2 || seen["n1/7"] != "" || seen["n2/7"] != first {
		t.Fatal("incorrect first observation or historical backfill", seen, err)
	}
	current.SyncedAt = "2026-01-03T07:00:00Z"
	seen, err = observeInbox(instanceSnapshot{Detail: current, InboxSeen: seen}, current)
	if err != nil || seen["n2/7"] != first || seen["cc/7"] != "" {
		t.Fatal("re-read changed the timestamp or released a planned copy", seen, err)
	}
	current.BusinessStatus = "approved"
	current.Copies = []int64{0, 7, 7}
	seen, err = observeInbox(instanceSnapshot{InboxSeen: seen}, current)
	if err != nil || seen["cc/7"] != current.SyncedAt || len(seen) != 3 {
		t.Fatal("copy observation", seen, err)
	}
}

func TestApprovalInboxProjection(t *testing.T) {
	row := db.ApprovalReceivedInstancesRow{
		ID: "x", ApplicantID: 19, BusinessStatus: "pending", SyncStatus: "partial",
		SummaryDesign:   []byte(`{"fields":[{"key":"a","label":"Public","type":"text"},{"key":"b","label":"Hidden","type":"text"}],"summaryFields":["a","b"]}`),
		SummarySnapshot: []byte(`{"fieldIds":{"b":"B"},"values":{"a":"visible","b":"secret hidden","c":"secret unlisted"},"detail":{"Form":{"B":{"Hidden":true}}}}`),
		InboxSeen:       []byte(`{"n3/7":"2026-01-10T00:00:00Z"}`),
		Nodes: []byte(`[
			{"id":"n1","mode":"any","participants":[{"accountId":8,"status":"approved","opinion":"secret peer"},{"accountId":7,"status":"pending","opinion":"secret skipped"}]},
			{"id":"n2","mode":"single","participants":[{"accountId":7,"status":"approved","time":"2026-01-03T07:00:00Z","opinion":"mine"}]},
			{"id":"n3","mode":"single","participants":[{"accountId":7,"status":"pending"}]},
			{"id":"n4","mode":"single","participants":[{"accountId":7,"status":"not_acted","opinion":"secret planned"}]}
		]`),
	}
	p := Plugin{}
	for _, entry := range p.syncEntries() {
		name := entry.Definition.Name
		if name != "approval.inbox.list" && name != "approval.inbox.get" {
			continue
		}
		detail := name == "approval.inbox.get"
		for _, box := range []string{"processed", "pending"} {
			item, err := inboxItem(row, 7, box, detail)
			if err != nil {
				t.Fatal(err)
			}
			if box == "processed" && (item["myStatus"] != "approved" || item["processedAt"] != "2026-01-03T07:00:00Z" || item["firstSeenAt"] != "") {
				t.Fatal("processed must follow the actor's own action", item)
			}
			if box == "pending" && (item["firstSeenAt"] != "2026-01-10T00:00:00Z" || item["processedAt"] != "") {
				t.Fatal("pending must follow the new pending step", item)
			}
			output := item
			if !detail {
				output = map[string]any{"items": []any{item}}
			}
			if err := entry.Definition.Output.ValidateValue(output); err != nil {
				t.Fatal(name, err)
			}
			raw, err := json.Marshal(output)
			if err != nil || strings.Contains(string(raw), "secret") || !strings.Contains(string(raw), "visible") || strings.Contains(string(raw), "mine") != detail {
				t.Fatal("unsafe or incomplete projection", string(raw), err)
			}
			if detail && len(item["actualActions"].([]any)) != 2 {
				t.Fatal(fmt.Sprint(item["actualActions"]))
			}
		}
	}
}
