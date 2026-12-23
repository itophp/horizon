package app

import (
	"horizon/foundation/ai/configuration"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/system/governance"
	"strings"
)

const aiConfigurationData = "_aiConfiguration"

func activeAISettingsApplication(version string) ar.ApplicationV2 {
	const id = "ai-settings"
	const route = "/ai-settings"
	title, subtitle := "governance:aiSettings.title", "governance:aiSettings.hint"
	editAllowed := permits(configuration.UpdatePermission)
	useSaveCapability := version == "1.0.9" || version == "1.0.10"
	if useSaveCapability {
		editAllowed = permits("ai.config.save")
	}
	save := ar.EventBinding{
		Event: "submit", Action: "invoke", Target: "ai.config.save@1.0.0", When: &editAllowed,
		Payload: objectValue(
			mapping("baseRevision", fieldPath("data."+aiConfigurationData+".revision")),
			mapping("changes", fieldPath("event.changes")),
		),
	}
	separateBindings := version == "1.0.8" || useSaveCapability
	withAgents := version == "1.0.7" || separateBindings
	var tabs []viewProps
	var panels []ar.Node
	for _, tab := range []string{"default", "models", "routes"} {
		tabs = append(tabs, viewProps{"id": tab, "labelKey": "governance:aiSettings.tabs." + tab})
		panel := componentNode(id+"-"+tab, "ai-model-settings", "$"+aiConfigurationData, viewProps{"view": tab}, save)
		componentOf(panel).Bindings = []ar.Mapping{mapping("disabled", operation("not", editAllowed))}
		if tab == "routes" && separateBindings {
			permission := permits("ai.config.agent.bind")
			bindings := componentNode("ai-scene-bindings", "ai-agent-bindings", "$"+aiConfigurationData, viewProps{},
				ar.EventBinding{Event: "bind", Action: "invoke", Target: "ai.config.agent.bind@1.0.0", When: &permission})
			componentOf(bindings).Bindings = []ar.Mapping{mapping("canBind", permission)}
			panels = append(panels, platformTab(tab, panel, bindings))
		} else {
			panels = append(panels, platformTab(tab, panel))
		}
	}
	props, _ := settingsChangeFormProps(func(definition governance.Definition) bool {
		if version == "1.0.1" && governance.IsBailianEmbeddingSetting(definition.Key) {
			return false
		}
		if version != "1.0.1" && strings.HasPrefix(definition.Key, "knowledge.embedding.") &&
			definition.Key != governance.KnowledgeEmbeddingProfileKey {
			return false
		}
		return governance.IsAISetting(definition.Key) && !governance.IsAIModelSetting(definition.Key)
	}, "governance:save")
	general := componentNode("ai-services-editor", "change-list-form", "$"+aiConfigurationData, props, save)
	componentOf(general).Bindings = []ar.Mapping{mapping("disabled", operation("not", editAllowed))}
	if version == "1.0.3" || version == "1.0.4" || version == "1.0.5" || version == "1.0.6" || withAgents {
		for _, field := range props["fields"].([]viewProps) {
			if field["key"] == governance.KnowledgeEmbeddingProfileKey {
				delete(field, "options")
				field["optionRows"] = viewProps{"source": "embeddingModels", "valuePath": "id", "labelPath": "label"}
			}
		}
		componentOf(general).Bindings = append(componentOf(general).Bindings,
			mapping("optionData", objectValue(mapping("embeddingModels", fieldPath("data."+aiConfigurationData+".embeddingModels")))),
		)
	}
	tabs = append(tabs, viewProps{"id": "general", "labelKey": "governance:aiSettings.tabs.general", "icon": "sliders"})
	panels = append(panels, platformTab("general", general))

	providers := []ar.Provider{{
		ID: "ai-configuration", Capability: ar.Ref("ai.config.read"), KeyField: "revision", Pagination: "none",
	}}
	permission := "ai.config.read"
	data := ar.DataSpec{ID: aiConfigurationData, Provider: "ai-configuration", NonBlocking: true}
	if version == "1.0.5" || version == "1.0.6" || withAgents {
		// The platform menu admits either grant. Each tab and provider checks its own.
		permission = ar.AuthenticatedPermission
		modelAllowed := permits("ai.config.read")
		data.EnabledWhen = &modelAllowed
		for i := range tabs {
			tabs[i]["permission"] = "ai.config.read"
			componentOf(panels[i]).Visible = &modelAllowed
		}
		outboundPermission := connectionCapability + "list"
		outboundAllowed := permits(outboundPermission)
		tabs = append(tabs, viewProps{"id": "outbound", "labelKey": outboundPrefix + "title", "icon": "plug", "permission": outboundPermission})
		outboundActive := operation("or", same("query.tab", "outbound"), operation("not", modelAllowed))
		tab := platformTab("outbound", outboundPanel(outboundActive, version == "1.0.6" || withAgents))
		componentOf(tab).Visible = &outboundAllowed
		panels = append(panels, tab)
		providers = append(providers, outboundProviders()...)
	}
	if withAgents {
		publish, bind := permits("ai.config.agent.publish"), permits("ai.config.agent.bind")
		tabs = append(tabs, viewProps{"id": "agents", "labelKey": "governance:aiSettings.tabs.agents", "permission": "ai.config.read"})
		panel := componentNode("ai-agents-editor", "ai-agent-settings", "$"+aiConfigurationData, viewProps{},
			ar.EventBinding{Event: "publish", Action: "invoke", Target: "ai.config.agent.publish@1.0.0", When: &publish},
		)
		componentOf(panel).Bindings = []ar.Mapping{mapping("canPublish", publish)}
		if !separateBindings {
			componentOf(panel).Events = append(componentOf(panel).Events,
				ar.EventBinding{Event: "bind", Action: "invoke", Target: "ai.config.agent.bind@1.0.0", When: &bind})
			componentOf(panel).Bindings = append(componentOf(panel).Bindings, mapping("canBind", bind))
		}
		tab := platformTab("agents", panel)
		modelAllowed := permits("ai.config.read")
		componentOf(tab).Visible = &modelAllowed
		panels = append(panels, tab)
	}
	app := platformPageVersion(id, route, title, subtitle, version, providers, platformTabs(id+"-tabs", viewProps{"param": "tab", "tabs": tabs}, panels...))
	app.Permission, app.Protocol.Permission = permission, permission
	page := &app.Protocol.Pages[0]
	page.Permission = permission
	page.Root.Layout.Props.ClassName = "ai-settings-page"
	page.Root.Layout.Data = []ar.DataSpec{data}
	return app
}
