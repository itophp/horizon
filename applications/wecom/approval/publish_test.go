package approval

import (
	"encoding/json"
	"horizon/applications/wecom/channel"
	"strings"
	"testing"
)

func TestSelectorContract(t *testing.T) {
	template, _, err := compilePublication("Leave", []publishedField{{Key: "kind", Label: "Kind", Type: "single", Options: []option{{Key: "a", Label: "Annual"}}}})
	if err != nil {
		t.Fatal(err)
	}
	controls := template.Content.Controls
	if !strings.Contains(string(controls[0].Config), `"value":{"text":"Annual"`) {
		t.Fatal(string(controls[0].Config))
	}
	remote := append([]channel.Control(nil), controls...)
	remote[0].Config = json.RawMessage(`{"selector":{"type":"single","options":[{"key":"a","value":[{"lang":"zh_CN","text":"Annual"}]}]}}`)
	if !sameControls(controls, remote) {
		t.Fatal("option label lookup")
	}
	remote[0].Config = json.RawMessage(`{"selector":{"type":"single","options":[{"key":"b","value":[{"lang":"zh_CN","text":"Annual"}]}]}}`)
	if sameControls(controls, remote) {
		t.Fatal("changed key accepted")
	}
}
