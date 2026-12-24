package approval

import (
	"fmt"
	"horizon/applications/approval/port"
	"strings"
)

func applyFormState(fields []any, values map[string]any, ids map[string]string, states map[string]port.FormState, prefix string) []any {
	if len(states) == 0 {
		return fields
	}
	visible := make([]any, 0, len(fields))
	for _, raw := range fields {
		f := raw.(map[string]any)
		key := f["key"].(string)
		state := states[ids[prefix+key]]
		if state.Hidden {
			delete(values, key)
			continue
		}
		if state.Seconds != nil {
			if period, ok := values[key].(map[string]any); ok {
				period["seconds"] = *state.Seconds
			}
		}
		if rows, ok := values[key].([]any); ok && f["type"] == "table" {
			for i, row := range rows {
				if i >= len(state.Rows) {
					break
				}
				cells, _ := row.(map[string]any)
				applyFormState(f["children"].([]any), cells, ids, state.Rows[i], key+".")
			}
		}
		visible = append(visible, raw)
	}
	return visible
}

func (s instanceSnapshot) hiddenFile(path string) bool {
	for key, id := range s.FieldIDs {
		if strings.Contains(key, ".") {
			continue
		}
		state := s.Detail.Form[id]
		base := "values." + key + "["
		if !strings.HasPrefix(path, base) {
			continue
		}
		if state.Hidden {
			return true
		}
		for i, row := range state.Rows {
			for child, childID := range s.FieldIDs {
				column, ok := strings.CutPrefix(child, key+".")
				if ok && row[childID].Hidden && strings.HasPrefix(path, fmt.Sprintf("%s%d].%s[", base, i, column)) {
					return true
				}
			}
		}
	}
	return false
}
