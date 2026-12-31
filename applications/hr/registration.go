package hr

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	c "horizon/foundation/kernel/capability/contracts"
)

//go:embed templates/registration.json
var registrationJSON []byte

type group struct {
	Key      string   `json:"key"`
	Multiple bool     `json:"multiple,omitempty"`
	Fields   []string `json:"fields"`
}
type formTemplate struct {
	Groups         []group  `json:"groups"`
	ApprovalFields []string `json:"approvalFields"`
	ArrivalFields  []string `json:"arrivalFields"`
	Materials      []string `json:"materials"`
}

var registration = func() formTemplate {
	var t formTemplate
	if err := json.Unmarshal(registrationJSON, &t); err != nil {
		panic(err)
	}
	return t
}()

const profileTextLimit = 3000

func profileSchema() *c.Schema {
	shape := fields{"jobId": number(), "gradeId": number()}
	for _, g := range registration.Groups {
		row := shape
		if g.Multiple {
			row = fields{}
		}
		for _, k := range g.Fields {
			switch k {
			case "departmentId", "supervisorId":
				row[k] = number()
			case "identityChecked", "highest":
				row[k] = c.Bool()
			case "note", "responsibility", "description", "materialNotes":
				row[k] = c.Str(0, profileTextLimit)
			default:
				row[k] = c.Str(0, 255)
			}
		}
		if g.Multiple {
			shape[g.Key] = many(c.Object(row))
		}
	}
	return c.Object(shape)
}
func str(m object, key string) string { value, _ := m[key].(string); return strings.TrimSpace(value) }
func integer(m object, key string) int64 {
	switch v := m[key].(type) {
	case json.Number:
		// Owned workflow checkpoints preserve JSON numbers. The input schema
		// has already constrained each numeric identifier to a safe integer.
		if n, err := v.Int64(); err == nil {
			return n
		}
		f, err := v.Float64()
		if err == nil {
			return int64(f)
		}
	case float64:
		return int64(v)
	case int64:
		return v
	case int:
		return int64(v)
	}
	return 0
}
func array(m object, key string) []any { a, _ := m[key].([]any); return a }
func required(profile object, keys []string) error {
	for _, key := range keys {
		if str(profile, key) == "" && integer(profile, key) == 0 {
			return c.Invalid("required", "profile."+key, "")
		}
	}
	return nil
}

var employeeCode = regexp.MustCompile(`^[A-Za-z0-9_.@-]{3,64}$`)

func validateProfile(profile object) error {
	for _, key := range []string{"plannedDate", "birthDate", "idExpiry"} {
		if v := str(profile, key); v != "" {
			if err := parseDay(v, "profile."+key); err != nil {
				return err
			}
		}
	}
	return nil
}
func checkArrival(profile object, day string) error {
	if err := required(profile, registration.ApprovalFields); err != nil {
		return err
	}
	if err := required(profile, registration.ArrivalFields); err != nil {
		return err
	}
	if !employeeCode.MatchString(str(profile, "employeeNo")) {
		return c.Invalid("hrEmployeeNumber", "profile.employeeNo", "")
	}
	return parseDay(day, "actualDate")
}

func reviewIssues(profile object, materials []string, today string) []object {
	issues := []object{}
	add := func(code, field string) { issues = append(issues, object{"code": code, "field": field}) }
	for _, key := range append(slices.Clone(registration.ApprovalFields), registration.ArrivalFields...) {
		if required(profile, []string{key}) != nil {
			add("missing", key)
		}
	}
	if len(array(profile, "contacts")) == 0 {
		add("missing", "contacts")
	}
	for _, key := range []string{"resume", "education", "separation"} {
		if !slices.Contains(materials, key) {
			add("material", key)
		}
	}
	for i, item := range array(profile, "certificates") {
		row := item.(object)
		if d, err := time.Parse(time.DateOnly, str(row, "expires")); err == nil && d.Format(time.DateOnly) < today {
			add("expired", fmt.Sprintf("certificates[%d]", i))
		}
	}
	for _, group := range []string{"experience", "education"} {
		var intervals [][2]string
		for i, item := range array(profile, group) {
			row := item.(object)
			start, end := str(row, "start"), str(row, "end")
			if _, err := time.Parse("2006-01", start); err != nil {
				continue
			}
			if end == "至今" || strings.EqualFold(end, "present") {
				end = today[:7]
			}
			if _, err := time.Parse("2006-01", end); err != nil {
				continue
			}
			field := fmt.Sprintf("%s[%d]", group, i)
			if start > end {
				add("dates", field)
				continue
			}
			for _, r := range intervals {
				if start < r[1] && end > r[0] {
					add("overlap", field)
					break
				}
			}
			intervals = append(intervals, [2]string{start, end})
		}
	}
	return issues
}
