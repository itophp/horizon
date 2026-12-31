package hr

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"horizon/applications/approval/port"
	"horizon/applications/approval/routing"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	wf "horizon/foundation/kernel/workflow/spec"
	"horizon/internal/repository/dbgen/hrdb"
)

const confirmFlow = "hr-confirm-arrival"

func confirmInput() *c.Schema { return changeInput(fields{"actualDate": dateSchema()}, "actualDate") }
func (p Plugin) confirmationEntries() []registry.Entry {
	owner := humanDecision(composite(entry(confirmName, "Confirm arrival after the current approved decision", "confirm", confirmInput(), ack(), c.Handler{}, "hr.arrival.completed")))
	owner.Definition.Executor = "workflow:" + confirmFlow + "@" + version
	verify := private(entry(verifyName, "Recheck the exact signed-off hiring request", "confirm", confirmInput(), c.Object(fields{"sequence": number(), "instance": caseKey()}, "sequence", "instance"), c.Handler{Execute: p.verify}), confirmName)
	verify.Definition.TransientResult = false
	verify.Definition.Kind = c.KindExternal
	persist := private(entry(recordName, "Record arrival, employee and pending access in one transaction", "confirm", changeInput(fields{"actualDate": dateSchema(), "sequence": number(), "instance": caseKey()}, "actualDate", "sequence", "instance"), ack(), c.Handler{ExecuteTx: p.recordArrival}, "hr.onboarding.confirmed"), confirmName)
	return []registry.Entry{owner, verify, persist}
}

// The external, multi-day approval stays in the approval center. Only a human
// decision launches this durable workflow. No dossier contents enter checkpoints.
func (Plugin) Workflows() []wf.Definition {
	args := func() map[string]wf.Mapping {
		return map[string]wf.Mapping{"id": {From: "input", Field: "id"}, "revision": {From: "input", Field: "revision"}, "actualDate": {From: "input", Field: "actualDate"}}
	}
	record := args()
	record["sequence"] = wf.Mapping{From: "verify", Field: "sequence"}
	record["instance"] = wf.Mapping{From: "verify", Field: "instance"}
	result := map[string]wf.Mapping{"id": {From: "record", Field: "id"}, "revision": {From: "record", Field: "revision"}}
	return []wf.Definition{{Name: confirmFlow, Version: version, Input: confirmInput(), Steps: []wf.Step{
		{ID: "verify", Capability: verifyName, Version: version, Input: args()},
		{ID: "record", Capability: recordName, Version: version, Input: record},
	}, Result: result, SuccessEvents: []wf.SuccessEvent{{Type: "hr.arrival.completed", AggregateType: onboarding, AggregateID: result["id"], Payload: result}}}}
}

func (r record) approved(values object) bool {
	return r.submission == "accepted" && r.instance != "" && r.external != "" && r.syncStatus == "synced" && r.business == "approved" && r.sequence > 0 && r.matchesApproval(values)
}

func (p Plugin) liveApproved(ctx context.Context, r record) error {
	return p.verifyLiveApproval(ctx, r, r.values())
}

// The bound preview and actor come from the immutable submission, never caller input.
// Only read the routing evidence required to recheck the same order with its issuer.
func (p Plugin) verifyLiveApproval(ctx context.Context, r record, values object) error {
	if !r.approved(values) {
		return c.Invalid("hrApprovalRequired", "id", "")
	}
	if p.Approvals == nil {
		return c.Problem("unavailable")
	}
	var key, template string
	var revision, applicant int64
	var participants map[int64]string
	var nodes []routing.ResolvedNode
	err := p.Core.Pool.QueryRow(ctx, `SELECT connection_key,applicant_id,(snapshot->>'configRevision')::bigint,
 snapshot->>'externalTemplateId',snapshot->'externalParticipants',snapshot->'nodes'
 FROM approval_instances WHERE tenant_id=$1 AND id=$2 AND external_no=$3
 AND snapshot->>'previewId'=$4 AND snapshot->>'submissionStatus'='accepted'
 AND snapshot->>'syncStatus'='synced' AND snapshot->'detail'->>'businessStatus'='approved'
 AND (snapshot->'detail'->>'sequence')::bigint=$5`,
		r.tenant, r.instance, r.external, str(r.approval, "previewId"), r.sequence).Scan(&key, &applicant, &revision, &template, &participants, &nodes)
	if err != nil {
		return readError(err)
	}
	connection, err := p.Approvals.ForKey(ctx, p.Core.Pool, r.tenant, key)
	if err != nil || connection == nil || connection.Revision() != revision {
		return c.Invalid("hrApprovalUnavailable", "id", "")
	}
	detail, syncState, err := connection.ReadDetail(ctx, r.external, port.Expected{Participants: participants, ExternalTemplateID: template, Nodes: nodes}, applicant)
	if err != nil || syncState != "synced" {
		return c.Invalid("hrApprovalUnavailable", "id", "")
	}
	if detail.BusinessStatus != "approved" {
		return c.Invalid("hrApprovalRequired", "id", "")
	}
	return nil
}
func (p Plugin) verify(ctx context.Context, in c.Input) (c.Output, error) {
	r, err := p.load(ctx, p.Core.Pool, confirmName, str(in, "id"), false)
	if err != nil {
		return c.Output{}, err
	}
	if r.revision != integer(in, "revision") {
		return c.Output{}, c.Problem("conflict")
	}
	if r.status() != "ready" {
		return c.Output{}, c.Invalid("hrApprovalRequired", "id", "")
	}
	if err = checkArrival(r.profile, str(in, "actualDate")); err != nil {
		return c.Output{}, err
	}
	if err = p.liveApproved(ctx, r); err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"sequence": r.sequence, "instance": r.instance}}, nil
}

func (r record) lockDecision(ctx context.Context, tx pgx.Tx) error {
	return r.lockApproval(ctx, tx, r.values())
}

func (r record) lockApproval(ctx context.Context, tx pgx.Tx, values object) error {
	if !r.approved(values) {
		return c.Invalid("hrApprovalRequired", "id", "")
	}
	var ok bool
	err := tx.QueryRow(ctx, `SELECT true FROM approval_instances
 WHERE tenant_id=$1 AND id=$2 AND snapshot->>'submissionStatus'='accepted'
 AND snapshot->>'syncStatus'='synced' AND snapshot->'detail'->>'businessStatus'='approved'
 AND (snapshot->'detail'->>'sequence')::bigint=$3 AND snapshot->>'previewId'=$4
 AND external_no=$5 FOR SHARE`, r.tenant, r.instance, r.sequence, str(r.approval, "previewId"), r.external).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Invalid("hrApprovalRequired", "id", "")
	}
	return err
}
func (p Plugin) recordArrival(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, err := p.current(ctx, tx, confirmName, in)
	if err != nil {
		return c.Output{}, err
	}
	if r.status() != "ready" || r.sequence != integer(in, "sequence") || r.instance != str(in, "instance") {
		return c.Output{}, c.Invalid("hrApprovalRequired", "id", "")
	}
	if err = r.lockDecision(ctx, tx); err != nil {
		return c.Output{}, err
	}
	if err = p.checkReferences(ctx, tx, r.profile); err != nil {
		return c.Output{}, err
	}
	day := str(in, "actualDate")
	if err = checkArrival(r.profile, day); err != nil {
		return c.Output{}, err
	}
	id, err := hrdb.New(tx).ConfirmEmployee(ctx, hrdb.ConfirmEmployeeParams{TenantID: r.tenant, OnboardingID: r.id, EmployeeNo: str(r.profile, "employeeNo"), ActualDate: day, ConfirmedBy: r.actor})
	if errors.Is(err, pgx.ErrNoRows) || numberOccupied(err) {
		return c.Output{}, c.Invalid("hrDuplicateEmployee", "profile.employeeNo", "")
	}
	if err != nil {
		return c.Output{}, err
	}
	if err = captureArrivalPayType(ctx, tx, r, id, day); err != nil {
		return c.Output{}, err
	}
	r.stage = "confirmed"
	return r.store(ctx, tx, "hr.onboarding.confirmed", object{"actualDate": day, "employeeId": id, "instanceId": r.instance, "sequence": r.sequence})
}
