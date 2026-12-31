package hr

import "horizon/foundation/system/navigation"

func (Plugin) MenuPositions() map[string]navigation.MenuPosition {
	domain := navigation.Domain{ID: "hr", ZhCN: "人事", En: "Human resources", Icon: "users", Workspace: "applications", Order: 20}
	overview := domain.Group("overview", "人事概览", "Overview", 10, false)
	people := domain.Group("people", "员工管理", "Employees", 20, false)
	organization := domain.Group("organization", "岗位与职级", "Positions & grades", 30, false)
	pay := domain.Group("pay", "薪酬管理", "Compensation", 40, false)
	performance := domain.Group("performance", "绩效管理", "Performance", 50, false)
	service := domain.Group("service", "员工服务", "Employee services", 60, false)
	return map[string]navigation.MenuPosition{
		"hr/hr.dashboard":               overview,
		"hr/" + reportPage:              overview,
		"hr/" + reminderPage:            overview,
		"hr/" + homePage:                people,
		"hr/hr.staff":                   people,
		"hr/" + temporaryPage:           people,
		"hr/hr.departure":               people,
		"hr/hr.pending":                 people,
		"hr/" + wecomPage:               people,
		"hr/" + agreementPage:           people,
		"hr/" + jobPage:                 organization,
		"hr/" + gradePage:               organization,
		"hr/" + capacityPage:            organization,
		"hr/" + payTypePage:             pay,
		"hr/" + jobPayTypePage:          pay,
		"hr/" + payerPage:               pay,
		"hr/" + payPlanPage:             pay,
		"hr/" + salaryPage:              pay,
		"hr/" + performancePage:         performance,
		"hr/" + performanceTemplatePage: performance,
		"hr/" + reviewsPage:             performance,
		"hr/" + servicePage:             service,
		"hr/" + selfPage:                service,
	}
}
