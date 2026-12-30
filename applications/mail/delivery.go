package mail

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/governance"
	"horizon/internal/repository/dbgen"
)

func (m *Module) listDeliveries(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, err := principal(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	var payload MessageListInput
	if err := contracts.Bind(in, &payload); err != nil {
		return contracts.Output{}, err
	}
	filters, err := contracts.ListFiltersJSON(in)
	if err != nil {
		return contracts.Output{}, err
	}
	rows, err := m.Q.MailDeliveryList(ctx, dbgen.MailDeliveryListParams{
		TenantID: p.TenantID, SubmittedBy: p.Account.ID, PageSize: 100, Filters: filters,
		MailboxID: payload.MailboxID, SharedAllowed: sharedMailAllowed(ctx),
		OwnerInstallation: m.messageApplication.Installation, OwnerPurpose: m.messageApplication.Purpose,
	})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	items := []map[string]any{}
	for _, row := range rows {
		items = append(items, map[string]any{
			"id": row.ID, "mailboxId": row.MailboxID, "messageId": row.MessageID,
			"status": row.Status, "attempts": row.Attempts, "nextAttemptAt": timeString(row.NextAttemptAt),
			"errorCode": row.ErrorCode, "sentAt": timeString(row.SentAt), "createdAt": timeString(row.CreatedAt),
			"subject": row.Subject, "from": row.FromAddress,
		})
	}
	return contracts.Output{Data: map[string]any{"items": items}, Summary: fmt.Sprintf("deliveries=%d", len(items))}, nil
}

func timeString(value pgtype.Timestamptz) string {
	if !value.Valid {
		return ""
	}
	return value.Time.UTC().Format(time.RFC3339)
}

func (m *Module) retryDelivery(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	p, err := principal(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	limits, err := m.limits(ctx, tx, p.TenantID)
	if err != nil {
		return contracts.Output{}, err
	}
	payload := DeliveryAction{}
	if err = contracts.Bind(in, &payload); err != nil {
		return contracts.Output{}, err
	}
	rows, err := dbgen.New(tx).MailDeliveryRetry(ctx, dbgen.MailDeliveryRetryParams{
		TenantID: p.TenantID, ID: payload.ID, SubmittedBy: p.Account.ID, Attempts: int32(limits.RetryMax),
		SharedAllowed: sharedMailAllowed(ctx) && p.Can("mail.message.send"),
	})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	if rows != 1 {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	return contracts.Output{Data: map[string]any{"id": payload.ID, "status": "queued"}, Events: []contracts.Event{
		mailEvent(DeliveryRetriedEvent, "mail_outbound_delivery", payload.ID, map[string]any{"deliveryId": payload.ID, "status": "queued"}),
	}}, nil
}

func (m *Module) cancelDelivery(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	p, err := principal(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	payload := DeliveryAction{}
	if err = contracts.Bind(in, &payload); err != nil {
		return contracts.Output{}, err
	}
	rows, err := dbgen.New(tx).MailDeliveryCancel(ctx, dbgen.MailDeliveryCancelParams{
		TenantID: p.TenantID, ID: payload.ID, SubmittedBy: p.Account.ID, SharedAllowed: sharedMailAllowed(ctx),
	})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	if rows != 1 {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	return contracts.Output{Data: map[string]any{"id": payload.ID, "status": "cancelled"}, Events: []contracts.Event{
		mailEvent(DeliveryCancelled, "mail_outbound_delivery", payload.ID, map[string]any{"deliveryId": payload.ID, "status": "cancelled"}),
	}}, nil
}

func timeout(err error) bool {
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	return errors.Is(err, context.DeadlineExceeded)
}

func smtpAmbiguityCode(err error) string {
	if timeout(err) {
		return "timeout"
	}
	if errors.Is(err, errSMTPDataUnconfirmed) {
		return "smtp_ambiguous"
	}
	return ""
}

func deliveryOutcome(err error, attempts, retryMax int) (status, code, eventType string) {
	if code := smtpAmbiguityCode(err); code != "" {
		return "ambiguous", code, DeliveryAmbiguous
	}
	status, code, eventType = "failed", "unavailable", DeliveryFailedEvent
	if attempts < retryMax {
		status = "queued"
	}
	return status, code, eventType
}

// Check again on every attempt, while holding the membership row through
// delivery. A revocation is terminal for the current queue entry. A database
// error must leave it untouched instead of being mistaken for a revocation.
func (m *Module) senderStillAuthorized(ctx context.Context, tx pgx.Tx, q *dbgen.Queries, row dbgen.MailOutboundClaimRow) (bool, error) {
	var app Application
	if row.OwnerInstallation != "" {
		var registered bool
		app, registered = m.messageOwner(row.OwnerInstallation, row.OwnerPurpose)
		if !registered || app.Mode == "receive" {
			return false, nil
		}
		if err := m.applicationAvailable(ctx, tx, row.TenantID, app); err != nil {
			if governance.Code(err) == "forbidden" || governance.Code(err) == "not_found" {
				return false, nil
			}
			return false, err
		}
		current, err := app.currentSender(ctx, q, row.TenantID, row.MailboxID)
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		if err != nil || current.EmailAddress != row.FromAddress {
			return false, err
		}
	} else {
		allowed, err := q.MailOutboundMemberCanSend(ctx, dbgen.MailOutboundMemberCanSendParams{
			TenantID: row.TenantID, MailboxID: row.MailboxID, AccountID: row.SubmittedBy,
		})
		if err != nil || !allowed {
			return false, err
		}
	}
	sender, err := m.Identity.WithReadQueries(q).PrincipalForBoundTask(ctx, row.TenantID, row.SubmittedBy, row.IdentityBindingID)
	if err != nil {
		switch governance.Code(err) {
		case "forbidden", "not_found", "unauthenticated":
			return false, nil
		default:
			return false, err
		}
	}
	return sender.Can(app.sendAuthority()), nil
}

func (m *Module) processOutbound(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	system, err := requireSystem(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	limits, err := m.limits(ctx, tx, system.TenantID)
	if err != nil {
		return contracts.Output{}, err
	}
	payload := DeliveryAction{}
	if err := contracts.Bind(in, &payload); err != nil {
		return contracts.Output{}, err
	}
	q := dbgen.New(tx)
	lease, err := governance.Token()
	if err != nil {
		return contracts.Output{}, err
	}
	row, err := q.MailOutboundClaim(ctx, dbgen.MailOutboundClaimParams{LeaseOwner: lease, TenantID: system.TenantID, ID: payload.ID})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	if row.Shared {
		allowed, err := m.senderStillAuthorized(ctx, tx, q, row)
		if err != nil {
			return contracts.Output{}, problem(err)
		}
		if !allowed {
			return finishUnsent(ctx, q, row, "failed", "permission_revoked", DeliveryFailedEvent, 0)
		}
	}
	password, err := openCredential(m.Core, row.TenantID, row.MailboxID, "smtp", row.Version, row.Ciphertext)
	if err != nil {
		return contracts.Output{}, contracts.Problem("unavailable")
	}
	recipientRows, err := q.MailOutboundRecipients(ctx, dbgen.MailOutboundRecipientsParams{
		TenantID: row.TenantID, MessageID: row.MessageID, Column3: []string{"to", "cc", "bcc"},
	})
	if err != nil {
		return contracts.Output{}, err
	}
	recipients := make([]outboundRecipient, 0, len(recipientRows))
	for _, recipient := range recipientRows {
		recipients = append(recipients, outboundRecipient{
			Kind: recipient.Kind, Address: mail.Address{Address: recipient.Address},
		})
	}
	attachmentRows, err := q.MailMessageAttachmentsList(ctx, dbgen.MailMessageAttachmentsListParams{TenantID: row.TenantID, MessageID: row.MessageID})
	if err != nil {
		return contracts.Output{}, err
	}
	attachmentIDs := make([]int64, 0, len(attachmentRows))
	for _, attachment := range attachmentRows {
		attachmentIDs = append(attachmentIDs, attachment.FileID)
	}
	var applicationMailboxID int64
	if row.OwnerInstallation != "" {
		applicationMailboxID = row.MailboxID
	}
	attachments, _, err := m.outboundAttachments(ctx, limits, tx, row.TenantID, row.SubmittedBy, row.MessageID, applicationMailboxID, attachmentIDs)
	if err != nil {
		return contracts.Output{}, err
	}
	sendCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	err = sendSMTP(sendCtx, smtpEndpoint{
		Host: row.Host, Port: int(row.Port), TLSMode: row.TlsMode, Username: row.Username, Password: password,
	}, m.options.AllowedEndpoints, row.FromAddress, recipients, row.Subject, row.BodyText, row.BodyHtml, row.ProviderUid, row.ReplyTo, attachments)
	if err == nil {
		finished, err := q.MailOutboundFinishSent(ctx, dbgen.MailOutboundFinishSentParams{TenantID: row.TenantID, ID: row.DeliveryID})
		if err != nil {
			return contracts.Output{}, err
		}
		if finished != 1 {
			return contracts.Output{}, contracts.Problem("conflict")
		}
		return contracts.Output{Data: map[string]any{"id": row.DeliveryID, "status": "sent"}, Events: []contracts.Event{
			mailEvent(MessageDeliveredEvent, "mail_outbound_delivery", row.DeliveryID, map[string]any{"deliveryId": row.DeliveryID, "status": "sent"}),
		}}, nil
	}
	status, code, eventType := deliveryOutcome(err, int(row.PreviousAttempts), limits.RetryMax)
	delay := time.Duration(1<<uint(row.PreviousAttempts)) * time.Minute
	if delay > 30*time.Minute {
		delay = 30 * time.Minute
	}
	return finishUnsent(ctx, q, row, status, code, eventType, delay)
}

func finishUnsent(ctx context.Context, q *dbgen.Queries, row dbgen.MailOutboundClaimRow, status, code, eventType string, delay time.Duration) (contracts.Output, error) {
	finished, updateErr := q.MailOutboundFinishRetryable(ctx, dbgen.MailOutboundFinishRetryableParams{
		Status: status, ErrorCode: code, NextAttemptAt: pgtype.Timestamptz{Time: time.Now().Add(delay), Valid: true},
		TenantID: row.TenantID, ID: row.DeliveryID,
	})
	if updateErr != nil {
		return contracts.Output{}, updateErr
	}
	if finished != 1 {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	return contracts.Output{Data: map[string]any{"id": row.DeliveryID, "status": status}, Events: []contracts.Event{
		mailEvent(eventType, "mail_outbound_delivery", row.DeliveryID, map[string]any{
			"deliveryId": row.DeliveryID, "status": status, "errorCode": code,
		}),
	}}, nil
}
