package hr

import (
	"slices"
	"strings"

	c "horizon/foundation/kernel/capability/contracts"
)

// Keep this projection explicit. Adding a field to the HR form must not
// automatically make it writable from an employee's supplement link.
var supplementColumns = map[string][]string{
	"personal":     {"name", "mobile", "email", "gender", "birthDate", "preferredName", "city", "address"},
	"identity":     {"idType", "idNumber", "idExpiry"},
	"family":       {"relation", "name", "phone", "employer", "note"},
	"contacts":     {"name", "relation", "phone", "priority"},
	"education":    {"start", "end", "school", "specialty", "educationLevel", "degree", "studyMode", "graduation", "highest"},
	"experience":   {"start", "end", "employer", "department", "position", "responsibility", "leavingReason"},
	"certificates": {"certificate", "level", "issuer", "issued", "expires", "number"},
}

// Repeated groups are indivisible. Offering partially filled rows would
// disclose the existing record or let a later submission replace those rows.
func supplementGroups(profile object) []group {
	groups := []group{}
	for _, g := range registration.Groups {
		if g.Multiple && len(array(profile, g.Key)) != 0 {
			continue
		}
		visible := group{Key: g.Key, Multiple: g.Multiple}
		for _, key := range g.Fields {
			if slices.Contains(supplementColumns[g.Key], key) && (g.Multiple || str(profile, key) == "") {
				visible.Fields = append(visible.Fields, key)
			}
		}
		if len(visible.Fields) != 0 {
			groups = append(groups, visible)
		}
	}
	return groups
}

func supplementProfileSchema() *c.Schema {
	source, projected := profileSchema().Properties, fields{}
	for _, g := range supplementGroups(nil) {
		if g.Multiple {
			row := fields{}
			for _, key := range g.Fields {
				row[key] = source[g.Key].Items.Properties[key]
			}
			projected[g.Key] = many(c.Object(row))
			continue
		}
		for _, key := range g.Fields {
			projected[key] = source[key]
		}
	}
	return c.Object(projected)
}

func hasSupplementText(row object) bool {
	for _, value := range row {
		if v, ok := value.(string); ok && strings.TrimSpace(v) != "" {
			return true
		}
	}
	return false
}

// Check the locked record again at submission time. HR may have completed
// a field while the employee had the form open.
func validateSupplement(profile, patch object) error {
	if len(patch) == 0 {
		return c.Invalid("required", "profile", "")
	}
	for key, value := range patch {
		if rows, ok := value.([]any); ok {
			if len(array(profile, key)) != 0 {
				return c.Problem("conflict")
			}
			if len(rows) == 0 {
				return c.Invalid("required", "profile."+key, "")
			}
			for _, row := range rows {
				if !hasSupplementText(row.(object)) {
					return c.Invalid("required", "profile."+key, "")
				}
			}
			continue
		}
		if str(profile, key) != "" {
			return c.Problem("conflict")
		}
		if str(patch, key) == "" {
			return c.Invalid("required", "profile."+key, "")
		}
	}
	return validateProfile(patch)
}
