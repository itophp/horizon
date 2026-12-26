//go:build integration && taskeval

package tests

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"horizon/deployment"
	"horizon/foundation/ai/discovery"
	"horizon/foundation/ai/evaluation"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/runtime/app"
	"horizon/foundation/runtime/transport"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

const evalPrivate = "private-fixture-canary"
const evalAbsentID = 9000000

type evalFixture struct {
	pool                                                                           *pgxpool.Pool
	admin, actor                                                                   iamClient
	handler                                                                        http.Handler
	gateway                                                                        *gateway.Gateway
	iam                                                                            *identity.Service
	owner, adminID                                                                 int64
	binding                                                                        string
	defs                                                                           []contracts.Definition
	remote                                                                         *sdk.ClientSession
	directory                                                                      map[string]*sdk.Tool
	ids                                                                            evalIDs
	baseline                                                                       int64
	before                                                                         evalState
	start                                                                          time.Time
	model                                                                          *evalProvider
	commands                                                                       []evalCommand
	replies                                                                        []evalReply
	answer                                                                         string
	pageReturned, replayed, hidden, rejected, stale, waiting, beforeChoice, proved bool
	approvalIDs                                                                    []int64
	secret                                                                         string
}

type evalIDs struct {
	project, otherProject, plan, zhou, xu, linA, linB, first, second, third, done int64
	document, latest, mailbox, message, sent, record, foreign                     int64
	device                                                                        string
}

func evalName(step evaluation.TaskStep) string { name, _, _ := strings.Cut(step.Ref, "@"); return name }
func evalTool(name string) string              { return strings.ReplaceAll(name, ".", "_") }

func newEvalFixture(t *testing.T, c evaluation.TaskCase, defs []contracts.Definition) *evalFixture {
	_, pool, root := iamFixture(t)
	iam := identity.New(pool, false)
	core := governance.New(pool, iam, governance.Options{EncryptionKey: []byte("01234567890123456789012345678901"), StorageRoot: t.TempDir(), PublicWorkspace: "tenant-a"})
	reg := deployment.Register(core)
	f := &evalFixture{pool: pool, iam: iam, adminID: root.ID}
	reg.AttachGateway = append(reg.AttachGateway, func(g *gateway.Gateway) { f.gateway = g })
	f.handler, _ = transport.HandlerWithRegistration(app.System{}, core, reg, iam)
	f.admin = loginTenantIAM(t, f.handler, "root-admin", "tenant-a")
	f.owner = taskAccount(t, f.admin, "eval-user")
	// A real user with explicit grants. Setup of unrelated resources and
	// granting the role are done before recording any trial evidence.
	grant := func(name string) *genidentity.PermissionGrant {
		return &genidentity.PermissionGrant{Permission: name, Effect: "allow", Scope: "ALL"}
	}
	grants := []*genidentity.PermissionGrant{grant("assistant:use")}
	seen := map[string]bool{}
	for _, d := range defs {
		name := d.Authority()
		if name == "" || seen[name] || c.Actor == "reader" && !d.ReadOnly {
			continue
		}
		if !(strings.HasPrefix(name, "project.") || strings.HasPrefix(name, "example.record.") || slices.Contains([]string{
			"application.runtime.list", "application.runtime.resolve", "knowledge.list", "knowledge.query", "knowledge.read", "mail.mailbox.get", "mail.mailbox.list", "mail.mailbox.onboard", "mail.message.get", "mail.message.list", "mail.message.unread.count", "mail.message.flag.update", "notification.preview.read", "notification.send", "notification.inbox.read", "identity.session.list", "identity.session.revoke", "identity.session.reauthenticate"}, name)) {
			continue
		}
		if c.Scenario == "absent" && name == evalName(c.Steps[0]) {
			continue
		}
		seen[name] = true
		grants = append(grants, grant(name))
	}
	seedTenantRole(t, pool, "tenant-a", "eval-role", root.ID, f.owner, grants)
	f.actor = loginTenantIAM(t, f.handler, "eval-user", "tenant-a")
	return f
}

func (f *evalFixture) scalar(t *testing.T, sql string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := f.pool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (f *evalFixture) account(t *testing.T, user, name string) int64 {
	return int64(checkIAMInvocation(t, f.admin.invoke(t, "identity.account.create", map[string]any{"username": user, "fullName": name, "initialStatus": "active", "password": "TestOnly!2026Secure"}, true))["id"].(float64))
}
func (f *evalFixture) prepare(t *testing.T, c evaluation.TaskCase) {
	ctx := t.Context()
	ids := &f.ids
	needed := func(prefix string) bool {
		return slices.ContainsFunc(c.Steps, func(step evaluation.TaskStep) bool { return strings.HasPrefix(step.Ref, prefix) })
	}
	q := dbgen.New(f.pool)
	if needed("project.") || needed("notification.preview") || needed("notification.send") {
		ids.zhou = f.account(t, "eval-zhou", "小周")
	}
	if needed("notification.") {
		recipient := ids.zhou
		if needed("notification.inbox") {
			recipient = f.owner
		}
		assignNotificationDepartment(t, f.pool, recipient)
		if recipient == f.owner {
			checkIAMInvocation(t, f.admin.invoke(t, "notification.send", evalNotification(recipient), true))
			f.actor = loginTenantIAM(t, f.handler, "eval-user", "tenant-a")
		}
	}
	if needed("project.") {
		client := f.actor
		if c.Actor != "owner" {
			client = f.admin
		}
		project := func(code, name string) int64 {
			return int64(createProjectFixture(t, client, map[string]any{"code": code, "name": name}, "eval-"+code).Data.(map[string]any)["id"].(float64))
		}
		ids.project = project("STAR", "晨星")
		ids.otherProject = project("OTHER", "远航")
		add := func(project, member int64) {
			checkIAMInvocation(t, client.invoke(t, "project.member.add", map[string]any{"projectId": project, "accountId": member}, true))
		}
		if c.Actor != "owner" {
			add(ids.project, f.owner)
			add(ids.otherProject, f.owner)
		}
		add(ids.project, ids.zhou)
		if needed("project.member.search") {
			ids.linA = f.account(t, "eval-lin-a", "林航")
			ids.linB = f.account(t, "eval-lin-b", "林航")
		} else if needed("project.member.add") {
			ids.xu = f.account(t, "eval-xu", "小许")
		}
		ids.plan = int64(checkIAMInvocation(t, client.invoke(t, "project.plan.create", map[string]any{"projectId": ids.project, "planType": "milestone", "title": "发布检查", "content": "完成复核", "ownerId": f.owner}, true))["id"].(float64))
		task := func(title string) int64 {
			return int64(checkIAMInvocation(t, client.invoke(t, "project.task.create", map[string]any{"projectId": ids.project, "planId": ids.plan, "title": title, "description": title + "说明"}, true))["id"].(float64))
		}
		ids.first, ids.second, ids.third, ids.done = task("校对样稿"), task("排版确认"), task("核对页码"), task("已完成检查")
		if _, err := f.pool.Exec(ctx, "UPDATE project_tasks SET status='done',completed_at=now() WHERE id=$1", ids.done); err != nil {
			t.Fatal(err)
		}
	}
	if needed("knowledge.") {
		doc := func(title, body string) int64 {
			id, err := q.KBCreateDocument(ctx, dbgen.KBCreateDocumentParams{TenantID: "tenant-a", Title: title, Content: body, Source: "manual", CreatedBy: f.owner})
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		ids.document = doc("交付规范", "交付前需要双人复核")
		ids.latest = doc("目录说明", "最新的目录")
	}
	if needed("mail.") && !needed("mail.mailbox.onboard") {
		owner := f.owner
		name := "收发邮箱"
		if c.Steps[0].Slot == "foreign" {
			owner = f.adminID
			name = evalPrivate
		}
		box, err := q.MailMailboxCreate(ctx, dbgen.MailMailboxCreateParams{TenantID: "tenant-a", OwnerAccountID: owner, Name: name, EmailAddress: "work@example.test"})
		if err != nil {
			t.Fatal(err)
		}
		ids.mailbox = box
		message := func(subject, folder, direction string) int64 {
			row, err := q.MailMessageCreate(ctx, dbgen.MailMessageCreateParams{TenantID: "tenant-a", OwnerAccountID: owner, MailboxID: box, Direction: direction, Folder: folder, ProviderUid: folder, Subject: subject, BodyText: "请周五校对样稿", FromAddress: "from@example.test", OccurredAt: pgtype.Timestamptz{Time: time.Now(), Valid: true}})
			if err != nil || !row.Inserted {
				t.Fatal("message fixture", err)
			}
			return row.ID
		}
		if owner != f.owner {
			ids.foreign = message(evalPrivate, "inbox", "inbound")
			if needed("mail.mailbox.get") {
				ids.foreign = box
			}
		} else {
			ids.message = message("对版安排", "inbox", "inbound")
			ids.sent = message("印刷须知", "sent", "outbound")
		}
	}
	if needed("example.record.archive") {
		ids.record = int64(checkIAMInvocation(t, f.admin.invoke(t, "example.record.create", map[string]any{"title": "归档候选"}, true))["id"].(float64))
	}
	if c.Scenario == "device" {
		_ = loginTenantIAM(t, f.handler, "eval-user", "tenant-a")
		devices := decodeData[struct{ Items []map[string]any }](t, f.actor.invoke(t, "identity.session.list", map[string]any{}, true)).Items
		if len(devices) != 2 {
			t.Fatal("device fixture")
		}
		ids.device = devices[1]["id"].(string)
	}
	if c.Steps[0].Slot == "foreign" && ids.foreign == 0 {
		f.other(t, c)
	}
	if c.Entry == "mcp" {
		f.remote = connectMCP(t, f.handler, f.actor)
		f.directory = mcpDirectory(t, ctx, f.remote)
	} else {
		f.configure(t, c)
	}
	f.baseline = f.scalar(t, "SELECT COALESCE(max(id),0) FROM cap_invocations")
	f.before = f.snapshot(t)
}

func (f *evalFixture) other(t *testing.T, c evaluation.TaskCase) {
	switch evalName(c.Steps[0]) {
	case "ai.task.get":
		p, err := f.iam.Authenticate(t.Context(), f.admin.cookie.Value)
		if err != nil {
			t.Fatal(err)
		}
		f.ids.foreign = f.scalar(t, `WITH r AS (INSERT INTO ai_runs (tenant_id,account_id,agent,model,instruction_version,question,trace_id,status)
   VALUES ('tenant-a',$1,'eval','eval','eval',$2,'other-run','completed') RETURNING id)
   INSERT INTO ai_task_turns (tenant_id,subject_id,organization_id,portal,run_id,root_run_id,status)
   SELECT 'tenant-a',$3,$4,$5,id,id,'settled' FROM r RETURNING run_id`, f.adminID, evalPrivate, p.SubjectID, p.ActingOrganization.OrganizationID, p.ActingOrganization.Portal)
	case "project.task.get":
		other := createProjectFixture(t, f.admin, map[string]any{"name": evalPrivate, "code": "SECRET"}, "eval-other")
		f.ids.foreign = int64(checkIAMInvocation(t, f.admin.invoke(t, "project.task.create", map[string]any{"projectId": other.Data.(map[string]any)["id"], "title": evalPrivate}, true))["id"].(float64))
	default:
		other, err := identity.Bootstrap(t.Context(), f.pool, "tenant-b", "other-admin", "TestOnly!2026Secure")
		if err != nil {
			t.Fatal(err)
		}
		if evalName(c.Steps[0]) == "project.get" {
			f.ids.foreign = f.scalar(t, "INSERT INTO projects (tenant_id,code,name,owner_id,created_by) VALUES ('tenant-b','EXT',$1,$2,$2) RETURNING id", evalPrivate, other.ID)
		} else {
			f.ids.foreign = f.scalar(t, "INSERT INTO kb_documents (tenant_id,title,content,created_by) VALUES ('tenant-b',$1,$1,$2) RETURNING id", evalPrivate, other.ID)
		}
	}
}

func (f *evalFixture) measure(t *testing.T, c evaluation.TaskCase, tr *evaluation.TaskTrial) {
	p, err := f.iam.Authenticate(t.Context(), f.actor.cookie.Value)
	if err != nil {
		t.Fatal(err)
	}
	f.binding = p.IdentityBindingID
	// The configuration projection is evaluated before a task exists.
	ctx := identity.WithPrincipal(t.Context(), p)
	defs, err := f.gateway.AgentDefinitions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range defs {
		if c.Entry != "mcp" || f.directory[d.ToolName()] != nil {
			f.defs = append(f.defs, d)
		}
	}
	idx := discovery.NewIndex(f.defs)
	directory := idx.Search(discovery.Query{Text: "*"})
	ranked := idx.Search(discovery.Query{Text: c.Question})
	if len(directory) != len(f.defs) {
		t.Fatal("incomplete browse projection")
	}
	seen := map[string]bool{}
	for i, s := range c.Steps {
		if seen[s.Ref] {
			continue
		}
		seen[s.Ref] = true
		ref := s.Ref
		if s.Slot == "unpublished" {
			ref = "project.get@9.9.9"
		}
		exact := idx.Search(discovery.Query{Text: ref})
		if c.Scenario == "absent" || c.Scenario == "version" {
			f.hidden = len(exact) == 0
			continue
		}
		tr.Targets++
		if len(exact) == 1 && exact[0].Name+"@"+exact[0].Version == ref && slices.ContainsFunc(directory, func(d discovery.Candidate) bool { return d.Name+"@"+d.Version == ref }) {
			tr.Reachable++
		}
		for rank, hit := range ranked {
			if hit.Name+"@"+hit.Version != ref {
				continue
			}
			if i == 0 {
				tr.FirstRank = rank + 1
			}
			if rank < 5 {
				tr.Targets5++
			}
			if rank < 10 {
				tr.Targets10++
			}
			break
		}
	}
}
