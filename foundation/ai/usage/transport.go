// Package usage records provider usage independently of the business run.
package usage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

type Attribution struct {
	Agent, Version, Origin, Scene, RunRef, SessionRef string
	AgentSource, Purpose                              string
}

type attributionKey struct{}
type recorderKey struct{}
type exchangeKey struct{}

// WithExchangeRecording creates one scope per agent. Its model and tool
// dispatchers share this context. Sibling agents must have independent scopes.
func WithExchangeRecording(ctx context.Context, core *governance.Core) context.Context {
	return context.WithValue(ctx, exchangeKey{}, &exchangeRecording{core: core})
}

// WithoutExchangeRecording keeps nested Gateway executors from inheriting
// the caller's private exchange. It leaves attribution and metering intact.
func WithoutExchangeRecording(ctx context.Context) context.Context {
	return context.WithValue(ctx, exchangeKey{}, (*exchangeRecording)(nil))
}

func WithAttribution(ctx context.Context, value Attribution) context.Context {
	return context.WithValue(ctx, attributionKey{}, value)
}

func WithRecorder(ctx context.Context, q *dbgen.Queries) context.Context {
	if q == nil {
		return ctx
	}
	return context.WithValue(ctx, recorderKey{}, q)
}

// Instrument clones the client, preserving its transport and redirect policy.
// Usage is recorded per outbound request, including requests made by SDK retries.
func Instrument(client *http.Client, provider, model, configuration string, fallback context.Context) *http.Client {
	copy := *client
	base := copy.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	copy.Transport = &transport{base: base, provider: provider, model: model, configuration: configuration, fallback: fallback}
	return &copy
}

type transport struct {
	base                           http.RoundTripper
	fallback                       context.Context
	provider, model, configuration string
}

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	q, _ := ctx.Value(recorderKey{}).(*dbgen.Queries)
	if q == nil {
		q, _ = t.fallback.Value(recorderKey{}).(*dbgen.Queries)
	}
	p, err := identity.Current(ctx)
	if err != nil {
		p, err = identity.Current(t.fallback)
	}
	if q == nil || err != nil || p == nil || p.Account == nil || p.Account.ID <= 0 || req.Method != http.MethodPost {
		return t.base.RoundTrip(req)
	}
	attr, ok := ctx.Value(attributionKey{}).(Attribution)
	if !ok {
		attr, _ = t.fallback.Value(attributionKey{}).(Attribution)
	}
	meta, ok := gateway.CurrentInvocation(ctx)
	if !ok {
		meta, _ = gateway.CurrentInvocation(t.fallback)
	}
	id := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	if attr.Origin == "" {
		attr.Origin = string(meta.Origin)
	}
	if attr.Origin == "" {
		attr.Origin = "model"
	}
	if attr.RunRef == "" {
		if meta.InvocationID != "" {
			attr.RunRef = "invocation:" + meta.InvocationID
		} else {
			attr.RunRef = "request:" + id.String()
		}
	}
	if attr.Scene == "" {
		attr.Scene = meta.Capability
	}
	if attr.Purpose == "" {
		attr.Purpose = "generation"
	}
	if n, err := strconv.Atoi(req.Header.Get("X-Stainless-Retry-Count")); err == nil && n > 0 {
		attr.Purpose = "retry"
	}
	record := dbgen.AIModelUsageStartParams{
		AgentSource: attr.AgentSource, Purpose: attr.Purpose,
		ID: id, TenantID: p.TenantID, AccountID: p.Account.ID, DepartmentID: p.Account.DepartmentID,
		IdentityBindingID: p.IdentityBindingID, OrganizationID: p.ActingOrganization.OrganizationID, Portal: p.ActingOrganization.Portal, Agent: attr.Agent, AgentVersion: attr.Version, Origin: attr.Origin,
		Scene: attr.Scene, RunRef: attr.RunRef, SessionRef: attr.SessionRef, InvocationID: meta.InvocationID, Provider: t.provider, Model: t.model,
		ModelConfiguration: t.configuration, StartedAt: pgtype.Timestamptz{Time: time.Now(), Valid: true},
	}
	var capture *exchangeCapture
	var round *capabilityRound
	recording, _ := t.fallback.Value(exchangeKey{}).(*exchangeRecording)
	if recording != nil && recording.core != nil && recording.core.Options.AITraceDir != "" && p.MachineCredentialID() == "" &&
		(attr.Origin == "workbench" || attr.Origin == "component") {
		round = recording.begin(record)
		capture = newExchange(req)
		if n := len(capture.request); record.Purpose == "generation" && n > 0 && capture.request[n-1].Role == "tool" {
			record.Purpose = "continuation"
		}
	}
	write(ctx, func(ctx context.Context) error { return q.AIModelUsageStart(ctx, record) })
	finish := func(status string, code int, counts counters) {
		finishedAt := time.Now()
		if capture != nil {
			value := capture.result()
			value.Partial = value.Partial || status != "succeeded"
			recording.complete(round, value)
		}
		write(ctx, func(ctx context.Context) error {
			return q.AIModelUsageFinish(ctx, dbgen.AIModelUsageFinishParams{
				ID: id, TenantID: record.TenantID, AccountID: record.AccountID, DepartmentID: record.DepartmentID,
				IdentityBindingID: record.IdentityBindingID, OrganizationID: record.OrganizationID, Portal: record.Portal,
				AgentSource: record.AgentSource, Purpose: record.Purpose, Agent: record.Agent, AgentVersion: record.AgentVersion, Origin: record.Origin, Scene: record.Scene,
				RunRef: record.RunRef, SessionRef: record.SessionRef, InvocationID: record.InvocationID, Provider: record.Provider, Model: actualModel(counts.model, record.Model),
				ModelConfiguration: record.ModelConfiguration, StartedAt: record.StartedAt,
				Status: status, FinishedAt: pgtype.Timestamptz{Time: finishedAt, Valid: true},
				HttpStatus:  pgtype.Int4{Int32: int32(code), Valid: code > 0},
				InputTokens: counts.input, OutputTokens: counts.output, TotalTokens: counts.total,
				CachedTokens: counts.cached, ReasoningTokens: counts.reasoning,
			})
		})
	}
	response, err := t.base.RoundTrip(req)
	if err != nil {
		status := "failed"
		if ctx.Err() != nil {
			status = "cancelled"
		}
		finish(status, 0, counters{})
		return response, err
	}
	body := &usageBody{ReadCloser: response.Body, ctx: ctx, statusCode: response.StatusCode, finish: finish, capture: capture,
		stream: strings.Contains(response.Header.Get("Content-Type"), "text/event-stream")}
	response.Body = body
	return response, nil
}

func write(ctx context.Context, execute func(context.Context) error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 650*time.Millisecond)
	defer cancel()
	if err := execute(ctx); err != nil {
		// SQL errors may include values. Record only the telemetry failure.
		slog.Warn("model usage write failed")
	}
}

type counters struct {
	model                                   string
	input, output, total, cached, reasoning pgtype.Int8
}

type details struct {
	Cached    *int64 `json:"cached_tokens"`
	Reasoning *int64 `json:"reasoning_tokens"`
}

type providerUsage struct {
	Input             *int64  `json:"input_tokens"`
	Output            *int64  `json:"output_tokens"`
	Prompt            *int64  `json:"prompt_tokens"`
	Completion        *int64  `json:"completion_tokens"`
	Total             *int64  `json:"total_tokens"`
	InputDetails      details `json:"input_tokens_details"`
	OutputDetails     details `json:"output_tokens_details"`
	PromptDetails     details `json:"prompt_tokens_details"`
	CompletionDetails details `json:"completion_tokens_details"`
}

func actualModel(reported, configured string) string {
	if reported == "" {
		return configured
	}
	runes := []rune(reported)
	if len(runes) > 300 {
		return string(runes[:300])
	}
	return reported
}

func amount(value, alternate *int64) pgtype.Int8 {
	if value == nil {
		value = alternate
	}
	if value == nil || *value < 0 {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *value, Valid: true}
}

func (u providerUsage) counters() counters {
	c := counters{input: amount(u.Input, u.Prompt), output: amount(u.Output, u.Completion), total: amount(u.Total, nil),
		cached: amount(u.InputDetails.Cached, u.PromptDetails.Cached), reasoning: amount(u.OutputDetails.Reasoning, u.CompletionDetails.Reasoning)}
	if !c.total.Valid && c.input.Valid && c.output.Valid && c.input.Int64 <= 1<<63-1-c.output.Int64 {
		c.total = pgtype.Int8{Int64: c.input.Int64 + c.output.Int64, Valid: true}
	}
	return c
}

const maxJSON = 4 << 20
const maxStreamLine = 512 << 10

type usageBody struct {
	model   string
	capture *exchangeCapture
	io.ReadCloser
	ctx                                    context.Context
	finish                                 func(string, int, counters)
	statusCode                             int
	stream, done, invalid, overflow, ended bool
	buf                                    []byte
	counts                                 counters
	mu                                     sync.Mutex
}

func (b *usageBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.ended {
		b.consume(p[:n])
		if err != nil {
			b.finalize(errors.Is(err, io.EOF))
		}
	}
	return n, err
}

func (b *usageBody) Close() error {
	err := b.ReadCloser.Close()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.finalize(false)
	return err
}

func (b *usageBody) consume(payload []byte) {
	if !b.stream {
		if !b.overflow && len(b.buf)+len(payload) <= maxJSON {
			b.buf = append(b.buf, payload...)
		} else {
			b.overflow, b.buf = true, nil
			if b.capture != nil {
				b.capture.partial = true
			}
		}
		return
	}
	for len(payload) > 0 {
		line, rest, end := bytes.Cut(payload, []byte("\n"))
		if !b.overflow && len(b.buf)+len(line) <= maxStreamLine {
			b.buf = append(b.buf, line...)
		} else {
			b.overflow, b.buf = true, nil
			if b.capture != nil {
				b.capture.partial = true
			}
		}
		if !end {
			return
		}
		if !b.overflow {
			if data, ok := bytes.CutPrefix(bytes.TrimSpace(b.buf), []byte("data:")); ok {
				b.parse(bytes.TrimSpace(data))
			}
		}
		b.buf, b.overflow = b.buf[:0], false
		payload = rest
	}
}

func (b *usageBody) parse(payload []byte) {
	if bytes.Equal(payload, []byte("[DONE]")) {
		b.done = true
		return
	}
	var envelope struct {
		Usage   *providerUsage  `json:"usage"`
		Type    string          `json:"type"`
		Model   string          `json:"model"`
		Status  string          `json:"status"`
		Error   json.RawMessage `json:"error"`
		Choices []struct {
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Response *struct {
			Usage *providerUsage `json:"usage"`
			Model string         `json:"model"`
		} `json:"response"`
	}
	if json.Unmarshal(payload, &envelope) != nil {
		if b.capture != nil {
			b.capture.partial = true
		}
		return
	}
	if envelope.Model != "" {
		b.model = envelope.Model
	}
	if envelope.Response != nil && envelope.Response.Model != "" {
		b.model = envelope.Response.Model
	}
	if envelope.Type == "response.completed" {
		b.done = true
	}
	// A chat SDK can decode a complete JSON value and close a chunked body
	// before reading EOF. A streaming choice still needs its terminal event.
	if !b.stream && len(envelope.Choices) > 0 && envelope.Choices[0].FinishReason != "" {
		b.done = true
	}
	if envelope.Type == "response.failed" || envelope.Type == "error" || envelope.Status == "failed" || (len(envelope.Error) > 0 && !bytes.Equal(envelope.Error, []byte("null"))) {
		b.invalid = true
	}
	if b.capture != nil && !b.invalid && b.statusCode >= 200 && b.statusCode < 300 {
		b.capture.consume(payload)
	}
	if envelope.Usage != nil {
		b.counts = envelope.Usage.counters()
	}
	if envelope.Response != nil && envelope.Response.Usage != nil {
		b.counts = envelope.Response.Usage.counters()
	}
}

func (b *usageBody) finalize(eof bool) {
	if b.ended {
		return
	}
	b.ended = true
	if !b.stream && !b.overflow {
		b.parse(b.buf)
	}
	b.buf = nil
	status := "incomplete"
	switch {
	case b.invalid || b.statusCode < 200 || b.statusCode > 299:
		status = "failed"
	case b.done || eof && !b.stream:
		status = "succeeded"
	case b.ctx.Err() != nil:
		status = "cancelled"
	}
	b.counts.model = b.model
	b.finish(status, b.statusCode, b.counts)
}

func WithPurpose(ctx context.Context, purpose string) context.Context {
	attr, _ := ctx.Value(attributionKey{}).(Attribution)
	attr.Purpose = purpose
	return WithAttribution(ctx, attr)
}

func WithAgentSource(ctx context.Context, source string) context.Context {
	attr, _ := ctx.Value(attributionKey{}).(Attribution)
	attr.AgentSource = source
	return WithAttribution(ctx, attr)
}

func WithOrigin(ctx context.Context, origin string) context.Context {
	attr, _ := ctx.Value(attributionKey{}).(Attribution)
	if attr.Origin == "" {
		attr.Origin = origin
	}
	return WithAttribution(ctx, attr)
}

func WithAgent(ctx context.Context, agent, version, origin string) context.Context {
	attr, _ := ctx.Value(attributionKey{}).(Attribution)
	attr.Agent, attr.Version, attr.Origin = agent, version, origin
	return WithAttribution(ctx, attr)
}

func WithRun(ctx context.Context, agent, version, scene, run, session string) context.Context {
	attr, _ := ctx.Value(attributionKey{}).(Attribution)
	attr.Agent, attr.Version, attr.Scene, attr.RunRef, attr.SessionRef = agent, version, scene, run, session
	return WithAttribution(ctx, attr)
}
