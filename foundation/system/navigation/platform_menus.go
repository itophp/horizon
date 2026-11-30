package navigation

// PlatformMenu declares a sidebar destination that does not publish a Runtime navigation item.
type PlatformMenu struct {
	Key                 string   `json:"key"`
	Route               string   `json:"route"`
	LabelKey            string   `json:"labelKey"`
	Icon                string   `json:"icon"`
	Permissions         []string `json:"permissions"`
	RequiresRuntimePage bool     `json:"requiresRuntimePage"`
}

// PlatformMenus is shared by the menu projection and the generated browser catalog.
func PlatformMenus() []PlatformMenu {
	return []PlatformMenu{
		{Key: "platform/applications", Route: "/applications", LabelKey: "runtime:applications", Icon: "network", Permissions: []string{"application.runtime.installation.list"}},
		{Key: "platform/ai", Route: "/ai", LabelKey: "ai:nav", Icon: "sparkles", Permissions: []string{"assistant:use"}},
		{Key: "platform/knowledge", Route: "/knowledge", LabelKey: "knowledge:nav", Icon: "book-open", Permissions: []string{"knowledge.query"}},
		{Key: "platform/ai-settings", Route: "/ai-settings", LabelKey: "governance:aiSettings.title", Icon: "sliders", Permissions: []string{"ai.config.read", "mcp.connection.list"}, RequiresRuntimePage: true},
		{Key: "platform/settings", Route: "/settings", LabelKey: "governance:settings", Icon: "settings", Permissions: []string{"settings.workspace.read", "dictionary.list.read"}, RequiresRuntimePage: true},
	}
}
