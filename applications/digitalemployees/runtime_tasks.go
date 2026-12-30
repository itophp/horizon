package digitalemployees

import ar "horizon/foundation/kernel/applicationruntime"

func taskTable() ar.ComponentSpec {
	state := ar.Path("record.state")
	available := ar.Path("record.available")
	open := ar.Condition("eq", state, ar.Literal(`"open"`))
	held := ar.Condition("eq", state, ar.Literal(`"held"`))
	ready := ar.Condition("and", available, ar.Condition("or", open, held))
	intake := ar.Condition("eq", ar.Path("record.kind"), ar.Literal(`"intake"`))
	customer := ar.Condition("eq", ar.Path("record.kind"), ar.Literal(`"customer"`))
	modify := func(action string) ar.EventBinding {
		return ar.EventBinding{Event: action, Action: "invoke", Target: runtimeAction + "task." + action + "@1.0.0",
			Payload: ar.Expression{Kind: "object", Fields: []ar.Mapping{ar.Bind("id", "event.id"), ar.Bind("revision", "event.revision")}}}
	}
	options := []map[string]any{{"value": "all", "labelKey": runtimeKey + "task.all"}}
	for _, value := range taskStates {
		options = append(options, map[string]any{"value": value, "labelKey": runtimeKey + "stateLabels." + value})
	}
	return ar.ComponentSpec{
		Props: map[string]any{
			"tabs": map[string]any{"param": "state", "field": "state", "options": options},
			"columns": []map[string]any{
				{"name": "id", "labelKey": runtimeKey + "field.taskId", "display": "mono"},
				column("objectRef", "mono"), column("kind", "enumBadge"), column("state", "enumBadge"), column("part", "enumBadge"),
				column("employeeName", ""), column("mine", "yesno"),
				{"name": "automatic", "labelKey": runtimeKey + "field.queued", "display": "yesno"},
				column("note", ""), column("receiptId", "mono"),
				{"name": "sample", "labelKey": runtimeKey + "field.sample", "display": "enumBadge", "valueLabelPrefix": runtimeKey + "samples."},
				column("parentId", "mono"), column("itemId", "mono"), column("dutyId", "mono"), column("version", ""),
				column("eventKey", "mono"), column("createdAt", "date"),
			},
			"forms": map[string]any{"edit": decisionForm("complete"), "access": decisionForm("decline")},
			"dialogTitles": map[string]any{
				"edit": decisionDialog("complete"), "access": decisionDialog("decline"),
			},
			"rowActions": []map[string]any{
				{"labelKey": runtimeKey + "task.take", "icon": "users", "permission": runtimeAction + "task.take", "mode": "event", "event": "take", "when": ar.Condition("and", available, open)},
				{"labelKey": runtimeKey + "task.release", "icon": "refresh", "permission": runtimeAction + "task.release", "mode": "event", "event": "release", "when": ar.Condition("and", available, held, ar.Path("record.mine"))},
				{"labelKey": runtimeKey + "task.file", "icon": "file", "permission": runtimeAction + "task.file", "mode": "event", "event": "file", "when": ar.Condition("and", ready, intake)},
				{"labelKey": runtimeKey + "task.targets", "icon": "network", "permission": runtimeAction + "task.targets", "requirePermissions": []string{runtimeAction + "task.forward"}, "mode": "event", "event": "targets", "when": ar.Condition("and", ready, customer)},
				{"labelKey": runtimeKey + "task.complete", "icon": "check", "permission": runtimeAction + "task.complete", "mode": "edit", "when": ar.Condition("and", ready, ar.Condition("not", intake))},
				{"labelKey": runtimeKey + "task.decline", "icon": "reject", "permission": runtimeAction + "task.decline", "mode": "access", "when": ready},
			},
		},
		Events: []ar.EventBinding{
			modify("take"), modify("release"), modify("file"),
			{Event: "targets", Action: "navigate", Target: "targets.list",
				Payload: ar.Expression{Kind: "object", Fields: []ar.Mapping{ar.Bind("id", "event.id"), ar.Bind("revision", "event.revision")}}},
		},
	}
}

func targetTable() ar.ComponentSpec {
	return ar.ComponentSpec{
		Props: map[string]any{
			"serverSearch": true, "searchParam": "keyword",
			"columns": []map[string]any{
				column("employeeName", ""), column("goal", ""), column("version", ""),
				{"name": "id", "labelKey": runtimeKey + "field.dutyId", "display": "mono"}, column("taskId", "mono"),
			},
			"rowActions": []map[string]any{
				{"labelKey": runtimeKey + "task.forward", "icon": "network", "permission": runtimeAction + "task.forward", "mode": "event", "event": "forward"},
			},
		},
		Events: []ar.EventBinding{
			// Keep the revision the operator opened. A later search may already
			// reflect a different decision on the same task.
			{Event: "forward", Action: "invoke", Target: runtimeAction + "task.forward@1.0.0",
				Payload: ar.Expression{Kind: "object", Fields: []ar.Mapping{
					ar.Bind("id", "route.id"), ar.Bind("revision", "route.revision"), ar.Bind("targetDutyId", "event.id"),
				}}},
			{Event: "forward", Action: "navigate", Target: "task.list"},
		},
	}
}

func receiptTable() ar.ComponentSpec {
	return ar.ComponentSpec{Props: map[string]any{
		"columns": []map[string]any{
			{"name": "id", "labelKey": runtimeKey + "field.receiptId", "display": "mono"},
			column("objectRef", "mono"), column("part", "enumBadge"), column("automatic", "enumBadge"),
			column("taskId", "mono"), column("sample", "mono"), column("eventKey", "mono"), column("createdAt", "date"),
		},
	}}
}
