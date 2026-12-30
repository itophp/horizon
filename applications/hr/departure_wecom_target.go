package hr

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"horizon/applications/identity/port"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

// A removal is bound to the exact HR change and the original, verified
// directory link. A new link with the same userid is a different target.
type removalBinding struct {
	employee, account, binding           int64
	user, corp, employeeName, lastChange string
	links                                int
}

func (b removalBinding) digest(tenant, change string) string {
	if b.account == 0 || b.binding == 0 || b.user == "" || b.corp == "" || b.links != 1 {
		return ""
	}
	return c.Digest(c.Input{"tenant": tenant, "change": change, "employee": b.employee, "account": b.account,
		"binding": b.binding, "user": b.user, "corp": b.corp})
}

// Never pick one of several corporate memberships arbitrarily.
func removalTarget(ctx context.Context, db dbgen.DBTX, tenant string, employee int64) (removalBinding, error) {
	var b removalBinding
	err := db.QueryRow(ctx, `SELECT e.id,COALESCE(e.account_id,0),COALESCE(e.assignment->>'name',''),
 COALESCE(e.history->0->>'changeId',''),COALESCE(w.id,0),COALESCE(w.corp_key,''),COALESCE(w.wecom_userid,''),w.links
 FROM hr_employees e LEFT JOIN LATERAL (
 SELECT min(id) id, min(corp_key) corp_key, min(wecom_userid) wecom_userid,count(*) links FROM identity_wecom_accounts
 WHERE tenant_id=e.tenant_id AND account_id=e.account_id
 ) w ON TRUE WHERE e.tenant_id=$1 AND e.id=$2`, tenant, employee).Scan(
		&b.employee, &b.account, &b.employeeName, &b.lastChange, &b.binding, &b.corp, &b.user, &b.links)
	return b, readError(err)
}

func (p Plugin) prepareDepartureWeCom(ctx context.Context, tx pgx.Tx, r staffChange) error {
	b, err := removalTarget(ctx, tx, r.tenant, r.employeeID)
	if err != nil {
		return err
	}
	target, issue := b.digest(r.tenant, r.id), "mailbox"
	if b.links > 1 {
		issue = "changed"
	} else if target == "" {
		issue = "unlinked"
	}
	_, err = tx.Exec(ctx, `INSERT INTO hr_departure_wecom(tenant_id,change_id,target,state,issue,code,updated_at)
 VALUES ($1,$2,$3,'pending',$4,0,clock_timestamp())`, r.tenant, r.id, target, issue)
	return err
}

func removalComplete(state string) bool {
	return state == "removed" || state == "verified" || state == "notApplicable"
}

func maskedWeComID(v string) string {
	runes := []rune(v)
	if len(runes) <= 4 {
		return "***"
	}
	return string(runes[:2]) + "***" + string(runes[len(runes)-2:])
}

type removalRecord struct {
	target, state, issue string
	code                 int
	at                   time.Time
}

func (p Plugin) enrichDepartureWeCom(ctx context.Context, db dbgen.DBTX, tenant string, changes []object) error {
	byID := map[string]object{}
	var ids []string
	for _, x := range changes {
		if x["kind"] == "departure" && (x["status"] == "ready" || x["stage"] == "applied") {
			id := str(x, "id")
			byID[id] = x
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	actor, err := identity.Current(ctx)
	if err != nil {
		return err
	}
	meta, _ := gateway.CurrentInvocation(ctx)
	canRemove := actor.CanPermanent(removeMemberName) && meta.Origin == c.OriginHumanUI
	var scope access
	if canRemove {
		scope, err = p.authorize(ctx, removeMemberName)
		if err != nil {
			return err
		}
	}
	// changes came from the caller's scoped employee query. Old applied
	// changes without a job are historical and remain manual receipts.
	rows, err := db.Query(ctx, `SELECT x.id,x.employee_id,e.owner_id,e.organization_id,o.name,
 COALESCE(j.target,''),COALESCE(j.state,''),COALESCE(j.issue,''),COALESCE(j.code,0),
 COALESCE(j.updated_at,x.updated_at) FROM hr_changes x
 JOIN hr_employees e ON e.tenant_id=x.tenant_id AND e.id=x.employee_id
 JOIN identity_organizations o ON o.tenant_id=e.tenant_id AND o.id=e.organization_id
 LEFT JOIN hr_departure_wecom j ON j.tenant_id=x.tenant_id AND j.change_id=x.id
 WHERE x.tenant_id=$1 AND x.id=ANY($2::text[]) AND x.kind='departure'
 AND (x.stage<>'applied' OR j.id IS NOT NULL)`, tenant, ids)
	if err != nil {
		return err
	}
	type detail struct {
		id, company          string
		employee, owner, org int64
		removalRecord
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (detail, error) {
		var d detail
		err := row.Scan(&d.id, &d.employee, &d.owner, &d.org, &d.company, &d.target, &d.state, &d.issue, &d.code, &d.at)
		return d, err
	})
	if err != nil {
		return err
	}
	var binding removalBinding
	for _, d := range items {
		preview := d.state == ""
		at := d.at.UTC().Format(time.RFC3339)
		if preview {
			d.state, at = "pending", ""
		}
		out := object{"state": d.state, "issue": d.issue, "code": d.code, "at": at, "target": "", "member": "", "company": ""}
		byID[d.id]["wecom"] = out
		if removalComplete(d.state) || !canRemove || (!scope.all && scope.actor != d.owner) || (scope.org != 0 && scope.org != d.org) {
			continue
		}
		if binding.employee != d.employee {
			binding, err = removalTarget(ctx, db, tenant, d.employee)
			if err != nil {
				return err
			}
		}
		key := binding.digest(tenant, d.id)
		switch {
		case binding.links > 1 || !preview && (key != d.target || binding.lastChange != d.id):
			out["issue"] = "changed"
		case key == "":
			out["issue"] = "unlinked"
		default:
			out["member"] = maskedWeComID(binding.user)
			out["company"] = d.company
			out["target"] = key
		}
	}
	return nil
}

type removalSend struct {
	writer       port.MemberRemover
	binding      removalBinding
	target       string
	state, issue string
	code         int
	claimTime    time.Time
}

func (a *removalSend) deliver(ctx context.Context) {
	a.state, a.issue = "failed", "unavailable"
	m, found, err := a.writer.Lookup(ctx, a.binding.user)
	if err != nil {
		a.recordDelivery(err)
		return
	}
	if !found {
		a.state, a.issue = "unknown", "notFound"
		return
	}
	if !strings.EqualFold(m.UserID, a.binding.user) || m.Name == "" || m.Name != a.binding.employeeName {
		a.issue = "changed"
		return
	}
	a.recordDelivery(a.writer.DeleteMember(ctx, a.binding.user))
}
