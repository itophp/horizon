// Package approval implements Horizon approval delivery using the WeCom API.
package approval

import (
	"context"
	"errors"
	"horizon/applications/approval/port"
	"horizon/applications/wecom/channel"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	"horizon/internal/repository/dbgen/identitydb"
	"strconv"
	"strings"
	"time"
)

type Directory struct {
	*channel.Store
	Provider func(*channel.Connection) channel.Provider
}

func (d Directory) ApplicationID() string { return "wecom" }
func (Directory) Installation() string    { return "builtin:wecom" }
func (d Directory) ForOrganizations(ctx context.Context, db dbgen.DBTX, tenant string, ids []int64) (map[int64]port.Connection, string, error) {
	cfg, err := d.Resolve(ctx, db, tenant)
	if err != nil {
		var issue channel.Issue
		if !errors.As(err, &issue) {
			return nil, "", err
		}
		// Only expose the same field identifier as the authorized configuration check.
		actor, err := identity.Current(ctx)
		if err != nil {
			return nil, "", err
		}
		if actor.Can("wecom.configuration.check") {
			return nil, "wecom." + string(issue), nil
		}
		return nil, "configuration", nil
	}
	result := make(map[int64]port.Connection, len(ids))
	for _, id := range ids {
		conn, err := cfg.ForOrganization(tenant, id)
		if errors.Is(err, channel.ErrConnection) {
			continue
		}
		if err != nil {
			return nil, "", err
		}
		result[id] = d.bind(cfg.Timezone(), conn)
	}
	return result, "", nil
}
func (d Directory) ForKey(ctx context.Context, db dbgen.DBTX, tenant, key string) (port.Connection, error) {
	cfg, err := d.Resolve(ctx, db, tenant)
	if err != nil {
		return nil, err
	}
	c, err := cfg.ForKey(tenant, key)
	if err != nil {
		return nil, err
	}
	return d.bind(cfg.Timezone(), c), nil
}
func (d Directory) bind(zone *time.Location, conn *channel.Connection) port.Connection {
	var provider channel.Provider = conn
	if d.Provider != nil {
		provider = d.Provider(conn)
	}
	return connection{zone: zone, mapping: conn, Provider: provider}
}

func (v connection) Timezone() *time.Location { return v.zone }

type connection struct {
	zone    *time.Location
	mapping *channel.Connection
	channel.Provider
}

func (v connection) Key() string     { return v.mapping.Key() }
func (v connection) Revision() int64 { return v.mapping.Revision() }

type publication struct {
	channel.Provider
	template channel.Template
	ids      map[string]string
	existing *port.ExistingForm
}

func (v connection) Compile(title string, fields []port.Field, existing *port.ExistingForm) (port.Publication, error) {
	var previous map[string]string
	if existing != nil {
		previous = existing.FieldIDs
	}
	template, ids, err := compilePublication(title, fields, previous)
	if err != nil {
		return nil, err
	}
	return publication{v.Provider, template, ids, existing}, nil
}
func (p publication) Publish(ctx context.Context, orgs []int64) port.Binding {
	return sendPublication(ctx, p.Provider, p.template, p.ids, orgs, p.existing)
}
func (v connection) ReadDetail(ctx context.Context, number string, expected port.Expected, owner int64) (port.Detail, string, error) {
	raw, err := v.Detail(ctx, number)
	if errors.Is(err, channel.ErrRejected) || errors.Is(err, channel.ErrCredentials) {
		return port.Detail{}, "denied", err
	}
	if err != nil {
		return port.Detail{}, "failed", err
	}
	if raw.Number != number {
		return port.Detail{}, "failed", channel.ErrUnavailable
	}
	accounts := make(map[string]int64, len(expected.Participants))
	for id, uid := range expected.Participants {
		if id <= 0 || uid == "" || accounts[uid] != 0 {
			return port.Detail{}, "denied", channel.ErrRejected
		}
		accounts[uid] = id
	}
	return syncProjection(func(uid string) int64 { return accounts[uid] }, raw, expected, owner)
}

type plan struct {
	channel.Provider
	submission channel.Submission
	values     []port.Content
	users      map[int64]string
	dept       int64
	contacts   mappedContacts
}

func (v connection) ApplicantLinked(ctx context.Context, db dbgen.DBTX, account int64) (bool, error) {
	members, err := identitydb.New(db).WecomApprovalMembers(ctx, identitydb.WecomApprovalMembersParams{TenantID: v.mapping.Tenant(), CorpKey: v.mapping.CorpKey(), AccountIds: []int64{account}})
	return len(members) == 1, err
}

func (v connection) Prepare(ctx context.Context, db dbgen.DBTX, in port.Submission) (port.Plan, error) {
	if v.mapping == nil || db == nil {
		return nil, c.Invalid("approvalIdentityPending", "creatorId", "")
	}
	q := identitydb.New(db)
	tenant, corp := v.mapping.Tenant(), v.mapping.CorpKey()
	rows, err := q.WecomApprovalDepartments(ctx, identitydb.WecomApprovalDepartmentsParams{TenantID: tenant, CorpKey: corp, DepartmentIds: contactReferences("department", []int64{in.DepartmentID}, in.Contents)})
	if err != nil {
		return nil, err
	}
	contacts := mappedContacts{members: map[int64]string{}, departments: map[int64]string{}}
	var dept int64
	for _, r := range rows {
		contacts.departments[r.ID] = strconv.FormatInt(r.ExternalID, 10)
		if r.ID == in.DepartmentID {
			dept = r.ExternalID
		}
	}
	title := []rune(in.Title)
	s := channel.Submission{CreatorID: in.CreatorID, DepartmentID: dept, TemplateID: in.TemplateID, Copies: in.Copies, NotifyType: 2, Summaries: [][]channel.Text{titleText(string(title[:min(20, len(title))]))}}
	ids := append([]int64{in.CreatorID}, in.Copies...)
	for _, node := range in.Nodes {
		ids = append(ids, node.AccountIDs...)
		s.Nodes = append(s.Nodes, channel.Node{Mode: node.Mode, AccountIDs: node.AccountIDs})
	}
	members, err := q.WecomApprovalMembers(ctx, identitydb.WecomApprovalMembersParams{TenantID: tenant, CorpKey: corp, DepartmentID: dept, AccountIds: contactReferences("member", ids, in.Contents)})
	if err != nil {
		return nil, err
	}
	assigned := false
	for _, m := range members {
		contacts.members[m.AccountID] = m.WecomUserid
		if m.AccountID == in.CreatorID {
			assigned = m.Assigned
		}
	}
	if contacts.members[in.CreatorID] == "" {
		return nil, c.Invalid("approvalIdentityPending", "creatorId", "")
	}
	if dept == 0 {
		return nil, c.Invalid("approvalMapping", "departmentId", "department")
	}
	if !assigned {
		return nil, c.Invalid("wecomNotAssigned", "departmentId", "")
	}
	// Only routing participants belong in the detail lookup snapshot.
	users := map[int64]string{}
	for i, id := range ids {
		uid := contacts.members[id]
		if uid == "" {
			if i <= len(in.Copies) {
				return nil, c.Invalid("wecomCopyMissing", "ccAccountIds", "")
			}
			return nil, c.Invalid("wecomApproverMissing", "nodes", "")
		}
		users[id] = uid
	}
	s.Users = users
	if err := contacts.resolve(in.Contents); err != nil {
		return nil, err
	}
	return plan{v.Provider, s, in.Contents, users, dept, contacts}, nil
}
func (p plan) NotifyType() int { return p.submission.NotifyType }
func (p plan) DigestInput() (map[int64]string, int64, any) {
	return p.users, p.dept, p.contacts.encode(p.values)
}
func (m mappedContacts) encode(fields []port.Content) []channel.Content {
	result := make([]channel.Content, 0, len(fields))
	for _, f := range fields {
		item := channel.Content{ID: f.ID, Control: channel.ControlType(f.Kind)}
		value := channel.Value{Text: f.Text, Number: f.Number, Money: f.Money}
		if len(f.Choices) > 0 {
			value.Selector = &channel.Selector{Type: f.Kind}
			for _, key := range f.Choices {
				value.Selector.Options = append(value.Selector.Options, channel.Option{Key: key})
			}
		}
		if !f.Date.IsZero() {
			precision := "day"
			if f.Kind == "datetime" {
				precision = "hour"
			}
			value.Date = &channel.Date{Type: precision, Timestamp: strconv.FormatInt(f.Date.Unix(), 10)}
		}
		for _, file := range f.Files {
			value.Files = append(value.Files, channel.File{ID: file.ID})
		}
		for _, row := range f.Rows {
			value.Rows = append(value.Rows, channel.Row{List: m.encode(row)})
		}
		m.extended(f, &value)
		item.Value = value
		result = append(result, item)
	}
	return result
}
func (p plan) Submit(ctx context.Context) (string, string, string) {
	p.submission.Contents = p.contacts.encode(p.values)
	n, err := p.Provider.Submit(ctx, p.submission)
	switch {
	case err == nil && strings.TrimSpace(n) != "":
		return n, "accepted", ""
	case errors.Is(err, channel.ErrRejected):
		return "", "failed", "rejected"
	case errors.Is(err, channel.ErrCredentials):
		return "", "failed", "credentials"
	case errors.Is(err, channel.ErrRateLimited):
		return "", "failed", "rate_limited"
	case errors.Is(err, channel.ErrUnavailable):
		return "", "failed", "unavailable"
	default:
		return "", "unknown", "unknown"
	}
}
