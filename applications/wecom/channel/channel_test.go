package channel

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func writeConfig(t *testing.T, edit func(string) string) string {
	t.Helper()
	original, err := os.ReadFile("../../../docs/approval-center-a01/connections.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	root := filepath.ToSlash(dir)
	input := strings.ReplaceAll(string(original), "/run/secrets/approval", root)
	for _, org := range []string{"sz", "su"} {
		for part, value := range map[string]string{
			"app":   "not-a-secret-" + org,
			"token": "callback-" + org,
			"aes":   base64.RawStdEncoding.EncodeToString([]byte(strings.Repeat(org, 16))),
		} {
			if err := os.WriteFile(filepath.Join(dir, org+"-"+part), []byte(value+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if edit != nil {
		input = edit(input)
	}
	filename := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(filename, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	return filename
}

func loadConfig(t *testing.T) (*fixtureConfig, *fixtureConnection) {
	t.Helper()
	cfg, err := Load(writeConfig(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	c, err := cfg.ForOrganization("tenant-demo", 11)
	if err != nil {
		t.Fatal(err)
	}
	return cfg, c
}

func TestFileConfigurationIsolation(t *testing.T) {
	cfg, c := loadConfig(t)
	old, err := cfg.ForKey("tenant-demo", "sz-wecom")
	if err != nil || old != c || c.Key() != "sz-wecom" || c.Tenant() != "tenant-demo" || c.Revision() != 3 {
		t.Fatal("key mismatch")
	}
	if _, err := cfg.ForKey("tenant-suzhou", "sz-wecom"); !errors.Is(err, ErrConnection) {
		t.Fatal("cross tenant key")
	}
	if _, err := cfg.ForOrganization("tenant-demo", 12); !errors.Is(err, ErrConnection) {
		t.Fatal("cross organization")
	}
	if _, err := c.UserID(401); !errors.Is(err, ErrMapping) {
		t.Fatal("cross enterprise user")
	}
	if _, err := c.DepartmentID(401); !errors.Is(err, ErrMapping) {
		t.Fatal("cross enterprise department")
	}
	if cb, err := cfg.ForCallback("/callbacks/approval/sz-wecom"); err != nil || cb != c {
		t.Fatal("wrong callback")
	}
	if _, err := cfg.ForCallback("/unknown"); !errors.Is(err, ErrConnection) {
		t.Fatal("unknown callback accepted")
	}
	for _, s := range []string{fmt.Sprintf("%+v", c), fmt.Sprintf("%#v", c)} {
		if strings.Contains(s, "not-a-secret") || strings.Contains(s, "callback-sz") {
			t.Fatal("connection logging exposes credentials")
		}
	}
	if _, err := Load(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Fatal("missing config")
	}
	for _, pair := range [][2]string{
		{"provider: wecom", "provider: feishu"},
		{"organization_ids: [11]", "organization_ids: [11, 11]"},
		{"u201", "u205"},
		{"3102", "3101"},
		{"/callbacks/approval/su-wecom", "/callbacks/approval/sz-wecom"},
		{"sz-app", "missing-app"},
		{"sz-aes", "sz-token"},
		{"secret_file:", "unknown:"},
	} {
		changed := writeConfig(t, func(s string) string { return strings.Replace(s, pair[0], pair[1], 1) })
		if _, err := Load(changed); err == nil || strings.Contains(err.Error(), "not-a-secret") {
			t.Errorf("invalid mapping accepted or leaked: %s", pair[0])
		}
	}
	detached, err := Load(writeConfig(t, func(s string) string { return strings.Replace(s, "organization_ids: [11]", "organization_ids: []", 1) }))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := detached.ForOrganization("tenant-demo", 11); err == nil {
		t.Fatal("old key routed new order")
	}
	if _, err := detached.ForKey("tenant-demo", "sz-wecom"); err != nil {
		t.Fatal("old instance lost key")
	}
}

func server(t *testing.T, c *Connection, handler http.HandlerFunc) *atomic.Int32 {
	t.Helper()
	var tokens atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gettoken" {
			if r.URL.Query().Get("corpid") != "example-sz" || r.URL.Query().Get("corpsecret") != "not-a-secret-sz" {
				t.Error("unexpected credential")
			}
			tokens.Add(1)
			io.WriteString(w, `{"errcode":0,"access_token":"test-token","expires_in":7200}`)
			return
		}
		if r.URL.Query().Get("access_token") != "test-token" {
			t.Error("missing token")
		}
		handler(w, r)
	}))
	t.Cleanup(s.Close)
	c.endpoint = s.URL
	return &tokens
}

func TestPurchaseContract(t *testing.T) {
	_, c := loadConfig(t)
	ctx := context.Background()
	var saved Template
	var sent atomic.Int32
	tokens := server(t, c.Connection, func(w http.ResponseWriter, r *http.Request) {
		dec := json.NewDecoder(r.Body)
		switch r.URL.Path {
		case "/oa/approval/create_template":
			if err := dec.Decode(&saved); err != nil {
				t.Error(err)
			}
			io.WriteString(w, `{"errcode":0,"template_id":"remote-03"}`)
		case "/oa/gettemplatedetail":
			if !strings.Contains(readBody(t, r.Body), "remote-03") {
				t.Error("wrong template id")
			}
			json.NewEncoder(w).Encode(map[string]any{"errcode": 0, "template_name": saved.Name, "template_content": saved.Content})
		case "/media/upload":
			file, h, err := r.FormFile("media")
			if err != nil {
				t.Error(err)
				return
			}
			defer file.Close()
			if h.Filename != "报价.pdf" || readBody(t, file) != "quote" || r.URL.Query().Get("type") != "file" {
				t.Error("upload mismatch")
			}
			io.WriteString(w, `{"errcode":0,"media_id":"material"}`)
		case "/media/get":
			if r.URL.Query().Get("media_id") != "material" {
				t.Error("bad media id")
			}
			w.Header().Set("Content-Disposition", "attachment; filename=quote.pdf")
			io.WriteString(w, "quote")
		case "/oa/applyevent":
			var req struct {
				Creator    string     `json:"creator_userid"`
				Department int64      `json:"choose_department"`
				Template   string     `json:"template_id"`
				Mode       *int       `json:"use_template_approver"`
				Approvers  []approver `json:"approver"`
				Copies     []string   `json:"notifyer"`
				NotifyType int        `json:"notify_type"`
				Data       struct {
					Contents []Content `json:"contents"`
				} `json:"apply_data"`
			}
			if err := dec.Decode(&req); err != nil {
				t.Error(err)
				return
			}
			if req.Creator != "u201" || req.Template != "remote-03" || req.Mode == nil || *req.Mode != 0 {
				t.Error("not explicit")
			}
			if req.NotifyType != 2 {
				t.Error("copies must be sent after approval")
			}
			switch sent.Add(1) {
			case 1:
				if req.Department != 3101 || !reflect.DeepEqual(req.Approvers, []approver{{1, []string{"u205"}}, {1, []string{"u206", "u207"}}}) || !reflect.DeepEqual(req.Copies, []string{"u208"}) {
					t.Error("R&D routing")
				}
			case 2:
				if req.Department != 3102 || !reflect.DeepEqual(req.Approvers, []approver{{1, []string{"u209"}}, {1, []string{"u211"}}, {2, []string{"u212", "u213"}}}) || !reflect.DeepEqual(req.Copies, []string{"u210"}) {
					t.Error("production routing")
				}
			default:
				t.Error("extra submission")
			}
			if req.Data.Contents[1].Value.Rows[0].List[2].Value.Money != "6800.00" || req.Data.Contents[3].Value.Files[0].ID != "material" {
				t.Error("form encoding")
			}
			io.WriteString(w, `{"errcode":0,"sp_no":"00123"}`)
		case "/oa/getapprovaldetail":
			if !strings.Contains(readBody(t, r.Body), "00123") {
				t.Error("wrong approval number")
			}
			io.WriteString(w, `{"errcode":0,"info":{"sp_no":"00123","sp_status":2,"template_id":"remote-03","comments":[{"commentid":"m1"}],"process_list":{"node_list":[]},"apply_data":{"contents":[]}}}`)
		default:
			t.Error("unexpected request")
		}
	})
	template, err := NewTemplate([]Text{{"设备采购", "zh_CN"}}, []Field{
		{Type: "text", ID: "Text-1", Required: true, Title: []Text{{"用途", "zh_CN"}}},
		{Type: "table", ID: "Table-1", Children: []Field{{Type: "text", ID: "Text-2"}, {Type: "number", ID: "Number-1"}, {Type: "money", ID: "Money-1"}}},
		{Type: "date", ID: "Date-1", DateType: "day"},
		{Type: "file", ID: "File-1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	id, err := c.CreateTemplate(ctx, template)
	if err != nil || id != "remote-03" {
		t.Fatal(err)
	}
	got, err := c.GetTemplate(ctx, id)
	if err != nil || len(got.Content.Controls) != 4 || !strings.Contains(string(got.Content.Controls[1].Config), "Money-1") {
		t.Fatal("template readback", err)
	}
	material, err := c.Upload(ctx, "报价.pdf", []byte("quote"))
	if err != nil {
		t.Fatal(err)
	}
	users := map[int64]string{}
	for _, id := range []int64{201, 205, 206, 207, 208, 209, 210, 211, 212, 213} {
		uid, err := c.UserID(id)
		if err != nil {
			t.Fatal(err)
		}
		users[id] = uid
	}
	req := Submission{Users: users, CreatorID: 201, DepartmentID: 3101, TemplateID: id, NotifyType: 2, Nodes: []Node{{"single", []int64{205}}, {"any", []int64{206, 207}}}, Copies: []int64{208},
		Contents: []Content{
			{Control: "Text", ID: "Text-1", Value: Value{Text: "入职"}},
			{Control: "Table", ID: "Table-1", Value: Value{Rows: []Row{{List: []Content{{Control: "Text", ID: "Text-2", Value: Value{Text: "电脑"}}, {Control: "Number", ID: "Number-1", Value: Value{Number: "2"}}, {Control: "Money", ID: "Money-1", Value: Value{Money: "6800.00"}}}}}}},
			{Control: "Date", ID: "Date-1", Value: Value{Date: &Date{"day", "1797897600"}}},
			{Control: "File", ID: "File-1", Value: Value{Files: []File{{ID: material}}}},
		}, Summaries: [][]Text{{{"采购", "zh_CN"}}},
	}
	no, err := c.Submit(ctx, req)
	if err != nil || no != "00123" {
		t.Fatal(err)
	}
	req.DepartmentID = 3102
	req.Nodes = []Node{{"single", []int64{209}}, {"single", []int64{211}}, {"all", []int64{212, 213}}}
	req.Copies = []int64{210}
	if _, err := c.Submit(ctx, req); err != nil {
		t.Fatal(err)
	}
	req.Copies = []int64{401}
	if _, err := c.Submit(ctx, req); !errors.Is(err, ErrMapping) || sent.Load() != 2 {
		t.Error("unmapped copy sent")
	}
	detail, err := c.Detail(ctx, no)
	if err != nil || detail.Number != no || detail.Status != 2 || !strings.Contains(string(detail.Comments), "m1") || detail.Process == nil || detail.Form == nil {
		t.Fatal("detail", err)
	}
	if _, err := c.Download(ctx, material, 4); !errors.Is(err, ErrSize) {
		t.Error("size limit")
	}
	(&Config{workspace: c.Connection}).ExpireTokens(time.Now().Add(3 * time.Hour))
	if v, err := c.Download(ctx, material, 5); err != nil || string(v) != "quote" {
		t.Fatal("download", err)
	}
	if tokens.Load() != 2 {
		t.Error("cache lifetime")
	}
}

func readBody(t *testing.T, r io.Reader) string {
	t.Helper()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Error(err)
	}
	return string(b)
}

func TestUpdateTemplate(t *testing.T) {
	template, err := NewTemplate([]Text{{"补卡申请", "zh_CN"}}, []Field{
		{Type: "text", ID: "Text-1", Title: []Text{{"补卡原因", "zh_CN"}}, Required: true},
		{Type: "date", ID: "Date-1", Title: []Text{{"补卡时间", "zh_CN"}}, Required: true, DateType: "day"},
		{Type: "file", ID: "File-1", Title: []Text{{"证明附件", "zh_CN"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	const body = `{
		"template_id":"original",
		"template_name":[{"text":"补卡申请","lang":"zh_CN"}],
		"template_content":{"controls":[
			{"property":{"control":"Text","id":"Text-1","title":[{"text":"补卡原因","lang":"zh_CN"}],"require":1,"un_print":0},"config":{}},
			{"property":{"control":"Date","id":"Date-1","title":[{"text":"补卡时间","lang":"zh_CN"}],"require":1,"un_print":0},"config":{"date":{"type":"day"}}},
			{"property":{"control":"File","id":"File-1","title":[{"text":"证明附件","lang":"zh_CN"}],"require":0,"un_print":0},"config":{"file":{"is_only_photo":0}}}
		]}
	}`
	var want map[string]any
	if err := json.Unmarshal([]byte(body), &want); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, response string
		wantErr        error
	}{
		{"acknowledged", `{"errcode":0,"errmsg":"ok"}`, nil},
		{"rejected", `{"errcode":301086,"errmsg":"secret:test-token"}`, ErrRejected},
		{"missing receipt", `{}`, ErrUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, c := loadConfig(t)
			var calls atomic.Int32
			server(t, c.Connection, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != http.MethodPost || r.URL.Path != "/oa/approval/update_template" || r.Header.Get("Content-Type") != "application/json" {
					t.Error("unexpected template update request")
				}
				var got map[string]any
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil || !reflect.DeepEqual(got, want) {
					t.Errorf("unexpected template update body: %v, %v", got, err)
				}
				io.WriteString(w, tc.response)
			})
			err := c.UpdateTemplate(t.Context(), "original", template)
			if !errors.Is(err, tc.wantErr) || calls.Load() != 1 {
				t.Fatalf("update: %v, calls: %d", err, calls.Load())
			}
			if tc.wantErr == ErrRejected {
				var api *APIError
				if !errors.As(err, &api) || api.Code != 301086 || api.TokenRequest || strings.Contains(err.Error(), "test-token") {
					t.Fatal("expected a sanitized template rejection with the original error code")
				}
			}
		})
	}
}

func TestNoReplayOrSensitiveError(t *testing.T) {
	for _, tc := range []struct {
		code int
		body string
		want error
	}{
		{200, `{"errcode":45009}`, ErrRateLimited},
		{200, `{"errcode":42001}`, ErrCredentials},
		{200, `{"errcode":301055,"errmsg":"secret:test-token"}`, ErrRejected},
		{200, `{"errcode":0}`, ErrUnknown},
		{200, "{", ErrUnknown},
		{429, "", ErrRateLimited},
		{503, "timeout", ErrUnknown},
		{307, "redirect", ErrUnknown},
	} {
		_, c := loadConfig(t)
		var calls atomic.Int32
		server(t, c.Connection, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if tc.code == 307 {
				w.Header().Set("Location", "/redirected")
			}
			w.WriteHeader(tc.code)
			io.WriteString(w, tc.body)
		})
		_, err := c.CreateTemplate(context.Background(), Template{})
		if !errors.Is(err, tc.want) || calls.Load() != 1 || strings.Contains(err.Error(), "test-token") {
			t.Errorf("%d: got %v want %v", tc.code, err, tc.want)
		}
		var api *APIError
		if errors.As(err, &api) && api.TokenRequest {
			t.Fatal("template error attributed to a successful token request")
		}
	}
}

func TestTemplateTokenRejection(t *testing.T) {
	var requests atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/gettoken" {
			t.Error("template request sent after token rejection")
		}
		io.WriteString(w, `{"errcode":60020,"errmsg":"private-token-error"}`)
	}))
	defer s.Close()
	c := newConnection(settings{Corp: "test-corp"}, "test-secret")
	c.endpoint = s.URL
	_, createErr := c.CreateTemplate(t.Context(), Template{})
	_, readErr := c.GetTemplate(t.Context(), "test-template")
	for _, err := range []error{createErr, readErr} {
		var api *APIError
		if !errors.As(err, &api) || !api.TokenRequest || api.Code != 60020 || !errors.Is(err, ErrRejected) {
			t.Fatal("expected the token API error to survive the outer request")
		}
		if strings.Contains(err.Error(), "private-token-error") || strings.Contains(err.Error(), "test-secret") {
			t.Fatal("sensitive token details leaked")
		}
	}
	if requests.Load() != 2 {
		t.Fatal("unexpected token retry")
	}
}
