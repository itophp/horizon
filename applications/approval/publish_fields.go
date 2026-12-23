package approval

import (
	"horizon/applications/approval/port"
	c "horizon/foundation/kernel/capability/contracts"
	"strings"
)

type publishedField = port.Field

func validateFields(fields []publishedField) (map[string]string, error) {
	ids := map[string]string{}
	var build func([]publishedField, string) (map[string]string, error)
	build = func(rows []publishedField, prefix string) (map[string]string, error) {

		roles := map[string]bool{}
		for _, r := range rows {
			path := prefix + r.Key
			switch r.Type {
			case "single", "multi", "textarea", "text", "number", "money", "file", "date", "table":
			default:
				return nil, c.Invalid("approvalControl", "design.fields", r.Type)
			}
			if strings.TrimSpace(r.Key) == "" || strings.Contains(r.Key, ".") || strings.TrimSpace(r.Label) == "" || ids[path] != "" || r.Key == "rowId" {
				return nil, c.Invalid("approvalField", "design.fields", "")
			}
			if r.CalcRole != "" {
				if roles[r.CalcRole] || prefix == "" || r.CalcRole == "quantity" && r.Type != "number" || r.CalcRole == "unitPrice" && r.Type != "money" {
					return nil, c.Invalid("approvalField", "design.fields", "")
				}
				roles[r.CalcRole] = true
			}
			ids[path] = path
			if r.Type == "single" || r.Type == "multi" {
				seen := map[string]bool{}
				if len(r.Options) == 0 {
					return nil, c.Invalid("approvalOptions", "design.fields", path)
				}
				for _, o := range r.Options {
					if strings.TrimSpace(o.Key) == "" || strings.TrimSpace(o.Label) == "" || seen[o.Key] {
						return nil, c.Invalid("approvalOptions", "design.fields", path)
					}
					seen[o.Key] = true
				}
			}
			if r.Type == "table" {
				if prefix != "" || len(r.Children) == 0 {
					return nil, c.Invalid("approvalField", "design.fields", "")
				}
				var err error
				_, err = build(r.Children, path+".")
				if err != nil {
					return nil, err
				}
			}
		}
		return ids, nil
	}
	return build(fields, "")
}
