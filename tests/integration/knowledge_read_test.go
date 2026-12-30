//go:build integration

package tests

import (
	"strings"
	"testing"

	gencapability "horizon/foundation/gen/capability"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

func TestKnowledgeAgentReadAndUpdateScope(t *testing.T) {
	h := newProjectHarness(t)
	reader := h.account(t, "kb-scope-reader", "knowledge.read", "knowledge.query")
	q := dbgen.New(h.pool)
	text := strings.Repeat("资料", 1000)
	var id int64
	for range 11 {
		var err error
		id, err = q.KBCreateDocument(t.Context(), dbgen.KBCreateDocumentParams{
			TenantID: "tenant-a", CreatedBy: h.root.id, Title: "Read test", Content: text, Source: "manual", Chunks: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, origin := range []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent} {
		invoke := func(name string, input map[string]any) *contracts.Result {
			t.Helper()
			r, err := h.callWith(t, reader, name, input, "", origin)
			return succeeded(t, r, err)
		}
		page := decodePayload[struct {
			Documents    []struct{ ID int64 }
			NextBeforeID int64
		}](t, invoke("knowledge.query", map[string]any{"keyword": "Read test", "limit": 10}).Data)
		if len(page.Documents) != 10 || page.Documents[0].ID != id || page.NextBeforeID != page.Documents[9].ID {
			t.Fatalf("%s changed the explicit page size or cursor", origin)
		}
		type doc struct {
			Content    string
			NextOffset int
		}
		read := func(input map[string]any) doc {
			input["id"] = id
			return decodePayload[doc](t, invoke("knowledge.read", input).Data)
		}
		full := read(map[string]any{})
		first := read(map[string]any{"offset": 0})
		last := read(map[string]any{"offset": first.NextOffset})
		if full.Content != text || full.NextOffset != 0 || first.NextOffset != 1500 || first.Content+last.Content != text || last.NextOffset != 0 {
			t.Fatalf("%s returned incomplete text or a broken cursor", origin)
		}
		update := map[string]any{"id": id, "expectedVersion": "obsolete", "content": "stale"}
		res, err := h.callWith(t, reader, "knowledge.update", update, "deny-"+string(origin), origin)
		rejected(t, res, err, "forbidden")
		res, err = h.callWith(t, h.root, "knowledge.update", update, "conflict-"+string(origin), origin)
		rejected(t, res, err, "conflict")
	}
}

func TestKnowledgeDocumentQueryAndRead(t *testing.T) {
	handler, pool, admin := iamFixture(t)
	root := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	other, err := identity.Bootstrap(t.Context(), pool, "tenant-b", "other-admin", "TestOnly!2026Secure")
	if err != nil {
		t.Fatal(err)
	}
	q := dbgen.New(pool)
	add := func(tenant string, owner int64, title, content string) int64 {
		t.Helper()
		id, err := q.KBCreateDocument(t.Context(), dbgen.KBCreateDocumentParams{
			TenantID: tenant, CreatedBy: owner, Title: title, Content: content, Source: "manual", Chunks: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	titleMatch := add("tenant-a", admin.ID, "VPN description", "Setup information")
	content := "Internal notes about Vpn availability\nOnly 50% of sites are enabled."
	bodyMatch := add("tenant-a", admin.ID, "Network policy", content)
	foreign := add("tenant-b", other.ID, "VPN procedures", "Another workspace's notes")
	add("tenant-a", admin.ID, "Office hours", "The office opens at eight.")

	for _, username := range []string{"knowledge-reader", "no-knowledge"} {
		account := decodeData[genidentity.AccountRecord](t, root.invoke(t, "identity.account.create", map[string]any{
			"username": username, "fullName": username, "initialStatus": "active", "password": "TestOnly!2026Secure",
		}, true))
		grants := []*genidentity.PermissionGrant{{Permission: "assistant:use", Effect: "allow", Scope: "ALL"}}
		if username == "knowledge-reader" {
			grants = append(grants,
				&genidentity.PermissionGrant{Permission: "knowledge.query", Effect: "allow", Scope: "ALL"},
				&genidentity.PermissionGrant{Permission: "knowledge.read", Effect: "allow", Scope: "ALL"},
			)
		}
		seedTenantRole(t, pool, "tenant-a", username, admin.ID, account.ID, grants)
	}
	reader := loginIAM(t, handler, "knowledge-reader")
	restricted := loginIAM(t, handler, "no-knowledge")
	type hit struct {
		ID      int64
		Title   string
		Content *string
	}
	type page struct {
		Documents    []hit
		NextBeforeID *int64
	}
	first := decodeData[page](t, reader.invoke(t, "knowledge.query", map[string]any{"keyword": " vpn ", "limit": 1}, true))
	if len(first.Documents) != 1 || first.Documents[0].ID != bodyMatch || first.Documents[0].Content != nil ||
		first.NextBeforeID == nil || *first.NextBeforeID != bodyMatch {
		t.Fatalf("unexpected first page: %+v", first)
	}
	second := decodeData[page](t, reader.invoke(t, "knowledge.query", map[string]any{"keyword": "vpn", "limit": 1, "beforeId": *first.NextBeforeID}, true))
	if len(second.Documents) != 1 || second.Documents[0].ID != titleMatch || second.NextBeforeID != nil {
		t.Fatalf("unexpected second page: %+v", second)
	}
	structured := decodeData[page](t, reader.invoke(t, "knowledge.query", map[string]any{
		"filters":  []map[string]any{{"key": "keyword", "condition": "contains", "value": "VPN"}},
		"beforeId": bodyMatch, "limit": 1,
	}, true))
	if len(structured.Documents) != 1 || structured.Documents[0].ID != titleMatch || structured.NextBeforeID != nil {
		t.Fatalf("structured filter lost the cursor or tenant scope: %+v", structured)
	}
	literal := decodeData[page](t, reader.invoke(t, "knowledge.query", map[string]any{"keyword": "%"}, true))
	if len(literal.Documents) != 1 || literal.Documents[0].ID != bodyMatch {
		t.Fatalf("expected a literal keyword match: %+v", literal)
	}
	document := decodeData[hit](t, reader.invoke(t, "knowledge.read", map[string]any{"id": bodyMatch}, true))
	if document.Content == nil || *document.Content != content || document.Title != "Network policy" {
		t.Fatalf("the original text and title were not returned")
	}
	outside := decodeBody[gencapability.CapabilityResult](t, reader.invoke(t, "knowledge.read", map[string]any{"id": foreign}, true))
	if outside.Status != "failed" || outside.ErrorCode != "not_found" {
		t.Fatalf("cross-workspace detail returned %s (%s)", outside.Status, outside.ErrorCode)
	}
	for _, name := range []string{"knowledge.query", "knowledge.read"} {
		payload := map[string]any{}
		if name == "knowledge.read" {
			payload["id"] = bodyMatch
		}
		checkStatus(t, restricted.invoke(t, name, payload, true), 403)
	}
	rows, err := pool.Query(t.Context(), "SELECT input::text, COALESCE(result::text, '') FROM cap_invocations WHERE capability IN ('knowledge.query', 'knowledge.read')")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var input, result string
		if err := rows.Scan(&input, &result); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(input, "vpn") || strings.Contains(result, "Internal notes") {
			t.Fatal("knowledge content or query was persisted in the invocation log")
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}
