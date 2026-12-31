package usage

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

func recordingContext(t *testing.T) context.Context {
	t.Helper()
	p := &identity.Principal{
		TenantID: "tenant", Account: &genidentity.AccountRecord{ID: 10, DepartmentID: 20}, IdentityBindingID: "binding",
		ActingOrganization: identity.OrganizationContext{OrganizationID: 30, Portal: "portal"},
	}
	core := &governance.Core{Options: governance.Options{AITraceDir: t.TempDir(), EncryptionKey: make([]byte, 32)}}
	return WithExchangeRecording(identity.WithPrincipal(t.Context(), p), core)
}

func startCallRound(ctx context.Context, ids ...string) dbgen.AiModelUsage {
	s := ctx.Value(exchangeKey{}).(*exchangeRecording)
	row := dbgen.AIModelUsageStartParams{
		ID: pgtype.UUID{Bytes: uuid.New(), Valid: true}, StartedAt: timestamp(time.Now()),
		TenantID: "tenant", AccountID: 10, DepartmentID: 20, IdentityBindingID: "binding", OrganizationID: 30, Portal: "portal",
	}
	round := s.begin(row)
	message := exchangeMessage{Role: "assistant", Content: "reply"}
	for _, id := range ids {
		message.ToolCalls = append(message.ToolCalls, exchangeCall{ID: id, Name: "item_read"})
	}
	s.complete(round, exchange{Request: []exchangeMessage{{Role: "user", Content: "request"}}, Response: []exchangeMessage{message}})
	return dbgen.AiModelUsage{ID: row.ID, StartedAt: row.StartedAt, TenantID: row.TenantID, AccountID: row.AccountID,
		DepartmentID: row.DepartmentID, IdentityBindingID: row.IdentityBindingID, OrganizationID: row.OrganizationID, Portal: row.Portal}
}

func readCallRound(t *testing.T, ctx context.Context, row dbgen.AiModelUsage) *exchange {
	t.Helper()
	s := ctx.Value(exchangeKey{}).(*exchangeRecording)
	v, status, err := loadExchange(s.core, row)
	if err != nil || status != "available" {
		t.Fatalf("reading receipt: %v %s", err, status)
	}
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	schema := requestDetailSchema(contracts.Object(map[string]*contracts.Schema{})).Properties["trace"]
	if err := schema.ValidateValue(out); err != nil {
		t.Fatalf("request trace failed output validation: %v", err)
	}
	if _, ok := out["capabilityCalls"]; ok != (v.CapabilityCalls != nil) {
		t.Fatal("absent and empty receipts must remain distinct on the wire")
	}
	return v
}

func TestCapabilityCallsOrderedAndSealed(t *testing.T) {
	ctx := recordingContext(t)
	row := startCallRound(ctx, "one", "two")
	if v := readCallRound(t, ctx, row); v.CapabilityCalls != nil {
		t.Fatal("reported a count before the runner finished")
	}
	var wg sync.WaitGroup
	for _, id := range []string{"two", "one"} {
		wg.Go(func() {
			RecordCapability(CapabilityContext(ctx), CapabilityCall{
				Capability: "item.read", Version: "1.0.0", Status: "succeeded", DurationMs: 10, InvocationID: "receipt-" + id, ToolCallID: id,
				Input:  `{"id":9007199254740993,"nested":{"password":"hidden-input"}}`,
				Output: `{"name":"private-value","items":[{"reasoning_content":"hidden-thinking"},{"attachmentText":"hidden-document"},"Bearer hidden-token",{"systemPrompt":"hidden-instructions"},{"role":"developer","content":"hidden-message"}]}`,
			})
		})
	}
	wg.Wait()
	FinishCapabilities(ctx)
	v := readCallRound(t, ctx, row)
	if v.Partial || len(v.CapabilityCalls) != 2 || v.CapabilityCalls[0].InvocationID != "receipt-one" || v.CapabilityCalls[1].InvocationID != "receipt-two" {
		t.Fatal("parallel receipts were lost or reordered")
	}
	call := v.CapabilityCalls[0]
	if strings.Contains(call.Input+call.Output, "hidden-") || !strings.Contains(call.Input, "9007199254740993") ||
		!strings.Contains(call.Output, "private-value") || !json.Valid([]byte(call.Output)) {
		t.Fatal("expected only redacted public JSON without numeric precision loss")
	}
	core := ctx.Value(exchangeKey{}).(*exchangeRecording).core
	raw, err := os.ReadFile(filepath.Join(core.Options.AITraceDir, exchangeName(row.StartedAt.Time, row.ID.String())))
	if err != nil || !bytes.HasPrefix(raw, []byte("enc:v1:")) || bytes.Contains(raw, []byte("private-value")) {
		t.Fatal("receipt not sealed")
	}
	row.AccountID++
	if value, _, err := loadExchange(core, row); value != nil || err == nil {
		t.Fatal("another identity read a receipt")
	}
	row.StartedAt = timestamp(time.Now().Add(-exchangeRetention))
	if value, status, err := loadExchange(core, row); value != nil || status != "expired" || err != nil {
		t.Fatal("expired receipt accessible")
	}
}

func TestCapabilityCallsIsolateAgentsRoundsAndMissingReceipts(t *testing.T) {
	ctx := recordingContext(t)
	other := WithExchangeRecording(ctx, ctx.Value(exchangeKey{}).(*exchangeRecording).core)
	old := startCallRound(ctx, "same")
	late := CapabilityContext(ctx)
	branch := startCallRound(other, "same")
	next := startCallRound(ctx, "same")
	call := CapabilityCall{ToolCallID: "same", Capability: "item.read", Version: "1.0.0", Status: "failed", ErrorCode: "invalid"}
	RecordCapability(late, call)
	call.InvocationID = "branch"
	RecordCapability(CapabilityContext(other), call)
	call.InvocationID = "next"
	RecordCapability(CapabilityContext(ctx), call)
	FinishCapabilities(other)
	FinishCapabilities(ctx)
	if v := readCallRound(t, ctx, old); v.CapabilityCalls != nil || !v.Partial {
		t.Fatal("lost receipt reported as zero or routed to an older round")
	}
	for name, row := range map[string]dbgen.AiModelUsage{"next": next, "branch": branch} {
		v := readCallRound(t, ctx, row)
		if v.Partial || len(v.CapabilityCalls) != 1 || v.CapabilityCalls[0].InvocationID != name || v.CapabilityCalls[0].ErrorCode != "invalid" {
			t.Fatalf("receipt belongs to a different request: %s", name)
		}
	}
	zero := startCallRound(ctx)
	FinishCapabilities(ctx)
	if v := readCallRound(t, ctx, zero); v.CapabilityCalls == nil || len(v.CapabilityCalls) != 0 || v.Partial {
		t.Fatal("measured empty round must return an empty list")
	}
}

func TestCapabilityCallsRejectUnboundOrAmbiguousReceipts(t *testing.T) {
	for _, tc := range []struct {
		name, id, capability string
		ids                  []string
	}{
		{"empty", "", "item.read", []string{"id"}},
		{"unknown", "other", "item.read", []string{"id"}},
		{"duplicate", "id", "item.read", []string{"id", "id"}},
		{"wrong-tool", "id", "other.read", []string{"id"}},
		{"wrong-binding", "id", "item.read", []string{"id"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := recordingContext(t)
			row := startCallRound(ctx, tc.ids...)
			bound := CapabilityContext(ctx)
			if tc.name == "wrong-binding" {
				p, _ := identity.Current(ctx)
				other := *p
				other.IdentityBindingID = "different"
				bound = identity.WithPrincipal(bound, &other)
			}
			RecordCapability(bound, CapabilityCall{ToolCallID: tc.id, Capability: tc.capability, Output: `{"private":true}`})
			FinishCapabilities(ctx)
			if v := readCallRound(t, ctx, row); v.CapabilityCalls != nil || !v.Partial {
				t.Fatal("missing receipt fabricated a count or leaked content")
			}
		})
	}
}

func TestCapabilityCallsWriteFailureKeepsCountUnknown(t *testing.T) {
	ctx := recordingContext(t)
	row := startCallRound(ctx, "one")
	RecordCapability(CapabilityContext(ctx), CapabilityCall{Capability: "item.read", ToolCallID: "one"})
	s := ctx.Value(exchangeKey{}).(*exchangeRecording)
	tmp := filepath.Join(s.core.Options.AITraceDir, exchangeName(row.StartedAt.Time, row.ID.String())+".tmp")
	if err := os.WriteFile(tmp, nil, 0600); err != nil {
		t.Fatal(err)
	}
	FinishCapabilities(ctx)
	if v := readCallRound(t, ctx, row); v.CapabilityCalls != nil || v.Response[0].Content != "reply" {
		t.Fatal("failed receipt write lost the original exchange or reported zero")
	}
}

func TestCapabilityCallsPreserveReceiptsWithoutUnsafePayloads(t *testing.T) {
	ctx := recordingContext(t)
	row := startCallRound(ctx, "large", "invalid")
	outer := CapabilityContext(ctx)
	nested := WithoutExchangeRecording(outer)
	RecordCapability(CapabilityContext(nested), CapabilityCall{Capability: "item.read", ToolCallID: "large", InvocationID: "wrong-agent"})
	FinishCapabilities(nested)
	large := `{"private":"` + strings.Repeat("x", maxJSON) + `"}`
	RecordCapability(outer, CapabilityCall{
		Capability: "item.read", Version: "1.0.0", ToolCallID: "large", InvocationID: "outer",
		Input: large, Output: large, Status: "succeeded",
	})
	RecordCapability(CapabilityContext(ctx), CapabilityCall{
		Capability: "item.read", Version: "1.0.0", ToolCallID: "invalid", InvocationID: "bad",
		Input: `{"id":1} hidden`, Output: `"Bearer hidden-value"`, Status: "awaiting_approval", ApprovalID: 18,
	})
	FinishCapabilities(ctx)
	v := readCallRound(t, ctx, row)
	if !v.Partial || len(v.CapabilityCalls) != 2 {
		t.Fatal("unavailable payloads must not hide execution metadata")
	}
	first, second := v.CapabilityCalls[0], v.CapabilityCalls[1]
	if first.Input != `{"omitted":"input_too_large"}` || first.Output != `{"omitted":"result_too_large"}` ||
		first.Status != "succeeded" || first.InvocationID != "outer" ||
		second.Input != "null" || second.Output != `"[redacted]"` || second.ApprovalID != 18 {
		t.Fatal("unsafe data or unrelated invocation returned")
	}
}
