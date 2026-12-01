package app

import ar "horizon/foundation/kernel/applicationruntime"

func aiUsageApplication() ar.ApplicationV2 {
	const permission = "ai.usage.summary"
	app := platformPageVersion("ai-usage", "/ai/usage", "ai:usage.title", "", "1.0.0", nil,
		componentNode("ai-usage-dashboard", "ai-usage-dashboard", "", viewProps{}))
	app.Permission, app.Protocol.Permission = permission, permission
	app.Protocol.Pages[0].Permission = permission
	app.Protocol.Navigation = []ar.Navigation{{PageID: app.Protocol.Pages[0].ID, LabelKey: "ai:usage.title", Icon: "dashboard"}}
	return app
}
