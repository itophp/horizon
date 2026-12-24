package usage

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func modelRequest(t *testing.T, body string) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "https://model.invalid/chat/completions", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer hidden-header")
	return req
}

func TestExchangeProjectsOnlyVisibleMessages(t *testing.T) {
	const body = `{"tools":[{"description":"hidden-schema"}],"messages":[
		{"role":"system","content":"hidden-context"},
		{"role":"user","content":"问题\n\n<attached_document>\nhidden-document\n</attached_document>"},
		{"role":"assistant","tool_calls":[{"id":"first","function":{"name":"lookup","arguments":"{\"id\":1,\"key\":{\"apiKey\":\"hidden-api-key\"}}"}}]},
		{"role":"tool","tool_call_id":"first","content":"hidden-tool-result"},
		{"role":"user","content":[{"type":"text","text":"识别图片"},{"type":"image_url","image_url":{"url":"hidden-image"}}]},
		{"role":"user","content":"{\"draft\":{\"id\":9007199254740993,\"name\":\"Lee\",\"password\":\"hidden-password\"},\"attachmentText\":\"hidden-extract\"}"}
	]}`
	req := modelRequest(t, body)
	capture := newExchange(req)
	if raw, err := io.ReadAll(req.Body); err != nil || string(raw) != body {
		t.Fatal("capture consumed or changed the request body")
	}
	capture.consume([]byte(`{"choices":[{"message":{"role":"assistant","reasoning_content":"hidden-reasoning","content":"回复"},"finish_reason":"stop"}]}`))
	got := capture.result()
	if got.Partial || len(got.Request) != 6 || len(got.Response) != 1 || got.Response[0].Content != "回复" {
		t.Fatal("missing message or wrong order")
	}
	for i, msg := range got.Request {
		if !msg.Redacted {
			t.Fatalf("request message %d is missing the redaction marker", i)
		}
	}
	if strings.TrimSpace(got.Request[1].Content) != "问题" || got.Request[4].Content != "识别图片" ||
		got.Request[3].ToolCallID != "first" || got.Request[2].ToolCalls[0].Name != "lookup" ||
		!strings.Contains(got.Request[2].ToolCalls[0].Arguments, `"id":1`) ||
		!strings.Contains(got.Request[5].Content, `"id":9007199254740993`) {
		t.Fatal("lost visible message data or changed numeric precision")
	}
	if raw, err := json.Marshal(got); err != nil || strings.Contains(string(raw), "hidden-") {
		t.Fatal("sensitive request or response data reached the file projection")
	}
}

func TestExchangeReassemblesStreamBeforeRedaction(t *testing.T) {
	capture := newExchange(modelRequest(t, `{"messages":[{"role":"user","content":"query"}]}`))
	body := usageBody{stream: true, statusCode: 200, capture: capture}
	for _, chunk := range []string{
		`{"choices":[{"index":0,"delta":{"role":"assistant","content":"调","tool_calls":[{"index":0,"id":"a","function":{"name":"get_","arguments":"{\"pass"}}]}}]}`,
		`{"choices":[{"index":0,"delta":{"content":"用","tool_calls":[{"index":1,"id":"b","function":{"name":"list","arguments":"{}"}},{"index":0,"function":{"name":"item","arguments":"word\":\"hidden-password\",\"id\":17}"}}]}}]}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
		`{"choices":[],"usage":{"total_tokens":50}}`,
	} {
		frame := []byte("data: " + chunk + "\n\n")
		for len(frame) != 0 {
			n := min(len(frame), 7)
			body.consume(frame[:n])
			frame = frame[n:]
		}
	}
	got := capture.result()
	if got.Partial || len(got.Response) != 1 {
		t.Fatal("stream did not produce one complete reply")
	}
	msg := got.Response[0]
	if msg.Content != "调用" || !msg.Redacted || len(msg.ToolCalls) != 2 ||
		msg.ToolCalls[0].Name != "get_item" || msg.ToolCalls[0].ID != "a" ||
		!strings.Contains(msg.ToolCalls[0].Arguments, `"id":17`) || strings.Contains(msg.ToolCalls[0].Arguments, "hidden-password") ||
		msg.ToolCalls[1].Name != "list" || msg.ToolCalls[1].ID != "b" {
		t.Fatal("tool deltas were not reassembled and redacted by index")
	}
}

func TestExchangeRedactsCredentials(t *testing.T) {
	for _, text := range []string{
		"密钥：hidden-value", "Bearer hidden-value", "Authorization: Basic hidden-value",
		"password='hidden-value'", "api_key=hidden-value", "sk-hidden-value",
		`{"values":[{"field":"password","value":"hidden-value"},{"accessToken":"hidden-value"}]}`,
	} {
		if strings.Contains(visibleText(text), "hidden-value") {
			t.Error("plaintext credential reached the file projection")
		}
	}
}

func TestExchangeUnavailableAndIncompleteData(t *testing.T) {
	req := modelRequest(t, `{"messages":[{"role":"user","content":"hello"}]}`)
	req.GetBody = nil
	capture := newExchange(req)
	body := usageBody{statusCode: 200, capture: capture}
	body.parse([]byte(`{"error":{"message":"private error"},"choices":[{"message":{"content":"hidden error"}}]}`))
	body = usageBody{statusCode: 400, capture: capture}
	body.parse([]byte(`{"choices":[{"message":{"content":"hidden error"}}]}`))
	if got := capture.result(); !got.Partial || got.Request == nil || got.Response == nil || len(got.Request)+len(got.Response) != 0 {
		t.Fatal("an unavailable request or upstream error must not fabricate messages")
	}
	large := modelRequest(t, strings.Repeat(" ", maxJSON+1))
	capture = newExchange(large)
	capture.consume([]byte(`{"choices":[{"delta":{"content":"begun"}}]}`))
	capture.consume(make([]byte, maxJSON))
	if got := capture.result(); !got.Partial || len(got.Request) != 0 || len(got.Response) != 1 || got.Response[0].Content != "begun" {
		t.Fatal("over-size or interrupted capture must be marked partial")
	}
}
