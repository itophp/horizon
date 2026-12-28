//go:build integration

package tests

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	gen "horizon/foundation/gen/capability"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/system/navigation"
	"horizon/internal/repository/dbgen"
)

func TestNavigationHomeAIProposal(t *testing.T) {
	handler, pool, root := iamFixture(t)
	admin := loginTenantIAM(t, handler, root.Username, "tenant-a")
	const question = "Hide unread mail on my home page"
	const token = "test-only-home-token"
	const project = "Private home project"
	const address = "private-home@example.test"
	const subject = "Private home subject"
	const body = "Private home message"

	// The requester has real, populated widgets. Even authorized data must
	// stay out of a layout-only model call.
	createProjectFixture(t, admin, map[string]any{"code": "HOME-AI", "name": project}, "home-ai-project")
	q := dbgen.New(pool)
	box, err := q.MailMailboxCreate(t.Context(), dbgen.MailMailboxCreateParams{
		TenantID: "tenant-a", OwnerAccountID: root.ID, Name: address, EmailAddress: address,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = q.MailMessageCreate(t.Context(), dbgen.MailMessageCreateParams{
		TenantID: "tenant-a", OwnerAccountID: root.ID, MailboxID: box, Direction: "inbound", Folder: "inbox",
		ProviderUid: "home-ai", Subject: subject, BodyText: body, OccurredAt: pgtype.Timestamptz{Time: time.Now(), Valid: true},
	}); err != nil {
		t.Fatal(err)
	}
	initial := readHomeLayout(t, admin)
	if len(initial.Items) != 2 || initial.Items[0].Key != "mail.unread" || initial.Items[1].Key != "projects.mine" {
		t.Fatal("expected both default widgets")
	}
	readWidget := func(slot navigation.HomeSlot) navigation.HomeWidgetData {
		t.Helper()
		return decodeData[navigation.HomeWidgetData](t, admin.invoke(t, "navigation.home.widget", map[string]any{
			"key": slot.Key, "version": slot.Version,
		}, true))
	}
	if count := readWidget(initial.Items[0]).Count; count == nil || *count != 1 {
		t.Fatal("test mailbox is not visible in the home widget")
	}
	if rows := readWidget(initial.Items[1]).Rows; !slices.ContainsFunc(rows, func(row navigation.HomeRow) bool { return row.Title == project }) {
		t.Fatal("test project is not visible in the home widget")
	}

	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		var request struct {
			taskTestChat
			Model string
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil || json.Unmarshal(raw, &request) != nil {
			t.Error("invalid model request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if request.Model != "home-model" || r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("expected the workspace model and its configured credential")
		}
		for _, private := range []string{token, admin.csrf, admin.cookie.Value, root.Username, "tenant-a", initial.Revision, address, subject, body, project} {
			if strings.Contains(string(raw), private) {
				t.Error("private data reached the layout model")
			}
		}
		checkHomeProposalPrompt(t, request.taskTestChat, initial, question)
		reply := `{"actions":[{"op":"hide","key":"mail.unread"}]}`
		if n == 2 {
			reply = `{"actions":[{"op":"show","key":"forged.widget"}]}`
		}
		taskTestReply(t, w, request.taskTestChat, "", nil, reply)
	}))
	defer upstream.Close()
	saveAIConfig(t, admin, 0, map[string]any{
		"agent.enabled": true, "assistant.enabled": false,
		"aiModels.deepseek.baseUrl": upstream.URL + "/default", "aiModels.deepseek.token": "test-only-default",
		"aiModels.custom-home.type": "text", "aiModels.custom-home.displayName": "Home",
		"aiModels.custom-home.providerId": "test", "aiModels.custom-home.baseUrl": upstream.URL + "/v1",
		"aiModels.custom-home.model": "home-model", "aiModels.custom-home.token": token,
		"aiModels.route.workspace": "custom-home",
	})
	propose := func(client iamClient, revision string) *httptest.ResponseRecorder {
		t.Helper()
		return client.request(t, http.MethodPost, "/api/capabilities/navigation.home.propose", map[string]any{
			"version": "1.0.0", "input": map[string]any{"question": question, "revision": revision},
		}, true)
	}
	fail := func(revision, code string) {
		t.Helper()
		result := decodeBody[gen.CapabilityResult](t, propose(admin, revision))
		if result.Status != "failed" || result.ErrorCode != code || result.Data != nil {
			t.Fatalf("expected %s without data, got status=%s code=%s", code, result.Status, result.ErrorCode)
		}
	}
	fail(initial.Revision, "unavailable")
	saveAIConfig(t, admin, 1, map[string]any{"assistant.enabled": true})
	readerID := createIAMGovernanceUser(t, admin, "home-no-ai")
	seedTenantRole(t, pool, "tenant-a", "home-no-ai", root.ID, readerID, []*genidentity.PermissionGrant{
		{Permission: "project.list", Scope: "ALL", Effect: "allow"},
	})
	reader := loginTenantIAM(t, handler, "home-no-ai", "tenant-a")
	other := readHomeLayout(t, reader)
	checkStatus(t, propose(reader, other.Revision), http.StatusForbidden)
	fail(other.Revision, "conflict")
	if calls.Load() != 0 {
		t.Fatal("a disabled, unauthorized or stale request reached the model")
	}
	proposal := decodeData[navigation.HomeProposal](t, propose(admin, initial.Revision))
	if proposal.Clarification != "" || !slices.Equal(proposal.Items, initial.Items[1:]) {
		t.Fatal("expected only the mail widget to be hidden in the preview")
	}
	fail(initial.Revision, "unavailable")
	if calls.Load() != 2 || !reflect.DeepEqual(initial, readHomeLayout(t, admin)) {
		t.Fatal("expected two model requests and no changes to the saved layout")
	}
	var writes int
	if err = pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM runtime_home_layouts WHERE tenant_id='tenant-a')
		+ (SELECT count(*) FROM cap_outbox WHERE tenant_id='tenant-a' AND event_type='navigation.home.saved')`).Scan(&writes); err != nil || writes != 0 {
		t.Fatalf("proposal must not save a layout or emit an event: writes=%d err=%v", writes, err)
	}
}

func checkHomeProposalPrompt(t *testing.T, chat taskTestChat, layout navigation.HomeLayout, question string) {
	t.Helper()
	if len(chat.Tools) != 0 || len(chat.Messages) != 2 || chat.Messages[0].Role != "system" || chat.Messages[1].Role != "user" {
		t.Error("expected instructions and one user message without conversation history or tools")
		return
	}
	var input struct {
		Question string
		Widgets  []struct {
			Key, ZhCN, En, DefaultSize string
			Sizes                      []string
		}
		Items []struct{ Key, Size string }
	}
	decoder := json.NewDecoder(strings.NewReader(chat.Messages[1].Content))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || input.Question != question || len(input.Widgets) != len(layout.Widgets) || len(input.Items) != len(layout.Items) {
		t.Error("layout model input must contain only the question, visible widget descriptions and current slots")
		return
	}
	for i, w := range layout.Widgets {
		got := input.Widgets[i]
		if got.Key != w.Key || got.En != w.Title.En || got.ZhCN != w.Title.ZhCN || got.DefaultSize != w.DefaultSize || !slices.Equal(got.Sizes, w.Sizes) {
			t.Error("widget label or size options did not match the authorized catalog")
		}
	}
	for i, slot := range layout.Items {
		if got := input.Items[i]; got.Key != slot.Key || got.Size != slot.Size {
			t.Error("layout model did not receive the visible slots in order")
		}
	}
}
