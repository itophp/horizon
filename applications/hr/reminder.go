package hr

import (
	"context"
	"fmt"
	"time"

	"horizon/foundation/kernel/approval"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/governance"
	"horizon/internal/repository/dbgen"
)

// Compare calendar dates in the workspace time zone. Lead times are separate
// integer settings. A repeated offset still produces only one reminder.
func reminderDates(values map[string]governance.Value, now time.Time) ([]object, error) {
	out := []object{{"kind": "transfer", "due": now.Format(time.DateOnly)}}
	for _, rule := range []struct {
		kind string
		keys []string
	}{
		{"arrival", []string{"Arrival"}}, {"probation", []string{"Probation1", "Probation2", "Probation3"}},
		{"agreement", []string{"Agreement1", "Agreement2", "Agreement3"}}, {"birthday", []string{"Birthday"}},
		{"anniversary", []string{"Anniversary"}}, {"document", []string{"Document"}}, {"departure", []string{"Departure"}}, {"transfer", []string{"Transfer"}},
	} {
		for _, key := range rule.keys {
			n, err := governance.Number(values["hr.reminder"+key].Raw)
			if err != nil {
				return nil, err
			}
			date := now.AddDate(0, 0, int(n))
			if date.Year() <= 9999 {
				out = append(out, object{"kind": rule.kind, "due": date.Format(time.DateOnly)})
			}
		}
	}
	return out, nil
}

const readyApproval = `a.snapshot->>'submissionStatus'='accepted' AND a.snapshot->>'syncStatus'='synced'
 AND a.snapshot->'detail'->>'businessStatus'='approved'`

// Never project the birth year, the underlying documents or approval content.
// Compare stored text to validated schedule dates so legacy certificate text
// cannot cause a date conversion failure.
const reminderQuery = `
 WITH schedule AS (
  SELECT DISTINCT kind, due FROM jsonb_to_recordset($6::jsonb) d(kind text,due text)
 ), active AS (
  SELECT e.id, e.tenant_id, e.owner_id, e.status, e.actual_date::text AS hire,
         e.assignment->>'name' AS name,e.probation_due::text AS regularization,
         btrim(h.profile->>'birthDate') AS birth,coalesce(e.id_expiry::text,btrim(h.profile->>'idExpiry')) AS expiry,
         h.profile->'certificates' AS certificates
  FROM hr_employees e LEFT JOIN hr_onboardings h ON h.tenant_id=e.tenant_id AND h.id=e.onboarding_id
  WHERE ` + staffScope + ` AND e.status<>'departed'
 ), cases AS (
  SELECT h.id AS target,h.owner_id,h.profile->>'name' AS name,'arrival' AS kind,
    coalesce(h.appointments->-1->>'arrivalDate',h.profile->>'plannedDate') AS due,'none' AS document` +
	linked + ` AND h.stage='submitted' AND ` + readyApproval + `
  UNION ALL
  SELECT e.id::text,e.owner_id,e.name,d.kind,d.due,'none'
  FROM active e JOIN schedule d ON
   (d.kind='probation' AND e.status='probation' AND e.regularization=d.due)
   OR (d.kind='birthday' AND right(e.birth,5)=right(d.due,5) AND e.birth<d.due)
   OR (d.kind='anniversary' AND right(e.hire,5)=right(d.due,5) AND e.hire<d.due)
  UNION ALL
  SELECT e.id::text,e.owner_id,e.name,'agreement',a.end_date::text,'none'
  FROM active e JOIN hr_agreements a ON a.tenant_id=e.tenant_id AND a.employee_id=e.id
  WHERE ` + agreementCurrent + ` AND a.terminated_on IS NULL AND a.start_date<=$5::text::date AND a.end_date>=$5::text::date
  UNION ALL
  SELECT e.id::text,e.owner_id,e.name,'document',e.expiry,'id' FROM active e
  UNION ALL
  SELECT e.id::text,e.owner_id,e.name,'document',btrim(cert->>'expires'),'certificate'
  FROM active e CROSS JOIN LATERAL jsonb_array_elements(e.certificates) cert
  UNION ALL
  SELECT e.id::text,e.owner_id,e.assignment->>'name',x.kind,x.effective_date::text,'none'
  FROM hr_changes x JOIN hr_employees e ON e.tenant_id=x.tenant_id AND x.employee_id=e.id` +
	changeApprovalJoin + ` WHERE ` + staffScope + ` AND (
     (x.kind='transfer' AND e.status<>'departed' AND x.stage='submitted' AND ` + readyApproval + `)
     OR (x.kind='departure' AND ` + openTaskCount + `>0
        AND (x.stage='applied' OR (x.stage='submitted' AND ` + readyApproval + `)))
    )
 )
 SELECT c.target,c.owner_id,coalesce(op.full_name,''),coalesce(c.name,''),c.kind,c.due,c.document,
        coalesce(i.state,'available'),coalesce(w.state,'available'),c.due::date-$5::text::date,
        CASE WHEN i.actor_id=$3 THEN coalesce(i.invocation_id,'') ELSE '' END
 FROM cases c
 LEFT JOIN account_profile_directory op ON op.tenant_id=$1 AND op.id=c.owner_id
 LEFT JOIN hr_reminder_deliveries i ON i.tenant_id=$1 AND i.service_day=$5::text::date AND i.recipient_id=c.owner_id AND i.channel='inbox'
 LEFT JOIN hr_reminder_deliveries w ON w.tenant_id=$1 AND w.service_day=$5::text::date AND w.recipient_id=c.owner_id AND w.channel='wecom'
 WHERE ($7::bigint=0 OR c.owner_id=$7)
 AND ((c.kind='departure' AND c.due<=$5::text) OR EXISTS (SELECT 1 FROM schedule d WHERE d.kind=c.kind AND d.due=c.due))
 ORDER BY c.due,c.kind,c.target,c.document`

func (p Plugin) dailyReminders(ctx context.Context, db dbgen.DBTX, s access, recipient int64, summary bool) (object, error) {
	values, err := p.Core.ValuesWith(ctx, dbgen.New(db), s.tenant, []string{"workspace:0"})
	if err != nil {
		return nil, err
	}
	zone, err := governance.String(values["display.timezone"].Raw)
	if err != nil {
		return nil, err
	}
	location, err := time.LoadLocation(zone)
	if err != nil {
		return nil, err
	}
	now := time.Now().In(location)
	today := now.Format(time.DateOnly)
	dates, err := reminderDates(values, now)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, reminderQuery, s.tenant, s.all, s.actor, s.org, today, dates, recipient)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := object{"today": today}
	for _, kind := range reminderKinds {
		counts[kind] = 0
	}
	items := []object{}
	recipients := []object{}
	owners := map[int64]object{}
	approvals := map[string]object{}
	total := 0
	for rows.Next() {
		var id, name, owner, kind, due, doc, inbox, wecom, invocation string
		var ownerID int64
		var days int
		if err = rows.Scan(&id, &ownerID, &owner, &name, &kind, &due, &doc, &inbox, &wecom, &days, &invocation); err != nil {
			return nil, err
		}
		total++
		counts[kind] = counts[kind].(int) + 1
		if summary {
			continue
		}
		items = append(items, object{"id": fmt.Sprint(total), "target": id, "name": name, "owner": owner, "kind": kind, "due": due, "days": days, "document": doc,
			"employee": kind != "arrival", "arrival": kind == "arrival"})
		if owners[ownerID] == nil {
			owners[ownerID] = object{"recipient": ownerID, "owner": owner, "count": 0, "inbox": inbox, "wecom": wecom}
			recipients = append(recipients, owners[ownerID])
			if inbox == "awaiting" && invocation != "" {
				approvals[invocation] = owners[ownerID]
			}
		}
		owners[ownerID]["count"] = owners[ownerID]["count"].(int) + 1
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	// A submission through notification.send creates a real confirmation
	// card. Only its owner in the original work context can retrieve it.
	for invocation, owner := range approvals {
		trace, err := p.gateway.Invocation(ctx, invocation)
		if err != nil {
			if c.Code(err) == "not_found" {
				continue
			}
			return nil, err
		}
		switch c.Status(trace.Status) {
		case c.StatusAwaitingApproval:
			// An expired card can still have an awaiting invocation. Check
			// the original confirmation, not just its execution trace.
			card, err := approval.NewStore(p.Core.Pool).Get(ctx, s.tenant, trace.ApprovalID)
			if err != nil {
				return nil, err
			}
			if card.InvocationID != invocation || card.Capability != "notification.send" || card.AccountID != s.actor {
				return nil, c.Problem("conflict")
			}
			if card.Status == approval.Pending && (card.ExpiresAt.IsZero() || now.Before(card.ExpiresAt)) {
				owner["approvalId"] = trace.ApprovalID
			} else {
				owner["inbox"] = "closed"
			}
		case c.StatusSucceeded:
			owner["inbox"] = "submitted"
		case c.StatusFailed:
			owner["inbox"] = "closed"
		case c.StatusCancelled:
			owner["inbox"] = "cancelled"
		}
	}
	counts["items"], counts["recipients"], counts["total"] = items, recipients, total
	return counts, nil
}

func (p Plugin) reminders(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.authorize(ctx, reminderListName)
	if err != nil {
		return c.Output{}, err
	}
	data, err := p.dailyReminders(ctx, p.Core.Pool, s, 0, in["summaryOnly"] == true)
	if err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: data}, nil
}
