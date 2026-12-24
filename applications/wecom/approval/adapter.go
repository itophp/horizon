// Package approval implements Horizon approval delivery using the WeCom API.
package approval

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"horizon/applications/approval/port"
	"horizon/applications/wecom/channel"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"strconv"
	"strings"
)

type Directory struct {
	*channel.Config
	Provider func(*channel.Connection) channel.Provider
}

func (d Directory) ApplicationID() string { return "wecom" }
func (Directory) Installation() string    { return "builtin:wecom" }
func (d Directory) ForOrganization(tenant string, id int64) (port.Connection, error) {
	return d.bind(d.Config.ForOrganization(tenant, id))
}
func (d Directory) ForKey(tenant, key string) (port.Connection, error) {
	return d.bind(d.Config.ForKey(tenant, key))
}
func (d Directory) bind(conn *channel.Connection, err error) (port.Connection, error) {
	if err != nil {
		return nil, err
	}
	var provider channel.Provider = conn
	if d.Provider != nil {
		provider = d.Provider(conn)
	}
	return connection{conn, provider}, nil
}

type connection struct {
	mapping *channel.Connection
	channel.Provider
}

func (v connection) Key() string     { return v.mapping.Key() }
func (v connection) Revision() int64 { return v.mapping.Revision() }

type publication struct {
	channel.Provider
	template channel.Template
	ids      map[string]string
}

func (v connection) Compile(title string, fields []port.Field) (port.Publication, error) {
	template, ids, err := compilePublication(title, fields)
	if err != nil {
		return nil, err
	}
	return publication{v.Provider, template, ids}, nil
}
func (p publication) Publish(ctx context.Context, orgs []int64, reuse string) port.Binding {
	return sendPublication(ctx, p.Provider, p.template, p.ids, orgs, reuse)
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
	return syncProjection(v.mapping.AccountID, raw, expected, owner)
}

type plan struct {
	channel.Provider
	submission channel.Submission
	values     []port.Content
	users      map[int64]string
	dept       int64
	contacts   mappedContacts
}

func (v connection) Prepare(in port.Submission) (port.Plan, error) {
	dept, err := v.mapping.DepartmentID(in.DepartmentID)
	if err != nil {
		return nil, c.Invalid("contractMismatch", "departmentId", "")
	}
	title := []rune(in.Title)
	s := channel.Submission{CreatorID: in.CreatorID, DepartmentID: in.DepartmentID, TemplateID: in.TemplateID, Copies: in.Copies, NotifyType: 2, Summaries: [][]channel.Text{titleText(string(title[:min(20, len(title))]))}}
	ids := append([]int64{in.CreatorID}, in.Copies...)
	for _, node := range in.Nodes {
		ids = append(ids, node.AccountIDs...)
		s.Nodes = append(s.Nodes, channel.Node{Mode: node.Mode, AccountIDs: node.AccountIDs})
	}
	users := make(map[int64]string, len(ids))
	for _, id := range ids {
		uid, err := v.mapping.UserID(id)
		if err != nil {
			return nil, c.Invalid("inactiveParticipant", "nodes", "")
		}
		users[id] = uid
	}
	contacts := mappedContacts{members: map[int64]string{}, departments: map[int64]string{}}
	if err := contacts.resolve(v.mapping, in.Contents); err != nil {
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
		item := channel.Content{ID: f.ID, Control: controls[f.Kind]}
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

// Receiver preserves the original event key across the listener handover.
func Receiver(receive func(context.Context, *gateway.Gateway, string, port.Notice) error) func(context.Context, *gateway.Gateway, *channel.Connection, channel.Notification) error {
	return func(ctx context.Context, gw *gateway.Gateway, conn *channel.Connection, n channel.Notification) error {
		key := fmt.Sprintf("wecom:%x", sha256.Sum256([]byte(conn.Key()+":"+n.EventKey)))
		return receive(ctx, gw, conn.Tenant(), port.Notice{Connection: conn.Key(), Number: n.Number, EventKey: key})
	}
}
