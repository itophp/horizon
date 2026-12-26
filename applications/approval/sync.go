package approval

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/files"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	db "horizon/internal/repository/dbgen/approvaldb"
)

const (
	syncCompleted = "approval.sync.completed"
	statusChanged = "approval.instance.statusChanged"
)

func syncDefinition(name, title string, input, output *c.Schema) c.Definition {
	name = "approval." + name
	return c.Definition{Name: name, Title: title, Description: title + " for an authorized approval instance.", Version: "1.0.0", Executor: "go:" + name, Domain: "approval", Entity: "approval_instance", Layer: c.LayerAtomic, Kind: c.KindSQL, Authorization: c.AuthorizationAuthenticated, Risk: c.RiskLow, Approval: c.ApprovalAuto, ReadOnly: true, TransientResult: true, Tags: []string{"approval", "read"}, Input: input, Output: output}
}

func syncObject(properties map[string]*c.Schema) *c.Schema {
	keys := make([]string, 0, len(properties))
	for k := range properties {
		keys = append(keys, k)
	}
	return c.Object(properties, keys...)
}

func (p Plugin) syncEntries() []registry.Entry {
	text := c.Text
	num := &c.Schema{Type: "integer"}
	instance := syncObject(map[string]*c.Schema{"instanceId": text()})
	props := map[string]*c.Schema{"id": text(), "instanceId": text(), "externalNo": text(), "title": text(), "templateCode": text(), "version": num, "submittedAt": text(), "submissionStatus": text(), "businessStatus": text(), "syncStatus": text()}
	list := syncDefinition("instance.list", "List my approval requests", c.Object(nil), syncObject(map[string]*c.Schema{"items": arrayOf(syncObject(instanceListFields(props)))}))
	list.Entities = []string{"approval_instance", "approval_template", "approval_template_version"}
	full := map[string]*c.Schema{"applicantId": num, "departmentId": num, "channelStatus": num, "syncedAt": text(), "values": {Type: "object", AdditionalProperties: true, Confidential: true}, "fields": designSchema().Properties["fields"], "ccAccountIds": arrayOf(num), "total": text(),
		"attachments": arrayOf(syncObject(map[string]*c.Schema{"id": text(), "name": text(), "origin": text(), "sourceRef": text(), "available": c.Bool()})),
		"comments":    arrayOf(syncObject(map[string]*c.Schema{"id": text(), "authorId": num, "time": text(), "text": text()})),
		"nodes":       arrayOf(syncObject(map[string]*c.Schema{"id": text(), "mode": text(), "participants": arrayOf(syncObject(map[string]*c.Schema{"accountId": num, "status": text(), "time": text(), "opinion": text()}))})),
	}
	for k, v := range props {
		full[k] = v
	}
	full["departmentName"] = c.ConfidentialField(text())
	full["participantLabels"] = c.ConfidentialField(arrayOf(syncObject(map[string]*c.Schema{"id": num, "label": text()})))
	detailSchema := syncObject(full)
	detailSchema.Properties["branchName"] = text()
	detailSchema.Properties["planned"] = arrayOf(syncObject(map[string]*c.Schema{"name": text(), "names": arrayOf(text()), "mode": text(), "accountIds": arrayOf(num), "conditional": c.Bool(), "part": num, "parts": num}))
	get := syncDefinition("instance.get", "Read my approval detail", instance, detailSchema)
	get.Entities = []string{"approval_instance", "approval_template", "approval_template_version", "account", "department"}
	download := syncDefinition("attachment.get", "Download a private approval attachment", syncObject(map[string]*c.Schema{"instanceId": text(), "attachmentId": text()}), syncObject(map[string]*c.Schema{"name": text(), "mime": text(), "contentBase64": c.ConfidentialField(text())}))
	download.Kind = c.KindExternal
	entries := []registry.Entry{{Definition: list, Handler: c.Handler{Execute: p.listInstances}}, {Definition: get, Handler: c.Handler{Execute: p.getInstance}}, {Definition: download, Handler: c.Handler{Execute: p.downloadAttachment}}}
	entries = append(entries, p.inboxEntries(props)...)
	return append(entries, syncWrite("instance.refresh", "Queue approval detail refresh", syncObject(map[string]*c.Schema{"instanceId": text(), "requestId": text()}), p.queueRefresh, false, "approval.sync.requested"))
}

func syncWrite(name, title string, input *c.Schema, exec c.TxExecutor, internal bool, events ...string) registry.Entry {
	d := syncDefinition(name, title, input, syncObject(map[string]*c.Schema{"instanceId": c.Text(), "syncStatus": c.Text()}))
	d.ReadOnly = false
	d.TransientResult = false
	d.Risk = c.RiskMedium
	d.Tags = []string{"approval", "write"}
	d.SuccessEvents = events
	d.Idempotency = c.Idempotency{Required: true, Scope: "tenant+operation+key"}
	if internal {
		d.Authorization = ""
		d.Permission = "approval:internal"
		d.Tags = []string{"approval", "internal", "system-only"}
		d.AllowedOrigins = []c.Origin{c.OriginEvent}
	}
	return registry.Entry{Definition: d, Handler: c.Handler{ExecuteTx: exec}}
}

func (s SyncPlugin) Entries() []registry.Entry {
	p := s.Owner
	instance := syncObject(map[string]*c.Schema{"instanceId": c.Text()})
	return []registry.Entry{
		syncWrite("sync.receive", "Persist a verified approval notification", syncObject(map[string]*c.Schema{"eventKey": c.Text()}), p.receiveSync, true, "approval.sync.received"),
		syncWrite("sync.apply", "Persist authoritative approval detail", instance, p.applySync, true, syncCompleted, statusChanged, "approval.sync.failed"),
		syncWrite("sync.reconcile", "Queue missed approval updates", syncObject(map[string]*c.Schema{"cursor": c.Text()}), p.reconcileSync, true, "approval.sync.scheduled"),
	}
}

func (p Plugin) listInstances(ctx context.Context, _ c.Input) (c.Output, error) {
	actor, err := approvalMember(ctx)
	if err != nil {
		return c.Output{}, err
	}
	rows, err := db.New(p.Core.Pool).ApprovalOwnedInstances(ctx, db.ApprovalOwnedInstancesParams{TenantID: actor.TenantID, ApplicantID: actor.Account.ID})
	if err != nil {
		return c.Output{}, err
	}
	items := make([]any, 0, len(rows))
	for _, v := range rows {
		summary, err := instanceSummary(v.SummaryDesign, v.SummarySnapshot)
		if err != nil {
			return c.Output{}, err
		}
		items = append(items, map[string]any{"id": v.ID, "instanceId": v.ID, "title": v.Title, "templateCode": v.TemplateCode, "version": v.Version, "externalNo": v.ExternalNo.String, "submittedAt": v.CreatedAt.Time.UTC().Format(time.RFC3339), "submissionStatus": v.SubmissionStatus, "businessStatus": v.BusinessStatus, "syncStatus": v.SyncStatus, "groupName": v.GroupName, "summary": summary})
	}
	return c.Output{Data: map[string]any{"items": items}}, nil
}

func ownedInstance(ctx context.Context, q *db.Queries, actor *identity.Principal, id string) (db.ApprovalOwnedInstanceRow, instanceSnapshot, error) {
	row, err := q.ApprovalOwnedInstance(ctx, db.ApprovalOwnedInstanceParams{TenantID: actor.TenantID, ApplicantID: actor.Account.ID, ID: id})
	var snapshot instanceSnapshot
	if errors.Is(err, pgx.ErrNoRows) {
		err = c.Problem("not_found")
	}
	if err == nil {
		err = json.Unmarshal(row.Snapshot, &snapshot)
	}
	return row, snapshot, err
}

func localAttachments(ctx context.Context, q *db.Queries, row db.ApprovalOwnedInstanceRow) ([]db.ApprovalInstanceFilesRow, error) {
	return q.ApprovalInstanceFiles(ctx, db.ApprovalInstanceFilesParams{TenantID: row.TenantID, ApplicantID: row.ApplicantID, ID: row.ID})
}

func (p Plugin) getInstance(ctx context.Context, in c.Input) (c.Output, error) {
	actor, err := approvalMember(ctx)
	if err != nil {
		return c.Output{}, err
	}
	q := db.New(p.Core.Pool)
	row, s, err := ownedInstance(ctx, q, actor, in["instanceId"].(string))
	if err != nil {
		return c.Output{}, err
	}
	var design struct {
		Title  string
		Fields []any
	}
	if err = json.Unmarshal(row.Design, &design); err != nil {
		return c.Output{}, err
	}
	design.Fields = applyFormState(design.Fields, s.Values, s.FieldIDs, s.Detail.Form, "")
	setVacations(design.Fields, s.Vacations)
	maskSensitive(design.Fields, s.Values)
	local, err := localAttachments(ctx, q, row)
	if err != nil {
		return c.Output{}, err
	}
	d := s.Detail
	if d.BusinessStatus == "" {
		d.BusinessStatus = "other"
	}
	if s.SyncStatus == "" {
		s.SyncStatus = "pending"
	}
	if d.Nodes == nil {
		d.Nodes = []map[string]any{}
		for i, n := range s.Nodes {
			people := []any{}
			for _, id := range n.AccountIDs {
				people = append(people, map[string]any{"accountId": id, "time": "", "status": "not_acted", "opinion": ""})
			}
			d.Nodes = append(d.Nodes, map[string]any{"id": fmt.Sprintf("n%d", i+1), "mode": n.Mode, "participants": people})
		}
	}
	if d.Copies == nil {
		d.Copies = append([]int64{}, s.Copies...)
	}
	if d.Comments == nil {
		d.Comments = []map[string]any{}
	}
	attachments := make([]syncAttachment, 0, len(local)+len(d.Files))
	for _, file := range local {
		if s.hiddenFile(file.SourceRef) {
			continue
		}
		attachments = append(attachments, syncAttachment{ID: fmt.Sprintf("form-%d", file.ID), Name: file.Name, Origin: "form", SourceRef: file.SourceRef, Available: file.Available.Bool})
	}
	data := map[string]any{"id": row.ID, "instanceId": row.ID, "templateCode": row.TemplateCode, "title": design.Title, "version": row.Version, "applicantId": row.ApplicantID, "departmentId": s.DepartmentID, "externalNo": row.ExternalNo.String, "submittedAt": row.CreatedAt.Time.UTC().Format(time.RFC3339), "submissionStatus": s.SubmissionStatus, "businessStatus": d.BusinessStatus, "channelStatus": d.ChannelStatus, "syncStatus": s.SyncStatus, "syncedAt": d.SyncedAt, "values": s.Values, "fields": publicFields(design.Fields, s.RequiredKeys), "nodes": d.Nodes, "ccAccountIds": d.Copies, "comments": d.Comments, "attachments": append(attachments, d.Files...), "total": s.Total}
	planned := []any{}
	for _, n := range s.Nodes {
		planned = append(planned, map[string]any{"name": n.Name, "names": append([]string{}, n.Names...), "accountIds": n.AccountIDs, "mode": n.Mode, "part": n.Part, "parts": n.Parts, "conditional": n.Conditional})
	}
	// Resolve only the applicant and the verified routing identities stored at submission.
	// The detail reader never accepts directory IDs or search terms from the client.
	ids := slices.Sorted(maps.Keys(s.ExternalParticipants))
	if _, ok := s.ExternalParticipants[row.ApplicantID]; !ok {
		ids = append(ids, row.ApplicantID)
	}
	names, err := participantNames(ctx, p.Core.Pool, actor.TenantID, ids)
	if err != nil {
		return c.Output{}, err
	}
	labels := make([]any, 0, len(names))
	for _, id := range ids {
		if label := names[id]; label != "" {
			labels = append(labels, map[string]any{"id": id, "label": label})
		}
	}
	data["participantLabels"] = labels
	data["departmentName"] = row.DepartmentName
	data["planned"] = planned
	data["branchName"] = s.BranchName
	return c.Output{Data: data}, nil
}

func (p Plugin) downloadAttachment(ctx context.Context, in c.Input) (c.Output, error) {
	actor, err := approvalMember(ctx)
	if err != nil {
		return c.Output{}, err
	}
	q := db.New(p.Core.Pool)
	row, s, err := ownedInstance(ctx, q, actor, in["instanceId"].(string))
	if err != nil {
		return c.Output{}, err
	}
	result := func(name, mime string, content []byte) c.Output {
		return c.Output{Data: map[string]any{"name": name, "mime": mime, "contentBase64": base64.StdEncoding.EncodeToString(content)}}
	}
	attachment := in["attachmentId"].(string)
	if media := s.Detail.Media[attachment]; media != "" {
		if ok, e := p.canSync(ctx, p.Core.Pool, row.TenantID); e != nil {
			return c.Output{}, e
		} else if !ok {
			return c.Output{}, c.Problem("unavailable")
		}
		conn, err := p.Config.ForKey(ctx, p.Core.Pool, row.TenantID, row.ConnectionKey)
		if err != nil || s.ConfigRevision != conn.Revision() {
			return c.Output{}, c.Problem("unavailable")
		}
		raw, err := p.Core.Setting(ctx, actor, "files.maxBytes")
		if err != nil {
			return c.Output{}, err
		}
		limit, err := governance.Number(raw)
		if err != nil {
			return c.Output{}, err
		}
		data, err := conn.Download(ctx, media, int64(limit))
		if err != nil {
			return c.Output{}, c.Problem("unavailable")
		}
		return result("attachment-"+attachment, "application/octet-stream", data), nil
	}
	local, err := localAttachments(ctx, q, row)
	if err != nil {
		return c.Output{}, err
	}
	for _, file := range local {
		if fmt.Sprintf("form-%d", file.ID) != attachment || !file.Available.Bool || s.hiddenFile(file.SourceRef) {
			continue
		}
		service, ok := p.Core.Logos.(*files.Service)
		if !ok {
			return c.Output{}, c.Problem("unavailable")
		}
		record, err := service.OwnedBoundFile(ctx, actor, file.FileID, "approval_attachment")
		if err != nil {
			return c.Output{}, err
		}
		data, err := service.ReadBound(ctx, row.TenantID, record)
		if err != nil {
			return c.Output{}, err
		}
		return result(record.Name, record.Mime, data), nil
	}
	return c.Output{}, c.Problem("not_found")
}
