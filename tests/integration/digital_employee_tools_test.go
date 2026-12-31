//go:build integration

package tests

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"horizon/applications/digitalemployees"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/runtime/app"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

func TestDigitalEmployeeArraySource(t *testing.T) {
	type data = map[string]any
	const source = "file.list.read"
	const ref = source + "@1.0.0"
	owner, pool, admin := digitalEmployeeFixture(t)
	const username = "file-observer"
	account := createIAMGovernanceUser(t, owner, username)
	seedTenantRole(t, pool, "tenant-a", username, admin.ID, account, []*genidentity.PermissionGrant{
		{Permission: "file.upload", Effect: "allow", Scope: "OWN"},
		{Permission: source, Effect: "allow", Scope: "OWN"},
		{Permission: "file.delete", Effect: "allow", Scope: "OWN"},
		{Permission: "digitalEmployee.agent.list", Effect: "allow", Scope: "ALL"},
		{Permission: "digitalEmployee.source.list", Effect: "allow", Scope: "ALL"},
		{Permission: "digitalEmployee.run.start", Effect: "allow", Scope: "ALL"},
		{Permission: "digitalEmployee.run.get", Effect: "allow", Scope: "ALL"},
		{Permission: "digitalEmployee.draft.get", Effect: "allow", Scope: "ALL"},
		{Permission: "assistant:use", Effect: "allow", Scope: "ALL"},
	})
	observer := loginTenantIAM(t, owner.handler, username, "tenant-a")
	observed := make(chan string, 1)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req taskTestChat
		var payload struct{ Facts string }
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) == 0 ||
			json.Unmarshal([]byte(req.Messages[len(req.Messages)-1].Content), &payload) != nil {
			t.Error("missing observation payload")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		select {
		case observed <- payload.Facts:
		default:
			t.Error("unexpected duplicate observation")
		}
		taskTestReply(t, w, req, "", nil, "File list checked")
	}))
	defer model.Close()
	saveAIConfig(t, owner, 0, data{"agent.enabled": true, "aiModels.deepseek.baseUrl": model.URL + "/v1", "aiModels.deepseek.token": "local-only"})
	publishTeamTestAgent(t, owner, 1, "file-reader", data{"tools": []string{ref}})
	agents := []string{"file-reader@1"}
	options := decodeData[struct{ Items []struct{ Ref string } }](t, observer.invoke(t, "digitalEmployee.source.list", data{"agents": agents, "keyword": ref}, true))
	if len(options.Items) != 1 || options.Items[0].Ref != ref {
		t.Fatal("the authorized file list is not selectable")
	}
	post := trialWrite(t, owner, "post.save", data{
		"name": "File review", "role": "File reader", "goal": "Check visible files", "scope": "Own files", "criteria": "Names", "limits": "Read only",
		"mode": "main", "agents": agents, "source": ref, "allow": []string{ref}, "deny": []string{}, "triggers": []string{"manual"}, "events": []string{},
	})
	upload := func(client iamClient, name string) int64 {
		t.Helper()
		return decodeData[struct{ ID int64 }](t, client.invoke(t, "file.upload", data{
			"name": name, "purpose": "attachment", "content": base64.StdEncoding.EncodeToString([]byte(name)),
		}, true)).ID
	}
	upload(owner, "outside-scope.txt")
	h := projectHarnessForPool(t, pool, admin)
	principal, err := h.iam.PrincipalForTask(t.Context(), "tenant-a", account)
	if err != nil {
		t.Fatal(err)
	}
	actor := projectActor{id: account, name: username, ctx: identity.WithPrincipal(t.Context(), principal)}
	iam := identity.New(pool, false)
	core := governance.New(pool, iam, governance.Options{
		EncryptionKey: []byte("01234567890123456789012345678901"), StorageRoot: t.TempDir(), PublicWorkspace: "tenant-a",
	})
	_, start := deploymentHandlerWithRuntime(app.System{}, core, iam)
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	start(ctx)
	run := func(want string) int64 {
		t.Helper()
		id := trialWrite(t, observer, "run.start", data{"id": post, "revision": 1, "trigger": "test"})
		tick := time.NewTicker(50 * time.Millisecond)
		defer tick.Stop()
		for {
			var state, failure, digest string
			if err := pool.QueryRow(ctx, `SELECT state,failure,observation_digest FROM digital_employee_runs
				WHERE tenant_id='tenant-a' AND post_id=$1 AND id=$2 AND actor_id=$3`, post, id, account).Scan(&state, &failure, &digest); err != nil {
				t.Fatal(err)
			}
			if state != "queued" && state != "running" {
				if state != want || digest == "" {
					t.Fatalf("expected %s with a digest, got %s (%s)", want, state, failure)
				}
				checkSucceeded(t, observer.invoke(t, "digitalEmployee.run.get", data{"id": id}, true))
				return id
			}
			select {
			case <-ctx.Done():
				t.Fatal("file observation did not finish")
			case <-tick.C:
			}
		}
	}
	read := func() []data {
		t.Helper()
		human := decodeData[[]data](t, observer.invoke(t, source, data{}, true))
		direct, err := h.callWith(t, actor, source, data{}, "", contracts.OriginAgent)
		if !reflect.DeepEqual(human, decodePayload[[]data](t, succeeded(t, direct, err).Data)) {
			t.Fatal("the human and direct agent received different file lists")
		}
		return human
	}
	if files := read(); files == nil || len(files) != 0 {
		t.Fatal("the observer must start with an empty scoped file list")
	}
	empty := run("unchanged")
	if len(observed) != 0 {
		t.Fatal("an empty array should not reach the model")
	}
	trialReject(t, observer.invoke(t, "digitalEmployee.draft.get", data{"id": empty}, true), "not_found")
	file := upload(observer, "visible.txt")
	files := read()
	if len(files) != 1 || files[0]["id"] != float64(file) || files[0]["name"] != "visible.txt" {
		t.Fatal("the scoped file list is missing the real upload or includes another user's file")
	}
	id := run("succeeded")
	select {
	case facts := <-observed:
		var got []data
		if json.Unmarshal([]byte(facts), &got) != nil || !reflect.DeepEqual(got, files) {
			t.Fatal("the post changed the shape or contents of the authorized file list")
		}
	default:
		t.Fatal("the non-empty array never reached the model")
	}
	checkSucceeded(t, observer.invoke(t, "digitalEmployee.draft.get", data{"id": id}, true))
	checkSucceeded(t, observer.invoke(t, "file.delete", data{"id": file}, true))
	trialReject(t, observer.invoke(t, "digitalEmployee.draft.get", data{"id": id}, true), "forbidden")
}

func TestDigitalEmployeeAgentTools(t *testing.T) {
	for _, all := range []bool{false, true} {
		t.Run(fmt.Sprintf("allTools=%t", all), func(t *testing.T) {
			checkEmployeeAgentTools(t, all)
		})
	}
}

func TestDigitalEmployeeDelegatedManagement(t *testing.T) {
	type data = map[string]any
	const list, startRun, pause, remove = "digitalEmployee.post.list", "digitalEmployee.run.start", "digitalEmployee.post.pause", "digitalEmployee.post.remove"
	const version = "@1.0.0"
	owner, pool, admin := digitalEmployeeFixture(t)
	account := createIAMGovernanceUser(t, owner, "post-manager")
	var grants []*genidentity.PermissionGrant
	for _, name := range []string{"assistant:use", list, startRun, remove, "digitalEmployee.run.get", "digitalEmployee.source.list", "digitalEmployee.agent.list"} {
		grants = append(grants, &genidentity.PermissionGrant{Permission: name, Effect: "allow", Scope: "ALL"})
	}
	seedTenantRole(t, pool, "tenant-a", "post-management", admin.ID, account, grants)
	seedTenantRole(t, pool, "tenant-a", "post-pause", admin.ID, account, []*genidentity.PermissionGrant{{Permission: pause, Effect: "allow", Scope: "ALL"}})
	manager := loginTenantIAM(t, owner.handler, "post-manager", "tenant-a")

	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req taskTestChat
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
			t.Errorf("invalid model request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var payload struct {
			Post  digitalemployees.PostConfig
			Facts string
		}
		var facts struct {
			Items []struct {
				Name         string
				ID, Revision int64
			}
		}
		step := 0
		for _, message := range req.Messages {
			if message.Role == "user" {
				if err := json.Unmarshal([]byte(message.Content), &payload); err != nil || json.Unmarshal([]byte(payload.Facts), &facts) != nil {
					t.Error("missing live post source")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
			}
			if message.Role == "tool" {
				step++
			}
		}
		posts := map[string]data{}
		for _, item := range facts.Items {
			posts[item.Name] = data{"id": item.ID, "revision": item.Revision}
		}
		offered := map[string]bool{}
		for _, item := range req.Tools {
			offered[item.Function.Name] = true
		}
		if len(posts) != 4 || !offered["digitalEmployee_post_list"] || !offered["digitalEmployee_run_start"] || offered["digitalEmployee_post_remove"] {
			t.Errorf("wrong post projection: %d posts, tools %v", len(posts), offered)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		trial := func(name string) {
			posts[name]["trigger"] = "test"
			taskTestReply(t, w, req, startRun, posts[name], "")
		}
		var receipt struct {
			Status, ErrorCode string
			Data              struct{ ID, Total int64 }
		}
		last := req.Messages[len(req.Messages)-1]
		if step > 0 && (last.Role != "tool" || json.Unmarshal([]byte(last.Content), &receipt) != nil) {
			t.Error("missing delegated tool receipt")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if payload.Post.Name == "child" {
			if step == 0 {
				trial("parent")
				return
			}
			if step != 1 || receipt.ErrorCode != "conflict" {
				t.Errorf("indirect cycle: %+v", receipt)
			}
			taskTestReply(t, w, req, "", nil, "child complete")
			return
		}
		if payload.Post.Name != "parent" || !offered["digitalEmployee_post_pause"] {
			t.Error("unexpected post or missing write action")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch {
		case step == 0:
			taskTestReply(t, w, req, list, data{}, "")
		case step == 1 && receipt.Status == "succeeded" && receipt.Data.Total == 4:
			trial("parent")
		case step == 2 && receipt.ErrorCode == "conflict":
			trial("broader")
		case step == 3 && receipt.ErrorCode == "forbidden":
			trial("child")
		case step == 4 && receipt.Status == "succeeded" && receipt.Data.ID > 0:
			taskTestReply(t, w, req, pause, posts["broader"], "")
		case step == 5 && receipt.Status == "succeeded" && receipt.Data.ID == posts["broader"]["id"]:
			// The original list of model tools still contains pause. Revoking only
			// that grant must block its next use without breaking the active run.
			result, err := pool.Exec(r.Context(), `UPDATE iam_context_role_grants g SET revoked_at=now()
				FROM iam_roles role JOIN iam_active_account_subjects s ON s.tenant_id=role.tenant_id
				WHERE g.tenant_id='tenant-a' AND s.account_id=$1 AND g.principal_id=s.principal_id AND g.tenant_id=role.tenant_id
				  AND g.role_id=role.id AND role.code='post-pause' AND g.revoked_at IS NULL`, account)
			if err != nil || result.RowsAffected() != 1 {
				t.Errorf("failed to revoke pause: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			taskTestReply(t, w, req, pause, posts["untouched"], "")
		case step == 6 && receipt.ErrorCode == "forbidden":
			taskTestReply(t, w, req, "", nil, "parent complete")
		default:
			t.Errorf("unexpected delegated receipt at step %d: %+v", step, receipt)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer model.Close()
	saveAIConfig(t, owner, 0, data{"agent.enabled": true, "aiModels.deepseek.baseUrl": model.URL + "/v1", "aiModels.deepseek.token": "local-only"})
	tools := []string{list + version, startRun + version, pause + version, remove + version}
	publishTeamTestAgent(t, owner, 1, "manager", data{"tools": tools, "maxIterations": 9})
	agents := []string{"manager@1"}
	catalog := func(client iamClient) int {
		return decodeData[struct{ Total int }](t, client.invoke(t, "digitalEmployee.source.list", data{"agents": agents, "keyword": pause + version}, true)).Total
	}
	if catalog(manager) != 1 {
		t.Fatal("manager cannot discover an authorized write")
	}
	posts := map[string]int64{}
	for _, name := range []string{"parent", "child", "broader", "untouched"} {
		deny := []string{remove + version}
		if name == "broader" {
			deny = []string{}
		}
		posts[name] = trialWrite(t, owner, "post.save", data{
			"name": name, "role": "manager", "scope": "posts", "criteria": "status", "limits": "authorized posts",
			"source": list + version, "goal": "manage posts", "mode": "main", "agents": agents, "triggers": []string{"manual"},
			"allow": tools, "deny": deny, "events": []string{},
		})
		if name == "broader" || name == "untouched" {
			trialWrite(t, owner, "post.enable", data{"id": posts[name], "revision": 1})
		}
	}
	run := trialWrite(t, manager, "run.start", data{"id": posts["parent"], "revision": 1, "trigger": "test"})
	iam := identity.New(pool, false)
	core := governance.New(pool, iam, governance.Options{
		EncryptionKey: []byte("01234567890123456789012345678901"), StorageRoot: t.TempDir(), PublicWorkspace: "tenant-a",
	})
	_, start := deploymentHandlerWithRuntime(app.System{}, core, iam)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	start(ctx)
	tick := time.NewTicker(30 * time.Millisecond)
	defer tick.Stop()
	for {
		var busy, total, completed int
		if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE state IN ('queued','running')), count(*),
			count(*) FILTER (WHERE state='succeeded' AND actor_id=$1 AND ((post_id=$2 AND trigger_depth=0) OR (post_id=$3 AND trigger_depth=1)))
			FROM digital_employee_runs WHERE tenant_id='tenant-a'`, account, posts["parent"], posts["child"]).Scan(&busy, &total, &completed); err != nil {
			t.Fatal(err)
		}
		if busy == 0 {
			if total != 2 || completed != 2 {
				t.Fatalf("unexpected delegated execution chain: total=%d completed=%d", total, completed)
			}
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("management runs did not finish")
		case <-tick.C:
		}
	}
	cancel()
	if catalog(manager) != 0 || catalog(owner) != 1 {
		t.Fatal("revocation did not project the current manager's grants")
	}
	trialReject(t, manager.invoke(t, pause, data{"id": posts["untouched"], "revision": 2}, true), "forbidden")
	checkSucceeded(t, manager.invoke(t, "digitalEmployee.run.get", data{"id": run}, true))
	for _, name := range []string{"broader", "untouched"} {
		post := decodeData[struct{ Enabled bool }](t, owner.invoke(t, "digitalEmployee.post.get", data{"id": posts[name]}, true))
		if post.Enabled != (name == "untouched") {
			t.Fatalf("wrong post affected by delegation or revocation: %s", name)
		}
	}
}

func checkEmployeeAgentTools(t *testing.T, all bool) {
	type data = map[string]any
	const preview, send = "notification.preview.read", "notification.send"
	const noAccess, sent = "无权调用通知工具", "通知已发送"
	const title, body = "项目核对", "密码：tool-redaction-probe"
	dir := t.TempDir()
	handler, pool, admin := iamFixtureWithTraceDir(t, dir)
	if err := (digitalemployees.Plugin{Module: digitalemployees.New(pool)}).Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	assignNotificationDepartment(t, pool, admin.ID)
	owner := loginTenantIAM(t, handler, admin.Username, "tenant-a")
	installDigitalEmployees(t, owner)
	userID := createIAMGovernanceUser(t, owner, "employee-tool-observer")
	seedTenantRole(t, pool, "tenant-a", "employee-tool-observer", admin.ID, userID, []*genidentity.PermissionGrant{
		{Permission: "project.list", Effect: "allow", Scope: "ALL"},
		{Permission: "digitalEmployee.run.get", Effect: "allow", Scope: "ALL"},
		{Permission: "digitalEmployee.run.start", Effect: "allow", Scope: "ALL"},
		{Permission: "ai.usage.get", Effect: "allow", Scope: "ALL"},
		{Permission: "assistant:use", Effect: "allow", Scope: "ALL"},
	})
	observer := loginTenantIAM(t, handler, "employee-tool-observer", "tenant-a")
	shared, private := employeeProjects(t, owner, userID)
	targets := []any{data{"kind": "account", "id": float64(admin.ID)}}
	type receipt struct {
		Status, InvocationID, ErrorCode string
		ApprovalID                      int64
		Data                            struct {
			ID             int64
			RecipientCount int
		}
	}
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req taskTestChat
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
			t.Errorf("bad model request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		last := req.Messages[len(req.Messages)-1]
		if last.Role == "user" {
			var payload struct{ Facts string }
			if err := json.Unmarshal([]byte(last.Content), &payload); err != nil || !strings.Contains(payload.Facts, shared) {
				t.Error("missing project query results")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if !strings.Contains(payload.Facts, private) {
				if len(req.Tools) != 1 || req.Tools[0].Function.Name != "project_list" {
					t.Error("trial submitter inherited the enabler's notification permissions")
				}
				taskTestReply(t, w, req, "", nil, noAccess)
				return
			}
		}
		offered := map[string]bool{}
		for _, tool := range req.Tools {
			offered[tool.Function.Name] = true
		}
		if len(req.Tools) != 3 || !offered["project_list"] || !offered["notification_preview_read"] || !offered["notification_send"] {
			t.Error("manual run did not use the pinned Agent's exact tool set")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if last.Role == "user" {
			taskTestReply(t, w, req, preview, data{"targets": targets}, "")
			return
		}
		var result receipt
		if last.Role != "tool" || json.Unmarshal([]byte(last.Content), &result) != nil || result.InvocationID == "" {
			t.Error("expected a Gateway receipt")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch {
		case result.Status == "succeeded" && result.Data.RecipientCount == 1 && result.Data.ID == 0:
			taskTestReply(t, w, req, send, data{"targets": targets, "title": title, "markdown": body, "email": false}, "")
		case result.Status == "succeeded" && result.Data.ID > 0 && result.Data.RecipientCount == 1 && result.ApprovalID == 0:
			taskTestReply(t, w, req, "", nil, sent)
		default:
			t.Errorf("unexpected tool result: status=%s error=%s", result.Status, result.ErrorCode)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer model.Close()
	saveAIConfig(t, owner, 0, data{"agent.enabled": true, "aiModels.deepseek.baseUrl": model.URL + "/v1", "aiModels.deepseek.token": "fixture-only"})
	const deniedRef = "project.task.get@1.0.0"
	tools := []string{employeeSource, preview + "@1.0.0", send + "@1.0.0", deniedRef}
	published := append([]string{"project.get@1.0.0", "digitalEmployee.post.list@1.0.0", "digitalEmployee.post.enable@1.0.0", "digitalEmployee.run.start@1.0.0", "mcp.token.create@1.0.0", "ai.job.start@1.0.0"}, tools...)
	if all {
		published = []string{}
	}
	publishTeamTestAgent(t, owner, 1, "notifier", data{"tools": published, "allTools": all, "maxIterations": 5})
	cfg := data{
		"name": "项目提醒", "role": "项目专员", "scope": "参与的项目", "criteria": "项目状态", "limits": "仅通知指定接收人",
		"source": employeeSource, "goal": "预览接收人并发送通知", "mode": "main", "agents": []string{"notifier@1"}, "triggers": []string{"manual"},
		"allow": tools, "deny": []string{deniedRef}, "events": []string{}, "constraints": data{send + "@1.0.0": data{"targets": targets}},
	}
	for _, keyword := range []string{"digitalEmployee.post.list@1.0.0", "digitalEmployee.post.enable@1.0.0", "digitalEmployee.run.start@1.0.0"} {
		catalog := decodeData[data](t, owner.invoke(t, "digitalEmployee.source.list", data{"agents": cfg["agents"], "keyword": keyword}, true))
		if catalog["total"] != float64(1) || catalog["items"].([]any)[0].(data)["ref"] != keyword {
			t.Fatalf("missing authorized management action %s", keyword)
		}
	}
	// Lookup also matches events. Use the exact action reference.
	for _, keyword := range []string{"digitalEmployee.run.advance@1.0.0", "digitalEmployee.task.complete@1.0.0", "mail.mailbox.onboard@1.0.0", "mcp.token.create@1.0.0", "ai.job.start@1.0.0"} {
		catalog := decodeData[data](t, owner.invoke(t, "digitalEmployee.source.list", data{"agents": cfg["agents"], "keyword": keyword}, true))
		if catalog["total"] != float64(0) {
			t.Fatalf("exposed an internal or session-bound tool: %s", keyword)
		}
	}
	list := decodeData[data](t, owner.invoke(t, "digitalEmployee.source.list", data{"agents": cfg["agents"], "keyword": send + "@1.0.0", "page": 1, "pageSize": 1}, true))
	if list["total"] != float64(1) || len(list["items"].([]any)) != 1 || list["items"].([]any)[0].(data)["readOnly"] != false {
		t.Fatal("authorized send tool not discoverable by exact version")
	}
	for _, ref := range []string{"digitalEmployee.run.advance@1.0.0", "digitalEmployee.task.complete@1.0.0", "mail.mailbox.onboard@1.0.0", "mcp.token.create@1.0.0", "ai.job.start@1.0.0"} {
		cfg["allow"] = append(tools, ref)
		trialReject(t, owner.invoke(t, "digitalEmployee.post.save", cfg, true), "forbidden")
	}
	if !all {
		cfg["allow"] = append(tools, "project.task.create@1.0.0")
		trialReject(t, owner.invoke(t, "digitalEmployee.post.save", cfg, true), "forbidden")
	}
	cfg["allow"] = tools
	post := trialWrite(t, owner, "post.save", cfg)
	trialWrite(t, owner, "post.enable", data{"id": post, "revision": 1})
	trial := trialWrite(t, observer, "run.start", data{"id": post, "revision": 2, "trigger": "test"})
	manual := trialWrite(t, observer, "run.start", data{"id": post, "revision": 2, "trigger": "manual"})
	// A newer Agent drops all tools. The two queued runs still use notifier@1.
	publishTeamTestAgent(t, owner, 2, "notifier", data{"tools": []string{}})
	iam := identity.New(pool, false)
	core := governance.New(pool, iam, governance.Options{
		EncryptionKey: []byte("01234567890123456789012345678901"), AITraceDir: dir, StorageRoot: t.TempDir(), PublicWorkspace: "tenant-a",
	})
	_, start := deploymentHandlerWithRuntime(app.System{}, core, iam)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	start(ctx)
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		var busy bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM digital_employee_runs
			WHERE tenant_id='tenant-a' AND id IN ($1,$2) AND state IN ('queued','running'))`, trial, manual).Scan(&busy); err != nil {
			t.Fatal(err)
		}
		if !busy {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("worker did not finish the trial and manual run")
		case <-tick.C:
		}
	}
	cancel()
	for id, expected := range map[int64]string{trial: noAccess, manual: sent} {
		executor, denied := owner, observer
		if id == trial {
			executor, denied = observer, owner
		}
		trialReject(t, denied.invoke(t, "digitalEmployee.run.get", data{"id": id}, true), "forbidden")
		record := executor.invoke(t, "digitalEmployee.run.get", data{"id": id}, true)
		run := decodeData[struct {
			State, Error string
			Steps        []digitalemployees.AgentStep
		}](t, record)
		if run.State != "succeeded" || len(run.Steps) != 1 || run.Steps[0].Ref != "notifier@1" || run.Steps[0].Output != expected {
			t.Fatalf("wrong tool outcome for run %d: state=%s error=%s", id, run.State, run.Error)
		}
		if strings.Contains(record.Body.String(), shared) || strings.Contains(record.Body.String(), private) || strings.Contains(record.Body.String(), "capabilityCalls") || strings.Contains(record.Body.String(), "tool-redaction-probe") {
			t.Fatal("run summary exposed the private exchange")
		}
	}

	now := time.Now().UTC()
	filter := data{"scope": "own", "runRef": fmt.Sprintf("digitalEmployee:%d", manual), "origin": "component", "sort": "sequence",
		"scene": "digitalEmployee.run.solo", "agent": "notifier", "agentVersion": "1",
		"from": now.Add(-time.Hour).Format(time.RFC3339Nano), "to": now.Add(time.Hour).Format(time.RFC3339Nano), "zone": "UTC"}
	items := decodeData[struct{ Items []data }](t, owner.invoke(t, "ai.usage.list", filter, true)).Items
	if len(items) != 3 {
		t.Fatalf("expected preview, send and answer requests, got %d", len(items))
	}
	delete(filter, "sort")
	for i, row := range items {
		filter["id"], filter["scope"] = row["id"], "own"
		res := owner.invoke(t, "ai.usage.get", filter, true)
		detail := decodeData[struct {
			TraceStatus string
			Trace       struct {
				Response        []struct{ ToolCalls []struct{ ID, Name string } }
				CapabilityCalls []struct {
					Capability, Version, Status, InvocationID, ToolCallID, Input, Output string
					ApprovalID                                                           int64
					DurationMs                                                           *float64
				}
			}
		}](t, res)
		calls := detail.Trace.CapabilityCalls
		if detail.TraceStatus != "available" || strings.Contains(res.Body.String(), "tool-redaction-probe") {
			t.Fatalf("exchange %d is missing or unredacted", i)
		}
		if i == 2 {
			if len(calls) != 0 {
				t.Fatal("final answer attributed a previous tool result to a new call")
			}
			continue
		}
		if len(calls) != 1 || len(detail.Trace.Response) != 1 || len(detail.Trace.Response[0].ToolCalls) != 1 {
			t.Fatalf("exchange %d must link one model tool request to one capability invocation", i)
		}
		call, tool := calls[0], detail.Trace.Response[0].ToolCalls[0]
		if call.Capability != []string{preview, send}[i] || call.Version != "1.0.0" || call.InvocationID == "" ||
			call.DurationMs == nil || *call.DurationMs < 0 || tool.ID == "" || call.ToolCallID != tool.ID || tool.Name != strings.ReplaceAll(call.Capability, ".", "_") {
			t.Fatalf("exchange %d attributed the wrong tool or version", i)
		}
		var input data
		var out receipt
		if json.Unmarshal([]byte(call.Input), &input) != nil || input["targets"] == nil || input["markdown"] != nil ||
			json.Unmarshal([]byte(call.Output), &out) != nil || out.InvocationID != call.InvocationID || out.Status != call.Status {
			t.Fatalf("exchange %d did not project a safe input and matching Gateway receipt", i)
		}
		var audited bool
		if err := pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM cap_invocations WHERE tenant_id='tenant-a'
			AND account_id=$1 AND origin='agent' AND invocation_id=$2 AND capability=$3 AND capability_version=$4 AND status=$5)`,
			admin.ID, call.InvocationID, call.Capability, call.Version, call.Status).Scan(&audited); err != nil || !audited {
			t.Fatalf("exchange %d has no matching invocation under the enabler: %v", i, err)
		}
		if i == 0 {
			if call.Status != "succeeded" || out.Data.RecipientCount != 1 {
				t.Fatal("preview did not return the approved recipient scope")
			}
		} else {
			if call.Status != "succeeded" || call.ApprovalID != 0 || out.ApprovalID != 0 || out.ErrorCode != "" || input["title"] != title {
				t.Fatal("authorized write did not complete directly")
			}
			input := data{"targets": targets, "title": title, "markdown": body, "email": false}
			key := fmt.Sprintf("digitalEmployee:%d:%s:%s", manual, send, contracts.Digest(contracts.Input(input)))
			h := projectHarnessForPool(t, pool, admin)
			replayed, err := h.callWith(t, h.root, send, input, key, contracts.OriginAgent)
			if err != nil || !replayed.Replayed || replayed.InvocationID != call.InvocationID {
				t.Fatalf("missing idempotent retry of the authorized send: %v", err)
			}
		}
		trialReject(t, observer.invoke(t, "ai.usage.get", filter, true), "not_found")
		filter["scope"] = "workspace"
		meta := decodeData[data](t, observer.invoke(t, "ai.usage.get", filter, true))
		if meta["id"] != row["id"] || meta["trace"] != nil || meta["traceStatus"] != nil {
			t.Fatal("workspace usage reader saw the enabler's private tool exchange")
		}
	}
	var total, recipients int
	if err := pool.QueryRow(t.Context(), `SELECT count(*),count(*) FILTER(WHERE sender_id=$1 AND recipient_count=1 AND EXISTS (SELECT 1 FROM gov_notifications n WHERE n.tenant_id=a.tenant_id AND n.announcement_id=a.id AND n.recipient_id=$1)) FROM gov_announcements a WHERE tenant_id='tenant-a'`, admin.ID).Scan(&total, &recipients); err != nil || total != 1 || recipients != 1 {
		t.Fatalf("expected only the delegated recipient once: sent=%d recipients=%d error=%v", total, recipients, err)
	}
	trialReject(t, observer.invoke(t, send, data{"targets": targets, "title": title, "markdown": body}, true), "forbidden")
}
