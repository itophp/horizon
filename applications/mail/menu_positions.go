package mail

import nav "horizon/foundation/system/navigation"

func (Plugin) MenuPositions() map[string]nav.MenuPosition {
	domain := nav.Domain{ID: "collaboration", ZhCN: "办公协同", En: "Collaboration", Icon: "boxes", Workspace: "applications", Order: 10}
	return map[string]nav.MenuPosition{
		"mail/mail.inbox":        domain.Group("mail", "邮件", "Email", 10, true),
		"mail/mail.compose-page": domain.Group("mail", "邮件", "Email", 10, false),
	}
}
