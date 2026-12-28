package mail

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/files"
	"horizon/internal/repository/dbgen"
)

// Registration fixes the installation, purpose and allowed directions. None
// of them is accepted from callers, including callers with multiple grants.
func (m *Module) applicationMessageEntries(a Application) []registry.Entry {
	bound := *m
	bound.messageApplication = a
	list := a.capability(messageListDefinition(), "message.list")
	list.Description = "List messages for this application's mailbox purpose, including its history."
	list.Entities = []string{"mail_message", "mail_message_read", "mail_mailbox"}
	if folder := a.messageFolder(); folder != "" {
		list.Input.Properties["folder"] = contracts.Enum(folder)
	}
	get := a.capability(messageGetDefinition(), "message.get")
	get.Description = "Read a message for this application's mailbox purpose."
	get.Entities = list.Entities
	flag := a.capability(messageFlagDefinition(), "message.flag.update")
	flag.Entities = list.Entities
	flag.Writes = []string{"mail_message_read"}
	entries := []registry.Entry{
		{Definition: list, Handler: contracts.Handler{Execute: bound.listMessages}},
		{Definition: get, Handler: contracts.Handler{Execute: bound.getMessage}},
		{Definition: flag, Handler: contracts.Handler{ExecuteTx: bound.updateMessageFlag}},
		{Definition: a.capability(files.WithContentPaging(attachmentReadDefinition()), "attachment.read"), Handler: contracts.Handler{Execute: bound.readAttachment}},
	}
	if a.Mode != "send" {
		count := a.capability(unreadCountDefinition(), "message.unread.count")
		count.Description = "Count the caller's unread messages for this application's mailbox purpose."
		count.Entities = list.Entities
		entries = append(entries, registry.Entry{Definition: count, Handler: contracts.Handler{Execute: bound.unreadCount}})
	}
	if a.Mode != "receive" {
		options := a.capability(mailboxOptionsDefinition(), "options")
		options.Entities = []string{"mail_mailbox", "mail_channel", "mail_application_binding"}
		options.Description = "Return the caller's active sender for this application purpose."
		send := a.capability(messageSendDefinition(), "send")
		send.Description = "Queue an email from the currently bound application mailbox."
		send.Entities = []string{"mail_message", "mail_message_recipient", "mail_message_attachment", "mail_outbound_delivery", "mail_application_binding", "mail_application_upload"}
		send.Loggable = []string{"clientKey", "mailboxId"}
		upload := a.capability(attachmentUploadDefinition(), "attachment.upload")
		upload.Entities = []string{"file", "mail_application_upload"}
		for _, d := range []*contracts.Definition{&send, &upload} {
			d.Input.Required = slices.DeleteFunc(d.Input.Required, func(name string) bool { return name == "mailboxId" })
		}
		entries = append(entries,
			registry.Entry{Definition: options, Handler: contracts.Handler{Execute: bound.applicationSenderOptions}},
			registry.Entry{Definition: send, Handler: contracts.Handler{ExecuteTx: bound.sendMessage}},
			registry.Entry{Definition: upload, Handler: contracts.Handler{ExecuteTx: bound.uploadAttachment}},
			registry.Entry{Definition: a.capability(deliveryListDefinition(), "delivery.list"), Handler: contracts.Handler{Execute: bound.listDeliveries}},
		)
	}
	return entries
}

func (a Application) messageFolder() string {
	switch a.Mode {
	case "send":
		return "sent"
	case "receive":
		return "inbox"
	}
	return ""
}

func (a Application) sendAuthority() string {
	if a.Installation == "" {
		return "mail.message.send"
	}
	return a.Prefix + ".send"
}

func (a Application) uploadMailbox(id int64) int64 {
	if a.Installation == "" {
		return 0
	}
	return id
}

func (a Application) currentSender(ctx context.Context, q *dbgen.Queries, tenant string, mailboxID int64) (dbgen.MailApplicationSendGetRow, error) {
	return q.MailApplicationSendGet(ctx, dbgen.MailApplicationSendGetParams{
		TenantID: tenant, MailboxID: mailboxID, OwnerInstallation: a.Installation, OwnerPurpose: a.Purpose,
	})
}

func (m *Module) applicationSenderOptions(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, err := principal(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	a := m.messageApplication
	items := []map[string]any{}
	if p.Can(a.sendAuthority()) {
		row, err := a.currentSender(ctx, m.Q, p.TenantID, 0)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return contracts.Output{}, problem(err)
		}
		query, _ := in["query"].(string)
		if err == nil && (strings.Contains(strings.ToLower(row.Name), strings.ToLower(query)) ||
			strings.Contains(strings.ToLower(row.EmailAddress), strings.ToLower(query))) {
			list := p.Can(a.Prefix + ".message.list")
			items = append(items, map[string]any{
				"id": row.MailboxID, "name": row.Name, "emailAddress": row.EmailAddress, "status": "active",
				"defaultSend": false, "shared": true, "canSend": true, "canRead": list && a.Mode == "both",
				"canReadSent": list, "canDownload": p.Can(a.Prefix + ".attachment.read"),
			})
		}
	}
	return contracts.Output{Data: map[string]any{"items": items}}, nil
}

// Workers get their authority from the current registration, never from a
// capability name in an old queue entry or an HTTP request.
func (m *Module) messageOwner(installation, purpose string) (Application, bool) {
	for _, app := range m.applications {
		if app.Installation == installation && app.Purpose == purpose {
			return app, true
		}
	}
	return Application{}, false
}
