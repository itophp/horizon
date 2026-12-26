package documents

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/files"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"

	"github.com/jackc/pgx/v5"
)

const (
	version           = "1.0.0"
	artifactPurpose   = "document_artifact"
	artifactGenerated = "document.artifact.generated"
	maxWorkbookBytes  = 2 << 20
	maxFileID         = 9007199254740991
)

type Module struct{ core *governance.Core }

func (m *Module) Entries() []registry.Entry {
	return []registry.Entry{
		{Definition: generateDefinition(), Handler: contracts.Handler{ExecuteTx: m.generate}},
		{Definition: files.WithContentPaging(downloadDefinition()), Handler: contracts.Handler{Execute: m.download}},
	}
}

func generateDefinition() contracts.Definition {
	cell := contracts.Object(map[string]*contracts.Schema{
		"text":    contracts.Str(0, maxCellText),
		"number":  {Type: "number"},
		"boolean": contracts.Bool(),
	})
	cell.Description = "Supply one of text, number or boolean. Use an empty object for an empty cell. Use text for dates and identifiers that must retain their exact spelling or leading zeros."
	sheet := contracts.Object(map[string]*contracts.Schema{
		"name": contracts.Str(1, 31),
		"rows": contracts.Array(contracts.Array(cell, 0, maxColumns), 0, maxRows),
	}, "name", "rows")
	return contracts.Definition{
		Name: "document.excel.generate", Version: version, Title: "Generate an Excel workbook",
		Description: "Create a private .xlsx file with one or more worksheets from structured rows. On success, link the returned filename to downloadUrl in Markdown.",
		Domain:      "documents", Entity: "file", Layer: contracts.LayerAtomic,
		Permission: "documents:create", Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto,
		Idempotency:   contracts.Idempotency{Required: true, Scope: "tenant+operation+key"},
		SuccessEvents: []string{artifactGenerated}, Executor: "go:document.excel.generate",
		Input: contracts.Object(map[string]*contracts.Schema{
			"filename": contracts.Str(1, 195),
			"sheets":   contracts.Array(sheet, 1, maxSheets),
		}, "filename", "sheets"),
		Output: contracts.Object(map[string]*contracts.Schema{
			"id": contracts.Int(1, maxFileID), "filename": contracts.Str(1, 200),
			"size": contracts.Int(1, maxWorkbookBytes), "downloadUrl": contracts.Text(),
		}, "id", "filename", "size", "downloadUrl"),
	}
}

func downloadDefinition() contracts.Definition {
	return contracts.Definition{
		Name: "document.artifact.download", Version: version, Title: "Download a generated document",
		Description: "Read a generated document owned by the signed-in caller. Set metadataOnly to read the filename and MIME type without the file contents.",
		Domain:      "documents", Entity: "file", Layer: contracts.LayerAtomic,
		Permission: "documents:read", Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto,
		ReadOnly: true, TransientResult: true, Executor: "go:document.artifact.download",
		Input: contracts.Object(map[string]*contracts.Schema{
			"id":           contracts.Int(1, maxFileID),
			"metadataOnly": contracts.Bool(),
		}, "id"),
		Output: contracts.Object(map[string]*contracts.Schema{
			"filename": contracts.Str(1, 200), "mime": contracts.Enum(workbookMIME),
			"content": contracts.Str(1, base64.StdEncoding.EncodedLen(maxWorkbookBytes)),
		}, "filename", "mime"),
		Loggable: []string{"id"},
	}
}

func (m *Module) generate(ctx context.Context, tx pgx.Tx, input contracts.Input) (contracts.Output, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	service, ok := m.core.Logos.(*files.Service)
	if !ok {
		return contracts.Output{}, contracts.Problem("unavailable")
	}
	var request workbookInput
	if err := contracts.Bind(input, &request); err != nil {
		return contracts.Output{}, err
	}
	filename, err := workbookFilename(request.Filename)
	if err != nil {
		return contracts.Output{}, err
	}
	data, err := writeWorkbook(ctx, request.Sheets)
	if err != nil {
		return contracts.Output{}, err
	}
	maxSize, err := service.SettingInTx(ctx, tx, p, "files.maxBytes")
	if err != nil {
		return contracts.Output{}, err
	}
	limit, err := governance.Number(maxSize)
	if err != nil {
		return contracts.Output{}, err
	}
	if len(data) > maxWorkbookBytes || int64(len(data)) > limit {
		return contracts.Output{}, contracts.Invalid("maxBytes", "workbook", fmt.Sprint(min(int64(maxWorkbookBytes), limit)))
	}
	row, _, err := service.CreateBoundInTx(ctx, tx, p, filename, workbookMIME, artifactPurpose, data)
	if err != nil {
		return contracts.Output{}, err
	}
	return contracts.Output{
		Data: map[string]any{
			"id": row.ID, "filename": row.Name, "size": row.Size,
			"downloadUrl": fmt.Sprintf("%s/documents/download/%d", strings.TrimRight(m.core.Options.PublicURL, "/"), row.ID),
		},
		Events: []contracts.Event{{
			Type: artifactGenerated, AggregateType: "file", AggregateID: fmt.Sprint(row.ID),
			Payload: map[string]any{"fileId": row.ID, "size": row.Size},
		}},
	}, nil
}

func (m *Module) download(ctx context.Context, input contracts.Input) (contracts.Output, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	service, ok := m.core.Logos.(*files.Service)
	if !ok {
		return contracts.Output{}, contracts.Problem("unavailable")
	}
	var request struct {
		ID           int64 `json:"id"`
		MetadataOnly bool  `json:"metadataOnly"`
	}
	if err := contracts.Bind(input, &request); err != nil {
		return contracts.Output{}, err
	}
	row, err := service.OwnedBoundFile(ctx, p, request.ID, artifactPurpose)
	if errors.Is(err, pgx.ErrNoRows) {
		return contracts.Output{}, contracts.Problem("not_found")
	}
	if err != nil {
		return contracts.Output{}, err
	}
	if row.Mime != workbookMIME {
		return contracts.Output{}, contracts.Invalid("workbookType", "id", "")
	}
	if row.Size > maxWorkbookBytes {
		return contracts.Output{}, contracts.Invalid("maxBytes", "workbook", fmt.Sprint(maxWorkbookBytes))
	}
	result := map[string]any{"filename": row.Name, "mime": row.Mime}
	if request.MetadataOnly {
		return contracts.Output{Data: result}, nil
	}
	data, err := service.ReadBound(ctx, p.TenantID, row)
	if err != nil {
		return contracts.Output{}, err
	}
	if input["contentPage"] != nil {
		return files.ContentPage(input, data, result, "")
	}
	result["content"] = base64.StdEncoding.EncodeToString(data)
	return contracts.Output{Data: result}, nil
}
