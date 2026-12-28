package mail

import (
	"context"
	"errors"
	"net/mail"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/governance"
	"horizon/internal/repository/dbgen"
	"horizon/internal/repository/dbgen/maildb"
)

// The handler registration fixes the scope. A personal request can never
// choose tenant administration by passing a mailbox ID or a flag.
type mailboxManager struct {
	*Module
	shared      bool
	application Application
}

func validateMailboxInput(in *OnboardInput) error {
	address, err := mail.ParseAddress(in.EmailAddress)
	if err != nil || address.Address == "" || strings.ContainsAny(in.EmailAddress, "\r\n") {
		return contracts.Invalid("format", "emailAddress", "email")
	}
	in.EmailAddress = strings.ToLower(address.Address)
	if in.Password == "" {
		return contracts.Invalid("required", "password", "")
	}
	if !headerSafe(in.Name) {
		return contracts.Invalid("mailHeader", "name", "")
	}
	if !headerSafe(in.EmailAddress) {
		return contracts.Invalid("mailHeader", "emailAddress", "")
	}
	if in.Mode != "send" {
		if err := in.ReceiveInput.normalize(in.EmailAddress); err != nil {
			return err
		}
	}
	if in.Mode == "receive" {
		return nil
	}
	return in.normalizeSMTP()
}

func (in *OnboardInput) normalizeSMTP() error {
	if in.SMTPHost == "" {
		return contracts.Invalid("required", "smtpHost", "")
	}
	if in.SMTPPort < 1 {
		return contracts.Invalid("minimum", "smtpPort", "1")
	}
	if in.SMTPPort > 65535 {
		return contracts.Invalid("maximum", "smtpPort", "65535")
	}
	if in.SMTPTLS != "starttls" && in.SMTPTLS != "tls" {
		return contracts.Invalid("enum", "smtpTls", "tls, starttls")
	}
	if !headerSafe(in.SMTPHost) {
		return contracts.Invalid("mailHeader", "smtpHost", "")
	}
	if !headerSafe(in.SMTPUsername) {
		return contracts.Invalid("mailHeader", "smtpUsername", "")
	}
	if in.SMTPUsername == "" {
		in.SMTPUsername = in.EmailAddress
	}
	return nil
}

func (m mailboxManager) onboard(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	p, err := principal(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	payload := OnboardInput{}
	if err = contracts.Bind(in, &payload); err != nil {
		return contracts.Output{}, err
	}
	if !m.shared {
		payload.Mode = "both"
	} else if m.application.Installation != "" {
		payload.Mode = m.application.Mode
	}
	if err = validateMailboxInput(&payload); err != nil {
		return contracts.Output{}, err
	}
	q := dbgen.New(tx)
	var id int64
	if m.shared {
		id, err = maildb.New(tx).SharedMailboxCreate(ctx, maildb.SharedMailboxCreateParams{
			TenantID: p.TenantID, CreatedBy: p.Account.ID, OwnerInstallation: m.application.Installation, OwnerPurpose: m.application.Purpose, Name: payload.Name, EmailAddress: payload.EmailAddress,
		})
	} else {
		existing, e := q.MailMailboxList(ctx, dbgen.MailMailboxListParams{TenantID: p.TenantID, OwnerAccountID: p.Account.ID})
		if e != nil {
			return contracts.Output{}, e
		}
		id, err = q.MailMailboxCreate(ctx, dbgen.MailMailboxCreateParams{
			TenantID: p.TenantID, OwnerAccountID: p.Account.ID, Name: payload.Name, EmailAddress: payload.EmailAddress, DefaultSend: len(existing) == 0,
		})
	}
	if err != nil {
		return contracts.Output{}, problem(err)
	}

	var channels []dbgen.MailChannelCreateParams
	if payload.Mode != "receive" {
		channels = append(channels, dbgen.MailChannelCreateParams{
			TenantID: p.TenantID, MailboxID: id, Direction: "send", Protocol: "smtp", Host: payload.SMTPHost,
			Port: int32(payload.SMTPPort), TlsMode: payload.SMTPTLS, Username: payload.SMTPUsername,
		})
	}
	if payload.Mode != "send" {
		channels = append(channels, dbgen.MailChannelCreateParams{
			TenantID: p.TenantID, MailboxID: id, Direction: "receive", Protocol: payload.Protocol, Host: payload.Host,
			Port: int32(payload.Port), TlsMode: payload.TLSMode, Username: payload.Username,
		})
	}
	verified := true
	for _, channel := range channels {
		purpose := "smtp"
		if channel.Direction == "receive" {
			purpose = receiveCredentialPurpose
		}
		ciphertext, fingerprint, e := sealCredential(m.Core, p.TenantID, id, purpose, payload.Password)
		if e != nil {
			return contracts.Output{}, e
		}
		credential, e := q.MailCredentialCreate(ctx, dbgen.MailCredentialCreateParams{
			TenantID: p.TenantID, MailboxID: id, Purpose: purpose, Ciphertext: ciphertext, Fingerprint: fingerprint,
		})
		if e != nil {
			return contracts.Output{}, problem(e)
		}
		channel.CredentialID = credential.ID
		if _, e = q.MailChannelCreate(ctx, channel); e != nil {
			return contracts.Output{}, problem(e)
		}
		status, code := "ok", ""
		if !verified {
			status, code = "failed", "untested"
		} else {
			if channel.Direction == "send" {
				e = m.testSMTPDirect(ctx, smtpEndpoint{Host: payload.SMTPHost, Port: payload.SMTPPort, TLSMode: payload.SMTPTLS,
					Username: payload.SMTPUsername, Password: payload.Password})
			} else {
				e = m.testReceiver(ctx, payload.ReceiveInput, payload.Password)
			}
			if e != nil {
				verified = false
				status, code = "failed", "unavailable"
			}
		}
		if _, err = q.MailChannelVerificationUpdate(ctx, dbgen.MailChannelVerificationUpdateParams{
			TenantID: p.TenantID, MailboxID: id, Direction: channel.Direction, VerificationStatus: status, LastErrorCode: code,
		}); err != nil {
			return contracts.Output{}, err
		}
	}
	status := "unverified"
	if verified {
		status = "active"
		n, e := q.MailMailboxStatusUpdate(ctx, dbgen.MailMailboxStatusUpdateParams{
			Status: status, TenantID: p.TenantID, ID: id, OwnerAccountID: p.Account.ID, Shared: m.shared, OwnerInstallation: m.application.Installation, OwnerPurpose: m.application.Purpose, ChannelMode: m.application.Mode, Statuses: []string{"unverified"},
		})
		if e != nil {
			return contracts.Output{}, e
		}
		if n != 1 {
			return contracts.Output{}, contracts.Problem("conflict")
		}
	}
	return contracts.Output{Data: map[string]any{"id": id, "status": status}, Summary: "mailbox=" + status,
		Events: []contracts.Event{mailEvent(MailboxOnboardedEvent, "mail_mailbox", id, map[string]any{"mailboxId": id, "status": status})},
	}, nil
}

func (m *Module) testSMTPDirect(ctx context.Context, endpoint smtpEndpoint) error {
	client, err := smtpConnect(ctx, endpoint, m.options.AllowedEndpoints)
	if err != nil {
		return contracts.Problem("unavailable")
	}
	if err = client.Noop(); err != nil {
		client.Close()
		return contracts.Problem("unavailable")
	}
	if err = client.Quit(); err != nil {
		return contracts.Problem("unavailable")
	}
	return nil
}

func mailboxData(row dbgen.MailMailboxListRow, channels []dbgen.MailChannelsListRow) map[string]any {
	items := []map[string]any{}
	for _, channel := range channels {
		items = append(items, map[string]any{
			"direction": channel.Direction, "protocol": channel.Protocol, "host": channel.Host,
			"port": channel.Port, "tlsMode": channel.TlsMode, "username": channel.Username,
			"verificationStatus": channel.VerificationStatus, "lastErrorCode": channel.LastErrorCode,
			"lastVerifiedAt": governance.Time(channel.LastVerifiedAt),
			"credential":     map[string]any{"version": channel.Version, "fingerprint": channel.Fingerprint},
		})
	}
	return map[string]any{
		"id": row.ID, "name": row.Name, "emailAddress": row.EmailAddress,
		"defaultSend": row.DefaultSend, "status": row.Status, "revision": row.Revision,
		"createdAt": governance.Time(row.CreatedAt), "updatedAt": governance.Time(row.UpdatedAt), "channels": items,
	}
}

func channelMode(channels []dbgen.MailChannelsListRow) string {
	if len(channels) == 1 {
		return channels[0].Direction
	}
	return "both"
}

func (m mailboxManager) listMailboxes(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, err := principal(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	filters, err := contracts.ListFiltersJSON(in)
	if err != nil {
		return contracts.Output{}, err
	}
	rows, err := m.Q.MailMailboxList(ctx, dbgen.MailMailboxListParams{TenantID: p.TenantID, Shared: m.shared, OwnerInstallation: m.application.Installation, OwnerPurpose: m.application.Purpose, OwnerAccountID: p.Account.ID, Filters: filters})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	items := []map[string]any{}
	for _, row := range rows {
		channels, err := m.Q.MailChannelsList(ctx, dbgen.MailChannelsListParams{
			TenantID: p.TenantID, MailboxID: row.ID, OwnerAccountID: p.Account.ID, Shared: m.shared, OwnerInstallation: m.application.Installation, OwnerPurpose: m.application.Purpose, ChannelMode: m.application.Mode,
		})
		if err != nil {
			return contracts.Output{}, problem(err)
		}
		item := mailboxData(row, channels)
		if m.shared {
			if m.application.Installation != "" {
				item["bound"] = row.Bound
			}
			item["mode"] = channelMode(channels)
		}
		items = append(items, item)
	}
	return contracts.Output{Data: map[string]any{"items": items}, Summary: "mailboxes=" + strconv.Itoa(len(items))}, nil
}

func (m *Module) getMailbox(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, err := principal(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	payload := MessageGetInput{}
	if err = contracts.Bind(in, &payload); err != nil {
		return contracts.Output{}, err
	}
	row, err := m.Q.MailMailboxGet(ctx, dbgen.MailMailboxGetParams{TenantID: p.TenantID, ID: payload.ID, OwnerAccountID: p.Account.ID})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	channels, err := m.Q.MailChannelsList(ctx, dbgen.MailChannelsListParams{TenantID: p.TenantID, MailboxID: row.ID, OwnerAccountID: p.Account.ID})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	return contracts.Output{Data: mailboxData(dbgen.MailMailboxListRow(row), channels)}, nil
}

func (m mailboxManager) updateMailbox(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	p, err := principal(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	payload := MailboxUpdateInput{}
	if err = contracts.Bind(in, &payload); err != nil {
		return contracts.Output{}, err
	}
	address, err := mail.ParseAddress(payload.EmailAddress)
	if err != nil || address.Address == "" || strings.ContainsAny(payload.EmailAddress, "\r\n") {
		return contracts.Output{}, contracts.Invalid("format", "emailAddress", "email")
	}
	if strings.ContainsAny(payload.Name, "\r\n") {
		return contracts.Output{}, contracts.Invalid("mailHeader", "name", "")
	}
	payload.EmailAddress = strings.ToLower(address.Address)
	legacyReceive := payload.Protocol == ""
	if !m.shared {
		if err = payload.ReceiveInput.normalize(payload.EmailAddress); err != nil {
			return contracts.Output{}, err
		}
	}
	if !headerSafe(payload.SMTPHost) {
		return contracts.Output{}, contracts.Invalid("mailHeader", "smtpHost", "")
	}
	if !headerSafe(payload.SMTPUsername) {
		return contracts.Output{}, contracts.Invalid("mailHeader", "smtpUsername", "")
	}
	q := dbgen.New(tx)
	if !m.shared && payload.DefaultSend {
		current, err := q.MailMailboxGet(ctx, dbgen.MailMailboxGetParams{
			TenantID: p.TenantID, ID: payload.ID, OwnerAccountID: p.Account.ID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return contracts.Output{}, contracts.Problem("conflict")
		}
		if err != nil {
			return contracts.Output{}, problem(err)
		}
		if current.Revision != payload.Revision {
			return contracts.Output{}, contracts.Problem("conflict")
		}
		// Clearing the default increments its revision. Only clear when switching mailboxes.
		if !current.DefaultSend {
			if _, err = q.MailMailboxDefaultClear(ctx, dbgen.MailMailboxDefaultClearParams{TenantID: p.TenantID, OwnerAccountID: p.Account.ID}); err != nil {
				return contracts.Output{}, err
			}
		}
	}
	rows, err := q.MailMailboxUpdate(ctx, dbgen.MailMailboxUpdateParams{
		Name: payload.Name, EmailAddress: strings.ToLower(payload.EmailAddress), DefaultSend: payload.DefaultSend,
		TenantID: p.TenantID, ID: payload.ID, Shared: m.shared, OwnerInstallation: m.application.Installation, OwnerPurpose: m.application.Purpose, OwnerAccountID: p.Account.ID, Revision: payload.Revision,
	})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	if rows != 1 {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	channels, err := q.MailChannelsList(ctx, dbgen.MailChannelsListParams{TenantID: p.TenantID, MailboxID: payload.ID, Shared: m.shared, OwnerInstallation: m.application.Installation, OwnerPurpose: m.application.Purpose, ChannelMode: m.application.Mode, OwnerAccountID: p.Account.ID})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	if m.shared {
		mode := channelMode(channels)
		if mode != "send" {
			if err = payload.ReceiveInput.normalize(payload.EmailAddress); err != nil {
				return contracts.Output{}, err
			}
		}
		if mode != "receive" {
			smtp := OnboardInput{EmailAddress: payload.EmailAddress, SMTPHost: payload.SMTPHost, SMTPPort: payload.SMTPPort, SMTPTLS: payload.SMTPTLS, SMTPUsername: payload.SMTPUsername}
			if err = smtp.normalizeSMTP(); err != nil {
				return contracts.Output{}, err
			}
			payload.SMTPUsername = smtp.SMTPUsername
		}
	}
	for _, channel := range channels {
		if channel.Direction == "receive" {
			if legacyReceive && channel.Protocol != "pop3" {
				return contracts.Output{}, contracts.Invalid("legacyPop3", "receiveProtocol", "")
			}
			if err = maildb.New(tx).ReceiveSettingsUpdate(ctx, maildb.ReceiveSettingsUpdateParams{
				TenantID: p.TenantID, MailboxID: payload.ID, Shared: m.shared, OwnerInstallation: m.application.Installation, OwnerPurpose: m.application.Purpose, OwnerAccountID: p.Account.ID, Protocol: payload.Protocol,
				Host: payload.Host, Port: int32(payload.Port), TlsMode: payload.TLSMode, Username: payload.Username,
			}); err != nil {
				return contracts.Output{}, problem(err)
			}
			continue
		}
		if m.shared && channel.Host == payload.SMTPHost && channel.Port == int32(payload.SMTPPort) &&
			channel.TlsMode == payload.SMTPTLS && channel.Username == payload.SMTPUsername {
			continue
		}
		if _, err = q.MailChannelCreate(ctx, dbgen.MailChannelCreateParams{
			TenantID: p.TenantID, MailboxID: payload.ID, Direction: channel.Direction, Protocol: channel.Protocol,
			Host: payload.SMTPHost, Port: int32(payload.SMTPPort), TlsMode: payload.SMTPTLS,
			Username: payload.SMTPUsername, CredentialID: channel.CredentialID,
		}); err != nil {
			return contracts.Output{}, problem(err)
		}
	}
	if err = m.invalidateUnverified(ctx, tx, p.TenantID, payload.ID); err != nil {
		return contracts.Output{}, problem(err)
	}
	return contracts.Output{Data: map[string]any{"id": payload.ID}, Events: []contracts.Event{
		mailEvent(MailboxUpdatedEvent, "mail_mailbox", payload.ID, map[string]any{"mailboxId": payload.ID}),
	}}, nil
}

// Serialize verification and rotation with settings changes so results
// cannot be applied to credentials or endpoints that have since changed.
func (m mailboxManager) lockShared(ctx context.Context, tx pgx.Tx, tenant string, id int64) error {
	if !m.shared {
		return nil
	}
	_, err := maildb.New(tx).LockSharedMailbox(ctx, maildb.LockSharedMailboxParams{TenantID: tenant, ID: id, OwnerInstallation: m.application.Installation, OwnerPurpose: m.application.Purpose})
	return err
}

func (m mailboxManager) invalidateUnverified(ctx context.Context, tx pgx.Tx, tenant string, id int64) error {
	if !m.shared {
		return nil
	}
	return maildb.New(tx).InvalidateSharedMailbox(ctx, maildb.InvalidateSharedMailboxParams{TenantID: tenant, ID: id, OwnerInstallation: m.application.Installation, OwnerPurpose: m.application.Purpose, ChannelMode: m.application.Mode})
}

func (m mailboxManager) replaceCredential(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	p, err := principal(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	payload := CredentialInput{}
	if err = contracts.Bind(in, &payload); err != nil {
		return contracts.Output{}, err
	}
	if payload.Password == "" {
		return contracts.Output{}, contracts.Invalid("required", "password", "")
	}
	if payload.Purpose != "smtp" && payload.Purpose != "pop3" && payload.Purpose != "imap" {
		return contracts.Output{}, contracts.Invalid("enum", "purpose", "smtp, pop3, imap")
	}
	if err = m.lockShared(ctx, tx, p.TenantID, payload.MailboxID); err != nil {
		return contracts.Output{}, problem(err)
	}
	q := dbgen.New(tx)
	channels, err := q.MailChannelsList(ctx, dbgen.MailChannelsListParams{TenantID: p.TenantID, MailboxID: payload.MailboxID, Shared: m.shared, OwnerInstallation: m.application.Installation, OwnerPurpose: m.application.Purpose, ChannelMode: m.application.Mode, OwnerAccountID: p.Account.ID})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	found := false
	credentialID := int64(0)
	nextVersion := int32(1)
	direction, purpose := "send", "smtp"
	if payload.Purpose != "smtp" {
		direction, purpose = "receive", receiveCredentialPurpose
	}
	for _, channel := range channels {
		if channel.Direction == direction && channel.Protocol == payload.Purpose {
			found, credentialID, nextVersion = true, channel.CredentialID, channel.Version+1
		}
	}
	if !found {
		return contracts.Output{}, contracts.Problem("not_found")
	}
	ciphertext, err := m.Seal(p.TenantID, credentialScope(payload.MailboxID), credentialKey(purpose, nextVersion), payload.Password)
	if err != nil {
		return contracts.Output{}, err
	}
	rows, err := q.MailCredentialReplace(ctx, dbgen.MailCredentialReplaceParams{
		Ciphertext: ciphertext, Fingerprint: governance.Hash(ciphertext)[:16], TenantID: p.TenantID,
		MailboxID: payload.MailboxID, Purpose: purpose, Version: nextVersion - 1,
	})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	if rows != 1 {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	if _, err = q.MailChannelVerificationUpdate(ctx, dbgen.MailChannelVerificationUpdateParams{
		VerificationStatus: "unknown", LastErrorCode: "", TenantID: p.TenantID, MailboxID: payload.MailboxID, Direction: direction,
	}); err != nil {
		return contracts.Output{}, err
	}
	if err = m.invalidateUnverified(ctx, tx, p.TenantID, payload.MailboxID); err != nil {
		return contracts.Output{}, problem(err)
	}
	return contracts.Output{Data: map[string]any{"mailboxId": payload.MailboxID, "purpose": payload.Purpose, "version": nextVersion},
		Events: []contracts.Event{mailEvent(CredentialRotated, "mail_credential", credentialID, map[string]any{
			"mailboxId": payload.MailboxID, "purpose": payload.Purpose,
		})}}, nil
}

func (m mailboxManager) setMailboxStatus(ctx context.Context, tx pgx.Tx, in contracts.Input, status string, event string) (contracts.Output, error) {
	p, err := principal(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	payload := MailboxStatusInput{}
	if err = contracts.Bind(in, &payload); err != nil {
		return contracts.Output{}, err
	}
	if err = m.lockShared(ctx, tx, p.TenantID, payload.ID); err != nil {
		return contracts.Output{}, problem(err)
	}
	allowed := []string{"active"}
	if status == "active" {
		allowed = []string{"disabled", "unverified"}
	}
	rows, err := dbgen.New(tx).MailMailboxStatusUpdate(ctx, dbgen.MailMailboxStatusUpdateParams{
		Status: status, TenantID: p.TenantID, ID: payload.ID, OwnerAccountID: p.Account.ID, Shared: m.shared, OwnerInstallation: m.application.Installation, OwnerPurpose: m.application.Purpose, ChannelMode: m.application.Mode, Statuses: allowed,
	})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	if rows != 1 {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	return contracts.Output{Data: map[string]any{"id": payload.ID, "status": status}, Events: []contracts.Event{
		mailEvent(event, "mail_mailbox", payload.ID, map[string]any{"mailboxId": payload.ID, "status": status}),
	}}, nil
}

func (m mailboxManager) enableMailbox(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	return m.setMailboxStatus(ctx, tx, in, "active", MailboxEnabledEvent)
}

func (m mailboxManager) disableMailbox(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	return m.setMailboxStatus(ctx, tx, in, "disabled", MailboxDisabledEvent)
}

func (m mailboxManager) testConnection(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	p, err := principal(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	payload := ConnectionTestInput{}
	if err = contracts.Bind(in, &payload); err != nil {
		return contracts.Output{}, err
	}
	if err = m.lockShared(ctx, tx, p.TenantID, payload.MailboxID); err != nil {
		return contracts.Output{}, problem(err)
	}
	q := dbgen.New(tx)
	channels, err := q.MailChannelsList(ctx, dbgen.MailChannelsListParams{TenantID: p.TenantID, MailboxID: payload.MailboxID, Shared: m.shared, OwnerInstallation: m.application.Installation, OwnerPurpose: m.application.Purpose, ChannelMode: m.application.Mode, OwnerAccountID: p.Account.ID})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	for _, channel := range channels {
		if (payload.Direction == "send" && channel.Direction != "send") || (payload.Direction == "receive" && channel.Direction != "receive") {
			continue
		}
		purpose := "smtp"
		if channel.Direction == "receive" {
			purpose = receiveCredentialPurpose
		}
		password, err := openCredential(m.Core, p.TenantID, payload.MailboxID, purpose, channel.Version, channel.Ciphertext)
		if err != nil {
			return contracts.Output{}, contracts.Problem("unavailable")
		}
		if channel.Direction == "send" {
			err = m.testSMTPDirect(ctx, smtpEndpoint{Host: channel.Host, Port: int(channel.Port), TLSMode: channel.TlsMode, Username: channel.Username, Password: password})
		} else {
			err = m.testReceiver(ctx, ReceiveInput{
				Protocol: channel.Protocol, Host: channel.Host, Port: int(channel.Port), TLSMode: channel.TlsMode, Username: channel.Username,
			}, password)
		}
		if err != nil {
			if _, updateErr := q.MailChannelVerificationUpdate(ctx, dbgen.MailChannelVerificationUpdateParams{
				VerificationStatus: "failed", LastErrorCode: "unavailable", TenantID: p.TenantID,
				MailboxID: payload.MailboxID, Direction: channel.Direction,
			}); updateErr != nil {
				return contracts.Output{}, updateErr
			}
			if err = m.invalidateUnverified(ctx, tx, p.TenantID, payload.MailboxID); err != nil {
				return contracts.Output{}, problem(err)
			}
			return contracts.Output{Data: map[string]any{"mailboxId": payload.MailboxID, "direction": payload.Direction, "status": "failed"},
				Events: []contracts.Event{mailEvent(ConnectionTestedEvent, "mail_channel", channel.ID, map[string]any{
					"mailboxId": payload.MailboxID, "direction": payload.Direction, "status": "failed",
				})}}, nil
		}
		if _, err = q.MailChannelVerificationUpdate(ctx, dbgen.MailChannelVerificationUpdateParams{
			VerificationStatus: "ok", LastErrorCode: "", TenantID: p.TenantID, MailboxID: payload.MailboxID, Direction: channel.Direction,
		}); err != nil {
			return contracts.Output{}, err
		}
		allChannels, err := q.MailChannelsList(ctx, dbgen.MailChannelsListParams{
			TenantID: p.TenantID, MailboxID: payload.MailboxID, Shared: m.shared, OwnerInstallation: m.application.Installation, OwnerPurpose: m.application.Purpose, ChannelMode: m.application.Mode, OwnerAccountID: p.Account.ID,
		})
		if err != nil {
			return contracts.Output{}, problem(err)
		}
		verified := len(allChannels) == 2 || (m.shared && len(allChannels) == 1)
		for _, item := range allChannels {
			verified = verified && item.VerificationStatus == "ok"
		}
		if verified {
			if _, err = q.MailMailboxStatusUpdate(ctx, dbgen.MailMailboxStatusUpdateParams{
				Status: "active", TenantID: p.TenantID, ID: payload.MailboxID, OwnerAccountID: p.Account.ID, Shared: m.shared, OwnerInstallation: m.application.Installation, OwnerPurpose: m.application.Purpose, ChannelMode: m.application.Mode,
				Statuses: []string{"unverified"},
			}); err != nil {
				return contracts.Output{}, problem(err)
			}
		}
		return contracts.Output{Data: map[string]any{"mailboxId": payload.MailboxID, "direction": payload.Direction, "status": "ok"},
			Events: []contracts.Event{mailEvent(ConnectionTestedEvent, "mail_channel", channel.ID, map[string]any{
				"mailboxId": payload.MailboxID, "direction": payload.Direction, "status": "ok",
			})}}, nil
	}
	return contracts.Output{}, contracts.Problem("not_found")
}
