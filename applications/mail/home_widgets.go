package mail

import (
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	nav "horizon/foundation/system/navigation"
)

func (Plugin) HomeWidgets() []nav.WidgetContribution {
	return []nav.WidgetContribution{{
		HomeWidget: nav.HomeWidget{
			Key: "mail.unread", Version: "1.0.0", ApplicationID: "mail",
			Title:    ar.LocaleMessage{Key: "mail:home.unread", ZhCN: "未读邮件", En: "Unread mail"},
			Renderer: "count", RendererVersion: "1.0", Sizes: []string{"half", "full"}, DefaultSize: "half",
			Order: 10, MenuKey: "mail/mail.inbox",
		},
		Provider: "mail.unread", Capability: ar.Ref("mail.message.unread.count"), Input: contracts.Input{}, Field: "count",
	}}
}
