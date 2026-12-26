package identityapp

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	"horizon/applications/identity/port"
	c "horizon/foundation/kernel/capability/contracts"
	iam "horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	"horizon/internal/repository/dbgen/identitydb"
)

// NewMemberTarget verifies the same two privileges used by directory import.
// Only a verified department of this corporation can receive a new member.
// Existing assignments and logins are never adopted, moved or renamed.
func NewMemberTarget(ctx context.Context, db dbgen.DBTX, service *iam.Service, corp string, department int64, userID string) (int64, string, error) {
	for _, action := range []string{"identity.account.create", "identity.departmentMembership.add"} {
		if err := requireFull(ctx, service, action); err != nil {
			return 0, "", err
		}
	}
	a, err := iam.Current(ctx)
	if err != nil {
		return 0, "", err
	}
	q := identitydb.New(db)
	rows, err := q.WecomApprovalDepartments(ctx, identitydb.WecomApprovalDepartmentsParams{TenantID: a.TenantID, CorpKey: corp, DepartmentIds: []int64{department}})
	if err != nil {
		return 0, "", err
	}
	if len(rows) != 1 || rows[0].ExternalID <= 0 {
		return 0, "department", nil
	}
	login := strings.ToLower(userID)
	occupied, err := q.WecomOccupiedLogins(ctx, []string{login})
	if err != nil {
		return 0, "", err
	}
	var linked bool
	if err = db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM identity_wecom_accounts WHERE tenant_id=$1 AND corp_key=$2 AND lower(wecom_userid)=$3)`, a.TenantID, corp, login).Scan(&linked); err != nil {
		return 0, "", err
	}
	if linked || len(occupied) > 0 {
		return rows[0].ExternalID, "loginConflict", nil
	}
	return rows[0].ExternalID, "", nil
}

// CreateLinkedMember is a transaction primitive. Callers hold the IAM grant
// write lock and save the originating record's account ID in the same transaction.
func CreateLinkedMember(ctx context.Context, tx pgx.Tx, service *iam.Service, corp string, department int64, m port.Member) (int64, []c.Event, error) {
	external, issue, err := NewMemberTarget(ctx, tx, service, corp, department, m.UserID)
	if err != nil {
		return 0, nil, err
	}
	if issue != "" || external != m.MainDepartment || len(m.Departments) != 1 || m.Departments[0] != external {
		return 0, nil, c.Problem("conflict")
	}
	actor, err := iam.Current(ctx)
	if err != nil {
		return 0, nil, err
	}
	source := directorySnapshot{Tenant: actor.TenantID, Corp: corp}
	ch := memberChange{member: m, action: "create", add: []int64{external}}
	events, err := ch.apply(ctx, tx, service, source, map[int64]int64{external: department})
	if err != nil {
		return 0, nil, err
	}
	var id int64
	err = tx.QueryRow(ctx, `SELECT account_id FROM identity_wecom_accounts WHERE tenant_id=$1 AND corp_key=$2 AND wecom_userid=$3`, source.Tenant, corp, m.UserID).Scan(&id)
	return id, events, err
}
