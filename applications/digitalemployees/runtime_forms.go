package digitalemployees

import (
	"maps"
	"slices"

	ar "horizon/foundation/kernel/applicationruntime"
)

func textField(name string, limit int) ar.FieldV2 {
	component := "string"
	if limit > 120 {
		component = "textarea"
	}
	return ar.FieldV2{Name: name, LabelKey: runtimeKey + "field." + name, Type: "string", Component: component, ComponentVersion: "2.0", Required: true, MinLength: 1, MaxLength: limit}
}

func sourceField() ar.FieldV2 {
	return ar.FieldV2{Name: "source", LabelKey: runtimeKey + "field.source", Type: "enum", Component: "enum", ComponentVersion: "2.0", Required: true,
		Enum: []string{"mail", "order"}, ValueLabelPrefix: runtimeKey + "sourceLabels."}
}

func commandFor(action string, fields []ar.FieldV2, input ...ar.Mapping) ar.Command {
	for _, field := range fields {
		input = append(input, ar.Bind(field.Name, "form."+field.Name))
	}
	return ar.Command{ActionType: "capability", Capability: ar.Ref(runtimeAction + action), Fields: fields, Input: input}
}

// The trial is limited to manually entered profiles and synthetic facts. No
// form fields or role details are forwarded to a model.
func employeeForm() ar.FormV2 {
	fields := []ar.FieldV2{textField("name", 100), textField("role", 100), textField("owner", 100), textField("scope", 500)}
	return ar.Canonical(ar.FormV2{
		ID: "employee.form", LabelKey: runtimeKey + "employee.title", Tags: []string{"employees"},
		Create: commandFor("employee.create", fields),
		Edit:   commandFor("employee.update", fields, ar.Bind("id", "record.id"), ar.Bind("revision", "record.revision")),
	})
}

func dutyForm() ar.FormV2 {
	agent := textField("agentRef", 100)
	agent.Required, agent.MinLength = false, 0
	agent.Display = "agentVersion"
	fields := []ar.FieldV2{sourceField(), textField("goal", 500), textField("criteria", 500), agent}
	return ar.Canonical(ar.FormV2{
		ID: "duty.form", LabelKey: runtimeKey + "duty.publish", Tags: []string{"duties"},
		Create: commandFor("duty.publish", fields, ar.Bind("employeeId", "record.id")),
	})
}

func approvalForm() ar.FormV2 {
	goal := textField("goal", 500)
	goal.ReadOnly = true
	return ar.Canonical(ar.FormV2{
		ID: "automation.approve.form", LabelKey: runtimeKey + "automation.approve", Tags: []string{"duties"},
		Edit: ar.Command{ActionType: "capability", Capability: ar.Ref(runtimeAction + "automation.approve"),
			Fields: []ar.FieldV2{goal}, Input: []ar.Mapping{ar.Bind("id", "record.id")}},
	})
}

func decisionForm(action string) ar.FormV2 {
	note := textField("note", 500)
	note.Required, note.MinLength = false, 0
	return ar.Canonical(ar.FormV2{
		ID: "task." + action + ".form", LabelKey: runtimeKey + "task." + action, Tags: []string{"tasks"},
		Edit: commandFor("task."+action, []ar.FieldV2{note}, ar.Bind("id", "record.id"), ar.Bind("revision", "record.revision")),
	})
}

func decisionDialog(action string) map[string]any {
	label := runtimeKey + "task." + action
	return map[string]any{"titleKey": label, "descriptionKey": label + "Hint", "submitKey": label, "reloadOnConflict": true}
}

func sampleField(name, source string, options []string) ar.FieldV2 {
	return ar.FieldV2{
		Name: name, LabelKey: runtimeKey + "field.sample", Type: "enum", Component: "enum", ComponentVersion: "2.0",
		Enum: options, ValueLabelPrefix: runtimeKey + "samples.", Required: true,
		VisibleWhen: ar.Condition("eq", ar.Path("form.source"), ar.Literal(`"`+source+`"`)),
	}
}

func signalForm() ar.FormV2 {
	source := sourceField()
	source.ReadOnly = true
	labels := func(name string) ar.FieldV2 {
		return ar.FieldV2{Name: name, LabelKey: runtimeKey + "signal." + name, Type: "datetime", Component: "datetime", ComponentVersion: "2.0", Required: true}
	}
	order := ar.Condition("eq", ar.Path("form.source"), ar.Literal(`"order"`))
	review := labels("reviewAt")
	review.VisibleWhen = ar.Condition("and", order,
		ar.Condition("not", ar.Condition("eq", ar.Path("form.orderSample"), ar.Literal(`"F03"`))))
	return ar.Canonical(ar.FormV2{
		ID: "signal.form", LabelKey: runtimeKey + "signal.title", Tags: []string{"items", "records"},
		Edit: ar.Command{
			ActionType: "capability", Capability: ar.Ref(runtimeAction + "signal.receive"),
			Fields: []ar.FieldV2{
				source, textField("eventKey", 120), textField("objectRef", 120),
				sampleField("mailSample", "mail", slices.Sorted(maps.Keys(mailSamples))),
				sampleField("orderSample", "order", slices.Sorted(maps.Keys(orderSamples))),
				labels("observedAt"), review,
			},
			Input: []ar.Mapping{
				ar.Bind("id", "record.id"), ar.Bind("eventKey", "form.eventKey"), ar.Bind("objectRef", "form.objectRef"),
				{Target: "sample", Value: ar.Condition("if", order, ar.Path("form.orderSample"), ar.Path("form.mailSample"))},
				ar.Bind("observedAt", "form.observedAt"),
				{Target: "reviewAt", Value: ar.Condition("if", review.VisibleWhen, ar.Path("form.reviewAt"), ar.Literal(`""`))},
			},
		},
	})
}
