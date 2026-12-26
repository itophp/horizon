package usage

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
)

func TestUsageStreamStoresOneTerminalRecord(t *testing.T) {
	const stream = "data: {\"usage\":{\"prompt_tokens\":8,\"completion_tokens\":3,\"total_tokens\":11}}\n\n" +
		"data: {\"usage\":{\"prompt_tokens\":8,\"completion_tokens\":4,\"total_tokens\":12,\"completion_tokens_details\":{\"reasoning_tokens\":1}}}\n\n" +
		"data: [DONE]\n\n"
	count := 0
	body := &usageBody{ReadCloser: io.NopCloser(strings.NewReader(stream)), ctx: t.Context(), stream: true, statusCode: 200, finish: func(status string, code int, c counters) {
		count++
		if status != "succeeded" || code != 200 || !c.total.Valid || c.total.Int64 != 12 || c.reasoning.Int64 != 1 {
			t.Fatalf("unexpected terminal record: %s %d %+v", status, code, c)
		}
	}}
	var b strings.Builder
	p := make([]byte, 7)
	for {
		n, err := body.Read(p)
		b.Write(p[:n])
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := body.Close(); err != nil {
		t.Fatal(err)
	}
	if count != 1 || b.String() != stream {
		t.Fatalf("records=%d; payload changed=%t", count, b.String() != stream)
	}
}

func TestUsageChatDecoderClosesWithoutEOF(t *testing.T) {
	for _, tc := range []struct {
		name, payload, want string
	}{
		{"complete", `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}],"usage":{"total_tokens":12}}`, "succeeded"},
		{"provider error", `{"error":{"type":"upstream"}}`, "failed"},
		{"truncated", `{"choices":[{`, "incomplete"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var status string
			body := &usageBody{ReadCloser: io.NopCloser(strings.NewReader(tc.payload)), ctx: t.Context(), statusCode: 200, finish: func(s string, _ int, c counters) {
				status = s
				if tc.want == "succeeded" && (!c.total.Valid || c.total.Int64 != 12) {
					t.Error("missing reported tokens")
				}
			}}
			if tc.want == "incomplete" {
				if _, err := body.Read(make([]byte, len(tc.payload))); err != nil {
					t.Fatal(err)
				}
			} else if err := json.NewDecoder(body).Decode(&json.RawMessage{}); err != nil {
				t.Fatal(err)
			}
			if err := body.Close(); err != nil {
				t.Fatal(err)
			}
			if status != tc.want {
				t.Fatalf("status = %q, want %q", status, tc.want)
			}
		})
	}
}

func TestUsageMissingAndCancelledAreIndependent(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	body := &usageBody{ReadCloser: io.NopCloser(strings.NewReader("")), ctx: ctx, stream: true, statusCode: 200, finish: func(status string, _ int, c counters) {
		if status != "cancelled" || c.total.Valid {
			t.Fatalf("expected cancelled with unknown tokens: %s %+v", status, c)
		}
	}}
	cancel()
	if err := body.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestUsageBucketCalendarBoundaries(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	from := time.Date(2026, 3, 8, 0, 0, 0, 0, zone)
	for _, tc := range []struct {
		grain string
		to    time.Time
		want  int
	}{
		{"hour", from.AddDate(0, 0, 1), 23}, {"day", from.AddDate(0, 0, 1), 1},
		{"week", from.AddDate(0, 0, 2), 2}, {"month", from.AddDate(0, 1, 0), 2},
	} {
		seq, err := timeBuckets(from, tc.to, zone, tc.grain)
		if err != nil || len(seq) != tc.want {
			t.Fatalf("%s: %v %v", tc.grain, seq, err)
		}
	}
}
