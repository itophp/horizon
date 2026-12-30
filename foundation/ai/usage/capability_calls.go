package usage

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"time"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

// CapabilityCall is a Gateway receipt, not a model's proposed tool call.
// The adapter projects protected fields before passing the JSON strings here.
type CapabilityCall struct {
	Capability   string `json:"capability"`
	Version      string `json:"version"`
	Status       string `json:"status"`
	DurationMs   int64  `json:"durationMs"`
	Input        string `json:"input"`
	Output       string `json:"output"`
	InvocationID string `json:"invocationId,omitempty"`
	ErrorCode    string `json:"errorCode,omitempty"`
	ApprovalID   int64  `json:"approvalId,omitempty"`
	ToolCallID   string `json:"toolCallId,omitempty"`
}

type exchangeRecording struct {
	core   *governance.Core
	mu     sync.Mutex
	active *capabilityRound
}

type capabilityRound struct {
	row        dbgen.AIModelUsageStartParams
	value      *exchange
	calls      map[string]CapabilityCall
	pending    int
	incomplete bool
}

type receiptKey struct{}

type capabilityDispatch struct {
	round *capabilityRound
	done  bool
}

func (s *exchangeRecording) begin(row dbgen.AIModelUsageStartParams) *capabilityRound {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.finish()
	s.active = &capabilityRound{row: row}
	return s.active
}

func (s *exchangeRecording) complete(r *capabilityRound, value exchange) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Persist the model messages before any action. Until the runner settles,
	// a proposed tool call is neither evidence of execution nor a measured zero.
	if err := saveExchange(s.core, r.row, value); err != nil {
		slog.Error("AI exchange write failed", "request_id", r.row.ID.String())
		return
	}
	r.value = &value
}

func (r *capabilityRound) owns(ctx context.Context) bool {
	p, err := identity.Current(ctx)
	return err == nil && p.MachineCredentialID() == "" && p.TenantID == r.row.TenantID &&
		p.Account.ID == r.row.AccountID && p.Account.DepartmentID == r.row.DepartmentID &&
		p.IdentityBindingID == r.row.IdentityBindingID && p.ActingOrganization.OrganizationID == r.row.OrganizationID &&
		p.ActingOrganization.Portal == r.row.Portal
}

// CapabilityContext pins the current request before Gateway dispatch. Providers
// may reuse tool IDs in the next turn, and several tools can finish concurrently.
func CapabilityContext(ctx context.Context) context.Context {
	s, _ := ctx.Value(exchangeKey{}).(*exchangeRecording)
	if s == nil {
		return ctx
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active == nil || !s.active.owns(ctx) {
		return ctx
	}
	s.active.pending++
	return context.WithValue(ctx, receiptKey{}, &capabilityDispatch{round: s.active})
}

// RecordCapability only observes the completed call. No storage failure can
// change its business outcome or cause Gateway to repeat the invocation.
func RecordCapability(ctx context.Context, call CapabilityCall) {
	s, _ := ctx.Value(exchangeKey{}).(*exchangeRecording)
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.active
	if r == nil || !r.owns(ctx) {
		return
	}
	dispatch, _ := ctx.Value(receiptKey{}).(*capabilityDispatch)
	if dispatch == nil {
		r.incomplete = true
		return
	}
	if dispatch.round != r || dispatch.done {
		return
	}
	dispatch.done = true
	r.pending--
	if call.ToolCallID == "" || publicText(call.ToolCallID) == "" {
		r.incomplete = true
		return
	}
	if r.calls == nil {
		r.calls = make(map[string]CapabilityCall)
	}
	if _, duplicate := r.calls[call.ToolCallID]; duplicate {
		r.incomplete = true
		return
	}
	call.Input = r.capabilityJSON(call.Input, "input_too_large")
	call.Output = r.capabilityJSON(call.Output, "result_too_large")
	r.calls[call.ToolCallID] = call
}

// Never truncate arbitrary JSON. A cut could retain a secret while losing
// the surrounding key that the redaction pass needs to identify it.
func (r *capabilityRound) capabilityJSON(raw, overLimit string) string {
	if len(raw) > maxJSON {
		r.incomplete = true
		return `{"omitted":"` + overLimit + `"}`
	}
	if raw == "" {
		return "null"
	}
	var value any
	raw = strings.TrimSpace(raw)
	d := json.NewDecoder(strings.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&value); err != nil || d.InputOffset() != int64(len(raw)) {
		r.incomplete = true
		return "null"
	}
	if text, ok := value.(string); ok && publicText(text) != text {
		return `"[redacted]"`
	}
	redactFields(value)
	clean, err := json.Marshal(value)
	if err != nil {
		r.incomplete = true
		return "null"
	}
	return string(clean)
}

// FinishCapabilities also handles the last round, which may terminate at a
// tool call without a subsequent model request.
func FinishCapabilities(ctx context.Context) {
	if s, _ := ctx.Value(exchangeKey{}).(*exchangeRecording); s != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.active != nil && s.active.owns(ctx) {
			s.finish()
		}
	}
}

// Caller holds s.mu. Only exact, unambiguous IDs from this response can own
// receipts. Persist in model order, independent of parallel completion order.
func (s *exchangeRecording) finish() {
	r := s.active
	s.active = nil
	if r == nil || r.value == nil || !time.Now().Before(r.row.StartedAt.Time.Add(exchangeRetention)) {
		return
	}
	value := r.value
	counts := map[string]int{}
	for _, reply := range value.Response {
		for _, proposed := range reply.ToolCalls {
			counts[proposed.ID]++
		}
	}
	for _, reply := range value.Response {
		for _, proposed := range reply.ToolCalls {
			call, ok := r.calls[proposed.ID]
			if ok && counts[proposed.ID] == 1 && (contracts.Definition{Name: call.Capability}).ToolName() == proposed.Name {
				value.CapabilityCalls = append(value.CapabilityCalls, call)
			}
		}
	}
	value.Partial = value.Partial || r.incomplete || r.pending != 0 || len(value.CapabilityCalls) != len(r.calls)
	if !value.Partial && len(value.CapabilityCalls) == 0 {
		value.CapabilityCalls = []CapabilityCall{}
	}
	if err := saveExchange(s.core, r.row, *value); err != nil {
		slog.Error("AI capability receipt write failed", "request_id", r.row.ID.String())
	}
}
