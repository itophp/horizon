package projects

import (
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
)

var textConditions = []string{"eq", "ne", "contains", "notContains"}
var orderConditions = []string{"eq", "ne", "gt", "gte", "lt", "lte"}
var enumConditions = []string{"eq", "ne"}

func projectListFilters() *contracts.Schema {
	return contracts.ListFilters(map[string]contracts.ListFilterRule{
		"keyword":   {Value: contracts.Str(1, 120), Conditions: []string{"contains", "notContains"}},
		"name":      {Value: contracts.Str(1, 120), Conditions: textConditions},
		"code":      {Value: contracts.Str(1, 40), Conditions: textConditions},
		"status":    {Value: contracts.Enum(projectStates...), Conditions: enumConditions},
		"priority":  {Value: contracts.Enum(priorities...), Conditions: enumConditions},
		"taskCount": {Value: contracts.Int(0, 1<<53), Conditions: orderConditions},
		"dueDate":   {Value: &contracts.Schema{Type: "string", Format: "date"}, Conditions: orderConditions},
	})
}

func taskListFilters() *contracts.Schema {
	return contracts.ListFilters(map[string]contracts.ListFilterRule{
		"title":    {Value: contracts.Str(1, 200), Conditions: textConditions},
		"status":   {Value: contracts.Enum(taskStates...), Conditions: enumConditions},
		"priority": {Value: contracts.Enum(priorities...), Conditions: enumConditions},
		"dueDate":  {Value: &contracts.Schema{Type: "string", Format: "date"}, Conditions: orderConditions},
	})
}

func projectFilterFields() []ar.ListFilterField {
	return []ar.ListFilterField{
		{Key: "keyword", LabelKey: "runtime:filters.search", ValueType: "string", Conditions: []string{"contains", "notContains"}, DefaultCondition: "contains", DefaultVisible: true, LegacyQuery: "keyword"},
		{Key: "name", LabelKey: "projects:name", ValueType: "string", Conditions: textConditions, DefaultCondition: "contains"},
		{Key: "code", LabelKey: "projects:code", ValueType: "string", Conditions: textConditions, DefaultCondition: "contains"},
		{Key: "status", LabelKey: "projects:status", ValueType: "enum", Conditions: enumConditions, DefaultCondition: "eq", DefaultVisible: true, LegacyQuery: "status", Options: filterOptions(projectStates, "projects:states.")},
		{Key: "priority", LabelKey: "projects:priority", ValueType: "enum", Conditions: enumConditions, DefaultCondition: "eq", LegacyQuery: "priority", Options: filterOptions(priorities, "projects:priorities.")},
		{Key: "taskCount", LabelKey: "projects:detail.taskTotal", ValueType: "number", Conditions: orderConditions, DefaultCondition: "gte"},
		{Key: "dueDate", LabelKey: "projects:dueDate", ValueType: "date", Conditions: orderConditions, DefaultCondition: "lte"},
	}
}

func taskFilterFields() []ar.ListFilterField {
	return []ar.ListFilterField{
		{Key: "title", LabelKey: "projects:tasks.title", ValueType: "string", Conditions: textConditions, DefaultCondition: "contains", DefaultVisible: true, LegacyQuery: "keyword"},
		{Key: "status", LabelKey: "projects:status", ValueType: "enum", Conditions: enumConditions, DefaultCondition: "eq", DefaultVisible: true, LegacyQuery: "status", Options: filterOptions(taskStates, "projects:tasks.states.")},
		{Key: "priority", LabelKey: "projects:priority", ValueType: "enum", Conditions: enumConditions, DefaultCondition: "eq", Options: filterOptions(priorities, "projects:priorities.")},
		{Key: "dueDate", LabelKey: "projects:dueDate", ValueType: "date", Conditions: orderConditions, DefaultCondition: "lte"},
	}
}

func filterOptions(values []string, labelPrefix string) []ar.ListFilterOption {
	options := make([]ar.ListFilterOption, 0, len(values))
	for _, value := range values {
		options = append(options, ar.ListFilterOption{Value: value, LabelKey: labelPrefix + value})
	}
	return options
}
