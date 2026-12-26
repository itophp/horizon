package identityapp

import (
	"context"
	"errors"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"

	"horizon/foundation/kernel/capability/contracts"
	iam "horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	"horizon/internal/repository/dbgen/identitydb"
)

// ParticipantDirectory is an internal dependency of an authorized application
// handler. Never expose the account/role filters as an independent user query.
// Pass the handler's read transaction to keep all lookups on the same snapshot.
type ParticipantDirectory struct {
	DB dbgen.DBTX
	// Reporting is supplied by an authoritative assignment/reporting source.
	// A department's free-text manager is not an account identifier.
	Reporting func(ctx context.Context, organizationID, departmentID int64, relation string) ([]int64, error)
}

func (d ParticipantDirectory) Assignment(ctx context.Context, departmentID int64) (int64, int64, error) {
	actor, err := iam.Current(ctx)
	if err != nil {
		return 0, 0, err
	}
	row, err := identitydb.New(d.DB).ParticipantAssignment(ctx, identitydb.ParticipantAssignmentParams{
		TenantID: actor.TenantID, AccountID: actor.Account.ID, DepartmentID: departmentID, ActingOrgID: actor.ActingOrganization.OrganizationID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, contracts.Problem("forbidden")
	}
	if err != nil {
		return 0, 0, iam.MapStorageError(err)
	}
	return row.OrganizationID, row.ParentID, nil
}

func (d ParticipantDirectory) Responsible(ctx context.Context, organizationID, departmentID int64, relation string) ([]int64, error) {
	if d.Reporting != nil {
		return d.Reporting(ctx, organizationID, departmentID, relation)
	}
	actor, err := iam.Current(ctx)
	if err != nil {
		return nil, err
	}
	if actor.ActingOrganization.OrganizationID != 0 && actor.ActingOrganization.OrganizationID != organizationID {
		return nil, contracts.Problem("forbidden")
	}
	ids, err := identitydb.New(d.DB).ResponsibleAccount(ctx, identitydb.ResponsibleAccountParams{TenantID: actor.TenantID, AccountID: actor.Account.ID, DepartmentID: departmentID, OrganizationID: organizationID, Relation: relation})
	return ids, iam.MapStorageError(err)
}

// SupervisorChain starts at the authenticated applicant's selected assignment.
// A missing link returns the verified prefix so routing can identify the level.
func (d ParticipantDirectory) SupervisorChain(ctx context.Context, organizationID, departmentID, levels int64) ([]int64, error) {
	actor, err := iam.Current(ctx)
	if err != nil {
		return nil, err
	}
	if acting := actor.ActingOrganization.OrganizationID; acting != 0 && acting != organizationID {
		return nil, contracts.Problem("forbidden")
	}
	q := identitydb.New(d.DB)
	current := actor.Account.ID
	seen := map[int64]bool{current: true}
	var chain []int64
	for level := int64(1); level <= levels; level++ {
		ids, err := q.ResponsibleAccount(ctx, identitydb.ResponsibleAccountParams{
			TenantID: actor.TenantID, AccountID: current, OrganizationID: organizationID,
			DepartmentID: departmentID, Relation: "direct_supervisor",
		})
		if err != nil {
			return nil, iam.MapStorageError(err)
		}
		if len(ids) == 0 {
			break
		}
		// The reporting table has one supervisor per account and department.
		current = ids[0]
		if seen[current] {
			// A live application can still show the verified levels before the cycle.
			return chain, contracts.Invalid("supervisorCycle", "nodes", strconv.FormatInt(level, 10))
		}
		seen[current] = true
		chain = append(chain, current)
	}
	return chain, nil
}

// Participants intersects active organization members with the requested
// selectors. applicant_organization uses IAM's base directory projection:
// identity-bound grants must never confer a role in this context.
func (d ParticipantDirectory) Participants(ctx context.Context, departmentID, organizationID int64, accounts, roles []int64) (map[int64]bool, map[int64][]int64, error) {
	actor, err := iam.Current(ctx)
	if err != nil {
		return nil, nil, err
	}
	if acting := actor.ActingOrganization.OrganizationID; acting != 0 && acting != organizationID {
		return nil, nil, contracts.Problem("forbidden")
	}
	candidates, err := identitydb.New(d.DB).ActiveParticipantAccounts(ctx, identitydb.ActiveParticipantAccountsParams{
		TenantID: actor.TenantID, OrganizationID: organizationID, ExpandRoles: len(roles) > 0,
		AccountIds: accounts, ActorID: actor.Account.ID, DepartmentID: departmentID,
	})
	if err != nil {
		return nil, nil, iam.MapStorageError(err)
	}
	active := make(map[int64]bool)
	for _, id := range candidates {
		if slices.Contains(accounts, id) {
			active[id] = true
		}
	}
	members := make(map[int64][]int64)
	if len(roles) == 0 || len(candidates) == 0 {
		return active, members, nil
	}
	grants, err := dbgen.New(d.DB).IAMListDirectoryAccountRoles(ctx, dbgen.IAMListDirectoryAccountRolesParams{
		TenantID: actor.TenantID, AccountIds: candidates,
	})
	if err != nil {
		return nil, nil, iam.MapStorageError(err)
	}
	for _, row := range grants {
		if slices.Contains(roles, row.RoleID) {
			members[row.RoleID] = append(members[row.RoleID], row.AccountID)
			active[row.AccountID] = true
		}
	}
	return active, members, nil
}

type Assignment struct {
	OrganizationID, DepartmentID, ParentID int64
	Label, Code                            string
	IsMain                                 bool
}

func ListApplicantAssignments(ctx context.Context, db dbgen.DBTX) ([]Assignment, error) {
	actor, err := iam.Current(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT m.organization_id,m.department_id,COALESCE(d.parent_id,0),d.name,d.code,
 EXISTS (SELECT 1 FROM identity_wecom_accounts w
         WHERE w.tenant_id=m.tenant_id AND w.account_id=m.account_id
           AND w.corp_key=d.wecom_corp_key AND w.main_department_id=m.department_id)
 FROM identity_department_memberships m
 JOIN iam_active_account_subjects a USING(tenant_id,account_id)
 JOIN identity_organizations o ON o.tenant_id=m.tenant_id AND o.id=m.organization_id AND o.status='active'
 JOIN identity_departments d ON d.tenant_id=m.tenant_id AND d.organization_id=m.organization_id AND d.id=m.department_id AND d.status='active'
 WHERE m.tenant_id=$1 AND m.account_id=$2 AND ($3::bigint=0 OR m.organization_id=$3) ORDER BY d.name,d.id`, actor.TenantID, actor.Account.ID, actor.ActingOrganization.OrganizationID)
	if err != nil {
		return nil, iam.MapStorageError(err)
	}
	assignments, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Assignment])
	if err != nil {
		return nil, err
	}
	// Only expose hierarchy edges between the applicant's active assignments.
	visible := make(map[int64]bool, len(assignments))
	for _, a := range assignments {
		visible[a.DepartmentID] = true
	}
	for i, a := range assignments {
		if !visible[a.ParentID] {
			assignments[i].ParentID = 0
		}
	}
	return assignments, nil
}
