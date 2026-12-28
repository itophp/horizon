package mail

import (
	"strings"

	"horizon/foundation/kernel/capability/contracts"
)

const (
	memberChanged = "mail.shared.member.changed"
)

// Use separate authorities for tenant configuration. Existing personal grants
// must not allow administering shared credentials or granting mailbox access.
func sharedConfiguration(d contracts.Definition, title string) contracts.Definition {
	d.Name = strings.Replace(d.Name, "mail.mailbox.", "mail.shared.", 1)
	d.Executor = "go:" + d.Name
	d.Title, d.Description = title, title+" in the current tenant."
	d.Discovery = contracts.Discovery{}
	switch d.Name {
	case "mail.shared.credential.replace":
		d.Entities = append(d.Entities, "mail_mailbox")
	case "mail.shared.list":
		item := d.Output.Properties["items"].Items
		item.Properties["mode"] = contracts.Enum("receive", "send", "both")
		item.Required = append(item.Required, "mode")
	case "mail.shared.onboard", "mail.shared.update":
		// Only configured directions participate. The executor validates the
		// corresponding fields against mode (or the stored channels on edit).
		delete(d.Input.Properties, "defaultSend")
		d.Input.Required = []string{"name", "emailAddress"}
		if d.Name == "mail.shared.onboard" {
			d.Input.Properties["mode"] = contracts.Enum("receive", "send", "both")
			d.Input.Required = append(d.Input.Required, "password", "mode")
			d.Loggable = append(d.Loggable, "mode")
			d.SecureInputFields = nil // confidential input stays out of model forms
		} else {
			d.Input.Required = append(d.Input.Required, "id", "revision")
		}
	}
	return d
}

func sharedRead(name, title, entity string, input, item *contracts.Schema) contracts.Definition {
	return contracts.Definition{
		Name: name, Version: version, Title: title, Description: title + " in the current tenant.",
		Layer: contracts.LayerAtomic, Kind: contracts.KindSQL, Domain: "mail", Entity: entity,
		Permission: "mail:configure", Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto,
		ReadOnly: true, TransientResult: true, Executor: "go:" + name, Tags: []string{"mail", "read"},
		Input: input, Output: contracts.Object(map[string]*contracts.Schema{
			"items": {Type: "array", Items: item},
		}, "items"),
	}
}

func mailboxOptionsDefinition() contracts.Definition {
	item := contracts.Object(map[string]*contracts.Schema{
		"id": idSchema(), "name": contracts.Str(1, 120), "emailAddress": contracts.Str(3, 254),
		"defaultSend": contracts.Bool(), "status": contracts.Enum(mailboxStatuses...), "shared": contracts.Bool(),
		"canRead": contracts.Bool(), "canReadSent": contracts.Bool(), "canSend": contracts.Bool(), "canDownload": contracts.Bool(),
	}, "id", "name", "emailAddress", "defaultSend", "status", "shared", "canRead", "canReadSent", "canSend", "canDownload")
	d := sharedRead("mail.mailbox.options", "List the caller's available mailbox identities", "mail_mailbox",
		contracts.Object(map[string]*contracts.Schema{"query": contracts.Str(0, 254)}), item)
	d.Entities = []string{"mail_mailbox", "mail_mailbox_member", "mail_channel"}
	d.Permission = ""
	d.Authorization = contracts.AuthorizationAuthenticated
	d.Tags = append(d.Tags, contracts.AuthenticatedProviderTag)
	return d
}

func memberSearchDefinition() contracts.Definition {
	return sharedRead("mail.shared.member.search", "Find accounts for shared mailbox access", "account",
		contracts.Object(map[string]*contracts.Schema{"query": contracts.Str(0, 254)}, "query"),
		contracts.Object(map[string]*contracts.Schema{"accountId": idSchema(), "username": contracts.Str(1, 254)}, "accountId", "username"))
}

func memberSchema() *contracts.Schema {
	return contracts.Object(map[string]*contracts.Schema{
		"accountId": idSchema(), "canRead": contracts.Bool(), "canDownload": contracts.Bool(), "canSend": contracts.Bool(), "canReadSent": contracts.Bool(),
	}, "accountId", "canRead", "canDownload", "canSend", "canReadSent")
}

func memberListDefinition() contracts.Definition {
	item := memberSchema()
	item.Properties["username"] = contracts.Str(1, 254)
	item.Required = append(item.Required, "username")
	return sharedRead("mail.shared.member.list", "List shared mailbox members", "mail_mailbox_member",
		contracts.Object(map[string]*contracts.Schema{"mailboxId": idSchema()}, "mailboxId"), item)
}

func sharedWrite(name, title, entity, event string, input, output *contracts.Schema) contracts.Definition {
	return contracts.Definition{
		Name: name, Version: version, Title: title, Description: title + " in the current tenant.",
		Layer: contracts.LayerAtomic, Kind: contracts.KindSQL, Domain: "mail", Entity: entity,
		Permission: "mail:configure", Risk: contracts.RiskHigh, Approval: contracts.ApprovalConfirm,
		Idempotency: contracts.Idempotency{Required: true, Scope: "tenant+operation+key"},
		Executor:    "go:" + name, Tags: []string{"mail", "write"}, SuccessEvents: []string{event},
		Input: input, Output: output, Loggable: input.Required,
	}
}

func memberSetDefinition() contracts.Definition {
	input := memberSchema()
	input.Properties["mailboxId"] = idSchema()
	input.Required = append(input.Required, "mailboxId")
	d := sharedWrite("mail.shared.member.set", "Grant or revoke shared mailbox access", "mail_mailbox_member", memberChanged, input,
		contracts.Object(map[string]*contracts.Schema{"mailboxId": idSchema(), "accountId": idSchema()}, "mailboxId", "accountId"))
	d.Reads = []string{"mail_mailbox_member", "mail_mailbox", "account"}
	return d
}
