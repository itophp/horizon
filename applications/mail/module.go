package mail

import (
	"context"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/files"
	"horizon/foundation/system/governance"
)

// Module owns personal and tenant-shared external-mail capabilities. The governance core supplies
// the trusted principal, transaction helper and credential root key; the
// business limits are resolved in the transaction for the current tenant.
type Module struct {
	applications       []Application
	messageApplication Application
	GenerateAgent      func(context.Context, string, string) (string, error)
	*governance.Core
	options Options
	gateway *gateway.Gateway
}

func New(core *governance.Core, options Options) *Module {
	if core == nil {
		core = governance.New(nil, nil, governance.Options{})
	}
	return &Module{Core: core, options: options}
}

func (m *Module) Entries() []registry.Entry {
	personal, shared := mailboxManager{Module: m}, mailboxManager{Module: m, shared: true}
	entries := []registry.Entry{
		{Definition: mailboxListDefinition(), Handler: contracts.Handler{Execute: personal.listMailboxes}},
		{Definition: mailboxGetDefinition(), Handler: contracts.Handler{Execute: m.getMailbox}},
		{Definition: mailboxOnboardDefinition(), Handler: contracts.Handler{ExecuteTx: personal.onboard}},
		{Definition: mailboxUpdateDefinition(), Handler: contracts.Handler{ExecuteTx: personal.updateMailbox}},
		{Definition: credentialReplaceDefinition(), Handler: contracts.Handler{ExecuteTx: personal.replaceCredential}},
		{Definition: mailboxEnableDefinition(), Handler: contracts.Handler{ExecuteTx: personal.enableMailbox}},
		{Definition: mailboxDisableDefinition(), Handler: contracts.Handler{ExecuteTx: personal.disableMailbox}},
		{Definition: connectionTestDefinition(), Handler: contracts.Handler{ExecuteTx: personal.testConnection}},
		{Definition: mailboxOptionsDefinition(), Handler: contracts.Handler{Execute: m.mailboxOptions}},
		{Definition: sharedConfiguration(mailboxListDefinition(), "List shared mailbox configurations"), Handler: contracts.Handler{Execute: shared.listMailboxes}},
		{Definition: sharedConfiguration(mailboxOnboardDefinition(), "Connect a shared mailbox"), Handler: contracts.Handler{ExecuteTx: shared.onboard}},
		{Definition: sharedConfiguration(mailboxUpdateDefinition(), "Edit a shared mailbox"), Handler: contracts.Handler{ExecuteTx: shared.updateMailbox}},
		{Definition: sharedConfiguration(credentialReplaceDefinition(), "Rotate a shared mailbox credential"), Handler: contracts.Handler{ExecuteTx: shared.replaceCredential}},
		{Definition: sharedConfiguration(mailboxEnableDefinition(), "Enable a shared mailbox"), Handler: contracts.Handler{ExecuteTx: shared.enableMailbox}},
		{Definition: sharedConfiguration(mailboxDisableDefinition(), "Disable a shared mailbox"), Handler: contracts.Handler{ExecuteTx: shared.disableMailbox}},
		{Definition: sharedConfiguration(connectionTestDefinition(), "Test a shared mailbox channel"), Handler: contracts.Handler{ExecuteTx: shared.testConnection}},
		{Definition: memberListDefinition(), Handler: contracts.Handler{Execute: m.listMembers}},
		{Definition: memberSearchDefinition(), Handler: contracts.Handler{Execute: m.searchMembers}},
		{Definition: memberSetDefinition(), Handler: contracts.Handler{ExecuteTx: m.setMember}},
		{Definition: messageListDefinition(), Handler: contracts.Handler{Execute: m.listMessages}},
		{Definition: unreadCountDefinition(), Handler: contracts.Handler{Execute: m.unreadCount}},
		{Definition: messageGetDefinition(), Handler: contracts.Handler{Execute: m.getMessage}},
		{Definition: recentAnalysisDefinition(), Handler: contracts.Handler{Execute: m.recommendRecent}},
		{Definition: messageAnalysisDefinition(), Handler: contracts.Handler{Execute: m.analyzeMessage}},
		{Definition: messageTranslationDefinition(), Handler: contracts.Handler{Execute: m.translateMessage}},
		{Definition: messageFlagDefinition(), Handler: contracts.Handler{ExecuteTx: m.updateMessageFlag}},
		{Definition: draftSuggestionDefinition(), Handler: contracts.Handler{Execute: m.suggestDraft}},
		{Definition: messageSendDefinition(), Handler: contracts.Handler{ExecuteTx: m.sendMessage}},
		{Definition: attachmentUploadDefinition(), Handler: contracts.Handler{ExecuteTx: m.uploadAttachment}},
		{Definition: files.WithContentPaging(attachmentReadDefinition()), Handler: contracts.Handler{Execute: m.readAttachment}},
		{Definition: deliveryListDefinition(), Handler: contracts.Handler{Execute: m.listDeliveries}},
		{Definition: deliveryRetryDefinition(), Handler: contracts.Handler{ExecuteTx: m.retryDelivery}},
		{Definition: deliveryCancelDefinition(), Handler: contracts.Handler{ExecuteTx: m.cancelDelivery}},
		{Definition: outboundProcessDefinition(), Handler: contracts.Handler{ExecuteTx: m.processOutbound}},
		{Definition: inboxSyncDefinition(), Handler: contracts.Handler{ExecuteTx: m.syncInbox("pop3")}},
		{Definition: imapInboxSyncDefinition(), Handler: contracts.Handler{ExecuteTx: m.syncInbox("imap")}},
	}
	for i := range entries {
		d := &entries[i].Definition
		// Personal mailbox queries do not resolve shared mailbox IDs.
		// Message submission identifies a delivery, not a message.
		switch d.Name {
		case "mail.mailbox.get", "mail.mailbox.onboard", "mail.mailbox.update", "mail.mailbox.enable", "mail.mailbox.disable",
			"mail.message.get", "mail.message.analyze", "mail.message.translate", "mail.message.flag.update":
			d.ObjectKey = d.Entity
			d.ObjectEvents = d.SuccessEvents
		}
	}
	return entries
}
