package projects

import (
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/navigation"
)

func (Plugin) HomeWidgets() []navigation.WidgetContribution {
	return []navigation.WidgetContribution{{
		HomeWidget: navigation.HomeWidget{
			Key: "projects.mine", Version: "1.0.0", ApplicationID: "projects",
			Title:    ar.LocaleMessage{Key: "projects:home.mine", ZhCN: "我参与的项目", En: "My projects"},
			Renderer: "list", RendererVersion: "1.0", Sizes: []string{"half", "full"}, DefaultSize: "half",
			Order: 20, MenuKey: "projects/project.list",
		},
		Provider: "projects", Capability: ar.Ref("project.list"), Input: contracts.Input{"page": 1, "pageSize": 5},
		Field: "items", TitleField: "name", StatusField: "status", DueDateField: "dueDate",
	}}
}
