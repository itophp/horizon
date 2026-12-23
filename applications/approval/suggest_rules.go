package approval

// Keep private predicates outside model input and restore them only by stable IDs.
func stripRules(v any) {
	switch x := v.(type) {
	case map[string]any:
		delete(x, "condition")
		delete(x, "requiredWhen")
		delete(x, "requiredHint")
		for _, child := range x {
			stripRules(child)
		}
	case []any:
		for _, child := range x {
			stripRules(child)
		}
	}
}

func restoreRules(original, proposal map[string]any, branch string) bool {
	stripRules(proposal)
	var merge func([]any, []any, string) bool
	merge = func(old, next []any, key string) bool {
		for _, raw := range old {
			item := raw.(map[string]any)
			if key == "id" && branch != "" && item[key] != branch {
				continue
			}
			if key == "nodeId" && item[key] == nil {
				continue
			}
			var target map[string]any
			for _, row := range next {
				candidate := row.(map[string]any)
				if candidate[key] == item[key] {
					if target != nil {
						return false
					}
					target = candidate
				}
			}
			for _, name := range []string{"condition", "requiredWhen", "requiredHint"} {
				if value, ok := item[name]; ok {
					if target == nil || name == "requiredWhen" && target["required"] == true {
						return false
					}
					target[name] = value
				}
			}
			if key == "nodeId" && item["name"] != nil {
				if target == nil {
					return false
				}
				target["name"] = item["name"]
			}
			if key == "id" {
				nodes, _ := target["nodes"].([]any)
				if !merge(item["nodes"].([]any), nodes, "nodeId") {
					return false
				}
			}
		}
		return true
	}
	return (branch != "" || merge(original["fields"].([]any), proposal["fields"].([]any), "key")) && merge(original["branches"].([]any), proposal["branches"].([]any), "id")
}
