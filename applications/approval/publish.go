package approval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"horizon/applications/approval/port"
	"horizon/applications/approval/routing"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/internal/repository/dbgen/approvaldb"
)

const (
	publishAction  = "approval.template.publish"
	reserveAction  = "approval.template.reserve"
	activateAction = "approval.template.activate"
)

func (p Plugin) publicationEntries() []registry.Entry {
	id := c.Int(1, 1<<53-1)
	channelError := c.Object(map[string]*c.Schema{
		"stage": c.Enum("getToken", "createTemplate", "updateTemplate", "getTemplate"),
		"code":  c.Int(-(1<<53 - 1), 1<<53-1),
	}, "stage", "code")
	target := c.Object(map[string]*c.Schema{
		"organizationId": id, "status": c.Enum("active", "unknown", "failed"),
		"reason": c.Text(), "channelError": channelError,
	}, "organizationId", "status")
	result := c.Object(map[string]*c.Schema{"templateCode": c.Text(), "revision": id, "version": id, "targets": arrayOf(target)}, "templateCode", "revision", "version", "targets")
	input := c.Object(map[string]*c.Schema{"design": designSchema(), "expectedRevision": id, "requestId": c.Str(1, 128)}, "design", "requestId")
	entry := func(name, title string, in, out *c.Schema, h c.Handler, events ...string) registry.Entry {
		d := c.Definition{Name: name, Title: title, Description: title + " for the current designer.", Version: "1.0.0", Domain: "approval", Entity: "approval_template", Risk: c.RiskMedium, Approval: c.ApprovalAuto,
			Input: in, Output: out, Executor: "go:" + name, SuccessEvents: events, Idempotency: c.Idempotency{Required: true, Scope: "tenant+operation+key"}}
		if name == publishAction {
			d.Layer = c.LayerOrchestration
			d.Kind = c.KindExternal
			d.Permission = "approval:publish"
			d.Tags = []string{"approval", "write"}
		} else {
			d.Layer = c.LayerAtomic
			d.Kind = c.KindSQL
			d.Risk = c.RiskLow
			d.Tags = []string{"internal-only", "parent:" + publishAction + "@1.0.0"}
			d.AllowedOrigins = []c.Origin{c.OriginCapability}
		}
		return registry.Entry{Definition: d, Handler: h}
	}
	return []registry.Entry{
		{Definition: availableDefinition(), Handler: c.Handler{Execute: p.available}},
		entry(publishAction, "Publish an approval template", input, result, c.Handler{Execute: p.publishTemplate}, "approval.template.publicationChecked"),
		entry(reserveAction, "Reserve a template version", input, result, c.Handler{ExecuteTx: p.reserveTemplate}, "approval.template.reserved"),
		entry(activateAction, "Record a publication receipt", c.Object(map[string]*c.Schema{"publicationId": id, "outcome": target, "receiptDigest": c.Text()}, "publicationId", "outcome", "receiptDigest"), target, c.Handler{ExecuteTx: p.finishTemplate}, "approval.template.published", "approval.template.publicationFailed", "approval.template.publicationUnknown"),
	}
}

type publicationSlot struct{}
type publicationAttempt struct {
	ID       int64
	Conn     port.Connection
	Compiled port.Publication
	Binding  publicationBinding
}

func (a publicationAttempt) visible() map[string]any {
	target := map[string]any{"organizationId": a.Binding.OrganizationIDs[0], "status": a.Binding.Status}
	if a.Binding.Reason != "" {
		target["reason"] = a.Binding.Reason
	}
	if issue := a.Binding.ChannelError; issue != nil {
		target["channelError"] = map[string]any{"stage": issue.Stage, "code": issue.Code}
	}
	return target
}

func (a publicationAttempt) appendTargets(targets []any) []any {
	for _, org := range a.Binding.OrganizationIDs {
		target := a.visible()
		target["organizationId"] = org
		targets = append(targets, target)
	}
	return targets
}

type publicationDesign struct {
	OrganizationIDs     []int64
	Fields              []publishedField
	Branches            []routing.Branch
	Title, TemplateCode string
}

func (d publicationDesign) validateRequired() error {
	switch {
	case strings.TrimSpace(d.Title) == "":
		return c.Invalid("approvalTitleRequired", "design.title", "")
	case strings.TrimSpace(d.TemplateCode) == "":
		return c.Invalid("approvalCodeRequired", "design.templateCode", "")
	case len(d.OrganizationIDs) == 0:
		return c.Invalid("approvalOrganizationRequired", "design.organizationIds", "")
	case len(d.Fields) == 0:
		return c.Invalid("approvalFieldsRequired", "design.fields", "")
	case len(d.Branches) == 0:
		return c.Invalid("approvalBranchesRequired", "design.branches", "")
	}
	return nil
}

func (p Plugin) publishTemplate(ctx context.Context, in c.Input) (c.Output, error) {
	actor, err := designer(ctx, "publish")
	if err != nil {
		return c.Output{}, err
	}
	if meta, ok := gateway.CurrentInvocation(ctx); !ok || in["requestId"] != meta.IdempotencyKey {
		return c.Output{}, c.Invalid("contractMismatch", "requestId", "")
	}
	if p.Gateway() == nil {
		return c.Output{}, c.Problem("unavailable")
	}
	var req struct{ Design publicationDesign }
	if err = c.Bind(in, &req); err != nil {
		return c.Output{}, err
	}
	d := req.Design
	if err = d.validateRequired(); err != nil {
		return c.Output{}, err
	}
	if err = validateTemplatePresentation(in["design"].(map[string]any)); err != nil {
		return c.Output{}, err
	}
	if err = routing.Validate(d.Branches); err != nil {
		return c.Output{}, err
	}
	orgs, err := templateReferences(ctx, p.Core, publishAction, "organizations", "", d.OrganizationIDs)
	if err != nil {
		return c.Output{}, err
	}
	allowed := map[int64]bool{}
	for _, org := range orgs {
		allowed[org.ID] = true
	}
	covered := map[int64]bool{}
	for i, b := range d.Branches {
		for _, prev := range d.Branches[:i] {
			if conflictingBranches(prev, b) {
				return c.Output{}, c.Invalid("ambiguousBranch", "design.branches", "")
			}
		}
		covered[b.When.OrganizationID] = true
	}
	if len(covered) != len(d.OrganizationIDs) {
		return c.Output{}, c.Invalid("branchCondition", "design.branches", "")
	}
	for _, id := range d.OrganizationIDs {
		if !allowed[id] {
			return c.Output{}, c.Problem("forbidden")
		}
		if !covered[id] {
			return c.Output{}, c.Invalid("branchCondition", "design.branches", "")
		}
		delete(allowed, id)
	}
	_, err = validateFields(d.Fields)
	if err != nil {
		return c.Output{}, err
	}
	var design applyDesign
	if err = c.Bind(in["design"].(map[string]any), &design); err != nil {
		return c.Output{}, err
	}
	if err = validateFormulaDefinitions(design.Fields, "design.fields"); err != nil {
		return c.Output{}, err
	}
	if err = p.validateRules(ctx, design, publishAction); err != nil {
		return c.Output{}, err
	}
	attempts := []publicationAttempt{}
	ctx = context.WithValue(ctx, publicationSlot{}, &attempts)
	invoke := func(name, slot string, input c.Input) (*c.Result, error) {
		r, e := p.Gateway().Invoke(ctx, gateway.Request{Name: name, Version: "1.0.0", Input: input, IdempotencyKey: gateway.ChildKey(ctx, slot)})
		if e != nil {
			return nil, e
		}
		if r.Status != c.StatusSucceeded {
			return nil, r.Problem()
		}
		return r, nil
	}
	reserved, err := invoke(reserveAction, "reserve", in)
	if err != nil {
		return c.Output{}, err
	}
	result := reserved.Data.(map[string]any)
	targets := []any{}
	// A replay cannot regain authority to send an external request.
	if reserved.Replayed || len(attempts) == 0 {
		rows, err := p.Core.Pool.Query(ctx, `SELECT p.result FROM approval_publications p JOIN approval_template_versions v ON (v.tenant_id,v.id)=(p.tenant_id,p.version_id)
 JOIN approval_templates t ON (t.tenant_id,t.id)=(v.tenant_id,v.template_id)
 WHERE p.tenant_id=$1 AND p.request_id=$2 AND t.template_code=$3 ORDER BY p.id`, actor.TenantID, in["requestId"], d.TemplateCode)
		if err != nil {
			return c.Output{}, err
		}
		defer rows.Close()
		for rows.Next() {
			var a publicationAttempt
			if err = rows.Scan(&a.Binding); err != nil {
				return c.Output{}, err
			}
			targets = a.appendTargets(targets)
		}
		if rows.Err() != nil {
			return c.Output{}, rows.Err()
		}
		if len(targets) != len(d.OrganizationIDs) {
			return c.Output{}, c.Problem("conflict")
		}
	} else {
		for i := range attempts {
			a := &attempts[i]
			if a.Conn != nil {
				a.Binding = a.Compiled.Publish(ctx, a.Binding.OrganizationIDs)
				_, err = invoke(activateAction, fmt.Sprintf("finish-%d", a.ID), c.Input{"publicationId": a.ID, "outcome": a.visible(), "receiptDigest": c.Digest(c.Input{"receipt": a.Binding})})
				if err != nil {
					return c.Output{}, err
				}
			}
			targets = a.appendTargets(targets)
		}
	}
	result["targets"] = targets
	return applyOutput(result, "approval_template", d.TemplateCode, "approval.template.publicationChecked"), nil
}

func (p Plugin) reserveTemplate(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	actor, err := designer(ctx, "publish")
	if err != nil {
		return c.Output{}, err
	}
	attempts, ok := ctx.Value(publicationSlot{}).(*[]publicationAttempt)
	if !ok {
		return c.Output{}, c.Problem("forbidden")
	}
	var req struct {
		RequestID        string
		ExpectedRevision int64
		Design           struct {
			TemplateCode, Title string
			OrganizationIDs     []int64
			Fields              []publishedField
		}
	}
	if err = c.Bind(in, &req); err != nil {
		return c.Output{}, err
	}
	tenant := actor.TenantID
	raw, err := json.Marshal(in["design"])
	if err != nil {
		return c.Output{}, err
	}
	q := approvaldb.New(tx)
	var id, revision int64
	if req.ExpectedRevision == 0 {
		row, e := q.CreateTemplate(ctx, approvaldb.CreateTemplateParams{TenantID: tenant, OwnerID: actor.Account.ID, TemplateCode: req.Design.TemplateCode, Title: req.Design.Title, Design: raw})
		id, revision, err = row.ID, row.Revision, e
	} else {
		row, e := q.UpdateTemplate(ctx, approvaldb.UpdateTemplateParams{TenantID: tenant, TemplateCode: req.Design.TemplateCode, Title: req.Design.Title, Design: raw, Revision: req.ExpectedRevision})
		id, revision, err = row.ID, row.Revision, e
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{}, c.Problem("conflict")
	}
	if err != nil {
		return c.Output{}, err
	}
	var blocked bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM approval_publications p
 JOIN approval_template_versions v ON (v.tenant_id,v.id)=(p.tenant_id,p.version_id)
 WHERE p.tenant_id=$1 AND (p.request_id=$2 OR (v.template_id=$3 AND p.result->>'status'='unknown')))`, tenant, req.RequestID, id).Scan(&blocked); err != nil {
		return c.Output{}, err
	}
	if blocked {
		return c.Output{}, c.Problem("conflict")
	}
	var versionID, version int64
	err = tx.QueryRow(ctx, `INSERT INTO approval_template_versions(tenant_id,template_id,version,design)
 SELECT $1,$2,coalesce(max(version),0)+1,$3 FROM approval_template_versions WHERE tenant_id=$1 AND template_id=$2 RETURNING id,version`, tenant, id, raw).Scan(&versionID, &version)
	if err != nil {
		return c.Output{}, err
	}
	current, err := q.CurrentPublications(ctx, approvaldb.CurrentPublicationsParams{TenantID: tenant, Code: req.Design.TemplateCode, Organizations: req.Design.OrganizationIDs})
	if err != nil {
		return c.Output{}, err
	}
	targets := []any{}
	enabled, err := p.channelEnabled(ctx, tx, tenant)
	if err != nil {
		return c.Output{}, err
	}
	var connections map[int64]port.Connection
	missingReason := "channelInactive"
	if enabled {
		connections, missingReason, err = p.Config.ForOrganizations(ctx, tx, tenant, req.Design.OrganizationIDs)
		if err != nil {
			return c.Output{}, err
		}
	}
	byConnection := map[string]int{}
	for _, org := range req.Design.OrganizationIDs {
		a := publicationAttempt{Binding: publicationBinding{OrganizationIDs: []int64{org}, Status: "unknown", Reason: "unknown"}}
		conn := connections[org]
		if conn != nil {
			a.Conn = conn
			key := conn.Key()
			if i, ok := byConnection[key]; ok {
				b := &(*attempts)[i].Binding
				b.OrganizationIDs = append(b.OrganizationIDs, org)
				continue
			}
			byConnection[key] = len(*attempts)
		} else {
			a.Binding.Status = "failed"
			a.Binding.Reason = missingReason
		}
		*attempts = append(*attempts, a)
	}
	for i := range *attempts {
		a := &(*attempts)[i]
		key, rev := "unconfigured/"+strconv.FormatInt(a.Binding.OrganizationIDs[0], 10), int64(0)
		if a.Conn != nil {
			key, rev = a.Conn.Key(), a.Conn.Revision()
			var existing *port.ExistingForm
			for _, active := range current {
				if active.TemplateID != id || active.ConnectionKey != key || active.ConfigRevision != rev {
					continue
				}
				var before struct {
					Title  string
					Fields []publishedField
				}
				var binding publicationBinding
				if err = json.Unmarshal(active.Design, &before); err != nil {
					return c.Output{}, err
				}
				if err = json.Unmarshal(active.Result, &binding); err != nil {
					return c.Output{}, err
				}
				if before.Title != req.Design.Title || !slices.Equal(binding.OrganizationIDs, a.Binding.OrganizationIDs) {
					continue
				}
				if binding.ExternalTemplateID == "" {
					return c.Output{}, c.Problem("conflict")
				}
				existing = &port.ExistingForm{
					ExternalTemplateID: binding.ExternalTemplateID,
					FieldIDs:           binding.FieldIDs,
					Update:             !reflect.DeepEqual(before.Fields, req.Design.Fields),
				}
				if existing.Update {
					// Record the affected binding before the external write, even if
					// the process stops before the receipt is saved.
					a.Binding.ExternalTemplateID = existing.ExternalTemplateID
				}
				break
			}
			a.Compiled, err = a.Conn.Compile(req.Design.Title, req.Design.Fields, existing)
			if err != nil {
				return c.Output{}, err
			}
		}
		err = tx.QueryRow(ctx, `INSERT INTO approval_publications(tenant_id,version_id,connection_key,config_revision,request_id,result) VALUES($1,$2,$3,$4,$5,$6) RETURNING id`, tenant, versionID, key, rev, req.RequestID, a.Binding).Scan(&a.ID)
		if err != nil {
			return c.Output{}, err
		}

		targets = a.appendTargets(targets)
	}
	return applyOutput(map[string]any{"templateCode": req.Design.TemplateCode, "revision": revision, "version": version, "targets": targets}, "approval_template", strconv.FormatInt(id, 10), "approval.template.reserved"), nil
}

func (p Plugin) finishTemplate(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	actor, err := designer(ctx, "publish")
	if err != nil {
		return c.Output{}, err
	}
	attempts, ok := ctx.Value(publicationSlot{}).(*[]publicationAttempt)
	if !ok {
		return c.Output{}, c.Problem("forbidden")
	}
	var req struct {
		PublicationID int64
		ReceiptDigest string
	}
	if err = c.Bind(in, &req); err != nil {
		return c.Output{}, err
	}
	for _, a := range *attempts {
		if a.ID != req.PublicationID || req.ReceiptDigest != c.Digest(c.Input{"receipt": a.Binding}) {
			continue
		}
		var templateID int64
		err = tx.QueryRow(ctx, `SELECT t.id FROM approval_templates t JOIN approval_template_versions v ON (t.tenant_id,t.id)=(v.tenant_id,v.template_id)
 JOIN approval_publications p ON (v.tenant_id,v.id)=(p.tenant_id,p.version_id)
 WHERE t.tenant_id=$1 AND p.id=$2 FOR UPDATE OF t`, actor.TenantID, a.ID).Scan(&templateID)
		if err != nil {
			return c.Output{}, err
		}
		tag, err := tx.Exec(ctx, `UPDATE approval_publications SET result=$1 WHERE tenant_id=$2 AND id=$3 AND result->>'status'='unknown'`, a.Binding, actor.TenantID, a.ID)
		if err != nil {
			return c.Output{}, err
		}
		if tag.RowsAffected() != 1 {
			return c.Output{}, c.Problem("conflict")
		}
		event := map[string]string{"active": "approval.template.published", "failed": "approval.template.publicationFailed", "unknown": "approval.template.publicationUnknown"}[a.Binding.Status]
		return applyOutput(a.visible(), "approval_publication", strconv.FormatInt(a.ID, 10), event), nil
	}
	return c.Output{}, c.Problem("forbidden")
}

// A department-specific branch may coexist with a rule that excludes that department.
func conflictingBranches(a, b routing.Branch) bool {
	if a.When.OrganizationID != b.When.OrganizationID {
		return false
	}
	if a.When.DepartmentID == b.When.DepartmentID {
		return a.Condition == nil || b.Condition == nil || reflect.DeepEqual(a.Condition, b.Condition)
	}
	return a.When.DepartmentID == 0 && a.Condition == nil || b.When.DepartmentID == 0 && b.Condition == nil
}
