package identityapp

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"horizon/applications/identity/port"
	c "horizon/foundation/kernel/capability/contracts"
	iam "horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	"horizon/internal/repository/dbgen/identitydb"
)

// DirectoryEmployees participates in the same reviewed transaction as the
// account import. Only the personnel application owns employee data.
type DirectoryEmployees interface {
	PlanDirectoryEmployees(context.Context, dbgen.DBTX, []string, []int64) ([]string, error)
	CreateDirectoryEmployees(context.Context, pgx.Tx, string, []string) ([]int64, error)
}

type importPlan struct {
	source        directorySnapshot
	departments   []departmentChange
	local         []identitydb.WecomLocalDepartmentsRow
	members       []memberChange
	digest, issue string
	pending       int
	newEmployees  []string
}

type memberChange struct {
	member   port.Member
	account  identitydb.WecomImportAccountsRow
	action   string
	employee string
	add      []int64 // external department IDs, resolved after department creation
	remove   []int64 // existing local department IDs
}

// Same username alphabet and length as IAM. IAM validates again on creation.
var importLogin = regexp.MustCompile("^[A-Za-z0-9_.@-]{3,80}$")

func (p Plugin) planImport(ctx context.Context, db dbgen.DBTX, actor *iam.Principal, conn port.Directory, data directoryData, revision int64) (importPlan, error) {
	q := identitydb.New(db)
	source := directorySnapshot{Tenant: actor.TenantID, Actor: actor.Account.ID, Corp: conn.CorpKey(), Connection: conn.Key(), Departments: data.Departments}
	local, err := q.WecomLocalDepartments(ctx, source.Tenant)
	if err != nil {
		return importPlan{}, err
	}
	deps, hash, err := planDepartments(source, local)
	if err != nil {
		return importPlan{}, err
	}
	accounts, err := q.WecomImportAccounts(ctx, identitydb.WecomImportAccountsParams{TenantID: source.Tenant, CorpKey: source.Corp})
	if err != nil {
		return importPlan{}, err
	}
	assignments, err := q.WecomImportAssignments(ctx, identitydb.WecomImportAssignmentsParams{TenantID: source.Tenant, CorpKey: source.Corp})
	if err != nil {
		return importPlan{}, err
	}
	byUser := map[string]identitydb.WecomImportAccountsRow{}
	for _, a := range accounts {
		byUser[strings.ToLower(a.WecomUserid)] = a
	}
	byAccount := map[int64][]identitydb.WecomImportAssignmentsRow{}
	for _, a := range assignments {
		byAccount[a.AccountID] = append(byAccount[a.AccountID], a)
	}
	candidates := []string{}
	for _, m := range data.Members {
		login := strings.ToLower(m.UserID)
		if byUser[login].AccountID == 0 {
			candidates = append(candidates, login)
		}
	}
	taken, err := q.WecomOccupiedLogins(ctx, candidates)
	if err != nil {
		return importPlan{}, err
	}
	occupied := map[string]bool{}
	for _, name := range taken {
		occupied[name] = true
	}
	plan := importPlan{source: source, local: local, departments: deps}
	plan.digest = c.Digest(c.Input{"revision": revision, "departments": hash, "members": data.Members, "accounts": accounts, "assignments": assignments, "taken": taken})
	ids := map[int64]int64{}
	for _, d := range deps {
		if d.action == "missing" {
			continue
		}
		if d.action == "conflict" {
			plan.issue = "wecomDirectoryConflict"
		}
		if d.action != "unchanged" {
			plan.pending++
		}
		ids[d.ID] = d.local.ID
	}
	for _, m := range data.Members {
		login := strings.ToLower(m.UserID)
		a := byUser[login]
		change := memberChange{member: m, account: a}
		issue, err := change.compare(ids, byAccount[a.AccountID], occupied[login])
		if err != nil {
			return importPlan{}, err
		}
		if issue != "" {
			change.action = issue
			if plan.issue == "" {
				plan.issue = issue
			}
		}
		if change.action != "unchanged" {
			plan.pending++
		}
		plan.members = append(plan.members, change)
	}
	if p.Employees != nil {
		users := make([]string, len(plan.members))
		linked := make([]int64, len(plan.members))
		for i, change := range plan.members {
			users[i], linked[i] = change.member.UserID, change.account.AccountID
		}
		actions, err := p.Employees.PlanDirectoryEmployees(ctx, db, users, linked)
		if err != nil {
			return importPlan{}, err
		}
		if actions != nil {
			plan.digest = c.Digest(c.Input{"directory": plan.digest, "employees": actions})
		}
		for i, action := range actions {
			change := &plan.members[i]
			change.employee = action
			switch action {
			case "create":
				plan.newEmployees = append(plan.newEmployees, users[i])
				if change.action == "unchanged" {
					plan.pending++
				}
			case "conflict":
				if plan.issue == "" {
					plan.issue = "hrDuplicateEmployee"
				}
			case "departed":
				// The departed marker invalidates older previews. A fresh
				// snapshot must never restore the person's assignments, but
				// an unchanged member does not block unrelated imports.
				if change.action != "unchanged" && plan.issue == "" {
					plan.issue = "hrDepartedEmployee"
				}
			}
		}
	}
	return plan, nil
}

func (ch *memberChange) compare(ids map[int64]int64, assignments []identitydb.WecomImportAssignmentsRow, occupied bool) (string, error) {
	m, a := ch.member, ch.account
	if a.AccountID == 0 {
		if !importLogin.MatchString(m.UserID) || strings.TrimSpace(m.Name) == "" {
			return "wecomMemberProfile", nil
		}
		if occupied {
			return "wecomLoginConflict", nil
		}
	}
	// A partial department list cannot authorize removal of existing assignments.
	if len(m.Departments) == 0 || (m.MainDepartment != 0 && !slices.Contains(m.Departments, m.MainDepartment)) {
		return "wecomMemberDepartments", nil
	}
	existing := map[int64]bool{}
	for _, row := range assignments {
		existing[row.DepartmentID] = true
	}
	keep := map[int64]bool{}
	for _, external := range m.Departments {
		id, ok := ids[external]
		if !ok {
			return "wecomMemberDepartments", nil
		}
		if id == 0 || !existing[id] {
			ch.add = append(ch.add, external)
		}
		keep[id] = true
	}
	for _, row := range assignments {
		if !row.Managed || keep[row.DepartmentID] {
			continue
		}
		if row.Protected {
			return "wecomAssignmentConflict", nil
		}
		ch.remove = append(ch.remove, row.DepartmentID)
	}
	ch.action = "create"
	if a.AccountID != 0 {
		var previous []int64
		if err := json.Unmarshal(a.DepartmentIds, &previous); err != nil {
			return "", err
		}
		ch.action = "unchanged"
		if ch.rename() || m.UserID != a.WecomUserid || len(ch.add)+len(ch.remove) > 0 || !slices.Equal(previous, m.Departments) || a.MainID != ids[m.MainDepartment] {
			ch.action = "update"
		}
	}
	return "", nil
}

func (ch memberChange) rename() bool {
	name := strings.TrimSpace(ch.member.Name)
	return name != "" && name != ch.account.DisplayName
}
