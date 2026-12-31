package identityapp

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"horizon/applications/identity/port"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	iam "horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	"horizon/internal/repository/dbgen/identitydb"
)

const (
	readSnapshot = "identity.wecomSync.read"
	pullSnapshot = "identity.wecomSync.pull"
	saveSnapshot = "identity.wecomSync.save"
	savedEvent   = "identity.wecomSync.saved"
	pulledEvent  = "identity.wecomSync.pulled"
)

type directoryData struct {
	Departments []port.Department
	Members     []port.Member
}

type pendingSnapshot struct {
	key             identitydb.WecomSnapshotParams
	actor, previous int64
	directoryData
}
type pendingSlot struct{}

func (p Plugin) snapshotEntries() []registry.Entry {
	n := &c.Schema{Type: "integer"}
	department := c.Object(map[string]*c.Schema{
		"id": c.Text(), "name": c.Text(), "parent": c.Text(), "previousName": c.Text(), "previousParent": c.Text(),
		"action": c.Enum("create", "verify", "update", "unchanged", "missing", "conflict"),
	}, "id", "name", "action")
	member := c.Object(map[string]*c.Schema{
		"id": n, "name": c.Text(), "departments": c.Text(), "main": c.Text(), "linked": c.Bool(), "action": c.Text(), "employee": c.Text(),
	}, "id", "name", "departments", "main", "linked")
	read := readDefinition(readSnapshot, "Review WeCom directory snapshot", "Review the last complete directory and compare it to local records.", snapshotEntity, "accounts:read", c.Object(map[string]*c.Schema{
		"departments": {Type: "array", Items: department}, "members": {Type: "array", Items: member},
		"importDigest": c.Text(), "blocked": c.Bool(), "pending": n, "syncedAt": c.Text(), "revision": n, "departmentCount": n, "memberCount": n,
	}, "departments", "members", "revision", "departmentCount", "memberCount"))
	read.Entities = []string{snapshotEntity, "department", "identity_wecom_account", "account", AccountProfileEntity, "login_account"}
	if p.Employees != nil {
		read.Entities = append(read.Entities, "hr_employee", "hr_person_number")
	}
	input := c.Object(map[string]*c.Schema{})
	output := c.Object(map[string]*c.Schema{"revision": n, "departmentCount": n, "memberCount": n}, "revision", "departmentCount", "memberCount")
	pull := structureWrite(pullSnapshot, "Fetch WeCom directory", "Replace only the review snapshot after a complete read. No accounts or departments are created.", snapshotEntity, "accounts:update", []string{pulledEvent}, input)
	pull.Layer, pull.Kind, pull.Output = c.LayerOrchestration, c.KindExternal, output
	save := structureWrite(saveSnapshot, "Save WeCom directory snapshot", "Atomically replace the reviewed enterprise directory snapshot.", snapshotEntity, "", []string{savedEvent}, input)
	save.Tags = []string{"internal-only", "parent:" + pullSnapshot + "@1.0.0"}
	save.AllowedOrigins = []c.Origin{c.OriginCapability}
	save.Risk, save.Approval, save.Kind, save.Output = c.RiskLow, c.ApprovalAuto, c.KindSQL, output
	return []registry.Entry{
		{Definition: read, Handler: c.Handler{Execute: p.readWecomSnapshot}},
		p.importEntry(),
		{Definition: pull, Handler: c.Handler{Execute: p.pullWecomSnapshot}},
		{Definition: save, Handler: c.Handler{ExecuteTx: p.IAM.AuthorizedWrite(p.saveWecomSnapshot)}},
	}
}

func (p Plugin) snapshotAccess(ctx context.Context, service *iam.Service, db dbgen.DBTX, write bool) (*iam.Principal, port.Directory, error) {
	a, accounts, err := service.Authorize(ctx, "identity.accounts.admin.read", true)
	if err != nil {
		return nil, nil, err
	}
	departments, err := service.ScopeFor(ctx, a, "identity.departments.read", true)
	if err != nil {
		return nil, nil, err
	}
	if !accounts.All || !departments.All || !a.Can(readSnapshot) || (write && !a.Can(pullSnapshot)) {
		return nil, nil, c.Problem("forbidden")
	}
	if p.directory == nil || p.directory.source == nil {
		return nil, nil, c.Problem("unavailable")
	}
	conn, err := p.directory.source.DirectoryForTenant(ctx, db, a.TenantID)
	return a, conn, err
}

func collectDirectory(ctx context.Context, conn port.Directory) (directoryData, error) {
	deps, err := conn.Departments(ctx)
	if err != nil {
		return directoryData{}, c.Invalid("wecomDirectoryRead", "departments", "")
	}
	// Validate the full hierarchy before it can replace a successful snapshot.
	changes, _, err := planDepartments(directorySnapshot{Departments: deps}, nil)
	if err != nil {
		return directoryData{}, err
	}
	data := directoryData{Departments: deps, Members: []port.Member{}}
	seen := map[string]int{}
	for _, dep := range changes {
		users, err := conn.DepartmentMembers(ctx, dep.ID)
		if err != nil {
			return directoryData{}, c.Invalid("wecomDirectoryRead", "members", "")
		}
		for _, user := range users {
			key := strings.ToLower(user.UserID)
			index, ok := seen[key]
			if !ok {
				index = len(data.Members)
				seen[key] = index
				data.Members = append(data.Members, user)
			} else {
				current := &data.Members[index]
				if current.MainDepartment != 0 && user.MainDepartment != 0 && current.MainDepartment != user.MainDepartment {
					return directoryData{}, c.Problem("conflict")
				}
				if current.Name == "" {
					current.Name = user.Name
				}
				if current.MainDepartment == 0 {
					current.MainDepartment = user.MainDepartment
				}
				current.Departments = append(current.Departments, user.Departments...)
			}
		}
	}
	for i := range data.Members {
		m := &data.Members[i]
		slices.Sort(m.Departments)
		m.Departments = slices.Compact(m.Departments)
	}
	return data, nil
}

func (p Plugin) pullWecomSnapshot(ctx context.Context, _ c.Input) (c.Output, error) {
	a, conn, err := p.snapshotAccess(ctx, p.IAM, p.DB, true)
	if err != nil {
		return c.Output{}, err
	}
	key := identitydb.WecomSnapshotParams{TenantID: a.TenantID, CorpKey: conn.CorpKey(), ConnectionKey: conn.Key()}
	rev, err := identitydb.New(p.DB).WecomSnapshotRevision(ctx, identitydb.WecomSnapshotRevisionParams{TenantID: key.TenantID, CorpKey: key.CorpKey})
	if err != nil {
		return c.Output{}, err
	}
	data, err := collectDirectory(ctx, conn)
	if err != nil {
		return c.Output{}, err
	}
	if p.directory.gw == nil {
		return c.Output{}, c.Problem("unavailable")
	}
	ctx = context.WithValue(ctx, pendingSlot{}, pendingSnapshot{key, a.Account.ID, rev, data})
	result, err := p.directory.gw.Invoke(ctx, gateway.Request{Name: saveSnapshot, Version: "1.0.0", Input: c.Input{}, IdempotencyKey: gateway.ChildKey(ctx, "snapshot")})
	if err != nil {
		return c.Output{}, err
	}
	if result.Status != c.StatusSucceeded {
		return c.Output{}, result.Problem()
	}
	return c.Output{Data: result.Data, Events: []c.Event{{Type: pulledEvent, AggregateType: snapshotEntity, AggregateID: key.CorpKey, Payload: map[string]any{"departments": len(data.Departments), "members": len(data.Members)}}}}, nil
}

func (p Plugin) saveWecomSnapshot(service *iam.Service, ctx context.Context, tx pgx.Tx, _ c.Input) (c.Output, error) {
	a, conn, err := p.snapshotAccess(ctx, service, tx, true)
	if err != nil {
		return c.Output{}, err
	}
	staged, ok := ctx.Value(pendingSlot{}).(pendingSnapshot)
	if !ok || staged.actor != a.Account.ID || staged.key.TenantID != a.TenantID {
		return c.Output{}, c.Problem("forbidden")
	}
	if staged.key.CorpKey != conn.CorpKey() || staged.key.ConnectionKey != conn.Key() {
		return c.Output{}, c.Problem("conflict")
	}
	raw, err := json.Marshal(staged.directoryData)
	if err != nil {
		return c.Output{}, err
	}
	rev, err := identitydb.New(tx).SaveWecomSnapshot(ctx, identitydb.SaveWecomSnapshotParams{
		TenantID: a.TenantID, CorpKey: conn.CorpKey(), ConnectionKey: conn.Key(), Previous: staged.previous, Directory: raw,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{}, c.Problem("conflict")
	}
	if err != nil {
		return c.Output{}, err
	}
	counts := map[string]any{"revision": rev, "departmentCount": len(staged.Departments), "memberCount": len(staged.Members)}
	return c.Output{Data: counts, Events: []c.Event{{Type: savedEvent, AggregateType: snapshotEntity, AggregateID: conn.CorpKey(), Payload: counts}}}, nil
}

func (p Plugin) readWecomSnapshot(ctx context.Context, _ c.Input) (c.Output, error) {
	a, conn, err := p.snapshotAccess(ctx, p.IAM, p.DB, false)
	if err != nil {
		return c.Output{}, err
	}
	q := identitydb.New(p.DB)
	row, err := q.WecomSnapshot(ctx, identitydb.WecomSnapshotParams{TenantID: a.TenantID, CorpKey: conn.CorpKey(), ConnectionKey: conn.Key()})
	result := map[string]any{"departments": []any{}, "members": []any{}, "revision": 0, "departmentCount": 0, "memberCount": 0}
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{Data: result}, nil
	}
	if err != nil {
		return c.Output{}, err
	}
	var data directoryData
	if err = json.Unmarshal(row.Directory, &data); err != nil {
		return c.Output{}, err
	}
	result["revision"] = row.Revision
	result["syncedAt"] = row.SyncedAt.Time.UTC().Format(time.RFC3339)
	result["departmentCount"] = len(data.Departments)
	result["memberCount"] = len(data.Members)
	// Full directory review is shared by the administrator and their Agent.
	invocation, ok := gateway.CurrentInvocation(ctx)
	if origin := invocation.AuthorizationOrigin(); !ok || (origin != c.OriginHumanUI && origin != c.OriginAgent) {
		return c.Output{Data: result}, nil
	}
	plan, err := p.planImport(ctx, p.DB, a, conn, data, row.Revision)
	if err != nil {
		return c.Output{}, err
	}
	result["importDigest"], result["blocked"], result["pending"] = plan.digest, plan.issue != "", plan.pending
	changes, local := plan.departments, plan.local
	names, previous := map[int64]string{}, map[int64]string{}
	for _, dep := range data.Departments {
		names[dep.ID] = dep.Name
	}
	for _, dep := range local {
		previous[dep.ID] = dep.Name
	}
	departments := make([]any, 0, len(changes))
	for _, ch := range changes {
		departments = append(departments, map[string]any{"id": number(ch.ID), "name": ch.Name, "action": ch.action, "parent": names[ch.ParentID], "previousName": ch.local.Name, "previousParent": previous[ch.local.ParentID]})
	}
	members := make([]any, 0, len(data.Members))
	for i, m := range data.Members {
		labels := []string{}
		for _, id := range m.Departments {
			if label := names[id]; label != "" {
				labels = append(labels, label)
			}
		}
		members = append(members, map[string]any{"id": i + 1, "name": m.Name, "linked": plan.members[i].account.AccountID != 0, "action": plan.members[i].action, "employee": plan.members[i].employee, "departments": strings.Join(labels, ", "), "main": names[m.MainDepartment]})
	}
	result["departments"], result["members"] = departments, members
	return c.Output{Data: result}, nil
}
