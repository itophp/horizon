package attendance

import "horizon/foundation/system/navigation"

func (Plugin) MenuPositions() map[string]navigation.MenuPosition {
	domain := navigation.Domain{ID: "hr", ZhCN: "人事", En: "Human resources", Icon: "users", Workspace: "applications", Order: 20}
	group := domain.Group("attendance", "考勤", "Attendance", 35, false)
	return map[string]navigation.MenuPosition{
		"attendance/attendance.self":      group,
		"attendance/attendance.workbench": group,
		"attendance/attendance.settings":  group,

		// Additional menu entries for installations pinned to 1.0.0.
		"attendance/attendance.requests":    group,
		"attendance/attendance.mine":        group,
		"attendance/attendance.records":     group,
		"attendance/attendance.device":      group,
		"attendance/attendance.wecom":       group,
		"attendance/attendance.monthly":     group,
		"attendance/attendance.hourly":      group,
		"attendance/attendance.period":      group,
		"attendance/attendance.calendar":    group,
		"attendance/attendance.monthlyRule": group,
		"attendance/attendance.hourlyRule":  group,
	}
}
