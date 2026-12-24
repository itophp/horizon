package approval

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"horizon/applications/approval/port"
	identityapp "horizon/applications/identity"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen/approvaldb"
)

type liveTemplate struct {
	Vacations                                                      []option
	TemplateID, VersionID, Version, OrganizationID, ConfigRevision int64
	ConnectionKey, ExternalTemplateID                              string
	FieldIDs                                                       map[string]string
	Design                                                         map[string]any
	Departments                                                    []any
}

type publicationBinding = port.Binding

func optionList(options []option) []any {
	out := make([]any, len(options))
	for i, o := range options {
		out[i] = map[string]any{"key": o.Key, "label": o.Label}
	}
	return out
}
func setVacations(fields []any, options []option) {
	for _, raw := range fields {
		f := raw.(map[string]any)
		if f["type"] == "vacation" {
			f["options"] = optionList(options)
		}
	}
}

func availableDefinition() c.Definition {
	id := c.Int(1, 1<<53-1)
	dept := c.Object(map[string]*c.Schema{"vacations": arrayOf(c.Object(map[string]*c.Schema{"key": c.Text(), "label": c.Text()}, "key", "label")), "id": id, "label": c.Text(), "code": c.Text(), "parentId": id}, "id", "label")
	draft := c.Object(map[string]*c.Schema{"draftId": c.Text(), "revision": id}, "draftId", "revision")
	item := c.Object(map[string]*c.Schema{"id": id, "templateCode": c.Text(), "title": c.Text(), "version": id, "conditional": c.Bool(), "fields": designSchema().Properties["fields"], "departments": arrayOf(dept), "drafts": arrayOf(draft)}, "id", "templateCode", "title", "version", "fields", "departments", "drafts")
	d := templateDefinition("available", "List current application forms for the applicant", c.Object(nil), c.Object(map[string]*c.Schema{"items": arrayOf(item)}, "items"))
	d.Permission = "approval:apply"
	return d
}

func (p Plugin) liveTemplates(ctx context.Context, db approvaldb.DBTX, tenant string, account int64, code string) ([]liveTemplate, error) {
	actor, err := identity.Current(ctx)
	if err != nil || actor.TenantID != tenant || actor.Account.ID != account || account <= 0 {
		return nil, c.Problem("forbidden")
	}
	enabled, err := p.channelEnabled(ctx, db, tenant)
	if err != nil || !enabled {
		return nil, err
	}
	assignments, err := identityapp.ListApplicantAssignments(ctx, db)
	if err != nil {
		return nil, err
	}
	var orgs []int64
	for _, a := range assignments {
		orgs = append(orgs, a.OrganizationID)
	}
	if len(orgs) == 0 {
		return nil, nil
	}
	rows, err := approvaldb.New(db).CurrentPublications(ctx, approvaldb.CurrentPublicationsParams{TenantID: tenant, Organizations: orgs, Code: code})
	if err != nil {
		return nil, err
	}
	var result []liveTemplate
	for _, r := range rows {
		var b publicationBinding
		if err = json.Unmarshal(r.Result, &b); err != nil {
			return nil, err
		}
		conn, err := p.Config.ForOrganization(tenant, r.OrganizationID)
		if err != nil || conn.Key() != r.ConnectionKey || conn.Revision() != r.ConfigRevision {
			continue
		}
		t := liveTemplate{TemplateID: r.TemplateID, VersionID: r.VersionID, Version: r.Version, OrganizationID: r.OrganizationID, ConfigRevision: r.ConfigRevision, ConnectionKey: r.ConnectionKey, ExternalTemplateID: b.ExternalTemplateID, FieldIDs: b.FieldIDs, Vacations: b.Vacations}
		if err = json.Unmarshal(r.Design, &t.Design); err != nil {
			return nil, err
		}
		setVacations(t.Design["fields"].([]any), b.Vacations)
		for _, a := range assignments {
			if a.OrganizationID == r.OrganizationID {
				department := map[string]any{"id": a.DepartmentID, "label": a.Label, "code": a.Code}
				if len(b.Vacations) > 0 {
					department["vacations"] = optionList(b.Vacations)
				}
				if a.ParentID > 0 {
					department["parentId"] = a.ParentID
				}
				t.Departments = append(t.Departments, department)
			}
		}
		result = append(result, t)
	}
	return result, nil
}

func (p Plugin) activeTemplate(ctx context.Context, q approvaldb.DBTX, tenant string, account int64, code string, version int64, department ...int64) (liveTemplate, error) {
	if code == "" {
		return liveTemplate{}, c.Invalid("required", "templateCode", "")
	}
	// Pin the effective revision until the atomic preview or claim commits.
	if tx, ok := q.(pgx.Tx); ok {
		var id int64
		err := tx.QueryRow(ctx, "SELECT id FROM approval_templates WHERE tenant_id=$1 AND template_code=$2 FOR SHARE", tenant, code).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return liveTemplate{}, c.Problem("not_found")
		}
		if err != nil {
			return liveTemplate{}, err
		}
	}
	forms, err := p.liveTemplates(ctx, q, tenant, account, code)
	if err != nil {
		return liveTemplate{}, err
	}
	for _, form := range forms {
		if form.Version == version {
			if len(department) > 0 {
				for _, d := range form.Departments {
					if d.(map[string]any)["id"] == department[0] {
						return form, nil
					}
				}
				continue
			}
			return form, nil
		}
	}
	if len(forms) > 0 {
		return liveTemplate{}, c.Problem("conflict")
	}
	return liveTemplate{}, c.Problem("not_found")
}

func (p Plugin) available(ctx context.Context, _ c.Input) (c.Output, error) {
	a, err := designer(ctx, "available")
	if err != nil {
		return c.Output{}, err
	}
	forms, err := p.liveTemplates(ctx, p.Core.Pool, a.TenantID, a.Account.ID, "")
	if err != nil {
		return c.Output{}, err
	}
	drafts, err := approvaldb.New(p.Core.Pool).PersonalDrafts(ctx, approvaldb.PersonalDraftsParams{TenantID: a.TenantID, OwnerID: a.Account.ID})
	if err != nil {
		return c.Output{}, err
	}
	items := []any{}
	byVersion := map[int64]map[string]any{}
	for _, f := range forms {
		if item := byVersion[f.VersionID]; item != nil {
			item["departments"] = append(item["departments"].([]any), f.Departments...)
			continue
		}
		saved := []any{}
		if a.Can(draftGet) {
			for _, d := range drafts {
				if d.VersionID == f.VersionID {
					saved = append(saved, map[string]any{"draftId": d.ID, "revision": d.Revision})
				}
			}
		}
		item := map[string]any{"id": f.VersionID, "templateCode": f.Design["templateCode"], "title": f.Design["title"], "fields": publicFields(f.Design["fields"].([]any), nil), "departments": f.Departments, "version": f.Version, "drafts": saved}
		for _, raw := range f.Design["fields"].([]any) {
			if raw.(map[string]any)["requiredWhen"] != nil {
				item["conditional"] = true
				break
			}
		}
		byVersion[f.VersionID] = item
		items = append(items, item)
	}
	return c.Output{Data: map[string]any{"items": items}}, nil
}
