package automation

import (
	"testing"

	"horizon/foundation/kernel/eventhub"
)

func TestAutomationWakeCoalescesCommittedRequests(t *testing.T) {
	w := NewWorker(nil, nil, nil)
	w.Wake(t.Context(), eventhub.Event{Type: "automation.task.deleted"})
	if len(w.wake) != 0 {
		t.Fatal("unrelated event scheduled a claim")
	}
	for range 10 {
		w.Wake(t.Context(), eventhub.Event{Type: "automation.run.requested"})
	}
	if len(w.wake) != 1 {
		t.Fatal("pending run requests should coalesce into a single claim")
	}
}
