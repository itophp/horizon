package identityapp

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	iam "horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen/identitydb"
)

const (
	importSnapshot    = "identity.wecomSync.import"
	importedEvent     = "identity.wecomSync.imported"
	addedAssignment   = "identity.departmentMembership.added"
	removedAssignment = "identity.departmentMembership.removed"
	employeeCreated   = "identity.wecomSync.employeeCreated"
)

func (p Plugin) importEntry() registry.Entry {
	d := structureWrite(importSnapshot, "Import reviewed WeCom directory", "Import departments, linked accounts, assignments and missing employee records from the reviewed snapshot.",
		snapshotEntity, "accounts:create", []string{importedEvent, syncEvent, "identity.department.created", "identity.department.updated", "identity.account.created", "identity.account.updated", addedAssignment, removedAssignment},
		c.Object(map[string]*c.Schema{"digest": c.Str(64, 64)}, "digest"), "digest")
	d.Entities = []string{snapshotEntity, "department", "identity_wecom_account", AccountProfileEntity, "account", "security_principal", "login_account", "password_credential", "tenant_membership"}
	d.Kind = c.KindSQL
	if p.Employees != nil {
		d.Entities = append(d.Entities, "hr_employee", "hr_person_number")
		d.SuccessEvents = append(d.SuccessEvents, employeeCreated)
	}
	counts := map[string]*c.Schema{}
	for _, key := range []string{"revision", "departmentsCreated", "departmentsUpdated", "accountsCreated", "accountsUpdated", "assignmentsAdded", "assignmentsRemoved", "employeesCreated"} {
		counts[key] = &c.Schema{Type: "integer"}
	}
	d.Output = c.Object(counts, "revision", "departmentsCreated", "departmentsUpdated", "accountsCreated", "accountsUpdated", "assignmentsAdded", "assignmentsRemoved", "employeesCreated")
	return registry.Entry{Definition: d, Handler: c.Handler{ExecuteTx: p.IAM.AuthorizedWrite(p.importDirectory)}}
}

func requireFull(ctx context.Context, service *iam.Service, permission string) error {
	_, scope, err := service.Authorize(ctx, permission, true)
	if err != nil {
		return err
	}
	if !scope.All {
		return c.Problem("forbidden")
	}
	return nil
}

// AuthorizedWrite holds the tenant write lock shared with snapshot replacement,
// interactive account administration and changes to assignments.
func (p Plugin) importDirectory(service *iam.Service, ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	if err := requireFull(ctx, service, importSnapshot); err != nil {
		return c.Output{}, err
	}
	a, conn, err := p.snapshotAccess(ctx, service, tx, false)
	if err != nil {
		return c.Output{}, err
	}
	q := identitydb.New(tx)
	row, err := q.WecomSnapshot(ctx, identitydb.WecomSnapshotParams{TenantID: a.TenantID, CorpKey: conn.CorpKey(), ConnectionKey: conn.Key()})
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{}, c.Invalid("wecomImportStale", "digest", "")
	}
	if err != nil {
		return c.Output{}, err
	}
	var data directoryData
	if err = json.Unmarshal(row.Directory, &data); err != nil {
		return c.Output{}, err
	}
	plan, err := p.planImport(ctx, tx, a, conn, data, row.Revision)
	if err != nil {
		return c.Output{}, err
	}
	if plan.digest != in["digest"] {
		return c.Output{}, c.Invalid("wecomImportStale", "digest", "")
	}
	if plan.issue != "" {
		return c.Output{}, c.Invalid(plan.issue, "digest", "")
	}
	if err = plan.authorize(ctx, service); err != nil {
		return c.Output{}, err
	}
	ids := map[int64]int64{}
	departments, err := writeWecomDepartments(ctx, service, tx, plan.source, plan.departments, plan.digest, ids)
	if err != nil {
		return c.Output{}, err
	}
	dc := departments.Data.(map[string]int)
	counts := map[string]int64{"revision": row.Revision, "departmentsCreated": int64(dc["created"]), "departmentsUpdated": int64(dc["updated"] + dc["verified"]), "accountsCreated": 0, "accountsUpdated": 0, "assignmentsAdded": 0, "assignmentsRemoved": 0}
	events := departments.Events
	for _, change := range plan.members {
		if change.action == "unchanged" {
			continue
		}
		memberEvents, err := change.apply(ctx, tx, service, plan.source, ids)
		if err != nil {
			return c.Output{}, err
		}
		events = append(events, memberEvents...)
		if change.action == "create" {
			counts["accountsCreated"]++
		} else {
			counts["accountsUpdated"]++
		}
		counts["assignmentsAdded"] += int64(len(change.add))
		counts["assignmentsRemoved"] += int64(len(change.remove))
	}
	counts["employeesCreated"] = 0
	if len(plan.newEmployees) > 0 {
		created, err := p.Employees.CreateDirectoryEmployees(ctx, tx, plan.source.Corp, plan.newEmployees)
		if err != nil {
			return c.Output{}, err
		}
		counts["employeesCreated"] = int64(len(created))
		for _, id := range created {
			events = append(events, c.Event{Type: employeeCreated, AggregateType: "hr_employee", AggregateID: number(id), Payload: map[string]any{"id": number(id), "revision": 1}})
		}
	}
	events = append(events, c.Event{Type: importedEvent, AggregateType: snapshotEntity, AggregateID: plan.digest, Payload: map[string]any{"counts": counts}})
	return c.Output{Data: counts, Events: events}, nil
}

func (plan importPlan) authorize(ctx context.Context, service *iam.Service) error {
	needed := map[string]bool{}
	for _, d := range plan.departments {
		switch d.action {
		case "create":
			needed["identity.department.create"] = true
		case "verify", "update":
			needed["identity.department.update"] = true
		}
	}
	for _, m := range plan.members {
		if m.action == "create" {
			needed["identity.account.create"] = true
		}
		if m.action == "update" {
			needed["identity.account.update"] = true
		}
		if len(m.add) > 0 {
			needed["identity.departmentMembership.add"] = true
		}
		if len(m.remove) > 0 {
			needed["identity.departmentMembership.remove"] = true
		}
	}
	for permission := range needed {
		if err := requireFull(ctx, service, permission); err != nil {
			return err
		}
	}
	return nil
}

func (ch memberChange) apply(ctx context.Context, tx pgx.Tx, service *iam.Service, source directorySnapshot, ids map[int64]int64) ([]c.Event, error) {
	m, a := ch.member, ch.account
	accountID := a.AccountID
	event := "identity.account.updated"
	if accountID == 0 {
		// Only IAM retains a salted hash. The password is never an invocation input,
		// an event field, a returned value or a shared bootstrap secret.
		var entropy [93]byte
		if _, err := rand.Read(entropy[:]); err != nil {
			return nil, err
		}
		input := iam.AccountInput{Username: m.UserID, FullName: m.Name, Status: "active", Password: base64.RawURLEncoding.EncodeToString(entropy[:]) + "aA1!"}
		created, err := service.CreateAccount(ctx, &input)
		if err != nil {
			return nil, err
		}
		accountID = created.ID
		event = "identity.account.created"
	} else if ch.rename() {
		if _, err := service.UpdateAccount(ctx, &iam.AccountInput{ID: accountID, Username: a.Username, FullName: m.Name, Email: a.Email, Status: a.Status}); err != nil {
			return nil, err
		}
	}
	events := []c.Event{{Type: event, AggregateType: "account", AggregateID: number(accountID), Payload: map[string]any{"accountId": accountID}}}
	q := identitydb.New(tx)
	raw, err := json.Marshal(m.Departments)
	if err != nil {
		return nil, err
	}
	saved, err := q.SaveWecomAccount(ctx, identitydb.SaveWecomAccountParams{
		TenantID: source.Tenant, CorpKey: source.Corp, AccountID: accountID, WecomUserid: m.UserID, DepartmentIds: raw, MainID: ids[m.MainDepartment],
	})
	if err != nil {
		return nil, iam.MapStorageError(err)
	}
	if saved != 1 {
		return nil, c.Problem("conflict")
	}
	for _, external := range ch.add {
		department := ids[external]
		result, err := changeMembership(ctx, tx, source.Tenant, membershipInput{AccountID: accountID, DepartmentID: department}, true, addedAssignment)
		if err != nil {
			return nil, err
		}
		if result.Events[0].Type != addedAssignment {
			return nil, c.Problem("conflict")
		}
		marked, err := q.MarkWecomAssignment(ctx, identitydb.MarkWecomAssignmentParams{TenantID: source.Tenant, AccountID: accountID, DepartmentID: department, CorpKey: source.Corp})
		if err != nil {
			return nil, iam.MapStorageError(err)
		}
		if marked != 1 {
			return nil, c.Problem("conflict")
		}
		events = append(events, result.Events...)
	}
	for _, id := range ch.remove {
		result, err := changeMembership(ctx, tx, source.Tenant, membershipInput{AccountID: accountID, DepartmentID: id}, false, removedAssignment)
		if err != nil {
			return nil, err
		}
		if result.Events[0].Type != removedAssignment {
			return nil, c.Problem("conflict")
		}
		events = append(events, result.Events...)
	}
	return events, nil
}
