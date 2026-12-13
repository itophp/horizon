package main

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode"
)

var (
	terminalEscape = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\|$))`)
	connectionURL  = regexp.MustCompile(`(?i)\b(?:postgres(?:ql)?|rediss?)://[^\s"']+`)
	urlUserInfo    = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://)[^/\s"'@]+@`)
	privateHeader  = regexp.MustCompile(`(?i)(\b(?:authorization|(?:set-)?cookie)["']?\s*[:=]\s*)[^\r\n]+`)
	bearerToken    = regexp.MustCompile(`(?i)(\b(?:bearer|basic)\s+)[^\s"',;]+`)
	privateField   = regexp.MustCompile(`(?i)(\b[\w-]*(?:token|secret|password|passwd|passphrase|api[-_]?key|access[-_]?key|private[-_]?key|database_url|redis_url)["']?\s*[:=]\s*)(?:"(?:\\.|[^"\\])*"|'[^']*'|\S+)`)
)

// Both logs and CLI diagnostics can carry credentials in nested error text.
// Preserve line breaks for joined CLI errors, but strip terminal instructions.
func redact(s string) string {
	s = terminalEscape.ReplaceAllString(s, "")
	s = strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
			return -1
		}
		return r
	}, s)
	s = privateHeader.ReplaceAllString(s, "${1}[redacted]")
	s = bearerToken.ReplaceAllString(s, "${1}[redacted]")
	s = privateField.ReplaceAllString(s, "${1}[redacted]")
	s = connectionURL.ReplaceAllString(s, "[redacted]")
	return urlUserInfo.ReplaceAllString(s, "${1}[redacted]@")
}

// Only expose known diagnostic fields from API slog records. Compiler and
// Vite output is plain text and travels through the same redaction path.
type logLine struct {
	Service   string      `json:"service"`
	Time      string      `json:"time,omitempty"`
	Level     string      `json:"level,omitempty"`
	Message   string      `json:"message"`
	Error     string      `json:"error,omitempty"`
	Address   string      `json:"address,omitempty"`
	Code      string      `json:"code,omitempty"`
	RequestID string      `json:"request_id,omitempty"`
	Method    string      `json:"method,omitempty"`
	Duration  json.Number `json:"duration_ms,omitempty"`
}

func parseLogLine(line string) logLine {
	if !strings.HasPrefix(strings.TrimSpace(line), "{") {
		return logLine{Message: line}
	}
	// A non-string attribute (e.g. a structured error) must not cause the
	// entire record, including unlisted fields, to be printed as plain text.
	var fields map[string]any
	decoder := json.NewDecoder(strings.NewReader(line))
	decoder.UseNumber()
	if err := decoder.Decode(&fields); err != nil {
		return logLine{Message: line}
	}
	if _, ok := fields["msg"]; !ok {
		return logLine{Message: line}
	}
	var entry logLine
	entry.Message, _ = fields["msg"].(string)
	entry.Time, _ = fields["time"].(string)
	entry.Level, _ = fields["level"].(string)
	entry.Error, _ = fields["error"].(string)
	entry.Address, _ = fields["address"].(string)
	entry.Code, _ = fields["code"].(string)
	if code, ok := fields["code"].(json.Number); ok {
		entry.Code = code.String()
	}
	entry.RequestID, _ = fields["request_id"].(string)
	entry.Method, _ = fields["method"].(string)
	entry.Duration, _ = fields["duration_ms"].(json.Number)
	return entry
}

func writeLogLine(out output, name, line string) error {
	entry := parseLogLine(line)
	entry.Service = name
	for _, field := range []*string{&entry.Time, &entry.Level, &entry.Message, &entry.Error, &entry.Address, &entry.Code, &entry.RequestID, &entry.Method} {
		if *field != "" {
			*field = strings.ReplaceAll(redact(*field), "\n", " ")
		}
	}
	if out.json {
		return json.NewEncoder(out.stdout).Encode(entry)
	}
	var text strings.Builder
	fmt.Fprintf(&text, "%s ", out.style("36", "["+name+"]"))
	if t, err := time.Parse(time.RFC3339Nano, entry.Time); err == nil {
		text.WriteString(t.Local().Format("15:04:05") + " ")
	}
	if entry.Level != "" {
		text.WriteString(entry.Level + " ")
	}
	text.WriteString(entry.Message)
	if entry.Error != "" {
		text.WriteString(": " + entry.Error)
	}
	if entry.Address != "" {
		text.WriteString(" address=" + entry.Address)
	}
	if entry.Code != "" {
		text.WriteString(" code=" + entry.Code)
	}
	if entry.Method != "" {
		text.WriteString(" " + entry.Method)
	}
	if entry.Duration != "" {
		fmt.Fprintf(&text, " %sms", entry.Duration)
	}
	if entry.RequestID != "" {
		text.WriteString(" request_id=" + entry.RequestID)
	}
	text.WriteByte('\n')
	_, err := io.WriteString(out.stdout, text.String())
	return err
}
