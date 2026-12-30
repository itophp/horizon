package hr

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
)

// Explicit projection: no government ID, family, review or login data.
const contactFields = `jsonb_build_object('mobile',COALESCE(e.contact_profile->>'mobile',h.profile->>'mobile',''),
 'email',COALESCE(e.contact_profile->>'email',h.profile->>'email',''),
 'address',COALESCE(e.contact_profile->>'address',h.profile->>'address',''),
 'contacts',COALESCE(e.contact_profile->'contacts',h.profile->'contacts','[]'::jsonb))`
const sourceJoin = ` LEFT JOIN hr_onboardings h ON h.tenant_id=e.tenant_id AND h.id=e.onboarding_id `
const selfScope = ` e.tenant_id=$1 AND e.account_id=$2 AND ($3::bigint=0 OR e.organization_id=$3) `

func contactProfile(m object) object {
	contacts := []any{}
	for _, raw := range array(m, "contacts") {
		v := raw.(object)
		contacts = append(contacts, object{"name": str(v, "name"), "relation": str(v, "relation"), "phone": str(v, "phone"), "priority": str(v, "priority")})
	}
	return object{"mobile": str(m, "mobile"), "email": str(m, "email"), "address": str(m, "address"), "contacts": contacts}
}

func (p Plugin) getSelf(ctx context.Context, _ c.Input) (c.Output, error) {
	s, err := reviewer(ctx)
	if err != nil {
		return c.Output{}, err
	}
	var emp, profile object
	var id int64
	err = p.Core.Pool.QueryRow(ctx, `SELECT e.id,jsonb_build_object('id',e.id::text,'revision',e.contact_revision,'name',e.assignment->>'name',
       'employeeNo',e.employee_no,'job',COALESCE(e.assignment->>'job',''),'department',COALESCE(d.name,''),'supervisor',COALESCE(sup.full_name,''),
       'actualDate',COALESCE(e.actual_date::text,''),'status',e.status,'workplace',COALESCE(e.assignment->>'workplace',''),
       'employer',COALESCE(e.assignment->>'employer',''),'grade',COALESCE(e.assignment->>'grade',''),
       'employment',COALESCE(e.assignment->>'employment',''),'category',COALESCE(e.assignment->>'category','')),
       `+contactFields+staffJoins+sourceJoin+" WHERE "+selfScope, s.tenant, s.actor, s.org).Scan(&id, &emp, &profile)
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{Data: object{"linked": false, "items": []object{}, "history": []object{}}}, nil
	}
	if err != nil {
		return c.Output{}, err
	}
	items, err := serviceRows(ctx, p.Core.Pool, s, "", id)
	if err != nil {
		return c.Output{}, err
	}
	var history []object
	// Employee history is newest first. Use the assignment before the first
	// confirmed change for the arrival row, even after subsequent transfers.
	err = p.Core.Pool.QueryRow(ctx, `WITH subject AS (
    SELECT e.id,e.tenant_id,e.history,e.onboarding_id,e.actual_date,e.confirmed_at,e.assignment,d.name AS department,sup.full_name AS supervisor
    `+staffJoins+" WHERE "+selfScope+` AND e.id=$4
 ), changes AS (
    SELECT v.pos,v.item->>'at' AS recorded,x.id,x.kind,x.effective_date,x.previous_assignment,x.proposed_assignment
    FROM subject e CROSS JOIN LATERAL jsonb_array_elements(e.history) WITH ORDINALITY AS v(item,pos)
    JOIN hr_changes x ON x.id=v.item->>'changeId' AND x.tenant_id=e.tenant_id AND x.employee_id=e.id AND x.stage='applied'
 ), events AS (
    SELECT NULL::bigint AS pos,jsonb_build_object('id','start','event',CASE WHEN e.onboarding_id IS NULL THEN 'import' ELSE 'arrival' END,
     'at',e.confirmed_at,'effectiveDate',coalesce(e.actual_date::text,''),'job',coalesce(coalesce(a.original,e.assignment)->>'job',''),
     'department',coalesce(a.original->>'department',e.department,''),'supervisor',coalesce(a.original->>'supervisor',e.supervisor,'')) AS item
    FROM subject e LEFT JOIN (SELECT previous_assignment AS original FROM changes ORDER BY pos DESC LIMIT 1) a ON true
    UNION ALL
    SELECT pos,jsonb_build_object('id',id,'event',kind,'at',recorded,'effectiveDate',effective_date::text,
     'job',coalesce(proposed_assignment->>'job',''),'department',proposed_assignment->>'department','supervisor',proposed_assignment->>'supervisor') FROM changes
 ) SELECT coalesce(jsonb_agg(item ORDER BY pos),'[]'::jsonb) FROM events`, s.tenant, s.actor, s.org, id).Scan(&history)
	if err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"linked": true, "employee": emp, "profile": contactProfile(profile), "history": history, "items": items}}, nil
}

func serviceAck(id string, rev int64, event string) c.Output {
	out := changed(id, rev, event)
	out.Events[0].AggregateType = serviceEntity
	return out
}

func (p Plugin) requestService(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := reviewer(ctx)
	if err != nil {
		return c.Output{}, err
	}
	var employeeID, revision int64
	var day, status string
	var profile object
	err = tx.QueryRow(ctx, `SELECT e.id,e.contact_revision,COALESCE(e.actual_date::text,''),e.status,`+contactFields+`
	 FROM hr_employees e`+sourceJoin+" WHERE "+selfScope+" FOR UPDATE OF e", s.tenant, s.actor, s.org).Scan(&employeeID, &revision, &day, &status, &profile)
	if err != nil {
		return c.Output{}, readError(err)
	}
	if revision != integer(in, "revision") || status == "departed" {
		return c.Output{}, c.Problem("conflict")
	}
	kind := str(in, "kind")
	info := object{}
	if kind == "profile" {
		v, ok := in["profile"].(object)
		if !ok {
			return c.Output{}, c.Invalid("required", "profile", "")
		}
		info["before"], info["profile"] = contactProfile(profile), contactProfile(v)
		if c.Digest(info["before"].(object)) == c.Digest(info["profile"].(object)) {
			return c.Output{}, c.Invalid("hrProfileUnchanged", "profile", "")
		}
	} else {
		info["reason"] = str(in, "reason")
		if kind == "departure" {
			d := str(in, "effectiveDate")
			if err = parseDay(d, "effectiveDate"); err != nil {
				return c.Output{}, err
			}
			if day != "" && d < day {
				return c.Output{}, c.Invalid("hrBeforeArrival", "effectiveDate", "")
			}
			info["effectiveDate"] = d
			if err = addLastWorkingDay(info, in, day, d); err != nil {
				return c.Output{}, err
			}
		}
	}
	var requestID string
	err = tx.QueryRow(ctx, `INSERT INTO hr_service_requests(tenant_id,employee_id,applicant_id,contact_revision,kind,details)
	    VALUES($1,$2,$3,$4,$5,$6) RETURNING id`, s.tenant, employeeID, s.actor, revision, kind, info).Scan(&requestID)
	if err != nil {
		return c.Output{}, err
	}
	return serviceAck(requestID, 1, "hr.service.requested"), nil
}
