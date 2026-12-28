package mail

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/files"
	"horizon/internal/repository/dbgen"
)

const attachmentUploaded = "mail.attachment.uploaded"

func attachmentUploadDefinition() contracts.Definition {
	return contracts.Definition{
		Name: "mail.attachment.upload", Version: version, Title: "Upload an email attachment",
		Description: "Upload a private attachment for a mailbox the caller can send from.",
		Domain:      "mail", Entity: "file", Layer: contracts.LayerAtomic, Kind: contracts.KindService,
		Permission: "mail:send", Risk: contracts.RiskMedium, Approval: contracts.ApprovalAuto,
		Idempotency:   contracts.Idempotency{Required: true, Scope: "tenant+operation+key"},
		SuccessEvents: []string{attachmentUploaded}, Executor: "go:mail.attachment.upload",
		Tags: []string{"mail", "write"}, Loggable: []string{"mailboxId"},
		Input: contracts.Object(map[string]*contracts.Schema{
			"mailboxId": idSchema(), "name": contracts.Str(1, 200), "content": contracts.Str(1, 13981016),
		}, "mailboxId", "name", "content"),
		Output: contracts.Object(map[string]*contracts.Schema{
			"id": idSchema(), "name": contracts.Str(1, 200), "mime": contracts.Str(1, 255), "size": contracts.Int(1, 10485760),
		}, "id", "name", "mime", "size"),
	}
}

func (m *Module) uploadAttachment(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	p, err := principal(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	if !p.Can(m.messageApplication.sendAuthority()) {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	var payload struct {
		MailboxID int64  `json:"mailboxId"`
		Name      string `json:"name"`
		Content   []byte `json:"content"`
	}
	if err := contracts.Bind(in, &payload); err != nil {
		return contracts.Output{}, err
	}
	q := dbgen.New(tx)
	mailbox, err := m.sendMailbox(ctx, q, p, payload.MailboxID)
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	limits, err := m.limits(ctx, tx, p.TenantID)
	if err != nil {
		return contracts.Output{}, err
	}
	if len(payload.Content) > limits.MaxAttachmentBytes {
		return contracts.Output{}, contracts.Invalid("maxBytes", "content", fmt.Sprint(limits.MaxAttachmentBytes))
	}
	service, err := m.fileService()
	if err != nil {
		return contracts.Output{}, err
	}
	purpose := "mail_attachment"
	if m.messageApplication.Installation != "" {
		purpose = "mail_application_attachment"
	}
	file, err := service.UploadBoundInTx(ctx, tx, p, files.UploadPayload{
		Name: payload.Name, Purpose: purpose, Content: payload.Content,
	})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	if m.messageApplication.Installation != "" {
		if err := q.MailApplicationUploadBind(ctx, dbgen.MailApplicationUploadBindParams{
			TenantID: p.TenantID, FileID: file.ID, MailboxID: mailbox.MailboxID,
		}); err != nil {
			return contracts.Output{}, problem(err)
		}
	}
	return contracts.Output{
		Data:   map[string]any{"id": file.ID, "name": file.Name, "mime": file.Mime, "size": file.Size},
		Events: []contracts.Event{mailEvent(attachmentUploaded, "file", file.ID, map[string]any{"fileId": file.ID, "mailboxId": mailbox.MailboxID})},
	}, nil
}
