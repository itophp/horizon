package approval

import (
	"context"
	"errors"

	"time"

	"github.com/jackc/pgx/v5"

	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/files"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen/approvaldb"
)

// A channel request can only be sent by the invocation that actually ran the
// claim transaction. An idempotent replay receives the stored public receipt,
// never this in-memory plan or another authorization to contact the channel.
type submissionSlot struct{}

func (p Plugin) submitApplication(ctx context.Context, in c.Input) (c.Output, error) {
	actor, err := applicant(ctx, submitAction, in)
	if err != nil {
		return c.Output{}, err
	}
	gw := p.Gateway()
	if gw == nil {
		return c.Output{}, c.Problem("unavailable")
	}
	var plan applyPlan
	ctx = context.WithValue(ctx, submissionSlot{}, &plan)
	invoke := func(action string, input c.Input) (*c.Result, error) {
		result, err := gw.Invoke(ctx, gateway.Request{Name: action, Version: "1.0.0", Input: input, IdempotencyKey: gateway.ChildKey(ctx, action)})
		if err != nil {
			return nil, err
		}
		if result.Status != c.StatusSucceeded {
			return nil, result.Problem()
		}
		return result, nil
	}
	claimed, err := invoke(claimAction, in)
	if err != nil {
		return c.Output{}, err
	}
	result, ok := claimed.Data.(map[string]any)
	if !ok {
		return c.Output{}, c.Problem("internal")
	}
	id, ok := result["instanceId"].(string)
	if !ok || id == "" {
		return c.Output{}, c.Problem("internal")
	}
	if claimed.Replayed || plan.submission == nil {
		var receipt map[string]any
		err = p.Core.Pool.QueryRow(ctx, `SELECT s.receipt FROM approval_submissions s JOIN approval_instances i ON i.id=s.instance_id AND i.tenant_id=s.tenant_id
 WHERE i.tenant_id=$1 AND i.applicant_id=$2 AND i.id=$3`, actor.TenantID, actor.Account.ID, id).Scan(&receipt)
		if err != nil {
			return c.Output{}, err
		}
		return applyOutput(receipt, "approval_instance", id, "approval.instance.submissionChecked"), nil
	}
	receipt := p.sendApplication(ctx, actor, id, plan)
	if _, err = invoke(receiptAction, receipt); err != nil {
		// The committed claim continues to block retries. A network success cannot
		// be displayed as accepted unless its external number was durably stored.
		return c.Output{}, err
	}
	return applyOutput(receipt, "approval_instance", id, "approval.instance.submissionChecked"), nil
}

func (p Plugin) claimApplication(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	slot, ok := ctx.Value(submissionSlot{}).(*applyPlan)
	if !ok {
		return c.Output{}, c.Problem("forbidden")
	}
	actor, err := identity.Current(ctx)
	if err != nil {
		return c.Output{}, err
	}
	if !actor.Can(submitAction) {
		return c.Output{}, c.Problem("forbidden")
	}
	var req applyRequest
	if err = c.Bind(in, &req); err != nil {
		return c.Output{}, err
	}
	var digest string
	err = tx.QueryRow(ctx, `SELECT p.department_id,p.digest FROM approval_previews p
 JOIN approval_drafts d ON d.id=p.draft_id AND d.tenant_id=p.tenant_id
 WHERE p.tenant_id=$1 AND d.owner_id=$2 AND p.id=$3 AND p.draft_id=$4 AND p.revision=$5`, actor.TenantID, actor.Account.ID, req.PreviewID, req.DraftID, req.ExpectedRevision).Scan(&req.DepartmentID, &digest)
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{}, c.Problem("conflict")
	}
	if err != nil {
		return c.Output{}, err
	}
	plan, err := p.planApplication(ctx, tx, actor, req)
	if err != nil {
		return c.Output{}, err
	}
	if plan.digest != digest {
		return c.Output{}, c.Problem("conflict")
	}
	// Persist an unknown outcome BEFORE the external call. A crash anywhere
	// after this transaction requires reconciliation rather than retransmission.
	snapshot := plan.preview
	snapshot["applicantId"] = actor.Account.ID
	snapshot["previewId"] = req.PreviewID
	snapshot["revision"] = req.ExpectedRevision
	snapshot["values"] = plan.draft.Values
	snapshot["fieldIds"] = plan.live.FieldIDs
	if len(plan.live.Vacations) > 0 {
		snapshot["vacations"] = plan.live.Vacations
	}
	// Bind detail reads to the verified participants from this claim, never a current login alias.
	participants, _, _ := plan.submission.DigestInput()
	snapshot["externalParticipants"] = participants
	snapshot["submittedAt"] = time.Now().UTC()
	snapshot["configRevision"] = plan.live.ConfigRevision
	snapshot["externalTemplateId"] = plan.live.ExternalTemplateID
	snapshot["submissionStatus"] = "unknown"
	var id string
	err = tx.QueryRow(ctx, `INSERT INTO approval_instances(id,tenant_id,applicant_id,version_id,connection_key,snapshot)
 VALUES(gen_random_uuid()::text,$1,$2,$3,$4,$5) RETURNING id`, actor.TenantID, actor.Account.ID, plan.live.VersionID, plan.live.ConnectionKey, snapshot).Scan(&id)
	if err != nil {
		return c.Output{}, err
	}
	receipt := map[string]any{"instanceId": id, "submissionStatus": "unknown", "reasonCode": "unknown"}
	tag, err := tx.Exec(ctx, `INSERT INTO approval_submissions(tenant_id,instance_id,request_id,receipt) VALUES($1,$2,$3,$4) ON CONFLICT (tenant_id,request_id) DO NOTHING`, actor.TenantID, id, req.RequestID, receipt)
	if err != nil {
		return c.Output{}, err
	}
	if tag.RowsAffected() != 1 {
		return c.Output{}, c.Problem("conflict")
	}
	for _, ref := range plan.files {
		_, err = tx.Exec(ctx, `INSERT INTO approval_attachments(tenant_id,instance_id,file_id,source_ref) VALUES($1,$2,$3,$4)`, actor.TenantID, id, ref.ID, ref.Path)
		if err != nil {
			return c.Output{}, err
		}
	}
	*slot = plan
	return applyOutput(receipt, "approval_instance", id, "approval.instance.claimed"), nil
}

func (p Plugin) sendApplication(ctx context.Context, actor *identity.Principal, id string, plan applyPlan) map[string]any {

	result := map[string]any{"instanceId": id, "submissionStatus": "failed"}
	for i, f := range plan.fileRows {
		store, ok := p.Core.Logos.(*files.Service)
		if !ok || store == nil {
			result["reasonCode"] = "attachment"
			return result
		}
		data, err := store.ReadBound(ctx, actor.TenantID, f)
		if err != nil {
			result["reasonCode"] = "attachment"
			return result
		}
		media, err := plan.submission.Upload(ctx, f.Name, data)
		if err != nil || media == "" {
			result["reasonCode"] = "attachment"
			return result
		}
		plan.files[i].Dest.ID = media
	}
	number, status, reason := plan.submission.Submit(ctx)
	result["submissionStatus"] = status
	if number != "" {
		result["externalNo"] = number
	}
	if reason != "" {
		result["reasonCode"] = reason
	}
	return result
}

func (p Plugin) recordApplication(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	actor, err := identity.Current(ctx)
	if err != nil {
		return c.Output{}, err
	}
	if !actor.Can(submitAction) {
		return c.Output{}, c.Problem("forbidden")
	}
	id := in["instanceId"].(string)
	number, _ := in["externalNo"].(string)
	status := in["submissionStatus"].(string)
	if (status == "accepted") != (number != "") {
		return c.Output{}, c.Invalid("contractMismatch", "externalNo", "")
	}
	var connection string
	err = tx.QueryRow(ctx, `UPDATE approval_instances SET external_no=NULLIF($1,''),snapshot=snapshot||$2::jsonb
 WHERE tenant_id=$3 AND applicant_id=$4 AND id=$5 AND external_no IS NULL AND snapshot->>'submissionStatus'='unknown' RETURNING connection_key`, number, in, actor.TenantID, actor.Account.ID, id).Scan(&connection)
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{}, c.Problem("conflict")
	}
	if err != nil {
		return c.Output{}, err
	}
	tag, err := tx.Exec(ctx, `UPDATE approval_submissions SET receipt=$1 WHERE tenant_id=$2 AND instance_id=$3 AND receipt->>'submissionStatus'='unknown'`, in, actor.TenantID, id)
	if err != nil {
		return c.Output{}, err
	}
	if tag.RowsAffected() != 1 {
		return c.Output{}, c.Problem("conflict")
	}
	event := "approval.instance." + status
	if status == "accepted" {
		event = "approval.instance.submitted"
		if err = queueSync(ctx, approvaldb.New(tx), actor.TenantID, syncSignal{Connection: connection, Number: number, EventKey: "submitted:" + id}); err != nil {
			return c.Output{}, err
		}
	}
	return applyOutput(in, "approval_instance", id, event), nil
}
