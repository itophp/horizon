package projects

import "horizon/foundation/system/navigation"

func (Plugin) MenuPositions() map[string]navigation.MenuPosition {
	domain := navigation.Domain{ID: "collaboration", ZhCN: "办公协同", En: "Collaboration", Icon: "boxes", Workspace: "applications", Order: 10}
	return map[string]navigation.MenuPosition{
		"projects/project.list": domain.Group("projects", "项目管理", "Project management", 20, true),
	}
}
