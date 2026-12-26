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

type membershipInput struct {
	AccountID    int64 `json:"accountId"`
	DepartmentID int64 `json:"departmentId"`
}

const membershipUnchanged = "identity.departmentMembership.unchanged"

func (p Plugin) membershipEntry(add bool) registry.Entry {
	action, event, title := "remove", "removed", "Remove a department member"
	if add {
		action, event, title = "add", "added", "Add a department member"
	}
	name := "identity.departmentMembership." + action
	event = "identity.departmentMembership." + event
	ids := contracts.Object(map[string]*contracts.Schema{
		"accountId": contracts.Int(1, 1<<53-1), "departmentId": contracts.Int(1, 1<<53-1),
	}, "accountId", "departmentId")
	definition := structureWrite(name, title, title+" in the current tenant.", "department",
		"departmentMemberships:manage", []string{event, membershipUnchanged}, ids, "accountId", "departmentId")
	definition.Output = ids
	definition.Entities = []string{"department", "account"}
	return registry.Entry{Definition: definition, Handler: contracts.Handler{
		ExecuteTx: p.IAM.AuthorizedWrite(func(service *iam.Service, ctx context.Context, tx pgx.Tx, input contracts.Input) (contracts.Output, error) {
			_, scope, err := service.Authorize(ctx, name, true)
			if err != nil {
				return contracts.Output{}, err
			}
			if !scope.All {
				return contracts.Output{}, contracts.Problem("forbidden")
			}
			var membership membershipInput
			if err := contracts.Bind(input, &membership); err != nil {
				return contracts.Output{}, err
			}
			return changeMembership(ctx, tx, scope.TenantID, membership, add, event)
		}),
	}}
}

func changeMembership(ctx context.Context, tx pgx.Tx, tenant string, member membershipInput, add bool, event string) (contracts.Output, error) {
	// Lock both tenant-scoped references so concurrent deletion cannot invalidate the pair.
	queries := identitydb.New(tx)
	organizationID, err := queries.LockMembershipReferences(ctx, identitydb.LockMembershipReferencesParams{
		TenantID: tenant, AccountID: member.AccountID, DepartmentID: member.DepartmentID,
	})
	if err != nil {
		return contracts.Output{}, iam.MapStorageError(err)
	}
	var changed int64
	if add {
		changed, err = queries.AddDepartmentMembership(ctx, identitydb.AddDepartmentMembershipParams{
			TenantID: tenant, AccountID: member.AccountID, DepartmentID: member.DepartmentID, OrganizationID: organizationID,
		})
	} else {
		changed, err = queries.RemoveDepartmentMembership(ctx, identitydb.RemoveDepartmentMembershipParams{
			TenantID: tenant, AccountID: member.AccountID, DepartmentID: member.DepartmentID,
		})
	}
	if err != nil {
		return contracts.Output{}, iam.MapStorageError(err)
	}
	payload := map[string]any{"accountId": member.AccountID, "departmentId": member.DepartmentID, "organizationId": organizationID}
	if changed == 0 {
		event = membershipUnchanged
		payload["operation"] = "remove"
		if add {
			payload["operation"] = "add"
		}
	}
	return contracts.Output{
		Data: member, Summary: fmt.Sprintf("account=%d department=%d", member.AccountID, member.DepartmentID),
		Events: []contracts.Event{{Type: event, AggregateType: "department", AggregateID: fmt.Sprint(member.DepartmentID), Payload: payload}},
	}, nil
}

// Populate only the intersection of accounts and departments authorized by Snapshot.
func (p Plugin) directoryWithMemberships(ctx context.Context) (*genidentity.AdminSnapshot, error) {
	snapshot, err := p.IAM.Snapshot(ctx, &genidentity.SnapshotPayload{})
	if err != nil || len(snapshot.Accounts) == 0 || len(snapshot.Departments) == 0 {
		return snapshot, err
	}
	actor, err := iam.Current(ctx)
	if err != nil {
		return nil, err
	}
	if p.DB == nil {
		return nil, contracts.Problem("unavailable")
	}
	accountIDs := make([]int64, 0, len(snapshot.Accounts))
	accounts := make(map[int64]*genidentity.AccountRecord, len(snapshot.Accounts))
	for _, account := range snapshot.Accounts {
		accountIDs = append(accountIDs, account.ID)
		accounts[account.ID] = account
	}
	departmentIDs := make([]int64, 0, len(snapshot.Departments))
	for _, department := range snapshot.Departments {
		departmentIDs = append(departmentIDs, department.ID)
	}
	rows, err := identitydb.New(p.DB).ListVisibleDepartmentMemberships(ctx, identitydb.ListVisibleDepartmentMembershipsParams{
		TenantID: actor.TenantID, AccountIds: accountIDs, DepartmentIds: departmentIDs,
	})
	if err != nil {
		return nil, iam.MapStorageError(err)
	}
	for _, row := range rows {
		account := accounts[row.AccountID]
		if row.IsMain {
			account.DepartmentID = row.DepartmentID
			account.OrganizationID = row.OrganizationID
		}
		account.Memberships = append(account.Memberships, &genidentity.DepartmentMembership{
			DepartmentID: row.DepartmentID, DepartmentName: &row.DepartmentName, OrganizationID: row.OrganizationID,
			RoleIds: []int64{}, Overrides: []*genidentity.PermissionGrant{},
		})
	}
	return snapshot, nil
}
