package attendance

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	approval "horizon/applications/approval/port"
	"horizon/applications/attendance/port"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/internal/repository/dbgen"
)

const (
	requestList     = "attendance.request.list"
	requestPreview  = "attendance.request.preview"
	requestStore    = "attendance.request.store"
	requestSubmit   = "attendance.request.submit"
	requestReserve  = "attendance.request.reserve"
	requestRelease  = "attendance.request.release"
	requestSync     = "attendance.request.sync"
	requestTemplate = "ATTENDANCE_REQUEST"
)

var requestKinds = []string{"leave", "correction", "field", "overtime", "travel"}

func (p Plugin) requestEntries() []registry.Entry {
	id := c.Str(1, 20)
	ack := required(fields{"id": id, "revision": number()})
	kind := c.Enum(requestKinds...)
	period := c.Enum("am", "pm", "full")
	form := c.Object(fields{"date": dateSchema(), "kind": kind, "period": period, "time": c.Text(), "direction": c.Text(), "exempt": c.Bool(), "reason": c.ConfidentialField(c.Str(1, 1000))}, "date", "kind", "period", "reason")
	row := required(fields{"id": id, "revision": number(), "date": dateSchema(), "kind": kind, "period": period, "direction": c.Enum("in", "out", "unknown"), "time": c.Text(), "exempt": c.Bool(), "reason": c.Text(), "route": c.Text(), "previewId": c.Text(),
		"stage": c.Enum("preview", "submitted", "approved", "rejected", "revoked", "failed", "unknown")})
	submit := composite(entry(requestSubmit, "Submit my previewed attendance request", "", required(fields{"id": id, "revision": number(), "previewId": c.Text()}), ack, c.Handler{Execute: p.submitRequest}, "attendance.request.submissionChecked"))
	submit.Definition.Risk, submit.Definition.Approval = c.RiskHigh, c.ApprovalConfirm
	entries := []registry.Entry{
		entry(requestList, "Read my attendance requests", "", c.Object(nil), required(fields{"items": c.ConfidentialField(many(row))}), c.Handler{Execute: p.listRequests}),
		composite(entry(requestPreview, "Preview my attendance request and approval route", "", form, ack, c.Handler{Execute: p.previewRequest}, "attendance.request.previewed")),
		private(entry(requestStore, "Bind my attendance request to its approval preview", "", required(fields{"form": form, "employeeId": number(), "binding": c.ConfidentialField(c.FreeObject())}), ack, c.Handler{ExecuteTx: p.storeRequest}, "attendance.request.bound"), requestPreview),
		submit,
		private(entry(requestReserve, "Reserve the previewed attendance submission", "", required(fields{"id": id, "revision": number(), "previewId": c.Text(), "submissionKey": c.Text()}), required(fields{"id": id, "revision": number(), "draftId": c.Text(), "expectedRevision": number()}), c.Handler{ExecuteTx: p.reserveRequest}, "attendance.request.reserved"), requestSubmit),
		private(entry(requestRelease, "Release an unclaimed attendance submission", "", required(fields{"id": id, "revision": number(), "submissionKey": c.Text()}), ack, c.Handler{ExecuteTx: p.releaseRequest}, "attendance.request.released"), requestSubmit),
		composite(entry(requestSync, "Queue a channel refresh for my submitted request", "", ack, ack, c.Handler{Execute: p.syncRequest}, "attendance.request.refreshQueued")),
	}
	for i := range entries {
		entries[i].Definition.Entity = requestEntity
	}
	return entries
}

type employeeRequest struct {
	id, day, kind, period, direction, clock, reason, key string
	revision, employee, applicant                        int64
	exempt                                               bool
	binding                                              object
	receipt                                              approval.Receipt
}

func requestFrom(in object) (employeeRequest, error) {
	r := employeeRequest{day: str(in, "date"), kind: str(in, "kind"), period: str(in, "period"), direction: str(in, "direction"), clock: str(in, "time"), reason: str(in, "reason")}
	r.exempt, _ = in["exempt"].(bool)
	if r.reason == "" {
		return r, c.Invalid("required", "reason", "")
	}
	if r.exempt && r.kind != "leave" && r.kind != "field" && r.kind != "travel" {
		return r, c.Invalid("attendanceRequestInvalid", "exempt", "")
	}
	if r.kind == "correction" {
		if r.direction != "in" && r.direction != "out" {
			return r, c.Invalid("attendanceRequestInvalid", "direction", "")
		}
		if _, err := time.Parse("15:04", r.clock); err != nil || len(r.clock) != 5 {
			return r, c.Invalid("attendanceRequestInvalid", "time", "")
		}
	} else if r.direction != "" || r.clock != "" {
		return r, c.Invalid("attendanceRequestInvalid", "kind", "")
	}
	return r, nil
}

// The ordinary approval template has no built-in payroll or check-in side
// effects. Send the exact exemption requested, never the employee's pay type.
func (r employeeRequest) values(caseNo string) object {
	kind := map[string]string{"correction": "补卡", "leave": "请假", "field": "外勤", "overtime": "加班", "travel": "出差"}[r.kind]
	period := map[string]string{"am": "上午", "pm": "下午", "full": "全天"}[r.period]
	if r.exempt {
		period += "（同时申请免卡）"
	}
	v := object{"caseNo": caseNo, "kind": kind, "date": r.day, "period": period, "reason": r.reason}
	if r.kind == "correction" {
		v["time"] = r.clock
		v["direction"] = map[string]string{"in": "上班", "out": "下班"}[r.direction]
	}
	return v
}

func (r employeeRequest) result(event string) c.Output {
	return c.Output{Data: object{"id": r.id, "revision": r.revision}, Events: []c.Event{{Type: event, AggregateType: requestEntity, AggregateID: r.id, Payload: object{"id": r.id, "revision": r.revision}}}}
}

func (p Plugin) applicantPosting(ctx context.Context, db dbgen.DBTX, s access, day string) (port.Posting, error) {
	days, err := p.People.Days(ctx, db, s.tenant, s.org, day, day, s.actor, 0)
	if err != nil {
		return port.Posting{}, err
	}
	if len(days) != 1 || days[0].DepartmentID == 0 {
		return port.Posting{}, c.Invalid("attendanceRequestUnavailable", "date", "")
	}
	return days[0], nil
}

func (p Plugin) requestApproval(ctx context.Context, name string, in object) (object, error) {
	in["requestId"] = gateway.ChildKey(ctx, name)
	return p.child(ctx, name, in)
}

func (p Plugin) previewRequest(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.self(ctx)
	if err != nil {
		return c.Output{}, err
	}
	r, err := requestFrom(in)
	if err != nil {
		return c.Output{}, err
	}
	posting, err := p.applicantPosting(ctx, p.Core.Pool, s, r.day)
	if err != nil {
		return c.Output{}, err
	}
	catalog, err := p.invoke(ctx, "approval.template.available", c.Input{}, "")
	if err != nil {
		return c.Output{}, err
	}
	var version int64
	items, _ := catalog["items"].([]any)
	for _, raw := range items {
		item := raw.(object)
		if str(item, "templateCode") != requestTemplate || item["needsAccountLink"] == true {
			continue
		}
		for _, dept := range item["departments"].([]any) {
			if integer(dept.(object), "id") == posting.DepartmentID {
				version = integer(item, "version")
			}
		}
	}
	if version == 0 {
		return c.Output{}, c.Invalid("attendanceRequestUnavailable", "date", "")
	}
	values := r.values(gateway.ChildKey(ctx, "attendance-case"))
	draft, err := p.requestApproval(ctx, "approval.draft.save", object{"templateCode": requestTemplate, "departmentId": posting.DepartmentID, "version": version, "values": values})
	if err != nil {
		return c.Output{}, err
	}
	b, err := p.requestApproval(ctx, "approval.instance.preview", object{"departmentId": posting.DepartmentID, "draftId": draft["draftId"], "expectedRevision": draft["revision"]})
	if err != nil {
		return c.Output{}, err
	}
	b["values"] = values
	data, err := p.child(ctx, requestStore, object{"employeeId": posting.EmployeeID, "form": object(in), "binding": b})
	if err != nil {
		return c.Output{}, err
	}
	r.id, r.revision = str(data, "id"), integer(data, "revision")
	return r.result("attendance.request.previewed"), nil
}

func (p Plugin) storeRequest(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.self(ctx)
	if err != nil {
		return c.Output{}, err
	}
	if err = lockOrg(ctx, tx, s); err != nil {
		return c.Output{}, err
	}
	r, err := requestFrom(in["form"].(object))
	if err != nil {
		return c.Output{}, err
	}
	posting, err := p.applicantPosting(ctx, tx, s, r.day)
	if err != nil {
		return c.Output{}, err
	}
	b := in["binding"].(object)
	if posting.EmployeeID != integer(in, "employeeId") || posting.DepartmentID != integer(b, "departmentId") || str(b, "templateCode") != requestTemplate {
		return c.Output{}, c.Invalid("attendanceRequestMismatch", "date", "")
	}
	err = tx.QueryRow(ctx, `INSERT INTO attendance_requests(tenant_id,organization_id,employee_id,applicant_id,day,kind,period,direction,punch_time,reason,exempt,approval,stage,revision)
 VALUES ($1,$2,$3,$4,$5::text::date,$6,$7,$8,$9,$10,$11,$12,'preview',1) RETURNING id::text,revision`, s.tenant, s.org, posting.EmployeeID, s.actor, r.day, r.kind, r.period, r.direction, r.clock, r.reason, r.exempt, b).Scan(&r.id, &r.revision)
	if err != nil {
		return c.Output{}, err
	}
	return r.result("attendance.request.bound"), nil
}

func (p Plugin) submitRequest(ctx context.Context, in c.Input) (c.Output, error) {
	key := gateway.ChildKey(ctx, "approval.instance.submit")
	reserved, err := p.child(ctx, requestReserve, object{"id": in["id"], "revision": in["revision"], "previewId": in["previewId"], "submissionKey": key})
	if err != nil {
		return c.Output{}, err
	}
	r := employeeRequest{id: str(reserved, "id"), revision: integer(reserved, "revision")}
	_, err = p.requestApproval(ctx, "approval.instance.submit", object{"draftId": reserved["draftId"], "expectedRevision": reserved["expectedRevision"], "previewId": in["previewId"]})
	if err != nil {
		_, releaseErr := p.child(context.WithoutCancel(ctx), requestRelease, object{"id": r.id, "revision": r.revision, "submissionKey": key})
		return c.Output{}, errors.Join(err, releaseErr)
	}
	return r.result("attendance.request.submissionChecked"), nil
}

func (p Plugin) reserveRequest(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.self(ctx)
	if err != nil {
		return c.Output{}, err
	}
	if err = lockOrg(ctx, tx, s); err != nil {
		return c.Output{}, err
	}
	r, err := p.readMyRequest(ctx, tx, s, in)
	if err != nil {
		return c.Output{}, err
	}
	if r.key != "" || str(r.binding, "previewId") != str(in, "previewId") {
		return c.Output{}, c.Problem("conflict")
	}
	posting, err := p.applicantPosting(ctx, tx, s, r.day)
	if err != nil {
		return c.Output{}, err
	}
	if posting.EmployeeID != r.employee || posting.DepartmentID != integer(r.binding, "departmentId") || !r.matchesValues() {
		return c.Output{}, c.Invalid("attendanceRequestMismatch", "previewId", "")
	}
	err = tx.QueryRow(ctx, `UPDATE attendance_requests SET stage='submitted',submission_key=$1,revision=revision+1
 WHERE tenant_id=$2 AND organization_id=$3 AND applicant_id=$4 AND id=$5::text::bigint AND revision=$6 AND stage='preview' RETURNING revision`,
		str(in, "submissionKey"), s.tenant, s.org, s.actor, r.id, r.revision).Scan(&r.revision)
	if err != nil {
		return c.Output{}, err
	}
	result := r.result("attendance.request.reserved")
	data := result.Data.(object)
	data["draftId"] = r.binding["draftId"]
	data["expectedRevision"] = r.binding["expectedRevision"]
	return result, nil
}

func (p Plugin) releaseRequest(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.self(ctx)
	if err != nil {
		return c.Output{}, err
	}
	if err = lockOrg(ctx, tx, s); err != nil {
		return c.Output{}, err
	}
	r, err := p.readMyRequest(ctx, tx, s, in)
	if err != nil {
		return c.Output{}, err
	}
	if r.key == "" || r.key != str(in, "submissionKey") {
		return c.Output{}, c.Problem("conflict")
	}
	claimed, err := approval.SubmissionClaimed(ctx, tx, s.tenant, r.key)
	if err != nil {
		return c.Output{}, err
	}
	if claimed {
		return c.Output{}, c.Invalid("attendanceRequestReceipt", "id", "")
	}
	err = tx.QueryRow(ctx, `UPDATE attendance_requests SET stage='preview',submission_key=NULL,revision=revision+1
 WHERE tenant_id=$1 AND organization_id=$2 AND applicant_id=$3 AND id=$4::text::bigint AND revision=$5 AND submission_key=$6 RETURNING revision`,
		s.tenant, s.org, s.actor, r.id, r.revision, r.key).Scan(&r.revision)
	if err != nil {
		return c.Output{}, err
	}
	return r.result("attendance.request.released"), nil
}

func (p Plugin) syncRequest(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.self(ctx)
	if err != nil {
		return c.Output{}, err
	}
	r, err := p.readMyRequest(ctx, p.Core.Pool, s, in)
	if err != nil {
		return c.Output{}, err
	}
	if r.receipt.Submission != "accepted" || r.receipt.InstanceID == "" {
		return c.Output{}, c.Invalid("attendanceRequestReceipt", "id", "")
	}
	_, err = p.requestApproval(ctx, "approval.instance.refresh", object{"instanceId": r.receipt.InstanceID})
	if err != nil {
		return c.Output{}, err
	}
	return r.result("attendance.request.refreshQueued"), nil
}
