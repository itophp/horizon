package mail

import (
	"context"
	"errors"
	"net/mail"

	"github.com/jackc/pgx/v5"

	"horizon/foundation/system/governance"
	"horizon/internal/repository/dbgen/maildb"
)

func (p Plugin) checkMailRoute(ctx context.Context, tx pgx.Tx, route governance.MailRoute) error {
	app, registered := p.Module.messageOwner(route.OwnerInstallation, route.Purpose)
	if !registered || app.Mode == "receive" {
		return governance.ErrMailSenderUnavailable
	}
	if err := p.Module.applicationAvailable(ctx, tx, route.TenantID, app); err != nil {
		if governance.Code(err) == "forbidden" || governance.Code(err) == "not_found" {
			return governance.ErrMailSenderUnavailable
		}
		return err
	}
	return nil
}

// ResolveMailSender snapshots the binding in the caller's enqueue transaction.
func (p Plugin) ResolveMailSender(ctx context.Context, tx pgx.Tx, route governance.MailRoute) (*governance.MailSender, error) {
	if err := p.checkMailRoute(ctx, tx, route); err != nil {
		return nil, err
	}
	row, err := maildb.New(tx).ApplicationMailSender(ctx, maildb.ApplicationMailSenderParams{
		TenantID: route.TenantID, OwnerInstallation: route.OwnerInstallation, Purpose: route.Purpose,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &governance.MailSender{ID: row.ID, Address: row.EmailAddress}, nil
}

// SendMail rechecks and locks the binding and endpoint for this attempt. The
// caller owns the queue. Credentials never leave this plugin.
func (p Plugin) SendMail(ctx context.Context, msg governance.MailMessage) error {
	m := p.Module
	var sent bool
	err := pgx.BeginFunc(ctx, m.Pool, func(tx pgx.Tx) error {
		if err := p.checkMailRoute(ctx, tx, msg.Route); err != nil {
			return err
		}
		row, err := maildb.New(tx).ApplicationMailEndpoint(ctx, maildb.ApplicationMailEndpointParams{
			TenantID: msg.Route.TenantID, OwnerInstallation: msg.Route.OwnerInstallation, Purpose: msg.Route.Purpose,
			ID: msg.Sender.ID, EmailAddress: msg.Sender.Address,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return governance.ErrMailSenderUnavailable
		}
		if err != nil {
			return err
		}
		password, err := openCredential(m.Core, msg.Route.TenantID, msg.Sender.ID, "smtp", row.Version, row.Ciphertext)
		if err != nil {
			return governance.ErrMailSenderUnavailable
		}
		_, html, err := RenderMarkdown(msg.Markdown)
		if err != nil {
			return err
		}
		endpoint := smtpEndpoint{
			Host: row.Host, Port: int(row.Port), TLSMode: row.TlsMode, Username: row.Username, Password: password,
		}
		to := []outboundRecipient{{Kind: "to", Address: mail.Address{Address: msg.To}}}
		err = sendSMTP(ctx, endpoint, m.options.AllowedEndpoints, msg.Sender.Address, to, msg.Subject, msg.Markdown, html, msg.MessageID, "", nil)
		if smtpAmbiguityCode(err) != "" {
			return governance.ErrMailAmbiguous
		}
		if err != nil {
			return governance.Problem("unavailable")
		}
		sent = true
		return nil
	})
	if sent && err != nil {
		// A database failure after SMTP accepted the message cannot undo it.
		return governance.ErrMailAmbiguous
	}
	return err
}
