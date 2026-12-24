package approval

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/files"
	"horizon/foundation/system/governance"
	"horizon/internal/repository/dbgen/approvaldb"
)

func fileField(fields []applyField, prefix, key string) bool {
	for _, f := range fields {
		if (f.Type == "file" || f.Type == "image") && prefix+f.Key == key {
			return true
		}
		if f.Type == "table" && fileField(f.Children, prefix+f.Key+".", key) {
			return true
		}
	}
	return false
}

const uploadAction = "approval.attachment.upload"

func (p Plugin) uploadEntry() registry.Entry {
	content := c.Text()
	content.Confidential = true
	d := c.Definition{Name: uploadAction, Title: "Upload an approval attachment", Description: "Store the current applicant's file for an approval request.", Version: "1.0.0", Domain: "approval", Entity: "approval_attachment", Layer: c.LayerAtomic, Kind: c.KindSQL, Risk: c.RiskMedium, Approval: c.ApprovalAuto, Permission: "approval:apply", Executor: "go:" + uploadAction, Tags: []string{"approval", "write"}, Idempotency: c.Idempotency{Required: true, Scope: "tenant+operation+key"}, SuccessEvents: []string{"approval.attachment.uploaded"},
		Input:  c.Object(map[string]*c.Schema{"templateCode": c.Text(), "version": c.Int(1, 1<<53-1), "fieldKey": c.Text(), "name": c.Str(1, 255), "content": content, "requestId": c.Str(1, 128)}, "name", "content", "requestId"),
		Output: c.Object(map[string]*c.Schema{"id": c.Int(1, 1<<53-1)}, "id")}
	return registry.Entry{Definition: d, Handler: c.Handler{ExecuteTx: p.uploadAttachment}}
}

func (p Plugin) uploadAttachment(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	a, err := applicant(ctx, uploadAction, in)
	if err != nil {
		return c.Output{}, err
	}
	store, ok := p.Core.Logos.(*files.Service)
	if !ok {
		return c.Output{}, c.Problem("unavailable")
	}
	_, scope, err := store.Identity.Authorize(ctx, "file.upload", true)
	if err != nil {
		return c.Output{}, err
	}
	if !scope.All && scope.OwnID != a.Account.ID && !governance.HasInt(scope.OrgIDs, a.Account.OrganizationID) && !governance.HasInt(scope.DeptIDs, a.Account.DepartmentID) {
		return c.Output{}, c.Problem("forbidden")
	}
	var target struct {
		TemplateCode, FieldKey string
		Version                int64
	}
	if err = c.Bind(in, &target); err != nil {
		return c.Output{}, err
	}
	var versionID int64
	if in["templateCode"] != nil || in["fieldKey"] != nil || in["version"] != nil {
		if !a.Can("approval.template.available") {
			return c.Output{}, c.Problem("forbidden")
		}
		live, err := p.activeTemplate(ctx, tx, a.TenantID, a.Account.ID, target.TemplateCode, target.Version)
		if err != nil {
			return c.Output{}, err
		}
		var design applyDesign
		if err = c.Bind(live.Design, &design); err != nil {
			return c.Output{}, err
		}
		if !fileField(design.Fields, "", target.FieldKey) {
			return c.Output{}, c.Invalid("contractMismatch", "fieldKey", "")
		}
		versionID = live.VersionID
	}
	name := in["name"].(string)
	raw, err := store.Setting(ctx, a, "files.extensions")
	if err != nil {
		return c.Output{}, err
	}
	var allowed []string
	if err = json.Unmarshal([]byte(raw), &allowed); err != nil {
		return c.Output{}, err
	}
	if !governance.Has(allowed, strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")) {
		return c.Output{}, c.Invalid("blockedExtension", "name", "")
	}
	raw, err = store.Setting(ctx, a, "files.maxBytes")
	if err != nil {
		return c.Output{}, err
	}
	limit, err := governance.Number(raw)
	if err != nil {
		return c.Output{}, err
	}
	data, err := base64.StdEncoding.DecodeString(in["content"].(string))
	if err != nil {
		return c.Output{}, c.Invalid("fileContentMismatch", "content", "")
	}
	if int64(len(data)) > limit {
		return c.Output{}, c.Invalid("maxBytes", "content", strconv.FormatInt(limit, 10))
	}
	mime, err := files.ValidateAttachment(name, data)
	if err != nil {
		return c.Output{}, err
	}
	row, cleanup, err := store.CreateBoundInTx(ctx, tx, a, name, mime, "approval_attachment", data)
	if err != nil {
		return c.Output{}, err
	}
	if versionID != 0 {
		err = approvaldb.New(tx).BindUploadField(ctx, approvaldb.BindUploadFieldParams{TenantID: a.TenantID, FileID: row.ID, VersionID: versionID, FieldKey: target.FieldKey})
		if err != nil {
			_ = cleanup(context.WithoutCancel(ctx))
			return c.Output{}, err
		}
	}
	return applyOutput(map[string]any{"id": row.ID}, "file", strconv.FormatInt(row.ID, 10), "approval.attachment.uploaded"), nil
}
