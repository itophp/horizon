package identityapp

import (
	"context"
	"fmt"
	"github.com/jackc/pgx/v5"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	iam "horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen/identitydb"
)

func (p Plugin) optionsEntry() registry.Entry {
	option := contracts.Object(map[string]*contracts.Schema{"id": {Type: "integer"}, "label": contracts.Text(), "code": contracts.Text()}, "id", "label", "code")
	d := readDefinition("identity.account.options", "Find accounts", "Search active accounts within the current directory scope.", "account", "accounts:read", contracts.Object(map[string]*contracts.Schema{"items": {Type: "array", Items: option}}, "items"))
	d.Input = contracts.Object(map[string]*contracts.Schema{"search": contracts.Text(), "ids": contracts.Array(contracts.Int(1, 1<<53-1), 0, 200)}, "search", "ids")
	return registry.Entry{Definition: d, Handler: contracts.Handler{Execute: func(ctx context.Context, in contracts.Input) (contracts.Output, error) {
		var query struct {
			Search string
			IDs    []int64
		}
		if err := contracts.Bind(in, &query); err != nil {
			return contracts.Output{}, err
		}
		options, err := p.IAM.ReferenceOptions(ctx, "accounts", query.Search, query.IDs...)
		if err != nil {
			return contracts.Output{}, err
		}
		items := make([]map[string]any, 0, len(options))
		for _, o := range options {
			items = append(items, map[string]any{"id": o.ID, "label": o.Label, "code": o.Code})
		}
		return contracts.Output{Data: map[string]any{"items": items}}, nil
	}}}
}

func validateReportingTarget(ctx context.Context, service *iam.Service, id int64) error {
	if id == 0 {
		return nil
	}
	options, err := service.ReferenceOptions(ctx, "accounts", "", id)
	if err != nil {
		return err
	}
	if len(options) != 1 {
		return contracts.Problem("forbidden")
	}
	return nil
}

func (s *structureService) setManager(ctx context.Context, tenant string, department, id int64) error {
	if err := validateReportingTarget(ctx, s.iam, id); err != nil {
		return err
	}
	q := identitydb.New(s.tx)
	if id == 0 {
		return iam.MapStorageError(q.ClearManager(ctx, identitydb.ClearManagerParams{TenantID: tenant, DepartmentID: department}))
	}
	return iam.MapStorageError(q.SetManager(ctx, identitydb.SetManagerParams{TenantID: tenant, DepartmentID: department, ManagerAccountID: id}))
}

func supervisorSchema() *contracts.Schema {
	return contracts.Object(map[string]*contracts.Schema{"accountId": contracts.Int(1, 1<<53-1), "departmentId": contracts.Int(1, 1<<53-1), "supervisorAccountId": contracts.Int(0, 1<<53-1)}, "accountId", "departmentId", "supervisorAccountId")
}

func (p Plugin) supervisorEntry() registry.Entry {
	const name = "identity.departmentMembership.setSupervisor"
	const event = "identity.departmentMembership.supervisorSet"
	d := structureWrite(name, "Set direct supervisor", "Set or clear the direct supervisor of one department membership.", "department", "departmentMemberships:manage", []string{event}, supervisorSchema(), "accountId", "departmentId", "supervisorAccountId")
	d.Entities = []string{"department", "account", "identity_assignment_supervisor"}
	d.Output = supervisorSchema()
	return registry.Entry{Definition: d, Handler: contracts.Handler{ExecuteTx: p.IAM.AuthorizedWrite(func(service *iam.Service, ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
		_, scope, err := service.Authorize(ctx, name, true)
		if err != nil {
			return contracts.Output{}, err
		}
		if !scope.All {
			return contracts.Output{}, contracts.Problem("forbidden")
		}
		var input struct{ AccountID, DepartmentID, SupervisorAccountID int64 }
		if err = contracts.Bind(in, &input); err != nil {
			return contracts.Output{}, err
		}
		if err = validateReportingTarget(ctx, service, input.SupervisorAccountID); err != nil {
			return contracts.Output{}, err
		}
		q := identitydb.New(tx)
		if _, err = q.LockAssignment(ctx, identitydb.LockAssignmentParams{TenantID: scope.TenantID, AccountID: input.AccountID, DepartmentID: input.DepartmentID}); err != nil {
			return contracts.Output{}, iam.MapStorageError(err)
		}
		if input.SupervisorAccountID == 0 {
			err = q.ClearSupervisor(ctx, identitydb.ClearSupervisorParams{TenantID: scope.TenantID, AccountID: input.AccountID, DepartmentID: input.DepartmentID})
		} else {
			err = q.SetSupervisor(ctx, identitydb.SetSupervisorParams{TenantID: scope.TenantID, AccountID: input.AccountID, DepartmentID: input.DepartmentID, SupervisorAccountID: input.SupervisorAccountID})
		}
		if err != nil {
			return contracts.Output{}, iam.MapStorageError(err)
		}
		payload := map[string]any{"accountId": input.AccountID, "departmentId": input.DepartmentID, "supervisorAccountId": input.SupervisorAccountID}
		return contracts.Output{Data: payload, Summary: fmt.Sprintf("account=%d department=%d", input.AccountID, input.DepartmentID), Events: []contracts.Event{{Type: event, AggregateType: "department", AggregateID: fmt.Sprint(input.DepartmentID), Payload: payload}}}, nil
	})}}
}

// Expose reporting lines only where both ends are visible to this reader.
func (p Plugin) reporting(ctx context.Context, snapshot *genidentity.AdminSnapshot, departments []any) ([]map[string]any, error) {
	actor, err := iam.Current(ctx)
	if err != nil {
		return nil, err
	}
	result := []map[string]any{}
	if !actor.Can("identity.accounts.read") || len(snapshot.Accounts) == 0 || len(snapshot.Departments) == 0 {
		return result, nil
	}
	args := identitydb.ListReportingParams{TenantID: actor.TenantID}
	names := map[int64]string{}
	records := map[int64]map[string]any{}
	for _, a := range snapshot.Accounts {
		args.AccountIds = append(args.AccountIds, a.ID)
		names[a.ID] = a.FullName
	}
	for i, d := range snapshot.Departments {
		args.DepartmentIds = append(args.DepartmentIds, d.ID)
		records[d.ID] = departments[i].(map[string]any)
	}
	rows, err := identitydb.New(p.DB).ListReporting(ctx, args)
	if err != nil {
		return nil, iam.MapStorageError(err)
	}
	for _, r := range rows {
		if r.AccountID == 0 {
			records[r.DepartmentID]["managerAccountId"] = r.TargetID
			records[r.DepartmentID]["manager"] = names[r.TargetID]
			continue
		}
		result = append(result, map[string]any{"accountId": r.AccountID, "departmentId": r.DepartmentID, "supervisorAccountId": r.TargetID})
	}
	return result, nil
}
