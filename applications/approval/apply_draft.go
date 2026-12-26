package approval

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"horizon/applications/approval/port"
	"horizon/applications/approval/routing"
	identityapp "horizon/applications/identity"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/files"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	"horizon/internal/repository/dbgen/approvaldb"
)

type applyRequest struct {
	DraftID, PreviewID, RequestID, TemplateCode string
	ExpectedRevision, DepartmentID, Version     int64
	Values                                      map[string]any
	ApproverChoices                             []routing.ApproverChoice
	AdditionalCcAccountIDs                      []int64
}
type approverSelection struct {
	DepartmentID           int64                    `json:"departmentId"`
	Choices                []routing.ApproverChoice `json:"approverChoices,omitempty"`
	AdditionalCcAccountIDs []int64                  `json:"additionalCcAccountIds,omitempty"`
}
type applicationDraft struct {
	ID, Code                     string
	Revision, Version, VersionID int64
	Values                       map[string]any
	Selection                    *approverSelection
}

func readApplication(ctx context.Context, q approvaldb.DBTX, actor *identity.Principal, id string, lock bool) (applicationDraft, error) {
	d := applicationDraft{ID: id}
	stmt := `SELECT d.revision,v.version,t.template_code,v.id,d.form_values,d.approver_selection FROM approval_drafts d
 JOIN approval_template_versions v ON v.id=d.version_id AND v.tenant_id=d.tenant_id
 JOIN approval_templates t ON t.id=v.template_id AND t.tenant_id=v.tenant_id
 WHERE d.tenant_id=$1 AND d.owner_id=$2 AND d.id=$3`
	if lock {
		stmt += " FOR UPDATE OF d"
	}
	err := q.QueryRow(ctx, stmt, actor.TenantID, actor.Account.ID, id).Scan(&d.Revision, &d.Version, &d.Code, &d.VersionID, &d.Values, &d.Selection)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, c.Problem("not_found")
	}
	return d, err
}
func (p Plugin) getApplication(ctx context.Context, in c.Input) (c.Output, error) {
	actor, err := applicant(ctx, draftGet, in)
	if err != nil {
		return c.Output{}, err
	}
	d, err := readApplication(ctx, p.Core.Pool, actor, in["draftId"].(string), false)
	if err != nil {
		return c.Output{}, err
	}
	if _, err = p.activeTemplate(ctx, p.Core.Pool, actor.TenantID, actor.Account.ID, d.Code, d.Version); err != nil {
		return c.Output{}, err
	}
	data := map[string]any{"draftId": d.ID, "revision": d.Revision, "version": d.Version, "templateCode": d.Code, "values": d.Values}
	if d.Selection != nil {
		data["departmentId"] = d.Selection.DepartmentID
		if len(d.Selection.Choices) > 0 {
			data["approverChoices"] = d.Selection.Choices
		}
		if len(d.Selection.AdditionalCcAccountIDs) > 0 {
			data["additionalCcAccountIds"] = d.Selection.AdditionalCcAccountIDs
		}
	}
	return c.Output{Data: data}, nil
}

func (p Plugin) participantDirectory(db dbgen.DBTX) routing.Directory {
	if p.Directory != nil {
		return p.Directory
	}
	return identityapp.ParticipantDirectory{DB: db}
}

// Only applicant additions are retained across edits. The template copies
// are resolved from the matching branch each time the route is evaluated.
func (req applyRequest) draftSelection(previous *approverSelection) (*approverSelection, error) {
	if previous != nil && len(previous.AdditionalCcAccountIDs) > 0 {
		retained := make(map[int64]int, len(req.AdditionalCcAccountIDs))
		for _, id := range req.AdditionalCcAccountIDs {
			retained[id]++
		}
		for _, id := range previous.AdditionalCcAccountIDs {
			if retained[id] == 0 {
				return nil, c.Invalid("approvalCcRemoval", "additionalCcAccountIds", "")
			}
			retained[id]--
		}
	}
	if req.DepartmentID == 0 {
		if previous != nil || len(req.ApproverChoices) > 0 || len(req.AdditionalCcAccountIDs) > 0 {
			return nil, c.Invalid("required", "departmentId", "")
		}
		return nil, nil
	}
	return &approverSelection{DepartmentID: req.DepartmentID, Choices: req.ApproverChoices, AdditionalCcAccountIDs: req.AdditionalCcAccountIDs}, nil
}

func (p Plugin) saveApplication(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	actor, err := applicant(ctx, draftSave, in)
	if err != nil {
		return c.Output{}, err
	}
	var req applyRequest
	if err = c.Bind(in, &req); err != nil {
		return c.Output{}, err
	}
	if (req.DraftID == "") != (req.ExpectedRevision == 0) {
		return c.Output{}, c.Invalid("contractMismatch", "expectedRevision", "")
	}
	var previous *approverSelection
	if req.DraftID != "" {
		d, err := lockEditableDraft(ctx, tx, actor, req)
		if err != nil {
			return c.Output{}, err
		}
		previous = d.Selection
	}
	selection, err := req.draftSelection(previous)
	if err != nil {
		return c.Output{}, err
	}
	var department []int64
	if selection != nil {
		department = []int64{req.DepartmentID}
	}
	live, err := p.activeTemplate(ctx, tx, actor.TenantID, actor.Account.ID, req.TemplateCode, req.Version, department...)
	if err != nil {
		return c.Output{}, err
	}
	var design applyDesign
	if err = c.Bind(live.Design, &design); err != nil {
		return c.Output{}, err
	}
	enc := applyEncoding{ids: live.FieldIDs, zone: live.connection.Timezone()}
	if _, err = enc.encode(design.Fields, req.Values, "", "values"); err != nil {
		return c.Output{}, err
	}
	if _, err = p.applicationFiles(ctx, tx, actor, live.VersionID, design, enc.files); err != nil {
		return c.Output{}, err
	}
	if len(req.ApproverChoices) > 0 || len(req.AdditionalCcAccountIDs) > 0 {
		facts := design.facts(req.Values, actor.Account.ID, req.DepartmentID, live.OrganizationID)
		facts.ApproverChoices = req.ApproverChoices
		facts.AdditionalCcAccountIDs = req.AdditionalCcAccountIDs
		if err = routing.ValidateDraftChoices(ctx, p.participantDirectory(tx), facts, design.Branches); err != nil {
			return c.Output{}, err
		}
	}
	var revision int64
	if req.DraftID == "" {
		err = tx.QueryRow(ctx, `INSERT INTO approval_drafts(id,tenant_id,owner_id,version_id,revision,form_values,approver_selection)
 VALUES(gen_random_uuid()::text,$1,$2,$3,1,$4,$5) RETURNING id,revision`, actor.TenantID, actor.Account.ID, live.VersionID, req.Values, selection).Scan(&req.DraftID, &revision)
	} else {
		err = tx.QueryRow(ctx, `UPDATE approval_drafts SET revision=revision+1,form_values=$1,approver_selection=$7
 WHERE tenant_id=$2 AND owner_id=$3 AND id=$4 AND revision=$5 AND version_id=$6 RETURNING revision`, req.Values, actor.TenantID, actor.Account.ID, req.DraftID, req.ExpectedRevision, live.VersionID, selection).Scan(&revision)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{}, c.Problem("conflict")
	}
	if err != nil {
		return c.Output{}, err
	}
	data := map[string]any{"draftId": req.DraftID, "revision": revision}
	return applyOutput(data, "approval_draft", req.DraftID, "approval.draft.saved"), nil
}

// Take the draft lock before consulting instances so a concurrent claimant's
// commit is visible to the next reader even when the draft row did not change.
func lockEditableDraft(ctx context.Context, tx pgx.Tx, actor *identity.Principal, req applyRequest) (applicationDraft, error) {
	d, err := readApplication(ctx, tx, actor, req.DraftID, true)
	if err != nil {
		return d, err
	}
	if d.Revision != req.ExpectedRevision {
		return d, c.Problem("conflict")
	}
	var claimed bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM approval_instances WHERE tenant_id=$1 AND applicant_id=$2 AND snapshot->>'draftId'=$3 AND snapshot->>'submissionStatus' IS DISTINCT FROM 'failed')`, actor.TenantID, actor.Account.ID, d.ID).Scan(&claimed)
	if err != nil {
		return d, err
	}
	if claimed {
		return d, c.Problem("conflict")
	}
	return d, nil
}

// Only legacy, unconditional designs predate upload field binding.
func (d applyDesign) usesRules() bool {
	for _, f := range d.Fields {
		if f.RequiredWhen != nil {
			return true
		}
	}
	for _, b := range d.Branches {
		if b.Condition != nil {
			return true
		}
		for _, n := range b.Nodes {
			if n.Condition != nil {
				return true
			}
		}
	}
	return false
}

func (p Plugin) applicationFiles(ctx context.Context, db approvaldb.DBTX, actor *identity.Principal, versionID int64, design applyDesign, refs []applyFile) ([]dbgen.GovFileRow, error) {
	if len(refs) > 6 {
		return nil, c.Invalid("approvalFileLimit", "values", "6")
	}
	if len(refs) == 0 {
		return nil, nil
	}
	store, ok := p.Core.Logos.(*files.Service)
	if !ok || store == nil {
		return nil, c.Problem("unavailable")
	}
	ids := make([]int64, len(refs))
	for i, r := range refs {
		ids[i] = r.ID
	}
	bindings, err := approvaldb.New(db).UploadFields(ctx, approvaldb.UploadFieldsParams{TenantID: actor.TenantID, OwnerID: actor.Account.ID, FileIds: ids})
	if err != nil {
		return nil, err
	}
	bound := make(map[int64]approvaldb.UploadFieldsRow, len(bindings))
	for _, b := range bindings {
		bound[b.FileID] = b
	}
	needsBinding := design.usesRules()
	rows := make([]dbgen.GovFileRow, len(refs))
	for i, ref := range refs {
		row, err := store.OwnedBoundFile(ctx, actor, ref.ID, "approval_attachment")
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, c.Problem("forbidden")
		}
		if err != nil {
			return nil, err
		}
		if ref.Image && !strings.HasPrefix(row.Mime, "image/") {
			return nil, c.Invalid("approvalPhoto", ref.Path, "")
		}
		b, found := bound[ref.ID]
		if (!found && needsBinding) || (found && (b.VersionID != versionID || b.FieldKey != ref.FieldKey)) {
			return nil, c.Invalid("contractMismatch", ref.Path, "")
		}
		rows[i] = row
	}
	return rows, nil
}

type applyPlan struct {
	draft      applicationDraft
	live       liveTemplate
	files      []applyFile
	fileRows   []dbgen.GovFileRow
	submission port.Plan
	preview    map[string]any
	digest     string
}

// Resolve only active, visible directory entries and the applicant's own
// accepted instances on this connection. The same checks run again at claim.
func (p Plugin) resolveReferences(ctx context.Context, tx pgx.Tx, actor *identity.Principal, connection string, items []port.Content) error {
	for _, item := range items {
		if len(item.Contacts) > 0 {
			source := "accounts"
			if item.Kind == "department" {
				source = "departments"
			}
			ids := make([]int64, len(item.Contacts))
			for i, ref := range item.Contacts {
				ids[i] = ref.ID
			}
			names := map[int64]string{}
			for len(ids) > 0 {
				n := min(len(ids), 200)
				refs, err := p.Core.Identity.ReferenceOptions(ctx, source, "", ids[:n]...)
				if err != nil {
					return err
				}
				for _, ref := range refs {
					names[ref.ID] = ref.Label
				}
				ids = ids[n:]
			}
			for i, ref := range item.Contacts {
				if names[ref.ID] == "" {
					return c.Invalid("approvalReference", "values", item.Kind)
				}
				item.Contacts[i].Name = names[ref.ID]
			}
		}
		for i, id := range item.Related {
			if !actor.Can("approval.instance.list") {
				return c.Problem("forbidden")
			}
			row, err := approvaldb.New(tx).ApprovalOwnedInstance(ctx, approvaldb.ApprovalOwnedInstanceParams{TenantID: actor.TenantID, ApplicantID: actor.Account.ID, ID: id})
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if err != nil || row.ConnectionKey != connection || row.ExternalNo.String == "" {
				return c.Invalid("approvalReference", "values", "related")
			}
			item.Related[i] = row.ExternalNo.String
		}
		for _, row := range item.Rows {
			if err := p.resolveReferences(ctx, tx, actor, connection, row); err != nil {
				return err
			}
		}
	}
	return nil
}

// Only pass the trusted applicant and participants returned by current routing.
func participantNames(ctx context.Context, db approvaldb.DBTX, tenant string, ids []int64) (map[int64]string, error) {
	rows, err := db.Query(ctx, `SELECT id,full_name FROM account_profile_directory WHERE tenant_id=$1 AND id=ANY($2::bigint[])`, tenant, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := make(map[int64]string, len(ids))
	for rows.Next() {
		var id int64
		var name string
		if err = rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		names[id] = name
	}
	return names, rows.Err()
}

func (p Plugin) planApplication(ctx context.Context, tx pgx.Tx, actor *identity.Principal, req applyRequest) (applyPlan, error) {
	var plan applyPlan
	d, err := lockEditableDraft(ctx, tx, actor, req)
	if err != nil {
		return plan, err
	}
	live, err := p.activeTemplate(ctx, tx, actor.TenantID, actor.Account.ID, d.Code, d.Version, req.DepartmentID)
	if err != nil {
		return plan, err
	}
	if live.VersionID != d.VersionID {
		return plan, c.Problem("conflict")
	}
	var design applyDesign
	if err = c.Bind(live.Design, &design); err != nil {
		return plan, err
	}
	facts := design.facts(d.Values, actor.Account.ID, req.DepartmentID, live.OrganizationID)
	if d.Selection != nil {
		if d.Selection.DepartmentID != req.DepartmentID {
			return plan, c.Invalid("approvalChoiceMismatch", "departmentId", "")
		}
		facts.ApproverChoices = d.Selection.Choices
		facts.AdditionalCcAccountIDs = d.Selection.AdditionalCcAccountIDs
	}

	enc := applyEncoding{ids: live.FieldIDs, zone: live.connection.Timezone(), complete: true}
	contents, err := enc.encode(design.Fields, d.Values, "", "values")
	if err != nil {
		return plan, err
	}
	rows, err := p.applicationFiles(ctx, tx, actor, live.VersionID, design, enc.files)
	if err != nil {
		return plan, err
	}
	required := design.requirements(facts)
	for _, key := range required {
		if routing.Empty(d.Values[key]) {
			return plan, c.Invalid("required", "values."+key, "")
		}
	}
	path, err := routing.ResolveApplication(ctx, p.participantDirectory(tx), facts, design.Branches)
	if err != nil {
		return plan, err
	}
	conn := live.connection
	if err = p.resolveReferences(ctx, tx, actor, live.ConnectionKey, contents); err != nil {
		return plan, err
	}
	submission, err := conn.Prepare(ctx, tx, port.Submission{CreatorID: actor.Account.ID, DepartmentID: req.DepartmentID, TemplateID: live.ExternalTemplateID, Contents: contents, Copies: path.CCAccountIDs, Title: design.Title, Nodes: path.Nodes})
	if err != nil {
		return plan, err
	}
	mapped, dept, encoded := submission.DigestInput()
	ids := append([]int64{actor.Account.ID}, path.CCAccountIDs...)
	for _, node := range path.Nodes {
		ids = append(ids, node.AccountIDs...)
	}
	names, err := participantNames(ctx, tx, actor.TenantID, ids)
	if err != nil {
		return plan, err
	}
	display := func(accounts []int64) []string {
		result := make([]string, len(accounts))
		for i, id := range accounts {
			result[i] = names[id]
		}
		return result
	}
	nodes := make([]any, 0, len(path.Nodes))
	for _, n := range path.Nodes {
		item := map[string]any{"mode": n.Mode, "accountIds": n.AccountIDs, "names": display(n.AccountIDs)}
		if n.NodeID != "" {
			item["nodeId"] = n.NodeID
		}
		if n.Name != "" {
			item["name"] = n.Name
		}
		if n.Conditional {
			item["conditional"] = true
		}
		if n.Part > 0 {
			item["part"] = n.Part
			item["parts"] = n.Parts
		}
		nodes = append(nodes, item)
	}
	preview := map[string]any{"draftId": d.ID, "expectedRevision": d.Revision, "templateCode": d.Code, "version": d.Version, "departmentId": req.DepartmentID, "branchId": path.BranchID, "nodes": nodes, "ccAccountIds": path.CCAccountIDs, "ccNames": display(path.CCAccountIDs), "total": enc.total(), "notifyType": submission.NotifyType()}
	if path.BranchName != "" {
		preview["branchName"] = path.BranchName
	}
	if len(required) > 0 {
		preview["requiredKeys"] = required
	}
	// Digest covers hidden destination identity as well as visible values. A
	// changed mapping with the same configuration revision still invalidates it.
	materials := make([]any, len(rows))
	hashes := make([]string, len(rows))
	for i, row := range rows {
		materials[i] = map[string]any{"label": enc.files[i].Label, "name": row.Name}
		hashes[i] = fmt.Sprint(row.ID, ":", row.Sha256)
	}
	if len(materials) > 0 {
		preview["materials"] = materials
	}
	digest := c.Digest(c.Input{"tenant": actor.TenantID, "applicant": actor.Account.ID, "preview": preview, "values": d.Values, "template": live.ExternalTemplateID, "versionId": live.VersionID, "connection": live.ConnectionKey, "config": live.ConfigRevision, "users": mapped, "department": dept, "content": encoded, "files": hashes})
	return applyPlan{draft: d, live: live, files: enc.files, fileRows: rows, submission: submission, preview: preview, digest: digest}, nil
}

func (p Plugin) previewApplication(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	actor, err := applicant(ctx, previewAction, in)
	if err != nil {
		return c.Output{}, err
	}
	var req applyRequest
	if err = c.Bind(in, &req); err != nil {
		return c.Output{}, err
	}
	plan, err := p.planApplication(ctx, tx, actor, req)
	if err != nil {
		return c.Output{}, err
	}
	var id string
	if err = tx.QueryRow(ctx, "SELECT gen_random_uuid()::text").Scan(&id); err != nil {
		return c.Output{}, err
	}
	plan.preview["previewId"] = id
	_, err = tx.Exec(ctx, `INSERT INTO approval_previews(id,tenant_id,draft_id,revision,department_id,digest,preview) VALUES($1,$2,$3,$4,$5,$6,$7)`, id, actor.TenantID, req.DraftID, req.ExpectedRevision, req.DepartmentID, plan.digest, plan.preview)
	if err != nil {
		return c.Output{}, err
	}
	return applyOutput(plan.preview, "approval_preview", id, "approval.instance.previewed"), nil
}
