package notifications

import (
	"context"
	"encoding/json"
	"fmt"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/files"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// The notification service fixes its own mailbox scope. Neither publishers
// nor queued message payloads can select a different application or purpose.
const (
	MailOwnerInstallation   = "builtin:notifications"
	AnnouncementMailPurpose = "announcement"
	MailboxPrefix           = "notification.mailbox"
)

func announcementMailRoute(tenant string) governance.MailRoute {
	return governance.MailRoute{
		TenantID: tenant, OwnerInstallation: MailOwnerInstallation, Purpose: AnnouncementMailPurpose,
	}
}

func targetKey(t *NotificationTarget) string { return t.Kind + ":" + strconv.FormatInt(t.ID, 10) }
func (s *Service) audience(ctx context.Context, q *dbgen.Queries, p *identity.Principal, scope identity.Scope) ([]dbgen.GovNotificationAudienceRow, error) {
	return q.GovNotificationAudience(ctx, dbgen.GovNotificationAudienceParams{TenantID: p.TenantID, AllData: scope.All, OwnID: scope.OwnID, OrgIds: scope.OrgIDs, DeptIds: scope.DeptIDs})
}
func (s *Service) Audience(ctx context.Context, _ *AudiencePayload) (res []*NotificationAudience, err error) {
	defer apiError(&err)
	p, scope, err := s.Identity.Authorize(ctx, "notification.send", true)
	if err != nil {
		return nil, err
	}
	rows, err := s.audience(ctx, s.Q, p, scope)
	if err != nil {
		return nil, err
	}
	res = []*NotificationAudience{}
	for _, r := range rows {
		res = append(res, &NotificationAudience{Kind: r.Kind, ID: r.TargetID, Name: r.Name, Recipients: int(r.Recipients)})
	}
	return res, nil
}
func (s *Service) recipients(ctx context.Context, q *dbgen.Queries, p *identity.Principal, scope identity.Scope, targets []*NotificationTarget) ([]dbgen.GovAnnouncementRecipientsRow, error) {
	available, err := s.audience(ctx, q, p, scope)
	if err != nil {
		return nil, err
	}
	allowed := map[string]bool{}
	for _, r := range available {
		allowed[r.Kind+":"+strconv.FormatInt(r.TargetID, 10)] = true
	}
	keys := []string{}
	for _, t := range targets {
		key := targetKey(t)
		if !allowed[key] {
			return nil, governance.Problem("forbidden")
		}
		keys = append(keys, key)
	}
	rows, err := q.GovAnnouncementRecipients(ctx, dbgen.GovAnnouncementRecipientsParams{TenantID: p.TenantID, TargetKeys: keys, AllData: scope.All, OwnID: scope.OwnID, OrgIds: scope.OrgIDs, DeptIds: scope.DeptIDs})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 || len(rows) > 10000 {
		return nil, contracts.Invalid("announcementAudience", "", "")
	}
	return rows, nil
}
func (s *Service) Preview(ctx context.Context, payload *PreviewPayload) (res *PreviewResult, err error) {
	defer apiError(&err)
	p, scope, err := s.Identity.Authorize(ctx, "notification.send", true)
	if err != nil {
		return nil, err
	}
	rows, err := s.recipients(ctx, s.Q, p, scope, payload.Targets)
	if err != nil {
		return nil, err
	}
	return &PreviewResult{RecipientCount: len(rows)}, nil
}

var fileReference = regexp.MustCompile(`file:([0-9]+)`)

func validateContent(title, markdown string, ids []int64) error {
	if strings.TrimSpace(title) == "" || strings.TrimSpace(markdown) == "" || strings.ContainsAny(title, "\r\n\x00") {
		return contracts.Invalid("announcementContent", "", "")
	}
	allowed := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 || allowed[id] {
			return contracts.Invalid("attachmentIds", "attachments", "")
		}
		allowed[id] = true
	}
	for _, match := range fileReference.FindAllStringSubmatch(markdown, -1) {
		id, e := strconv.ParseInt(match[1], 10, 64)
		if e != nil || !allowed[id] {
			return contracts.Invalid("attachmentReference", "", "")
		}
	}
	return nil
}
func (s *Service) Send(ctx context.Context, payload *SendPayload) (res *SentNotification, err error) {
	defer apiError(&err)
	p, scope, err := s.Identity.Authorize(ctx, "notification.send", true)
	if err != nil {
		return nil, err
	}
	if err = validateContent(payload.Title, payload.Markdown, payload.FileIds); err != nil {
		return nil, err
	}
	targets, err := json.Marshal(payload.Targets)
	if err != nil {
		return nil, err
	}
	// Cookie is never part of persisted content or the idempotency fingerprint.
	fingerprint, err := json.Marshal(struct {
		Title, Markdown string
		Targets         json.RawMessage
		Files           []int64
		Email           bool
	}{payload.Title, payload.Markdown, targets, payload.FileIds, payload.Email})
	if err != nil {
		return nil, err
	}
	payloadHash := governance.Hash(string(fingerprint))
	senderDepartment := p.Account.DepartmentID
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		q := s.Q.WithTx(tx)
		rows, e := s.recipients(ctx, q, p, scope, payload.Targets)
		if e != nil {
			return e
		}
		created, e := q.GovCreateAnnouncement(ctx, dbgen.GovCreateAnnouncementParams{
			TenantID: p.TenantID, SenderID: p.Account.ID, DepartmentID: senderDepartment,
			ClientKey: payload.ClientKey, PayloadHash: payloadHash, Title: payload.Title,
			Markdown: payload.Markdown, Targets: targets, Email: payload.Email, RecipientCount: int32(len(rows)),
		})
		if e != nil {
			return e
		}
		if created.PayloadHash != payloadHash || created.DepartmentID != senderDepartment {
			return governance.Problem("conflict")
		}
		res = &SentNotification{ID: created.ID, Title: created.Title, Markdown: created.Markdown, RecipientCount: int(created.RecipientCount), CreatedAt: governance.Time(created.CreatedAt)}
		if !created.Inserted {
			return nil
		}
		var sender *governance.MailSender
		if payload.Email && s.MailTransport != nil {
			sender, e = s.MailTransport.ResolveMailSender(ctx, tx, announcementMailRoute(p.TenantID))
			if e != nil {
				return e
			}
		}
		attachments := []*NotificationAttachment{}
		fileIDs := append([]int64{}, payload.FileIds...)
		sort.Slice(fileIDs, func(i, j int) bool { return fileIDs[i] < fileIDs[j] })
		for _, id := range fileIDs {
			if e = q.GovLockAttachment(ctx, dbgen.GovLockAttachmentParams{TenantID: p.TenantID, FileID: id}); e != nil {
				return e
			}
			file, e := q.GovFile(ctx, dbgen.GovFileParams{TenantID: p.TenantID, ID: id, OwnID: p.Account.ID})
			if e != nil {
				return e
			}
			if file.Purpose != "attachment" {
				return contracts.Invalid("attachmentPurpose", "", "")
			}
			if _, e = q.GovBindAnnouncementFile(ctx, dbgen.GovBindAnnouncementFileParams{TenantID: p.TenantID, AnnouncementID: created.ID, ID: id, OwnerID: p.Account.ID}); e != nil {
				return e
			}
			attachments = append(attachments, &NotificationAttachment{ID: id, Name: file.Name, Mime: file.Mime})
		}
		data := eventPayload{
			Event: "announcement", Title: payload.Title, Markdown: payload.Markdown,
			Attachments: attachments, Sender: sender,
		}
		if e = s.addAnnouncementMessages(ctx, q, p.TenantID, created.ID, rows, data, payload.Email); e != nil {
			return e
		}
		target := governance.Target{Kind: "account", ID: p.Account.ID}
		if senderDepartment > 0 {
			target = governance.Target{Kind: "department", ID: senderDepartment}
		}
		target.Key = governance.TargetKey(target.Kind, target.ID)
		// No Markdown or recipient addresses in audit.
		return s.Audit(ctx, q, p, target, "notifications.send", fmt.Sprintf("announcement:%d", created.ID), []byte(fmt.Sprintf(`{"recipients":%d}`, created.RecipientCount)))
	})
	if err != nil {
		return nil, err
	}
	err = s.loadAnnouncementFiles(ctx, p.TenantID, []*SentNotification{res})
	return res, err
}

// Recipients are already deduplicated and authorized in this transaction.
// Read the same workspace/account preference chain for the whole audience.
func (s *Service) addAnnouncementMessages(ctx context.Context, q *dbgen.Queries, tenant string, announcement int64, rows []dbgen.GovAnnouncementRecipientsRow, data eventPayload, email bool) error {
	params := dbgen.GovAddAnnouncementMessagesParams{
		TenantID: tenant, AnnouncementID: announcement, Email: email,
		Accounts: make([]int64, len(rows)), Departments: make([]int64, len(rows)),
		Enabled: make([]bool, len(rows)),
	}
	scopes := make([]string, 1+len(rows))
	scopes[0] = "workspace:0"
	for i, r := range rows {
		params.Accounts[i], params.Departments[i] = r.AccountID, r.DepartmentID
		scopes[i+1] = governance.TargetKey("account", r.AccountID)
	}
	preferences, err := q.GovAnnouncementPreferences(ctx, dbgen.GovAnnouncementPreferencesParams{TenantID: tenant, Scopes: scopes})
	if err != nil {
		return err
	}
	defaultValue := s.Definition("notifications.inApp")
	if defaultValue == nil {
		return governance.Problem("internal")
	}
	values := map[string]string{scopes[0]: defaultValue.Default}
	for _, pref := range preferences {
		values[pref.ScopeKey] = string(pref.ValueJson)
	}
	for i, scope := range scopes[1:] {
		raw, ok := values[scope]
		if !ok {
			raw = values[scopes[0]]
		}
		params.Enabled[i], err = governance.Bool(raw)
		if err != nil {
			return err
		}
	}
	data.InApp = true
	params.Visible, err = json.Marshal(data)
	if err != nil {
		return err
	}
	data.InApp = false
	params.Muted, err = json.Marshal(data)
	if err != nil {
		return err
	}
	return q.GovAddAnnouncementMessages(ctx, params)
}

func (s *Service) Sent(ctx context.Context, _ *SentPayload) (res []*SentNotification, err error) {
	defer apiError(&err)
	p, _, err := s.Identity.Authorize(ctx, "notification.sent.read", true)
	if err != nil {
		return nil, err
	}
	rows, err := s.Q.GovSentAnnouncements(ctx, dbgen.GovSentAnnouncementsParams{TenantID: p.TenantID, SenderID: p.Account.ID, DepartmentID: p.Account.DepartmentID})
	if err != nil {
		return nil, err
	}
	res = make([]*SentNotification, 0, len(rows))
	for _, r := range rows {
		res = append(res, &SentNotification{ID: r.ID, Title: r.Title, Markdown: r.Markdown, RecipientCount: int(r.RecipientCount), CreatedAt: governance.Time(r.CreatedAt)})
	}
	if err = s.loadAnnouncementFiles(ctx, p.TenantID, res); err != nil {
		return nil, err
	}
	return res, nil
}
func (s *Service) Attachment(ctx context.Context, payload *AttachmentPayload) (res *FileContent, err error) {
	defer apiError(&err)
	f, ok := s.Logos.(*files.Service)
	if !ok {
		return nil, governance.Problem("unavailable")
	}
	name, mime, data, err := f.NotificationContent(ctx, payload.ID, payload.FileID)
	if err != nil {
		return nil, err
	}
	return &FileContent{Name: name, Mime: mime, Content: data}, nil
}

func (s *Service) loadAnnouncementFiles(ctx context.Context, tenant string, sent []*SentNotification) error {
	if len(sent) == 0 {
		return nil
	}
	ids := make([]int64, len(sent))
	byID := make(map[int64]*SentNotification, len(sent))
	for i, item := range sent {
		ids[i] = item.ID
		byID[item.ID] = item
		item.Attachments = []*NotificationAttachment{}
	}
	rows, err := s.Q.GovAnnouncementFiles(ctx, dbgen.GovAnnouncementFilesParams{TenantID: tenant, Announcements: ids})
	if err != nil {
		return err
	}
	for _, r := range rows {
		item := byID[r.AnnouncementID]
		item.Attachments = append(item.Attachments, &NotificationAttachment{ID: r.ID, Name: r.Name, Mime: r.Mime})
	}
	return nil
}

func (s *Service) Message(ctx context.Context, payload *MessagePayload) (res *InboxMessage, err error) {
	defer apiError(&err)
	p, err := identity.Current(ctx)
	if err != nil {
		return nil, err
	}
	row, err := s.Q.GovInboxMessage(ctx, dbgen.GovInboxMessageParams{TenantID: p.TenantID, RecipientID: p.Account.ID, ID: payload.ID, DepartmentID: p.Account.DepartmentID, TenantBase: p.IdentityBindingID == "", CanReview: p.CanPermanent("temporary:approve")})
	if err != nil {
		return nil, err
	}
	var data eventPayload
	if err = json.Unmarshal(row.Payload, &data); err != nil {
		return nil, err
	}
	if data.Event == "requested" && !p.Can("temporary:approve") {
		return nil, governance.Problem("not_found")
	}
	if data.Attachments == nil {
		data.Attachments = []*NotificationAttachment{}
	}
	return &InboxMessage{ID: row.ID, Title: data.Title, Markdown: data.Markdown, Attachments: data.Attachments, Event: data.Event, RequestID: data.RequestID, ApplicantName: data.ApplicantName, DepartmentName: data.DepartmentName, Status: data.Status, Read: row.ReadAt.Valid, CreatedAt: governance.Time(row.CreatedAt)}, nil
}
