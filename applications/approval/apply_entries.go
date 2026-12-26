package approval

import (
	"context"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/identity"
)

const (
	draftSave     = "approval.draft.save"
	draftGet      = "approval.draft.get"
	previewAction = "approval.instance.preview"
	submitAction  = "approval.instance.submit"
	claimAction   = "approval.instance.claim"
	receiptAction = "approval.instance.receipt"
)

func addSelectionFields(specs ...*c.Schema) {
	id := c.Int(1, 1<<53-1)
	choices := c.ConfidentialField(arrayOf(syncObject(map[string]*c.Schema{"nodeId": c.Text(), "accountIds": arrayOf(id)})))
	additionalCopies := c.ConfidentialField(arrayOf(id))
	for _, spec := range specs {
		spec.Properties["approverChoices"] = choices
		spec.Properties["additionalCcAccountIds"] = additionalCopies
		spec.Properties["departmentId"] = id
	}
}

func (p Plugin) applyEntries() []registry.Entry {
	id := c.Int(1, 1<<53-1)
	token := c.Str(1, 128)
	values := &c.Schema{Type: "object", AdditionalProperties: true, Confidential: true}
	node := c.Object(map[string]*c.Schema{"name": c.Text(), "nodeId": c.Text(), "conditional": c.Bool(), "part": id, "parts": id, "mode": c.Enum("single", "any", "all"), "accountIds": arrayOf(id), "names": arrayOf(c.Text())}, "mode", "accountIds", "names")
	previewOut := c.Object(map[string]*c.Schema{
		"previewId": token, "draftId": token, "expectedRevision": id, "templateCode": c.Text(), "version": id,
		"materials": arrayOf(syncObject(map[string]*c.Schema{"label": c.Text(), "name": c.Text()})), "branchName": c.Text(), "requiredKeys": arrayOf(c.Text()), "departmentId": id, "branchId": c.Text(), "total": c.Text(), "nodes": arrayOf(node), "ccAccountIds": arrayOf(id), "ccNames": arrayOf(c.Text()), "notifyType": {Type: "integer"},
	}, "previewId", "draftId", "expectedRevision", "templateCode", "version", "departmentId", "branchId", "total", "nodes", "ccAccountIds", "ccNames", "notifyType")
	saveIn := c.Object(map[string]*c.Schema{"templateCode": c.Text(), "version": id, "draftId": token, "expectedRevision": id, "values": values, "requestId": token}, "templateCode", "version", "values", "requestId")
	saveOut := c.Object(map[string]*c.Schema{"draftId": token, "revision": id}, "draftId", "revision")
	getIn := c.Object(map[string]*c.Schema{"draftId": token}, "draftId")
	getOut := c.Object(map[string]*c.Schema{"draftId": token, "revision": id, "templateCode": c.Text(), "version": id, "values": values}, "draftId", "revision", "templateCode", "version", "values")
	addSelectionFields(saveIn, getOut)
	previewIn := c.Object(map[string]*c.Schema{"draftId": token, "expectedRevision": id, "departmentId": id, "requestId": token}, "draftId", "expectedRevision", "departmentId", "requestId")
	submitIn := c.Object(map[string]*c.Schema{"draftId": token, "expectedRevision": id, "previewId": token, "requestId": token}, "draftId", "expectedRevision", "previewId", "requestId")
	result := c.Object(map[string]*c.Schema{
		"instanceId": token, "submissionStatus": c.Enum("accepted", "failed", "unknown"), "externalNo": c.Text(), "reasonCode": c.Enum("rejected", "attachment", "credentials", "rate_limited", "unavailable", "unknown"),
	}, "instanceId", "submissionStatus")
	entry := func(name, title, entity string, input, output *c.Schema, handler c.Handler, events ...string) registry.Entry {
		d := c.Definition{Layer: c.LayerAtomic, Kind: c.KindSQL, Name: name, Version: "1.0.0", Title: title, Description: title + " for the current applicant.",
			Domain: "approval", Entity: entity, Authorization: c.AuthorizationAuthenticated, Risk: c.RiskMedium, Approval: c.ApprovalAuto, Input: input, Output: output, Executor: "go:" + name,
			Tags: []string{"approval", "write"}, Idempotency: c.Idempotency{Required: true, Scope: "tenant+operation+key"}, SuccessEvents: events}
		switch name {
		case draftGet:
			d.ReadOnly = true
			d.TransientResult = true
			d.Risk = c.RiskLow
			d.Idempotency = c.Idempotency{}
			d.Tags = []string{"approval", "read"}
		case submitAction:
			d.Layer = c.LayerOrchestration
			d.Kind = c.KindExternal
		case claimAction, receiptAction:
			d.Authorization = ""
			d.Risk = c.RiskLow
			d.Tags = []string{"internal-only", "parent:" + submitAction + "@1.0.0"}
			d.AllowedOrigins = []c.Origin{c.OriginCapability}
		}
		return registry.Entry{Definition: d, Handler: handler}
	}
	return []registry.Entry{
		entry(draftGet, "Open an approval draft", "approval_draft", getIn, getOut, c.Handler{Execute: p.getApplication}),
		entry(draftSave, "Save an approval draft", "approval_draft", saveIn, saveOut, c.Handler{ExecuteTx: p.saveApplication}, "approval.draft.saved"),
		entry(previewAction, "Preview the current approval route", "approval_preview", previewIn, previewOut, c.Handler{ExecuteTx: p.previewApplication}, "approval.instance.previewed"),
		entry(submitAction, "Submit a previewed application to the configured approval channel", "approval_instance", submitIn, result, c.Handler{Execute: p.submitApplication}, "approval.instance.submissionChecked"),
		entry(claimAction, "Claim a single submission attempt", "approval_instance", submitIn, result, c.Handler{ExecuteTx: p.claimApplication}, "approval.instance.claimed"),
		entry(receiptAction, "Record the channel submission outcome", "approval_instance", result, result, c.Handler{ExecuteTx: p.recordApplication}, "approval.instance.submitted", "approval.instance.failed", "approval.instance.unknown"),
	}
}

func approvalMember(ctx context.Context) (*identity.Principal, error) {
	actor, err := identity.Current(ctx)
	if err != nil {
		return nil, err
	}
	if !actor.IsAuthenticatedMember() {
		return nil, c.Problem("forbidden")
	}
	return actor, nil
}

func applicantWrite(ctx context.Context, in c.Input) (*identity.Principal, error) {
	actor, err := approvalMember(ctx)
	if err != nil {
		return nil, err
	}
	meta, ok := gateway.CurrentInvocation(ctx)
	if !ok || in["requestId"] != meta.IdempotencyKey {
		return nil, c.Invalid("contractMismatch", "requestId", "")
	}
	return actor, nil
}

func applyOutput(data map[string]any, entity, id, event string) c.Output {
	return c.Output{Data: data, Events: []c.Event{{Type: event, AggregateType: entity, AggregateID: id, Payload: map[string]any{"id": id}}}}
}
