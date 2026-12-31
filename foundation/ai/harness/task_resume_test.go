package harness

import (
	"strings"
	"testing"

	"horizon/foundation/ai/tools"
	"horizon/foundation/kernel/audit"
	"horizon/foundation/kernel/capability/contracts"
)

func TestApprovalContinuationDoesNotReplaySecureDelivery(t *testing.T) {
	definition := contracts.Definition{
		Name: "fixture.credential.issue", Version: "1.0.0",
		Loggable: []string{"name"}, Input: contracts.Object(map[string]*contracts.Schema{"name": contracts.Text()}),
		Output: contracts.Object(map[string]*contracts.Schema{"id": contracts.Int(1, 100), "secret": contracts.Text()}),
	}
	call := audit.Invocation{
		Capability: definition.Name, Version: definition.Version, InvocationID: "issued-once", Status: "succeeded",
		Input: []byte(`{"name":"exchange-input"}`), Result: []byte(`{"data":{"id":17,"secret":"private-value"}}`),
	}
	if publicRecordID(definition, call) != 0 {
		t.Fatal("secure delivery became a continuation dependency")
	}
	message, err := approvalContinuationMessage("Issue a credential", []audit.Invocation{call}, []contracts.Definition{definition}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(message.Content, "issued-once") || !strings.Contains(message.Content, "succeeded") ||
		strings.Contains(message.Content, "exchange-input") || strings.Contains(message.Content, "private-value") || strings.Contains(message.Content, "recordId") {
		t.Fatal("continuation lost the receipt or replayed a secure delivery")
	}
}

func TestPartialTaskUsesOnlyConfirmedDependencies(t *testing.T) {
	read := contracts.Definition{Name: "sample.get", Version: "1.0.0", ReadOnly: true, Entity: "sample",
		Input:  contracts.Object(map[string]*contracts.Schema{"id": contracts.Int(1, 1000)}, "id"),
		Output: contracts.Object(map[string]*contracts.Schema{"id": contracts.Int(1, 1000)}, "id")}
	write := contracts.Definition{Name: "sample.add", Version: "1.0.0", Entity: "sample"}
	approved := contracts.Input{"groupId": 7, "accountId": 3}
	plan := &taskPlan{strict: true, reads: map[string][]int64{"sample": {42}},
		steps: map[string][]contracts.Input{write.Key(): {approved}}, previous: map[string]bool{}, terminal: write.Key()}
	var adapter tools.Adapter
	plan.constrain(&adapter)
	if !adapter.Allow(read) || !adapter.CheckInput(read, contracts.Input{"id": float64(42)}) || !adapter.Allow(write) || !adapter.CheckInput(write, approved) {
		t.Fatal("lost a confirmed dependency")
	}
	for _, in := range []contracts.Input{{"id": 43}, {"id": 42, "includePrivate": true}, {}} {
		if adapter.CheckInput(read, in) {
			t.Fatal("broadened record read")
		}
	}
	other := read
	other.Entity = "other"
	if adapter.Allow(other) {
		t.Fatal("unrelated entity exposed")
	}
	list := read
	list.Input = contracts.Object(nil)
	if adapter.Allow(list) {
		t.Fatal("list not scoped to the new resource")
	}
	for _, in := range []contracts.Input{{"groupId": 8, "accountId": 3}, {"groupId": 7, "accountId": 4}, {"groupId": 7, "accountId": 3, "extra": true}} {
		if adapter.CheckInput(write, in) {
			t.Fatal("accepted a different target or scope")
		}
	}
	newer := write
	newer.Version = "2.0.0"
	if adapter.Allow(newer) || adapter.CheckInput(newer, approved) {
		t.Fatal("changed the selected version")
	}
	plan.previous[write.Name+":"+contracts.Digest(approved)] = true
	if adapter.CheckInput(write, approved) {
		t.Fatal("repeated a committed action")
	}
	plan.strict = false
	if adapter.CheckInput(write, approved) {
		t.Fatal("repeated the original write after full approval")
	}
	constrained := tools.Adapter{Allow: func(contracts.Definition) bool { return false }}
	plan.constrain(&constrained)
	if constrained.Allow(write) {
		t.Fatal("plan widened the profile allowlist")
	}
	direct := plan.directTools()
	if len(direct) != 1 || !direct[write.ToolName()] || (*taskPlan)(nil).directTools() != nil {
		t.Fatal("unexpected terminal action")
	}
}

func TestOnlyPublicReceiptIDsMayBecomeDependencies(t *testing.T) {
	d := contracts.Definition{Output: contracts.Object(map[string]*contracts.Schema{"id": contracts.Int(1, 1000)}, "id")}
	receipt := audit.Invocation{Result: []byte(`{"data":{"id":19,"secret":33}}`)}
	if publicRecordID(d, receipt) != 19 {
		t.Fatal("public receipt lost")
	}
	d.Output.Properties["id"].Confidential = true
	if publicRecordID(d, receipt) != 0 {
		t.Fatal("used a protected field")
	}
	d.Output.Properties["id"].Confidential = false
	d.Output.Confidential = true
	if publicRecordID(d, receipt) != 0 {
		t.Fatal("used a protected result")
	}
	d.Output.Confidential = false
	d.Output.BusinessData = true
	if publicRecordID(d, receipt) != 0 {
		t.Fatal("used a protected business result")
	}
	d.Output.BusinessData = false
	d.Output.Properties["id"].BusinessData = true
	if publicRecordID(d, receipt) != 0 {
		t.Fatal("used a protected business field")
	}
	d.Output.Properties["id"].BusinessData = false
	for _, raw := range []string{`{"data":{"id":"19"}}`, `{"data":{"id":-1}}`, `{"id":19}`, "null"} {
		if publicRecordID(d, audit.Invocation{Result: []byte(raw)}) != 0 {
			t.Fatal("used an unproven record")
		}
	}
}
