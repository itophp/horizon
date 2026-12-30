package approval

import (
	"encoding/json"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"

	"horizon/applications/approval/port"
	"horizon/applications/approval/routing"
	c "horizon/foundation/kernel/capability/contracts"
)

// The publication owns the field keys and their channel identifiers. The client
// supplies values only, including stable row IDs for repeating table entries.
type option = port.Option
type applyField struct {
	Options                          []option
	RequiredWhen                     *routing.Rule `json:"requiredWhen,omitempty"`
	Key, Type, Label, CalcRole, Unit string
	Expression                       string
	Multiple                         bool
	Required                         bool
	Children                         []applyField
}
type applyDesign struct {
	TemplateCode, Title string
	Fields              []applyField
	Branches            []routing.Branch
}
type applyFile struct {
	ID       int64
	Path     string
	FieldKey string
	Label    string
	Image    bool
	Dest     *port.File
}
type applyEncoding struct {
	ids                  map[string]string
	zone                 *time.Location
	complete, simulation bool
	files                []applyFile
	computed             map[string]any
	amount               big.Rat
}

func applyDecimal(raw any, money bool) (string, *big.Rat, bool) {
	s, ok := raw.(string)
	if !ok && !money {
		switch n := raw.(type) {
		case float64:
			s = strconv.FormatFloat(n, 'f', -1, 64)
		case json.Number:
			s = n.String()
		case int:
			s = strconv.Itoa(n)
		case int64:
			s = strconv.FormatInt(n, 10)
		}
	}
	if !routing.Decimal.MatchString(s) {
		return "", nil, false
	}
	v, ok := new(big.Rat).SetString(s)
	return s, v, ok
}

func (e *applyEncoding) total() string {
	// Pad to two places for purchase totals without rounding away valid precision.
	scale := 2
	for v := new(big.Rat).Mul(&e.amount, big.NewRat(100, 1)); !v.IsInt(); v.Mul(v, big.NewRat(10, 1)) {
		scale++
	}
	return e.amount.FloatString(scale)
}

func (e *applyEncoding) encode(fields []applyField, values map[string]any, prefix, path string) ([]port.Content, error) {
	e.computed = make(map[string]any)
	return e.encodeFields(fields, values, prefix, path, e.computed)
}

func (e *applyEncoding) encodeFields(fields []applyField, values map[string]any, prefix, path string, computed map[string]any) ([]port.Content, error) {
	allowed := map[string]bool{}
	for _, f := range fields {
		allowed[f.Key] = true
	}
	for key := range values {
		if !allowed[key] && !(prefix != "" && key == "rowId") {
			return nil, c.Invalid("contractMismatch", path, "")
		}
	}
	if err := calculateFormulas(fields, values, computed, path, e.simulation); err != nil {
		return nil, err
	}
	var quantity, price *big.Rat
	result := make([]port.Content, 0, len(fields))
	for _, f := range fields {
		raw, present := values[f.Key]
		field := path + "." + f.Key
		id := e.ids[prefix+f.Key]
		if id == "" {
			return nil, c.Problem("conflict")
		}
		if f.Type == "formula" {
			raw, present = computed[f.Key]
			// Only the server-loaded copy used for preview/claim gets results.
			// Editable drafts never store client-supplied or stale computed cells.
			if e.complete && present {
				values[f.Key] = raw
			}
		}
		if f.Type == "tips" {
			if present && raw != nil {
				return nil, c.Invalid("contractMismatch", field, "")
			}
			if prefix != "" {
				result = append(result, port.Content{ID: id, Kind: f.Type})
			}
			continue
		}
		if !present || raw == nil || raw == "" {
			if f.Required && e.complete {
				return nil, c.Invalid("required", field, "")
			}
			if prefix == "" {
				continue
			}
			// Empty optional table cells still need their published control ID.
			raw = nil
		}
		item := port.Content{ID: id, Kind: f.Type}
		invalid := func() error { return c.Invalid("contractMismatch", field, "") }
		switch f.Type {
		case "single", "multi":
			if raw == nil {
				break
			}
			var items []any
			if f.Type == "single" {
				items = []any{raw}
			} else {
				var ok bool
				items, ok = raw.([]any)
				if !ok {
					return nil, invalid()
				}
			}
			if len(items) == 0 {
				if e.complete && f.Required {
					return nil, c.Invalid("required", field, "")
				}
				if prefix == "" {
					continue
				}
				break
			}
			available := map[string]bool{}
			for _, o := range f.Options {
				available[o.Key] = true
			}

			for _, v := range items {
				key, ok := v.(string)
				if !ok || !available[key] {
					return nil, invalid()
				}
				delete(available, key)
				item.Choices = append(item.Choices, key)
			}

		case "text", "textarea", "formula":
			if raw != nil {
				value, ok := raw.(string)
				if !ok {
					return nil, invalid()
				}
				if f.Required && e.complete && strings.TrimSpace(value) == "" {
					return nil, c.Invalid("required", field, "")
				}
				item.Text = value
			}
		case "number", "money":
			money := f.Type == "money"
			if raw != nil {
				s, v, ok := applyDecimal(raw, money)
				if !ok {
					return nil, invalid()
				}
				if money {
					item.Money = s
				} else {
					item.Number = s
				}
				if prefix != "" {
					role := f.CalcRole
					if role == "" {
						role = f.Key
					}
					if role == "quantity" && !money {
						if quantity != nil {
							return nil, invalid()
						}
						quantity = v
					}
					if role == "unitPrice" && money {
						if price != nil {
							return nil, invalid()
						}
						price = v
					}
				}
			}
		case "date", "datetime":
			if raw != nil {
				s, ok := raw.(string)
				if !ok {
					return nil, invalid()
				}
				if e.zone == nil {
					return nil, c.Problem("unavailable")
				}
				layout := time.DateOnly
				if f.Type == "datetime" {
					layout = routing.DateTimeLayout
				}
				dt, err := time.ParseInLocation(layout, s, e.zone)
				if err != nil {
					return nil, invalid()
				}
				item.Date = dt
			}
		case "file", "image":
			if raw != nil {
				ids, ok := raw.([]any)
				if !ok {
					return nil, invalid()
				}
				if len(ids) == 0 && e.complete && f.Required {
					return nil, c.Invalid("required", field, "")
				}
				item.Files = make([]port.File, len(ids))
				for i, value := range ids {
					n, ok := value.(float64)
					if !ok || n < 1 || n > 1<<53-1 || float64(int64(n)) != n {
						return nil, invalid()
					}
					e.files = append(e.files, applyFile{Image: f.Type == "image", ID: int64(n), Path: fmt.Sprintf("%s[%d]", field, i), FieldKey: prefix + f.Key, Label: f.Label, Dest: &item.Files[i]})
				}
			}
		case "member", "department", "related", "location", "duration", "vacation", "business_trip", "out", "overtime", "bank", "phone", "punch", "shift":
			if raw != nil {
				if err := e.extended(&item, f, raw, field); err != nil {
					return nil, err
				}
			}
		case "table":
			if prefix != "" {
				return nil, invalid()
			}

			rows, ok := raw.([]any)
			if !ok {
				return nil, invalid()
			}
			if len(rows) == 0 && f.Required && e.complete {
				return nil, c.Invalid("required", field, "")
			}
			seen := map[string]bool{}
			for i, data := range rows {
				row, ok := data.(map[string]any)
				if !ok {
					return nil, invalid()
				}
				rowID, _ := row["rowId"].(string)
				if rowID == "" || seen[rowID] {
					return nil, invalid()
				}
				seen[rowID] = true
				rowComputed := make(map[string]any)
				cells, err := e.encodeFields(f.Children, row, f.Key+".", fmt.Sprintf("%s[%d]", field, i), rowComputed)
				if err != nil {
					return nil, err
				}
				item.Rows = append(item.Rows, cells)
				if len(rowComputed) != 0 {
					rowComputed["rowId"] = rowID
					rows, _ := computed[f.Key].([]any)
					computed[f.Key] = append(rows, rowComputed)
				}
			}
		default:
			return nil, invalid()
		}
		result = append(result, item)
	}
	if quantity != nil && price != nil {
		e.amount.Add(&e.amount, new(big.Rat).Mul(quantity, price))
	}
	return result, nil
}
