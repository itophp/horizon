package mail

import (
	"context"
	"encoding/json"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/files"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	"horizon/internal/repository/dbgen/maildb"
)

// The initiating user's mailbox grants are checked by the same SQL predicates
// for direct reads and authorized calls from analysis or translation.
func sharedMailAllowed(ctx context.Context) bool {
	meta, ok := gateway.CurrentInvocation(ctx)
	origin := meta.AuthorizationOrigin()
	return ok && (origin == contracts.OriginHumanUI || origin == contracts.OriginAgent)
}

func (m *Module) sendMailbox(ctx context.Context, q *dbgen.Queries, p *identity.Principal, id int64) (dbgen.MailChannelSendGetRow, error) {
	if app := m.messageApplication; app.Installation != "" {
		row, err := app.currentSender(ctx, q, p.TenantID, id)
		return dbgen.MailChannelSendGetRow{MailboxID: row.MailboxID, EmailAddress: row.EmailAddress}, err
	}
	return q.MailChannelSendGet(ctx, dbgen.MailChannelSendGetParams{
		TenantID: p.TenantID, ID: id, AccountID: p.Account.ID, SharedAllowed: sharedMailAllowed(ctx) && p.Can("mail.message.send"),
	})
}

func bindAddresses(field string, list []Address) ([]mail.Address, error) {
	out := make([]mail.Address, 0, len(list))
	for i, item := range list {
		path := fmt.Sprintf("%s[%d]", field, i)
		address, err := safeAddress(item.Address, path+".address")
		if err != nil {
			return nil, err
		}
		name := strings.TrimSpace(item.DisplayName)
		if strings.ContainsAny(name, "\r\n") {
			return nil, contracts.Invalid("mailHeader", path+".displayName", "")
		}
		out = append(out, mail.Address{Address: address, Name: name})
	}
	return out, nil
}

func addressData(list []dbgen.MailMessageRecipientsListRow) []map[string]any {
	items := []map[string]any{}
	for _, row := range list {
		items = append(items, map[string]any{"kind": row.Kind, "address": row.Address, "displayName": row.DisplayName})
	}
	return items
}

func (m *Module) listMessages(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, err := principal(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	payload := MessageListInput{}
	if err = contracts.Bind(in, &payload); err != nil {
		return contracts.Output{}, err
	}
	if payload.Folder == "" {
		payload.Folder = "inbox"
	}
	if payload.Page == 0 {
		payload.Page = 1
	}
	if payload.PageSize == 0 {
		payload.PageSize = 50
	}
	filters, err := contracts.ListFiltersJSON(in)
	if err != nil {
		return contracts.Output{}, err
	}
	rows, err := m.Q.MailMessageList(ctx, dbgen.MailMessageListParams{
		TenantID: p.TenantID, AccountID: p.Account.ID, Folder: payload.Folder,
		OwnerInstallation: m.messageApplication.Installation, OwnerPurpose: m.messageApplication.Purpose,
		MailboxID: payload.MailboxID, SharedAllowed: sharedMailAllowed(ctx), Filters: filters,
		PageSize: int32(payload.PageSize), PageOffset: int32((payload.Page - 1) * payload.PageSize),
	})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	total, err := m.Q.MailMessageCount(ctx, dbgen.MailMessageCountParams{
		TenantID: p.TenantID, AccountID: p.Account.ID, Folder: payload.Folder,
		OwnerInstallation: m.messageApplication.Installation, OwnerPurpose: m.messageApplication.Purpose,
		MailboxID: payload.MailboxID, SharedAllowed: sharedMailAllowed(ctx), Filters: filters,
	})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	items := []map[string]any{}
	for _, row := range rows {
		items = append(items, map[string]any{
			"id": row.ID, "mailboxId": row.MailboxID, "direction": row.Direction, "folder": row.Folder,
			"subject": messageSubject(row.Direction, row.Subject), "from": row.FromAddress, "snippet": row.Snippet,
			"occurredAt": governance.Time(row.OccurredAt), "read": row.IsRead,
		})
	}
	return contracts.Output{Data: map[string]any{
		"items": items, "total": total, "page": payload.Page, "pageSize": payload.PageSize,
	}, Summary: fmt.Sprintf("messages=%d", len(items))}, nil
}

func (m *Module) unreadCount(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, err := principal(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	var payload MessageListInput
	if err := contracts.Bind(in, &payload); err != nil {
		return contracts.Output{}, err
	}
	count, err := maildb.New(m.Pool).UnreadInboxCount(ctx, maildb.UnreadInboxCountParams{
		TenantID: p.TenantID, AccountID: p.Account.ID,
		OwnerInstallation: m.messageApplication.Installation, OwnerPurpose: m.messageApplication.Purpose,
		MailboxID: payload.MailboxID, SharedAllowed: sharedMailAllowed(ctx),
	})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	return contracts.Output{Data: map[string]any{"count": count}}, nil
}

func (m *Module) messageData(ctx context.Context, q *dbgen.Queries, tenant string, row dbgen.MailMessageGetRow) (map[string]any, error) {
	recipients, err := q.MailMessageRecipientsList(ctx, dbgen.MailMessageRecipientsListParams{TenantID: tenant, MessageID: row.ID})
	if err != nil {
		return nil, err
	}
	attachments, err := q.MailMessageAttachmentsList(ctx, dbgen.MailMessageAttachmentsListParams{TenantID: tenant, MessageID: row.ID})
	if err != nil {
		return nil, err
	}
	attachmentItems := []map[string]any{}
	for _, attachment := range attachments {
		attachmentItems = append(attachmentItems, map[string]any{
			"id": attachment.ID, "fileId": attachment.FileID, "contentId": attachment.ContentID,
			"filename": attachment.Filename, "mime": attachment.MimeType, "size": attachment.Size,
			"disposition": attachment.Disposition,
		})
	}
	return map[string]any{
		"id": row.ID, "mailboxId": row.MailboxID, "direction": row.Direction, "folder": row.Folder,
		"rfcMessageId": row.RfcMessageID, "subject": messageSubject(row.Direction, row.Subject), "from": row.FromAddress,
		"replyTo": row.ReplyTo, "bodyText": row.BodyText, "bodyHtml": row.BodyHtml,
		"snippet": row.Snippet, "occurredAt": governance.Time(row.OccurredAt),
		"read": row.IsRead, "createdAt": governance.Time(row.CreatedAt),
		"recipients": addressData(recipients), "attachments": attachmentItems,
	}, nil
}

func (m *Module) getMessage(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, err := principal(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	payload := MessageGetInput{}
	if err = contracts.Bind(in, &payload); err != nil {
		return contracts.Output{}, err
	}
	row, err := m.Q.MailMessageGet(ctx, dbgen.MailMessageGetParams{
		TenantID: p.TenantID, ID: payload.ID, AccountID: p.Account.ID, SharedAllowed: sharedMailAllowed(ctx),
		OwnerInstallation: m.messageApplication.Installation, OwnerPurpose: m.messageApplication.Purpose, FolderScope: m.messageApplication.messageFolder(),
	})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	data, err := m.messageData(ctx, m.Q, p.TenantID, row)
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	if row.Shared {
		data["shared"] = true
		if app := m.messageApplication; app.Installation != "" {
			data["canSend"] = row.CanSend && app.Mode != "receive" && p.Can(app.sendAuthority())
			data["canDownload"] = row.CanDownload && p.Can(app.Prefix+".attachment.read")
		} else {
			data["canSend"] = row.CanSend && sharedMailAllowed(ctx) && p.Can("mail.message.send")
			data["canDownload"] = row.CanDownload && p.Can("mail.attachment.read")
		}
	}
	return contracts.Output{Data: data}, nil
}

func (m *Module) updateMessageFlag(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	p, err := principal(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	payload := MessageFlagInput{}
	if err = contracts.Bind(in, &payload); err != nil {
		return contracts.Output{}, err
	}
	if !payload.Read {
		return contracts.Output{}, contracts.Invalid("enum", "read", "true")
	}
	rows, err := dbgen.New(tx).MailMessageMarkRead(ctx, dbgen.MailMessageMarkReadParams{
		TenantID: p.TenantID, ID: payload.ID, AccountID: p.Account.ID, SharedAllowed: sharedMailAllowed(ctx),
		OwnerInstallation: m.messageApplication.Installation, OwnerPurpose: m.messageApplication.Purpose, FolderScope: m.messageApplication.messageFolder(),
	})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	if rows != 1 {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	return contracts.Output{Data: map[string]any{"id": payload.ID, "read": true}, Events: []contracts.Event{
		mailEvent(MessageReadEvent, "mail_message", payload.ID, map[string]any{"messageId": payload.ID}),
	}}, nil
}

func (m *Module) fileService() (*files.Service, error) {
	service, ok := m.Logos.(*files.Service)
	if !ok || service == nil {
		return nil, contracts.Problem("unavailable")
	}
	return service, nil
}

func (m *Module) outboundAttachments(ctx context.Context, limits limits, tx pgx.Tx, tenant string, owner, messageID, applicationMailboxID int64, ids []int64) ([]outboundAttachment, []dbgen.MailMessageAttachmentAddParams, error) {
	if len(ids) > limits.MaxAttachments {
		return nil, nil, contracts.Invalid("maxItems", "fileIds", fmt.Sprint(limits.MaxAttachments))
	}
	q := dbgen.New(tx)
	seen := map[int64]bool{}
	totalBytes := 0
	service, err := m.fileService()
	if err != nil {
		return nil, nil, err
	}
	attachments := make([]outboundAttachment, 0, len(ids))
	bindings := make([]dbgen.MailMessageAttachmentAddParams, 0, len(ids))
	for _, id := range ids {
		if seen[id] {
			return nil, nil, contracts.Invalid("duplicate", "fileIds", "")
		}
		seen[id] = true
		file, err := q.MailAttachmentFile(ctx, dbgen.MailAttachmentFileParams{TenantID: tenant, ID: id, OwnerID: owner, ApplicationMailboxID: applicationMailboxID})
		if err != nil {
			return nil, nil, problem(err)
		}
		if file.Size > int64(limits.MaxAttachmentBytes) {
			return nil, nil, contracts.Invalid("maxBytes", "fileIds", fmt.Sprint(limits.MaxAttachmentBytes))
		}
		totalBytes += int(file.Size)
		if totalBytes > limits.MaxMessageBytes {
			return nil, nil, contracts.Invalid("maxBytes", "attachments", fmt.Sprint(limits.MaxMessageBytes))
		}
		data, err := service.ReadBoundInTx(ctx, tx, tenant, dbgen.GovFileRow(file))
		if err != nil {
			return nil, nil, problem(err)
		}
		attachments = append(attachments, outboundAttachment{Filename: file.Name, MIME: file.Mime, Data: data})
		bindings = append(bindings, dbgen.MailMessageAttachmentAddParams{
			TenantID: tenant, MessageID: messageID, FileID: id, Filename: file.Name,
			MimeType: file.Mime, Size: file.Size, Disposition: "attachment",
		})
	}
	return attachments, bindings, nil
}

func (m *Module) sendMessage(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	p, err := principal(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	limits, err := m.limits(ctx, tx, p.TenantID)
	if err != nil {
		return contracts.Output{}, err
	}
	payload := SendMessage{}
	if err = contracts.Bind(in, &payload); err != nil {
		return contracts.Output{}, err
	}
	if payload.ClientKey == "" {
		return contracts.Output{}, contracts.Invalid("required", "clientKey", "")
	}
	if !headerSafe(payload.Subject) {
		return contracts.Output{}, contracts.Invalid("mailHeader", "subject", "")
	}
	if !headerSafe(payload.ClientKey) {
		return contracts.Output{}, contracts.Invalid("mailHeader", "clientKey", "")
	}
	to, err := bindAddresses("to", payload.To)
	if err != nil {
		return contracts.Output{}, err
	}
	cc, err := bindAddresses("cc", payload.CC)
	if err != nil {
		return contracts.Output{}, err
	}
	bcc, err := bindAddresses("bcc", payload.BCC)
	if err != nil {
		return contracts.Output{}, err
	}
	if len(to)+len(cc)+len(bcc) > limits.SendMaxRecipients {
		return contracts.Output{}, contracts.Invalid("maxItems", "recipients", fmt.Sprint(limits.SendMaxRecipients))
	}
	textBody, htmlBody, err := renderOutboundBody(payload.Markdown, payload.HTML, limits.MaxMessageBytes)
	if err != nil {
		return contracts.Output{}, err
	}
	if len(textBody)+len(htmlBody) > limits.MaxMessageBytes {
		return contracts.Output{}, contracts.Invalid("maxBytes", "body", fmt.Sprint(limits.MaxMessageBytes))
	}
	if payload.ReplyTo != "" {
		if _, err = safeAddress(payload.ReplyTo, "replyTo"); err != nil {
			return contracts.Output{}, err
		}
	}
	q := dbgen.New(tx)
	mailbox, err := m.sendMailbox(ctx, q, p, payload.MailboxID)
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	fingerprint, err := json.Marshal(struct {
		To, CC, BCC []mail.Address
		Subject     string
		Markdown    string
		HTML        string `json:"HTML,omitempty"`
		Files       []int64
	}{to, cc, bcc, payload.Subject, payload.Markdown, payload.HTML, payload.FileIDs})
	if err != nil {
		return contracts.Output{}, err
	}
	uid := governance.Hash(payload.ClientKey + ":" + string(fingerprint))
	message, err := q.MailMessageCreate(ctx, dbgen.MailMessageCreateParams{
		TenantID: p.TenantID, MailboxID: mailbox.MailboxID, OwnerAccountID: mailbox.OwnerAccountID,
		Direction: "outbound", Folder: "sent", ProviderUid: uid, RfcMessageID: uid,
		Subject: payload.Subject, FromAddress: mailbox.EmailAddress, ReplyTo: payload.ReplyTo,
		BodyText: textBody, BodyHtml: htmlBody, Snippet: Snippet(textBody),
		OccurredAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	if !message.Inserted {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	for _, list := range []struct {
		kind string
		rows []mail.Address
	}{{"to", to}, {"cc", cc}, {"bcc", bcc}} {
		for _, recipient := range list.rows {
			if err = q.MailMessageRecipientsAdd(ctx, dbgen.MailMessageRecipientsAddParams{
				TenantID: p.TenantID, MessageID: message.ID, Kind: list.kind,
				Address: recipient.Address, DisplayName: recipient.Name,
			}); err != nil {
				return contracts.Output{}, problem(err)
			}
		}
	}
	_, bindings, err := m.outboundAttachments(ctx, limits, tx, p.TenantID, p.Account.ID, message.ID, m.messageApplication.uploadMailbox(mailbox.MailboxID), payload.FileIDs)
	if err != nil {
		return contracts.Output{}, err
	}
	attachmentBytes := 0
	for _, binding := range bindings {
		attachmentBytes += int(binding.Size)
	}
	if len(textBody)+len(htmlBody)+attachmentBytes > limits.MaxMessageBytes {
		return contracts.Output{}, contracts.Invalid("maxBytes", "message", fmt.Sprint(limits.MaxMessageBytes))
	}
	for _, binding := range bindings {
		if _, err = q.MailMessageAttachmentAdd(ctx, binding); err != nil {
			return contracts.Output{}, problem(err)
		}
	}
	delivery, err := q.MailDeliveryCreate(ctx, dbgen.MailDeliveryCreateParams{
		TenantID: p.TenantID, MailboxID: mailbox.MailboxID, MessageID: message.ID, SubmittedBy: p.Account.ID, IdentityBindingID: p.IdentityBindingID,
		OwnerInstallation: m.messageApplication.Installation, OwnerPurpose: m.messageApplication.Purpose,
	})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	return contracts.Output{
		Data: map[string]any{"messageId": message.ID, "deliveryId": delivery.ID, "status": delivery.Status},
		Events: []contracts.Event{mailEvent(MessageSubmittedEvent, "mail_outbound_delivery", delivery.ID, map[string]any{
			"mailboxId": mailbox.MailboxID, "messageId": message.ID, "deliveryId": delivery.ID, "status": "queued",
		})},
	}, nil
}

func (m *Module) readAttachment(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, err := principal(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	payload := struct {
		MessageID    int64 `json:"messageId"`
		AttachmentID int64 `json:"attachmentId"`
	}{}
	if err = contracts.Bind(in, &payload); err != nil {
		return contracts.Output{}, err
	}
	file, err := m.Q.MailAttachmentDownload(ctx, dbgen.MailAttachmentDownloadParams{
		TenantID: p.TenantID, MessageID: payload.MessageID, AttachmentID: payload.AttachmentID,
		AccountID: p.Account.ID, SharedAllowed: sharedMailAllowed(ctx),
		OwnerInstallation: m.messageApplication.Installation, OwnerPurpose: m.messageApplication.Purpose, FolderScope: m.messageApplication.messageFolder(),
	})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	service, err := m.fileService()
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	data, err := service.ReadBound(ctx, p.TenantID, dbgen.GovFileRow(file))
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	if in["contentPage"] != nil {
		return files.ContentPage(in, data, map[string]any{"name": file.Name, "mime": file.Mime}, "")
	}
	return contracts.Output{Data: map[string]any{"name": file.Name, "mime": file.Mime, "content": data}}, nil
}
