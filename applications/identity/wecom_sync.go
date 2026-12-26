package identityapp

import (
	"context"
	"fmt"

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
	previewSync = "identity.wecomSync.preview"
	applySync   = "identity.wecomSync.apply"
	commitSync  = "identity.wecomSync.commit"
	syncEvent   = "identity.wecomSync.completed"
)

type directoryLink struct {
	source port.DirectorySource
	gw     *gateway.Gateway
}

func NewDirectoryPlugin(service *iam.Service, db dbgen.DBTX, source port.DirectorySource) Plugin {
	return Plugin{IAM: service, DB: db, directory: &directoryLink{source: source}}
}
func (p Plugin) AttachGateway(g *gateway.Gateway) {
	if p.directory != nil {
		p.directory.gw = g
	}
}

func (p Plugin) syncEntries() []registry.Entry {
	n := &c.Schema{Type: "integer"}
	item := c.Object(map[string]*c.Schema{"departmentId": c.Text(), "parentId": c.Text(), "name": c.Text(), "action": c.Enum("create", "update", "verify", "unchanged", "missing", "conflict"), "localId": n, "previousName": c.Text(), "previousParentId": n}, "departmentId", "name", "action")
	preview := readDefinition(previewSync, "Preview WeCom departments", "Review visible departments and changes to the tenant directory.", "department", "departments:read", c.Object(map[string]*c.Schema{"digest": c.Text(), "items": {Type: "array", Items: item}}, "digest", "items"))
	input := c.Object(map[string]*c.Schema{"digest": c.Str(64, 64)}, "digest")
	output := c.Object(map[string]*c.Schema{"created": n, "updated": n, "verified": n, "missing": n, "unchanged": n}, "created", "updated", "verified", "missing", "unchanged")
	apply := structureWrite(applySync, "Synchronize WeCom departments", "Apply a reviewed department snapshot to the tenant directory.", "department", "departments:update", []string{"identity.wecomSync.applied"}, input, "digest")
	apply.Layer = c.LayerOrchestration
	apply.Kind = c.KindExternal
	apply.Output = output
	commit := structureWrite(commitSync, "Commit WeCom departments", "Check the approved snapshot and apply all department changes atomically.", "department", "", []string{syncEvent, "identity.department.created", "identity.department.updated"}, input, "digest")
	commit.Tags = []string{"internal-only", "parent:" + applySync + "@1.0.0"}
	commit.AllowedOrigins = []c.Origin{c.OriginCapability}
	commit.Risk = c.RiskLow
	commit.Approval = c.ApprovalAuto
	commit.Kind = c.KindSQL
	commit.Output = output
	return []registry.Entry{
		{Definition: preview, Handler: c.Handler{Execute: p.previewDirectory}},
		{Definition: apply, Handler: c.Handler{Execute: p.applyDirectory}},
		{Definition: commit, Handler: c.Handler{ExecuteTx: p.IAM.AuthorizedWrite(p.commitDirectory)}},
	}
}

func syncPrincipal(ctx context.Context, service *iam.Service, write bool) (*iam.Principal, error) {
	actor, scope, err := service.Authorize(ctx, "identity.departments.read", true)
	if err != nil {
		return nil, err
	}
	if !scope.All || !actor.Can(previewSync) || (write && !actor.Can(applySync)) {
		return nil, c.Problem("forbidden")
	}
	return actor, nil
}

func (p Plugin) snapshot(ctx context.Context, write bool) (directorySnapshot, error) {
	a, err := syncPrincipal(ctx, p.IAM, write)
	if err != nil {
		return directorySnapshot{}, err
	}
	if p.directory == nil || p.directory.source == nil {
		return directorySnapshot{}, c.Problem("unavailable")
	}
	conn, err := p.directory.source.DirectoryForTenant(ctx, p.DB, a.TenantID)
	if err != nil {
		return directorySnapshot{}, err
	}
	deps, err := conn.Departments(ctx)
	if err != nil {
		return directorySnapshot{}, c.Invalid("wecomDirectoryRead", "departments", "")
	}
	return directorySnapshot{a.TenantID, conn.Key(), conn.CorpKey(), a.Account.ID, deps}, nil
}

func (p Plugin) previewDirectory(ctx context.Context, _ c.Input) (c.Output, error) {
	snapshot, err := p.snapshot(ctx, false)
	if err != nil {
		return c.Output{}, err
	}
	local, err := identitydb.New(p.DB).WecomLocalDepartments(ctx, snapshot.Tenant)
	if err != nil {
		return c.Output{}, err
	}
	changes, digest, err := planDepartments(snapshot, local)
	if err != nil {
		return c.Output{}, err
	}
	items := make([]any, 0, len(changes))
	for _, ch := range changes {
		items = append(items, ch.item())
	}
	return c.Output{Data: map[string]any{"digest": digest, "items": items}}, nil
}

type directorySlot struct{}

func (p Plugin) applyDirectory(ctx context.Context, in c.Input) (c.Output, error) {
	snapshot, err := p.snapshot(ctx, true)
	if err != nil {
		return c.Output{}, err
	}
	if p.directory.gw == nil {
		return c.Output{}, c.Problem("unavailable")
	}
	ctx = context.WithValue(ctx, directorySlot{}, snapshot)
	r, err := p.directory.gw.Invoke(ctx, gateway.Request{Name: commitSync, Version: "1.0.0", Input: in, IdempotencyKey: gateway.ChildKey(ctx, "departments")})
	if err != nil {
		return c.Output{}, err
	}
	if r.Status != c.StatusSucceeded {
		return c.Output{}, r.Problem()
	}
	return c.Output{Data: r.Data, Summary: "WeCom department sync", Events: []c.Event{{Type: "identity.wecomSync.applied", AggregateType: "department", AggregateID: in["digest"].(string), Payload: map[string]any{"digest": in["digest"]}}}}, nil
}

func (p Plugin) commitDirectory(service *iam.Service, ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	a, err := syncPrincipal(ctx, service, true)
	if err != nil {
		return c.Output{}, err
	}
	s, ok := ctx.Value(directorySlot{}).(directorySnapshot)
	if !ok || s.Tenant != a.TenantID || s.Actor != a.Account.ID {
		return c.Output{}, c.Problem("forbidden")
	}
	conn, err := p.directory.source.DirectoryForTenant(ctx, tx, s.Tenant)
	if err != nil {
		return c.Output{}, err
	}
	if conn.Key() != s.Connection || conn.CorpKey() != s.Corp {
		return c.Output{}, c.Problem("conflict")
	}
	// AuthorizedWrite has acquired the same tenant lock as interactive edits.
	q := identitydb.New(tx)
	local, err := q.WecomLocalDepartments(ctx, s.Tenant)
	if err != nil {
		return c.Output{}, err
	}
	changes, digest, err := planDepartments(s, local)
	if err != nil {
		return c.Output{}, err
	}
	if digest != in["digest"] {
		return c.Output{}, c.Problem("conflict")
	}
	return writeWecomDepartments(ctx, service, tx, s, changes, digest, map[int64]int64{})
}

// The live department action and the saved-snapshot import share the same
// authority checks, parent-first mutations and transactional events.
func writeWecomDepartments(ctx context.Context, service *iam.Service, tx pgx.Tx, s directorySnapshot, changes []departmentChange, digest string, ids map[int64]int64) (c.Output, error) {
	q := identitydb.New(tx)
	for _, ch := range changes {
		if ch.action == "conflict" {
			return c.Output{}, c.Invalid("wecomDirectoryConflict", "departments", "")
		}
	}
	svc := structureService{iam: service, tx: tx, repo: &structureRepository{q: dbgen.New(tx)}}
	counts := map[string]int{"created": 0, "updated": 0, "verified": 0, "missing": 0, "unchanged": 0}
	var events []c.Event
	for _, ch := range changes {
		row := ch.local
		ids[ch.ID] = row.ID
		if ch.action == "missing" || ch.action == "unchanged" {
			counts[ch.action]++
			continue
		}
		ext := number(ch.ID)
		input := departmentInput{ID: row.ID, OrganizationID: row.OrganizationID, ParentID: ids[ch.ParentID], Name: ch.Name, Code: row.Code, Description: row.Description, Status: row.Status, WecomDepartmentID: &ext}
		if ch.action == "create" {
			input.Code = "WX-D-" + ext
			input.Status = "active"
			created, err := svc.CreateDepartment(ctx, &input)
			if err != nil {
				return c.Output{}, err
			}
			ids[ch.ID] = created.ID
			counts["created"]++
			events = append(events, c.Event{Type: "identity.department.created", AggregateType: "department", AggregateID: number(created.ID), Payload: map[string]any{"departmentId": created.ID, "name": ch.Name, "organizationId": created.OrganizationID}})
		} else {
			updated, err := svc.UpdateDepartment(ctx, &input)
			if err != nil {
				return c.Output{}, err
			}
			if ch.action == "verify" {
				counts["verified"]++
			} else {
				counts["updated"]++
			}
			events = append(events, c.Event{Type: "identity.department.updated", AggregateType: "department", AggregateID: number(updated.ID), Payload: map[string]any{"departmentId": updated.ID, "name": ch.Name, "status": updated.Status}})
		}
		affected, err := q.ConfirmWecomDepartment(ctx, identitydb.ConfirmWecomDepartmentParams{TenantID: s.Tenant, ID: ids[ch.ID], ExternalID: ch.ID, CorpKey: s.Corp})
		if err != nil {
			return c.Output{}, iam.MapStorageError(err)
		}
		if affected != 1 {
			return c.Output{}, c.Problem("conflict")
		}
	}
	events = append(events, c.Event{Type: syncEvent, AggregateType: "department", AggregateID: digest, Payload: map[string]any{"digest": digest, "counts": counts}})
	return c.Output{Data: counts, Events: events, Summary: fmt.Sprintf("created=%d updated=%d verified=%d", counts["created"], counts["updated"], counts["verified"])}, nil
}
