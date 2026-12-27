package tests

import (
	"sort"

	"horizon/applications/articles"
	"horizon/applications/drive"
	"horizon/foundation/system/files"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

// permissionGroups maps the definition policy groups (the historical
// resource:action codes) to the capability names they cover. Test fixtures
// still request authority by group so a flow that touches several capabilities
// of one module stays readable; the seeding helpers expand the group into the
// exact capability grants the gateway now requires.
// Modules that are not part of the deployed baseline (drive, articles) still
// seed fixtures; their groups are derived from the live definitions at startup
// and merged over the deployment catalog snapshot below.
func init() {
	live := map[string][]string{}
	iam := identity.New(nil, false)
	core := governance.New(nil, iam, governance.Options{})
	for _, entry := range iam.Entries() {
		if p := entry.Definition.Permission; p != "" {
			live[p] = append(live[p], entry.Definition.Name)
		}
	}
	for _, entry := range drive.NewWithFiles(nil, files.New(core)).Entries() {
		if p := entry.Definition.Permission; p != "" {
			live[p] = append(live[p], entry.Definition.Name)
		}
	}
	for _, entry := range articles.New(governance.New(nil, identity.New(nil, false), governance.Options{})).Entries() {
		if p := entry.Definition.Permission; p != "" {
			live[p] = append(live[p], entry.Definition.Name)
		}
	}
	for group, names := range live {
		permissionGroups[group] = names
	}
}

var permissionGroups = map[string][]string{
	"access:manage":           {"identity.audit.configureExport", "identity.binding.approve", "identity.binding.list", "identity.binding.remove", "identity.binding.suspend", "identity.externalReview.decide", "identity.governance.report", "identity.loginMerge.decide", "identity.machine.create", "identity.machine.credential.list", "identity.machine.credential.revoke", "identity.machine.credential.rotate", "identity.membership.invitation.revoke", "identity.membership.list", "identity.membership.restore", "identity.membership.revoke", "identity.membership.setExpiry", "identity.membership.suspend", "identity.policy.check", "identity.policy.draft", "identity.policy.history", "identity.policy.preview", "identity.policy.publish", "identity.policy.rollback", "identity.policy.searchContexts", "identity.policy.simulate", "identity.principal.create", "identity.principal.detail", "identity.principal.disable", "identity.principal.list", "identity.principal.reauthenticate", "identity.principal.restore", "identity.principal.setSecurity", "identity.principal.suspend", "identity.resource.list", "identity.resource.setStatus", "identity.review.configure", "identity.review.decide", "identity.review.list", "identity.review.start", "identity.roleGrant.create", "identity.roleGrant.list", "identity.roleGrant.previewRevoke", "identity.roleGrant.revoke", "identity.tenant.create", "identity.tenant.deactivate", "identity.tenant.list", "identity.tenant.registration.configure", "identity.tenant.registration.read", "identity.tenant.restore"},
	"accounts:create":         {"identity.account.create", "identity.membership.invite"},
	"accounts:delete":         {"identity.account.delete"},
	"accounts:read":           {"identity.accounts.admin.read", "identity.accounts.read"},
	"accounts:security":       {"identity.login.freeze", "identity.login.reauthenticate", "identity.login.restore"},
	"accounts:update":         {"identity.account.update"},
	"aiConfig:read":           {"ai.config.read"},
	"aiConfig:update":         {"ai.config.save"},
	"applications:design":     {"application.runtime.definition.baselines", "application.runtime.definition.contracts", "application.runtime.definition.create", "application.runtime.definition.diff", "application.runtime.definition.discard", "application.runtime.definition.inspect", "application.runtime.definition.preview", "application.runtime.definition.propose", "application.runtime.definition.rebase", "application.runtime.definition.rebase.check", "application.runtime.definition.validate"},
	"applications:manage":     {"application.runtime.application.disable", "application.runtime.application.enable", "application.runtime.definition.publish", "application.runtime.definition.rollback", "application.runtime.installation.disable", "application.runtime.installation.enable", "application.runtime.installation.install", "application.runtime.installation.rollback", "application.runtime.installation.uninstall", "application.runtime.installation.upgrade"},
	"applications:read":       {"application.runtime.definition.get", "application.runtime.definition.history", "application.runtime.definition.list", "application.runtime.installation.check", "application.runtime.installation.get", "application.runtime.installation.list"},
	"assistant:use":           {"application.runtime.ai.analyze", "application.runtime.ai.suggest", "identity.agentDelegation.create", "knowledge.search"},
	"automation:read":         {"automation.run.get", "automation.run.list", "automation.task.get", "automation.task.list"},
	"automation:write":        {"automation.run.now", "automation.task.create", "automation.task.createService", "automation.task.delete", "automation.task.disable", "automation.task.enable", "automation.task.update"},
	"departments:create":      {"identity.department.create"},
	"departments:delete":      {"identity.department.delete"},
	"departments:read":        {"identity.departments.read"},
	"departments:update":      {"identity.department.update"},
	"dictionaries:import":     {"dictionary.import.draft", "dictionary.import.preview"},
	"dictionaries:publish":    {"dictionary.draft.publish"},
	"dictionaries:read":       {"dictionary.detail.read", "dictionary.export.read", "dictionary.list.read"},
	"dictionaries:rollback":   {"dictionary.history.rollback"},
	"dictionaries:update":     {"dictionary.delete", "dictionary.draft.create", "dictionary.override.save"},
	"dictionaries:use":        {"dictionary.options.read"},
	"example-orders:manage":   {"example.order.create"},
	"example-orders:read":     {"example.order.export", "example.order.get", "example.order.list"},
	"example-orders:write":    {"example.order.batchUpdate", "example.order.update"},
	"example:archive":         {"example.record.archive"},
	"example:create":          {"example.record.create"},
	"example:read":            {"example.record.assess", "example.record.get", "example.record.list"},
	"executionPlans:bind":     {"execution.plan.bind"},
	"executionPlans:edit":     {"execution.plan.create"},
	"executionPlans:publish":  {"execution.plan.publish"},
	"executionPlans:read":     {"execution.plan.binding", "execution.plan.history", "execution.plan.inspect", "execution.plan.list", "execution.plan.references"},
	"executionPlans:records":  {"execution.plan.records", "execution.plan.trace"},
	"executionPlans:rollback": {"execution.plan.rollback"},
	"executionPlans:validate": {"execution.plan.preflight", "execution.plan.validate"},
	"files:create":            {"file.upload"},
	"files:delete":            {"file.delete"},
	"files:read":              {"file.content.read", "file.drivers.read", "file.list.read"},
	"knowledge:create":        {"knowledge.create", "knowledge.reindex"},
	"knowledge:delete":        {"knowledge.delete"},
	"knowledge:read":          {"knowledge.list", "knowledge.query", "knowledge.read"},
	"knowledge:update":        {"knowledge.update"},
	"mail:configure":          {"mail.mailbox.connection.test", "mail.mailbox.credential.replace", "mail.mailbox.disable", "mail.mailbox.enable", "mail.mailbox.get", "mail.mailbox.list", "mail.mailbox.onboard", "mail.mailbox.update"},
	"mail:read":               {"mail.attachment.read", "mail.delivery.list", "mail.inbox.recommend", "mail.message.analyze", "mail.message.flag.update", "mail.message.get", "mail.message.list", "mail.message.translate", "mail.message.unread.count"},
	"mail:send":               {"mail.attachment.upload", "mail.delivery.cancel", "mail.delivery.retry", "mail.message.send", "mail.message.suggest-draft"},
	"mail:sync":               {"mail.inbox.imap.sync", "mail.inbox.sync", "mail.outbound.process"},
	"mcp:revoke":              {"mcp.audit.list", "mcp.token.admin_revoke", "mcp.token.revoke", "mcp.token.rotate"},
	"memory:collect":          {"memory.activity.collect"},
	"memory:manage":           {"memory.policy.list", "memory.policy.set"},
	"memory:read":             {"memory.entity.data.get", "memory.entity.data.list", "memory.entity.data.sources", "memory.entity.get", "memory.entity.list", "memory.entity.sources", "memory.event.list", "memory.group.get", "memory.group.list", "memory.group.sources", "memory.item.get", "memory.item.list", "memory.item.sources", "memory.project.data.events", "memory.project.data.get", "memory.project.data.list", "memory.project.data.sources", "memory.project.events", "memory.project.get", "memory.project.list", "memory.project.sources"},
	"memory:replay":           {"memory.ingestion.failures", "memory.ingestion.replay", "memory.ingestion.replay_range"},
	"memory:write":            {"memory.entity.archive", "memory.entity.correct", "memory.entity.create", "memory.entity.data.archive", "memory.entity.data.correct", "memory.entity.data.create", "memory.entity.data.delete", "memory.entity.delete", "memory.group.archive", "memory.group.correct", "memory.group.create", "memory.group.delete", "memory.item.archive", "memory.item.correct", "memory.item.create", "memory.item.delete", "memory.project.archive", "memory.project.correct", "memory.project.create", "memory.project.data.archive", "memory.project.data.correct", "memory.project.data.create", "memory.project.data.delete", "memory.project.delete"},
	"notifications:read":      {"notification.attachment.read", "notification.inbox.mark_read", "notification.message.read"},
	"notifications:retry":     {"notification.delivery.retry"},
	"notifications:send":      {"notification.audience.read", "notification.delivery.read", "notification.preview.read", "notification.send", "notification.sent.read"},
	"notifications:test":      {"notification.smtp.test"},
	"orchestration:cancel":    {"orchestration.workflow.cancel"},
	"orchestration:read":      {"orchestration.workflow.diagram", "orchestration.workflow.get", "orchestration.workflow.list"},
	"orchestration:run":       {"orchestration.workflow.run"},
	"organizations:read":      {"identity.organizations.read"},
	"organizations:update":    {"identity.organization.update"},
	"projects:admin":          {"project.create", "project.import.commit", "project.import.extract"},
	"projects:read":           {"project.get", "project.list", "project.member.list", "project.member.search", "project.plan.get", "project.plan.list", "project.task.get", "project.task.list"},
	"projects:write":          {"project.member.add", "project.member.remove", "project.owner.transfer", "project.plan.create", "project.plan.status.change", "project.plan.update", "project.status.change", "project.task.assign", "project.task.assign.batch", "project.task.brief.record", "project.task.create", "project.task.status.change", "project.task.update", "project.update"},
	"roles:create":            {"identity.role.copy", "identity.role.create"},
	"roles:delete":            {"identity.role.delete"},
	"roles:read":              {"identity.roles.read"},
	"roles:update":            {"identity.role.preview", "identity.role.update"},
	"settings:export":         {"settings.export.read"},
	"settings:publish":        {"settings.draft.publish", "settings.schedule.cancel", "settings.schedule.create"},
	"settings:read":           {"settings.schedule.list", "settings.workspace.read"},
	"settings:rollback":       {"settings.history.rollback"},
	"settings:update":         {"settings.draft.create"},
}

// expandPermissionGroups turns fixture permission arguments into capability
// grants. Kernel meta permissions pass through unchanged; unknown codes are
// kept so a stale fixture fails with the gateway's own rejection, not silently.
func expandPermissionGroups(codes ...string) []string {
	out := make([]string, 0, len(codes))
	for _, code := range codes {
		if group, ok := permissionGroups[code]; ok {
			out = append(out, group...)
			continue
		}
		out = append(out, code)
	}
	sort.Strings(out)
	return out
}
