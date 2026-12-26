package approval

import (
	"encoding/json"
	"strings"

	c "horizon/foundation/kernel/capability/contracts"
)

// The selection belongs to the local template version. Never send it to
// the approval channel or infer it from the first fields of an older design.
func validateSummaryFields(design map[string]any) error {
	keys, _ := design["summaryFields"].([]any)
	if len(keys) == 0 {
		return nil
	}
	eligible := map[string]bool{}
	for _, raw := range design["fields"].([]any) {
		field := raw.(map[string]any)
		key := field["key"].(string)
		_, duplicate := eligible[key]
		switch field["type"] {
		case "text", "textarea", "number", "money", "date", "datetime", "single", "multi",
			"duration", "vacation", "business_trip", "out", "overtime":
			eligible[key] = !duplicate
		default:
			eligible[key] = false
		}
	}
	for _, raw := range keys {
		key := raw.(string)
		if strings.TrimSpace(key) == "" || !eligible[key] {
			return c.Invalid("contractMismatch", "design.summaryFields", "")
		}
		delete(eligible, key)
	}
	return nil
}

func approvalSummary(designJSON []byte, s instanceSnapshot) ([]map[string]any, error) {
	var design struct {
		SummaryFields []string
		Fields        []applyField
	}
	if err := json.Unmarshal(designJSON, &design); err != nil {
		return nil, err
	}
	result := make([]map[string]any, 0, len(design.SummaryFields))
	if len(design.SummaryFields) == 0 {
		return result, nil
	}
	selected := make(map[string]bool, len(design.SummaryFields))
	for _, key := range design.SummaryFields {
		selected[key] = true
	}
	for _, field := range design.Fields {
		if !selected[field.Key] || s.Detail.Form[s.FieldIDs[field.Key]].Hidden {
			continue
		}
		value := summaryValue(field, s.Values[field.Key], s.Vacations)
		if value != "" {
			result = append(result, map[string]any{"label": field.Label, "value": value})
		}
	}
	return result, nil
}

func summaryValue(field applyField, raw any, vacations []option) string {
	label := func(options []option, key any) string {
		for _, item := range options {
			if item.Key == key {
				return item.Label
			}
		}
		return ""
	}
	date := func(raw any) string {
		value, _ := raw.(string)
		return strings.Replace(value, "T", " ", 1)
	}
	switch field.Type {
	case "text", "textarea":
		value, _ := raw.(string)
		return strings.TrimSpace(value)
	case "number", "money":
		value, _, _ := applyDecimal(raw, field.Type == "money")
		return value
	case "date", "datetime":
		return date(raw)
	case "single":
		return label(field.Options, raw)
	case "multi":
		items, _ := raw.([]any)
		names := make([]string, 0, len(items))
		for _, key := range items {
			if name := label(field.Options, key); name != "" {
				names = append(names, name)
			}
		}
		return strings.Join(names, " · ")
	case "duration", "vacation", "business_trip", "out", "overtime":
		period, _ := raw.(map[string]any)
		begin, end := date(period["begin"]), date(period["end"])
		if begin == "" || end == "" {
			return ""
		}
		value := begin + " – " + end
		if field.Type == "vacation" {
			if name := label(vacations, period["leaveKey"]); name != "" {
				return name + " · " + value
			}
		}
		return value
	}
	return ""
}
