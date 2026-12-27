package attendance

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	approval "horizon/applications/approval/port"
	"horizon/applications/attendance/engine"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

func (r employeeRequest) matchesValues() bool {
	v, ok := r.binding["values"].(object)
	return ok && str(v, "caseNo") != "" && str(r.binding, "templateCode") == requestTemplate && c.Digest(v) == c.Digest(r.values(str(v, "caseNo")))
}

// queryRequests is scoped either to the authenticated employee account or to
// employee IDs already selected by the caller's authorized daily projection.
func queryRequests(ctx context.Context, db dbgen.DBTX, s access, employee, id int64, from, until string, staff []int64) ([]employeeRequest, error) {
	query := `SELECT r.id::text,r.employee_id,r.applicant_id,r.day::text,r.kind,r.period,r.direction,r.punch_time,
 r.exempt,r.reason,r.approval,r.revision,coalesce(r.submission_key,'')
 FROM attendance_requests r WHERE r.tenant_id=$1 AND r.organization_id=$2`
	args := []any{s.tenant, s.org}
	if staff == nil {
		query += ` AND r.applicant_id=$3 AND ($4::bigint=0 OR r.id=$4) AND r.employee_id=$5`
		args = append(args, s.actor, id, employee)
	} else {
		query += ` AND r.stage='submitted' AND r.day BETWEEN $3::text::date AND $4::text::date AND r.employee_id=ANY($5::bigint[])`
		args = append(args, from, until, staff)
	}
	rows, err := db.Query(ctx, query+" ORDER BY r.id DESC", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var requests []employeeRequest
	var bindings []approval.ReceiptBinding
	for rows.Next() {
		var r employeeRequest
		if err = rows.Scan(&r.id, &r.employee, &r.applicant, &r.day, &r.kind, &r.period, &r.direction, &r.clock, &r.exempt, &r.reason, &r.binding, &r.revision, &r.key); err != nil {
			return nil, err
		}
		requests = append(requests, r)
		if r.key != "" && r.matchesValues() {
			bindings = append(bindings, approval.ReceiptBinding{Key: r.key, Applicant: r.applicant, Expected: r.binding})
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	receipts, err := approval.BoundReceipts(ctx, db, s.tenant, bindings)
	if err != nil {
		return nil, err
	}
	for i := range requests {
		requests[i].receipt = receipts[requests[i].key]
	}
	return requests, nil
}

func (p Plugin) myRequests(ctx context.Context, db dbgen.DBTX, s access, id int64) ([]employeeRequest, error) {
	employee, err := p.People.LinkedEmployee(ctx, db, s.tenant, s.org, s.actor)
	if err != nil || employee == 0 {
		return nil, err
	}
	return queryRequests(ctx, db, s, employee, id, "", "", nil)
}

func (p Plugin) readMyRequest(ctx context.Context, db dbgen.DBTX, s access, in object) (employeeRequest, error) {
	id, err := strconv.ParseInt(str(in, "id"), 10, 64)
	if err != nil || id <= 0 {
		return employeeRequest{}, c.Problem("not_found")
	}
	rows, err := p.myRequests(ctx, db, s, id)
	if err != nil {
		return employeeRequest{}, err
	}
	if len(rows) != 1 {
		return employeeRequest{}, c.Problem("not_found")
	}
	r := rows[0]
	if r.revision != integer(in, "revision") {
		return employeeRequest{}, c.Problem("conflict")
	}
	return r, nil
}

func (r employeeRequest) stage() string {
	if r.key == "" {
		return "preview"
	}
	switch r.receipt.Submission {
	case "failed":
		return "failed"
	case "accepted":
		if r.receipt.Sync != "synced" || r.receipt.Sequence <= 0 {
			return "submitted"
		}
		switch r.receipt.Business {
		case "approved", "rejected":
			return r.receipt.Business
		case "revoked", "deleted", "canceled":
			return "revoked"
		}
		return "submitted"
	}
	return "unknown"
}

func routeText(b object) string {
	var parts []string
	nodes, _ := b["nodes"].([]any)
	for _, raw := range nodes {
		node := raw.(object)
		names, _ := node["names"].([]any)
		var labels []string
		for _, v := range names {
			labels = append(labels, v.(string))
		}
		parts = append(parts, strings.Join(labels, " / "))
	}
	cc, _ := b["ccNames"].([]any)
	if len(cc) > 0 {
		var names []string
		for _, v := range cc {
			names = append(names, v.(string))
		}
		parts = append(parts, "CC "+strings.Join(names, " / "))
	}
	return strings.Join(parts, " → ")
}

func (p Plugin) listRequests(ctx context.Context, _ c.Input) (c.Output, error) {
	s, err := p.self(ctx)
	if err != nil {
		return c.Output{}, err
	}
	rows, err := p.myRequests(ctx, p.Core.Pool, s, 0)
	if err != nil {
		return c.Output{}, err
	}
	items := make([]object, 0, len(rows))
	for _, r := range rows {
		direction := r.direction
		if direction == "" {
			direction = "unknown"
		}
		items = append(items, object{"id": r.id, "revision": r.revision, "date": r.day, "kind": r.kind, "period": r.period, "time": r.clock, "direction": direction, "exempt": r.exempt, "reason": r.reason, "route": routeText(r.binding), "previewId": r.binding["previewId"], "stage": r.stage()})
	}
	return c.Output{Data: object{"items": items}}, nil
}

// Changes to approval status alter open-period evidence on read. A reversal
// therefore needs no destructive edit, and a closed snapshot is never changed.
func applyRequests(ctx context.Context, db dbgen.DBTX, s access, from, until string, days map[dayKey]*daily) error {
	if len(days) == 0 {
		return nil
	}
	seen := make(map[int64]bool)
	var staff []int64
	for k := range days {
		if !seen[k.employee] {
			seen[k.employee] = true
			staff = append(staff, k.employee)
		}
	}
	requests, err := queryRequests(ctx, db, s, 0, 0, from, until, staff)
	if err != nil {
		return err
	}
	for _, r := range requests {
		d := days[dayKey{employee: r.employee, date: r.day}]
		if d == nil {
			continue
		}
		stage := r.stage()
		d.requestVersion += fmt.Sprintf("%s/%s/%d|", r.id, stage, r.receipt.Sequence)
		switch stage {
		case "submitted", "unknown":
			// A verified pending application cannot excuse a missing punch.
			// Keep settlement open until a verified decision arrives.
			if stage == "submitted" && r.receipt.Sync == "synced" && r.receipt.Business == "pending" && r.receipt.Sequence > 0 {
				d.pendingApproval = true
			} else {
				d.input.UnderReview = true
			}
		case "approved":
			if err = r.apply(&d.input); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r employeeRequest) apply(d *engine.Day) error {
	if r.exempt {
		if d.Exempt == "" {
			d.Exempt = r.period
		} else if d.Exempt != r.period {
			d.Exempt = "full"
		}
	}
	switch r.kind {
	case "correction":
		at, err := time.ParseInLocation("2006-01-02 15:04", r.day+" "+r.clock, d.Date.Location())
		if err != nil {
			return err
		}
		for _, card := range d.Cards {
			if card.Direction == r.direction && card.At.Equal(at) {
				return nil
			}
		}
		d.Cards = append(d.Cards, engine.Card{At: at, Direction: r.direction})
	case "field", "travel", "overtime":
		// The approval is evidence for HR to review, not a duration or day credit.
		d.WorkEvidence = true
	}
	return nil
}
