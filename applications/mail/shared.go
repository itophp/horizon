package mail

import (
	"context"

	"github.com/jackc/pgx/v5"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen/maildb"
)

func (m *Module) mailboxOptions(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, err := principal(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	var input struct {
		Query string `json:"query"`
	}
	if err = contracts.Bind(in, &input); err != nil {
		return contracts.Output{}, err
	}
	rows, err := maildb.New(m.Pool).MailboxOptions(ctx, maildb.MailboxOptionsParams{
		TenantID: p.TenantID, AccountID: p.Account.ID, Query: input.Query,
	})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	list, send, download := p.Can("mail.message.list"), p.Can("mail.message.send"), p.Can("mail.attachment.read")
	items := make([]map[string]any, 0, len(rows))
	sharedAllowed := sharedMailAllowed(ctx)
	for _, r := range rows {
		if r.Shared && !sharedAllowed {
			continue
		}
		if !(list && (r.CanRead || r.CanReadSent) || send && r.CanSend) {
			continue
		}
		items = append(items, map[string]any{
			"id": r.ID, "name": r.Name, "emailAddress": r.EmailAddress, "status": r.Status, "defaultSend": r.DefaultSend,
			"shared": r.Shared, "canRead": r.CanRead && list, "canReadSent": r.CanReadSent && list,
			"canSend": r.CanSend && send, "canDownload": r.CanDownload && download,
		})
	}
	return contracts.Output{Data: map[string]any{"items": items}}, nil
}

func (m *Module) searchMembers(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, err := principal(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	var input struct {
		Query string `json:"query"`
	}
	if err = contracts.Bind(in, &input); err != nil {
		return contracts.Output{}, err
	}
	rows, err := maildb.New(m.Pool).SharedMemberSearch(ctx, maildb.SharedMemberSearchParams{TenantID: p.TenantID, Query: input.Query})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	items := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		items = append(items, map[string]any{"accountId": r.AccountID, "username": r.Username})
	}
	return contracts.Output{Data: map[string]any{"items": items}}, nil
}

func (m *Module) listMembers(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, err := principal(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	var input struct {
		MailboxID int64 `json:"mailboxId"`
	}
	if err = contracts.Bind(in, &input); err != nil {
		return contracts.Output{}, err
	}
	rows, err := maildb.New(m.Pool).SharedMembers(ctx, maildb.SharedMembersParams{TenantID: p.TenantID, MailboxID: input.MailboxID})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	items := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		items = append(items, map[string]any{"accountId": r.AccountID, "username": r.Username, "canRead": r.CanRead,
			"canDownload": r.CanDownload, "canSend": r.CanSend, "canReadSent": r.CanReadSent})
	}
	return contracts.Output{Data: map[string]any{"items": items}}, nil
}

func (m *Module) setMember(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	p, err := principal(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	var input struct {
		MailboxID   int64 `json:"mailboxId"`
		AccountID   int64 `json:"accountId"`
		CanRead     bool  `json:"canRead"`
		CanSend     bool  `json:"canSend"`
		CanDownload bool  `json:"canDownload"`
		CanReadSent bool  `json:"canReadSent"`
	}
	if err = contracts.Bind(in, &input); err != nil {
		return contracts.Output{}, err
	}
	q := maildb.New(tx)
	var id int64
	if input.CanRead || input.CanSend || input.CanReadSent || input.CanDownload {
		id, err = q.SharedMemberSet(ctx, maildb.SharedMemberSetParams{TenantID: p.TenantID, MailboxID: input.MailboxID,
			AccountID: input.AccountID, CanRead: input.CanRead, CanSend: input.CanSend, CanDownload: input.CanDownload, CanReadSent: input.CanReadSent})
	} else {
		id, err = q.SharedMemberRemove(ctx, maildb.SharedMemberRemoveParams{TenantID: p.TenantID, MailboxID: input.MailboxID, AccountID: input.AccountID})
	}
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	data := map[string]any{"mailboxId": input.MailboxID, "accountId": input.AccountID}
	return contracts.Output{Data: data, Events: []contracts.Event{mailEvent(memberChanged, "mail_mailbox_member", id, data)}}, nil
}
