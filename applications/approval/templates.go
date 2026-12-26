package approval

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen/approvaldb"
)

const (
	createdEvent = "approval.template.created"
	updatedEvent = "approval.template.updated"
)

func templateDefinition(action, title string, input, output *c.Schema) c.Definition {
	name := "approval.template." + action
	return c.Definition{Layer: c.LayerAtomic, Kind: c.KindSQL, Name: name, Version: "1.0.0", Title: title,
		Description: title + " in the current tenant.", Domain: "approval", Entity: "approval_template", Permission: "approval:read",
		Risk: c.RiskLow, Approval: c.ApprovalAuto, ReadOnly: true, TransientResult: true, Executor: "go:" + name, Tags: []string{"approval", "read"},
		Input: input, Output: output}
}

func writeDefinition(action, title, event, field string, value *c.Schema) c.Definition {
	def := templateDefinition(action, title, c.Object(map[string]*c.Schema{
		"design": designSchema(), field: value}, "design", field), c.Object(map[string]*c.Schema{
		"templateCode": c.Text(), "revision": {Type: "integer"}}, "templateCode", "revision"))
	def.Permission = "approval:design"
	def.ReadOnly = false
	def.TransientResult = false
	def.Risk = c.RiskMedium
	def.Tags = []string{"approval", "write"}
	def.Idempotency = c.Idempotency{Required: true, Scope: "tenant+operation+key"}
	def.SuccessEvents = []string{event}
	return def
}

func (p Plugin) Entries() []registry.Entry {
	item := c.Object(map[string]*c.Schema{
		"id": {Type: "integer"}, "title": c.Text(), "templateCode": c.Text(), "revision": {Type: "integer"},
		"groupName": c.Text(), "icon": templateIconSchema(), "publishedVersion": c.Int(1, 1<<53-1),
		"publicationStatus":     c.Enum("draft", "active", "changed", "partial", "failed", "unknown"),
		"hasUnpublishedChanges": c.Bool(), "canDescribe": c.Bool(),
	}, "id", "title", "templateCode", "revision", "publicationStatus", "hasUnpublishedChanges")
	list := templateDefinition("list", "List templates and publication status", c.Object(map[string]*c.Schema{}), c.Object(map[string]*c.Schema{"items": arrayOf(item)}, "items"))
	list.Entities = []string{"approval_template", "approval_template_version", "approval_publication"}
	get := templateDefinition("get", "Read a template draft", c.Object(map[string]*c.Schema{"templateCode": c.Text()}, "templateCode"),
		c.Object(map[string]*c.Schema{"design": designSchema(), "revision": {Type: "integer"}}, "design", "revision"))
	entries := []registry.Entry{
		{Definition: list, Handler: c.Handler{Execute: p.list}},
		{Definition: get, Handler: c.Handler{Execute: p.get}},
		{Definition: writeDefinition("create", "Create a template draft", createdEvent, "requestId", c.Str(1, 128)), Handler: c.Handler{ExecuteTx: create}},
		{Definition: writeDefinition("update", "Update a template draft", updatedEvent, "expectedRevision", c.Int(1, 1<<53-1)), Handler: c.Handler{ExecuteTx: update}},
		{Definition: suggestionDefinition(), Handler: c.Handler{Execute: p.suggest}},
		referencesEntry(p.Core), p.uploadEntry(), p.evaluateEntry(), p.simulateEntry(),
	}
	entries = append(entries, p.publicationEntries()...)
	entries = append(entries, p.applyEntries()...)
	entries = append(entries, p.syncEntries()...)
	return append(entries, p.inlineAIEntries()...)
}

func designer(ctx context.Context, action string) (*identity.Principal, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return nil, c.Problem("unauthenticated")
	}
	if p.Account.ID <= 0 || !p.Can("approval.template."+action) {
		return nil, c.Problem("forbidden")
	}
	return p, nil
}

func (p Plugin) list(ctx context.Context, _ c.Input) (c.Output, error) {
	user, err := designer(ctx, "list")
	if err != nil {
		return c.Output{}, err
	}
	rows, err := approvaldb.New(p.Core.Pool).ListTemplates(ctx, approvaldb.ListTemplatesParams{TenantID: user.TenantID, OwnerID: user.Account.ID})
	if err != nil {
		return c.Output{}, err
	}
	items := make([]any, 0, len(rows))
	canDescribe := user.Can("approval.template.publish") && user.Can("approval.template.describe") && user.Can("assistant:use")
	for _, row := range rows {
		item := map[string]any{
			"id": row.ID, "templateCode": row.TemplateCode, "title": row.Title, "revision": row.Revision,
			"publicationStatus": row.PublicationStatus, "hasUnpublishedChanges": row.HasUnpublishedChanges,
			"canDescribe": row.IsCreator && canDescribe,
		}
		if row.PublishedVersion > 0 {
			item["publishedVersion"] = row.PublishedVersion
		}
		if row.GroupName != "" {
			item["groupName"] = row.GroupName
		}
		if row.Icon != "" {
			item["icon"] = row.Icon
		}
		items = append(items, item)
	}
	return c.Output{Data: map[string]any{"items": items}}, nil
}

func (p Plugin) get(ctx context.Context, in c.Input) (c.Output, error) {
	user, err := designer(ctx, "get")
	if err != nil {
		return c.Output{}, err
	}
	row, err := approvaldb.New(p.Core.Pool).GetTemplate(ctx, approvaldb.GetTemplateParams{TenantID: user.TenantID, TemplateCode: in["templateCode"].(string)})
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{}, c.Problem("not_found")
	}
	if err != nil {
		return c.Output{}, err
	}
	var design map[string]any
	if err = json.Unmarshal(row.Design, &design); err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: map[string]any{"design": design, "revision": row.Revision}}, nil
}

func create(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	user, err := designer(ctx, "create")
	if err != nil {
		return c.Output{}, err
	}
	if meta, ok := gateway.CurrentInvocation(ctx); !ok || meta.IdempotencyKey != in["requestId"] {
		return c.Output{}, c.Invalid("contractMismatch", "requestId", "")
	}
	design := in["design"].(map[string]any)
	code := design["templateCode"].(string)
	if strings.TrimSpace(code) == "" {
		return c.Output{}, c.Invalid("required", "design.templateCode", "")
	}
	if err = validateTemplatePresentation(design); err != nil {
		return c.Output{}, err
	}
	raw, err := json.Marshal(design)
	if err != nil {
		return c.Output{}, err
	}
	row, err := approvaldb.New(tx).CreateTemplate(ctx, approvaldb.CreateTemplateParams{TenantID: user.TenantID, OwnerID: user.Account.ID, TemplateCode: code, Title: design["title"].(string), Design: raw})
	return saved(row.ID, row.TemplateCode, row.Revision, createdEvent, err)
}

func update(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	user, err := designer(ctx, "update")
	if err != nil {
		return c.Output{}, err
	}
	var request struct {
		ExpectedRevision int64
		Design           json.RawMessage
	}
	if err = c.Bind(in, &request); err != nil {
		return c.Output{}, err
	}
	design := in["design"].(map[string]any)
	if err = validateTemplatePresentation(design); err != nil {
		return c.Output{}, err
	}
	row, err := approvaldb.New(tx).UpdateTemplate(ctx, approvaldb.UpdateTemplateParams{TenantID: user.TenantID, TemplateCode: design["templateCode"].(string), Title: design["title"].(string), Design: request.Design, Revision: request.ExpectedRevision})
	return saved(row.ID, row.TemplateCode, row.Revision, updatedEvent, err)
}

func saved(id int64, code string, revision int64, event string, err error) (c.Output, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{}, c.Problem("conflict")
	}
	if err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: map[string]any{"templateCode": code, "revision": revision},
		Events: []c.Event{{Type: event, AggregateType: "approval_template", AggregateID: strconv.FormatInt(id, 10), Payload: map[string]any{"id": id, "revision": revision}}}}, nil
}
