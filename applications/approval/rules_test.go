package approval

import (
	"encoding/json"

	"strings"
	"testing"
)

func TestPrivateApprovalRules(t *testing.T) {
	var original map[string]any
	if err := json.Unmarshal([]byte(`{"templateCode":"leave","title":"Leave","organizationIds":[1],"fields":[{"key":"proof","label":"Proof","type":"file","required":false,"requiredWhen":{"match":"any","groups":[{"match":"all","conditions":[{"source":"applicant","op":"in","ids":[47325]}]}]}}],"branches":[{"id":"b","when":{"organizationId":1,"departmentId":2},"nodes":[{"nodeId":"n","selector":"direct_supervisor","mode":"single","condition":{"match":"any","groups":[]}}],"cc":[]}]}`), &original); err != nil {
		t.Fatal(err)
	}
	input, refs, err := suggestionInput(original, "")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"design": input["design"]})
	if strings.Contains(string(body), "47325") || strings.Contains(string(body), "condition") {
		t.Fatal("private predicates in model input")
	}
	restored, err := decodeSuggestion(string(body), original, "", refs)
	if err != nil {
		t.Fatal(err)
	}
	reply, _ := json.Marshal(restored.Data)
	if !strings.Contains(string(reply), "47325") || !strings.Contains(string(reply), `"condition":`) {
		t.Fatal("lost predicates")
	}
}
