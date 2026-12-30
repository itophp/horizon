package usage

import (
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

type exchange struct {
	Request  []exchangeMessage `json:"request"`
	Response []exchangeMessage `json:"response"`
	Partial  bool              `json:"partial"`
	// nil means that execution was not measured. A measured zero is [].
	CapabilityCalls []CapabilityCall `json:"capabilityCalls,omitzero"`
}

type exchangeMessage struct {
	Role       string         `json:"role"`
	Content    string         `json:"content,omitempty"`
	ToolCallID string         `json:"toolCallId,omitempty"`
	ToolCalls  []exchangeCall `json:"toolCalls,omitempty"`
	Redacted   bool           `json:"redacted,omitempty"`
}

type exchangeCall struct {
	Name      string `json:"name"`
	ID        string `json:"id,omitempty"`
	Arguments string `json:"arguments,omitempty"`
}

// Only the public Chat Completions message fields are eligible. Never copy
// provider envelopes, headers, tool definitions or reasoning into the record.
type chatMessage struct {
	Role       string `json:"role"`
	Content    any    `json:"content"`
	ToolCallID string `json:"tool_call_id"`
	ToolCalls  []struct {
		Index    *int   `json:"index"`
		ID       string `json:"id"`
		Function struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		} `json:"function"`
	} `json:"tool_calls"`
}

type exchangeCapture struct {
	request  []exchangeMessage
	replies  map[int]*messageParts
	received int
	partial  bool
}

type messageParts struct {
	text     strings.Builder
	calls    map[int]*callParts
	redacted bool
	finished bool
}

type callParts struct {
	id, name, arguments strings.Builder
}

// Read a fresh copy of the SDK's byte buffer. Never drain or replace the
// request stream, even on an unsupported or over-size request.
func newExchange(req *http.Request) *exchangeCapture {
	c := &exchangeCapture{request: []exchangeMessage{}, replies: make(map[int]*messageParts), partial: true}
	if req.GetBody == nil || req.ContentLength > maxJSON {
		return c
	}
	body, err := req.GetBody()
	if err != nil {
		return c
	}
	raw, err := io.ReadAll(io.LimitReader(body, maxJSON+1))
	if closeErr := body.Close(); err != nil || closeErr != nil || len(raw) > maxJSON {
		return c
	}
	var request struct {
		Messages []chatMessage `json:"messages"`
	}
	if json.Unmarshal(raw, &request) != nil || len(request.Messages) == 0 {
		return c
	}
	c.partial = false
	for _, m := range request.Messages {
		var out exchangeMessage
		switch m.Role {
		case "system", "developer":
			out = exchangeMessage{Role: m.Role, Redacted: true}
		case "tool", "function":
			out = exchangeMessage{Role: m.Role, Redacted: true, ToolCallID: publicText(m.ToolCallID)}
		case "user", "assistant":
			var p messageParts
			p.append(m)
			out = c.project(m.Role, &p)
		default:
			c.partial = true
			continue
		}
		c.request = append(c.request, out)
	}
	return c
}

func (c *exchangeCapture) consume(payload []byte) {
	if len(payload) > maxJSON-c.received {
		c.partial, c.received = true, maxJSON
		return
	}
	c.received += len(payload)
	var response struct {
		Choices []struct {
			Index        int          `json:"index"`
			Message      *chatMessage `json:"message"`
			Delta        *chatMessage `json:"delta"`
			FinishReason string       `json:"finish_reason"`
		} `json:"choices"`
	}
	if json.Unmarshal(payload, &response) != nil {
		c.partial = true
		return
	}
	for _, choice := range response.Choices {
		msg := choice.Message
		if msg == nil {
			msg = choice.Delta
		}
		if msg == nil || (msg.Role != "" && msg.Role != "assistant") {
			c.partial = true
			continue
		}
		p := c.replies[choice.Index]
		if p == nil {
			p = &messageParts{}
			c.replies[choice.Index] = p
		}
		p.append(*msg)
		p.finished = choice.Message != nil || choice.FinishReason != ""
		if choice.FinishReason == "length" || choice.FinishReason == "content_filter" {
			c.partial = true
		}
	}
}

func (p *messageParts) append(msg chatMessage) {
	switch value := msg.Content.(type) {
	case string:
		p.text.WriteString(value)
	case []any:
		for _, part := range value {
			item, _ := part.(map[string]any)
			if text, ok := item["text"].(string); ok && item["type"] == "text" {
				p.text.WriteString(text)
			} else {
				p.redacted = true
			}
		}
	case nil:
	default:
		p.redacted = true
	}
	for i, call := range msg.ToolCalls {
		if call.Index != nil {
			i = *call.Index
		}
		if p.calls == nil {
			p.calls = make(map[int]*callParts)
		}
		if p.calls[i] == nil {
			p.calls[i] = &callParts{}
		}
		parts := p.calls[i]
		parts.id.WriteString(call.ID)
		parts.name.WriteString(call.Function.Name)
		parts.arguments.WriteString(call.Function.Arguments)
	}
}

// Redact only after stitching fragments together. A credential or a sensitive
// JSON field can span several SSE frames.
func (c *exchangeCapture) project(role string, p *messageParts) exchangeMessage {
	text := p.text.String()
	content := visibleText(text)
	out := exchangeMessage{Role: role, Content: content, Redacted: p.redacted || text != content}
	for _, i := range slices.Sorted(maps.Keys(p.calls)) {
		call := p.calls[i]
		name, id := publicText(call.name.String()), publicText(call.id.String())
		if name == "" {
			c.partial, out.Redacted = true, true
			continue
		}
		args := call.arguments.String()
		clean := visibleText(args)
		if args != "" && !json.Valid([]byte(args)) {
			c.partial, clean = true, ""
		}
		out.Redacted = out.Redacted || args != clean || id != call.id.String()
		out.ToolCalls = append(out.ToolCalls, exchangeCall{Name: name, ID: id, Arguments: clean})
	}
	return out
}

func (c *exchangeCapture) result() exchange {
	replies := []exchangeMessage{}
	for _, index := range slices.Sorted(maps.Keys(c.replies)) {
		p := c.replies[index]
		if p.text.Len() == 0 && len(p.calls) == 0 {
			c.partial = true
			continue
		}
		c.partial = c.partial || !p.finished
		replies = append(replies, c.project("assistant", p))
	}
	return exchange{Request: c.request, Response: replies, Partial: c.partial || len(replies) == 0}
}

const credentialKey = `(?:authorization|cookie|password|passwd|passphrase|secret|token|(?:api|private|secret|access)[-_ ]?key|credentials?|otp|(?:verification|pass|one[-_ ]?time)[-_ ]?code|密码|口令|密钥|验证码|令牌)`

var (
	privateField = regexp.MustCompile(`(?i)(?:` + credentialKey + `|attachments?(?:_?text)?|image[-_ ]?url|base64|reasoning(?:_?content)?|thinking|(?:system|developer)[-_ ]?(?:prompts?|instructions?|messages?))$`)
	privateText  = regexp.MustCompile(`(?i)` + credentialKey + `["']?\s*(?:[=:：是为]|is\s)|\b(?:bearer|basic)\s+\S+|\b(?:sk-|ghp_|github_pat_)\S+|\beyJ[\w-]+\.[\w-]+\.[\w-]+|-----BEGIN [^-]*PRIVATE KEY|data:[^,\s]*;base64,|://[^/\s]+:[^/\s]+@|<think>|<attached_document>`)
)

func publicText(s string) string {
	if privateText.MatchString(s) {
		return ""
	}
	return s
}

func visibleText(text string) string {
	if prefix, _, ok := strings.Cut(text, "<attached_document>"); ok {
		text = strings.TrimSuffix(prefix, "\n\n")
	}
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, "[") {
		return publicText(text)
	}
	var value any
	decoder := json.NewDecoder(strings.NewReader(trimmed))
	decoder.UseNumber()
	if decoder.Decode(&value) != nil || decoder.InputOffset() != int64(len(trimmed)) {
		return publicText(text)
	}
	if !redactFields(value) {
		return text
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(raw)
}

func redactFields(value any) bool {
	changed := false
	switch data := value.(type) {
	case map[string]any:
		field, _ := data["field"].(string)
		role, _ := data["role"].(string)
		protected := strings.EqualFold(role, "system") || strings.EqualFold(role, "developer")
		for key, item := range data {
			text, _ := item.(string)
			if (protected && key == "content") || privateField.MatchString(key) || (key == "value" && privateField.MatchString(field)) || privateText.MatchString(text) {
				data[key] = "[redacted]"
				changed = true
			} else if redactFields(item) {
				changed = true
			}
		}
	case []any:
		for i, item := range data {
			if text, ok := item.(string); ok && privateText.MatchString(text) {
				data[i] = "[redacted]"
				changed = true
			} else if redactFields(item) {
				changed = true
			}
		}
	}
	return changed
}
