package mail

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/internal/repository/dbgen/maildb"
)

// Application is a trusted deployment contribution, never a request DTO.
// Prefix names the consuming application's independently grantable actions.
// Platform is reserved for built-in services without a runtime installation.
type Application struct {
	Installation, Purpose, Prefix, Mode string
	Platform                            bool
	// Callers are versioned parent capabilities permitted to compose the
	// application's actions through Gateway. IAM still checks the child.
	Callers []string
}

func (a Application) capability(d contracts.Definition, suffix string) contracts.Definition {
	d.Name = a.Prefix + "." + suffix
	d.Executor = "go:" + d.Name
	d.Discovery = contracts.Discovery{}
	return d
}

// ApplicationEntries is called at assembly time, before the catalog and
// workers are started. A binding is selected by installation and purpose.
func (m *Module) ApplicationEntries(a Application) []registry.Entry {
	if a.Installation == "" || a.Purpose == "" || a.Prefix == "" || (a.Mode != "send" && a.Mode != "receive" && a.Mode != "both") {
		panic("incomplete mailbox application declaration")
	}
	a.Callers = slices.Clone(a.Callers)
	if current, found := m.messageOwner(a.Installation, a.Purpose); found {
		if current.Prefix != a.Prefix || current.Mode != a.Mode || current.Platform != a.Platform || !slices.Equal(current.Callers, a.Callers) {
			panic("conflicting mailbox application declarations")
		}
	} else {
		m.applications = append(m.applications, a)
	}
	manager := mailboxManager{Module: m, shared: true, application: a}
	entries := []registry.Entry{
		{Definition: a.configuration(mailboxListDefinition(), "List application mailboxes"), Handler: contracts.Handler{Execute: manager.listMailboxes}},
		{Definition: a.configuration(mailboxOnboardDefinition(), "Connect an application mailbox"), Handler: contracts.Handler{ExecuteTx: manager.onboard}},
		{Definition: a.configuration(mailboxUpdateDefinition(), "Update an application mailbox"), Handler: contracts.Handler{ExecuteTx: manager.updateMailbox}},
		{Definition: a.configuration(credentialReplaceDefinition(), "Rotate an application mailbox credential"), Handler: contracts.Handler{ExecuteTx: manager.replaceCredential}},
		{Definition: a.configuration(connectionTestDefinition(), "Verify an application mailbox channel"), Handler: contracts.Handler{ExecuteTx: manager.testConnection}},
		{Definition: a.configuration(mailboxEnableDefinition(), "Enable an application mailbox"), Handler: contracts.Handler{ExecuteTx: manager.enableMailbox}},
		{Definition: a.configuration(mailboxDisableDefinition(), "Disable an application mailbox"), Handler: contracts.Handler{ExecuteTx: manager.disableMailbox}},
		{Definition: a.bindDefinition(), Handler: contracts.Handler{ExecuteTx: manager.bindMailbox}},
	}
	entries = append(entries, m.applicationMessageEntries(a)...)
	// IAM groups the actions under the consumer. Gateway enforces runtime
	// installation availability in discovery and again under the write lock.
	domain, _, _ := strings.Cut(a.Prefix, ".")
	for i := range entries {
		d := &entries[i].Definition
		d.Domain = domain
		if !a.Platform {
			d.Installation = a.Installation
		}
		entries[i].Handler = a.handler(entries[i].Handler)
	}
	return entries
}

func (a Application) configuration(d contracts.Definition, title string) contracts.Definition {
	suffix := strings.TrimPrefix(d.Name, "mail.mailbox.")
	d = a.capability(sharedConfiguration(d, title), suffix)
	switch suffix {
	case "list":
		item := d.Output.Properties["items"].Items
		item.Properties["bound"] = contracts.Bool()
		item.Required = append(item.Required, "bound")
		d.Entities = []string{"mail_mailbox", "mail_channel", "mail_credential", "mail_application_binding"}
	case "onboard":
		d.Input.Properties["mode"] = contracts.Enum(a.Mode)
		d.Input.Required = slices.DeleteFunc(d.Input.Required, func(k string) bool { return k == "mode" })
	}
	return d
}

func (m *Module) applicationAvailable(ctx context.Context, tx pgx.Tx, tenant string, a Application) error {
	if a.Platform {
		return nil
	}
	q := maildb.New(m.Pool)
	if tx != nil {
		q = maildb.New(tx)
	}
	enabled, err := q.MailApplicationEnabled(ctx, maildb.MailApplicationEnabledParams{TenantID: tenant, PluginID: a.Installation})
	if err != nil {
		return problem(err)
	}
	if !enabled {
		return contracts.Problem("forbidden")
	}
	return nil
}

func (a Application) handler(h contracts.Handler) contracts.Handler {
	check := func(ctx context.Context) error {
		meta, ok := gateway.CurrentInvocation(ctx)
		if !ok {
			return contracts.Problem("forbidden")
		}
		if meta.Origin == contracts.OriginCapability {
			if meta.ParentCapability == "" || !slices.Contains(a.Callers, meta.ParentCapability) {
				return contracts.Problem("forbidden")
			}
		} else if origin := meta.AuthorizationOrigin(); origin != contracts.OriginHumanUI && origin != contracts.OriginAgent {
			return contracts.Problem("forbidden")
		}
		return nil
	}
	if read := h.Execute; read != nil {
		h.Execute = func(ctx context.Context, in contracts.Input) (contracts.Output, error) {
			if err := check(ctx); err != nil {
				return contracts.Output{}, err
			}
			return read(ctx, in)
		}
	}
	if write := h.ExecuteTx; write != nil {
		h.ExecuteTx = func(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
			if err := check(ctx); err != nil {
				return contracts.Output{}, err
			}
			return write(ctx, tx, in)
		}
	}
	return h
}

const bindingChanged = "mail.application.binding.changed"

func (a Application) bindDefinition() contracts.Definition {
	fields := contracts.Object(map[string]*contracts.Schema{"mailboxId": idSchema(), "enabled": contracts.Bool()}, "mailboxId", "enabled")
	d := sharedWrite(a.Prefix+".bind", "Select or remove the application's mailbox", "mail_application_binding", bindingChanged, fields, fields)
	d.Reads = []string{"mail_mailbox", "mail_channel", "mail_application_binding"}
	return d
}

func (m mailboxManager) bindMailbox(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	p, err := principal(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	var input struct {
		MailboxID int64 `json:"mailboxId"`
		Enabled   bool  `json:"enabled"`
	}
	if err = contracts.Bind(in, &input); err != nil {
		return contracts.Output{}, err
	}
	q, a := maildb.New(tx), m.application
	var id int64
	if input.Enabled {
		direction := "send"
		if a.Mode == "receive" {
			direction = "receive"
		}
		id, err = q.BindApplicationMailbox(ctx, maildb.BindApplicationMailboxParams{TenantID: p.TenantID,
			OwnerInstallation: a.Installation, Purpose: a.Purpose, MailboxID: input.MailboxID, Direction: direction})
	} else {
		id, err = q.UnbindApplicationMailbox(ctx, maildb.UnbindApplicationMailboxParams{TenantID: p.TenantID,
			OwnerInstallation: a.Installation, Purpose: a.Purpose, MailboxID: input.MailboxID})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	data := map[string]any{"mailboxId": input.MailboxID, "enabled": input.Enabled}
	return contracts.Output{Data: data, Events: []contracts.Event{mailEvent(bindingChanged, "mail_application_binding", id, data)}}, nil
}
