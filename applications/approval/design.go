package approval

import (
	_ "embed"
	"slices"
	"strings"

	c "horizon/foundation/kernel/capability/contracts"
)

func arrayOf(item *c.Schema) *c.Schema { return &c.Schema{Type: "array", Items: item} }

// The editor can hold incomplete drafts. The publication contract is stricter.
func designSchema() *c.Schema {
	id := c.Int(0, 1<<53-1)
	simple := c.Object(map[string]*c.Schema{
		"requiredWhen": ruleSchema(), "requiredHint": c.Text(), "key": c.Text(), "label": c.Text(), "required": c.Bool(), "type": c.Enum("text", "textarea", "number", "money", "formula", "date", "datetime", "duration", "single", "multi", "member", "department", "location", "file", "image", "related", "tips", "phone", "bank", "vacation", "business_trip", "out", "overtime", "punch", "shift"),
		"calcRole": c.Enum("quantity", "unitPrice"), "hint": c.Text(), "print": c.Bool(), "multiple": c.Bool(), "unit": c.Enum("day", "hour"), "expression": c.Text(),
		"distance": c.Int(100, 300), "workdays": c.Bool(), "perDaySeconds": c.Int(1, 86400),
		"linkTitle": c.Text(), "linkURL": c.Text(),
		"options": arrayOf(c.Object(map[string]*c.Schema{"key": c.Text(), "label": c.Text()}, "key", "label")),
	}, "key", "label", "required", "type")
	table := c.Object(map[string]*c.Schema{
		"requiredWhen": ruleSchema(), "requiredHint": c.Text(), "key": c.Text(), "label": c.Text(), "required": c.Bool(), "type": c.Enum("table"), "hint": c.Text(), "print": c.Bool(), "children": arrayOf(simple),
	}, "key", "label", "required", "type", "children")
	node := &c.Schema{AnyOf: []*c.Schema{
		c.Object(map[string]*c.Schema{"selector": c.Enum("applicant_choice"), "mode": c.Enum("any", "all")}, "selector", "mode"),
		c.Object(map[string]*c.Schema{"selector": c.Enum("multi_account", "supervisor_chain", "manager_chain"), "mode": c.Enum("single", "any", "all", "sequential"),
			"members": arrayOf(c.Object(map[string]*c.Schema{"selector": c.Enum("account"), "accountId": id}, "selector", "accountId")),
			"levels":  c.Int(1, 1<<53-1)}, "selector", "mode"),
		c.Object(map[string]*c.Schema{"selector": c.Enum("department_manager", "parent_department_manager", "direct_supervisor"), "mode": c.Enum("single")}, "selector", "mode"),
		c.Object(map[string]*c.Schema{"selector": c.Enum("account"), "accountId": id, "mode": c.Enum("single")}, "selector", "accountId", "mode"),
		c.Object(map[string]*c.Schema{"selector": c.Enum("iam_role"), "roleId": id, "mode": c.Enum("single", "any", "all"), "scope": c.Enum("applicant_organization")}, "selector", "roleId", "mode", "scope"),
	}}
	for _, variant := range node.AnyOf {
		variant.Properties["nodeId"] = c.Text()
		variant.Properties["name"] = c.Text()
		variant.Properties["condition"] = ruleSchema()
	}
	branch := c.Object(map[string]*c.Schema{
		"name": c.Text(), "condition": ruleSchema(), "id": c.Text(), "when": c.Object(map[string]*c.Schema{"organizationId": id, "departmentId": id}, "organizationId", "departmentId"),
		"nodes": arrayOf(node), "cc": arrayOf(c.Object(map[string]*c.Schema{"selector": c.Enum("account"), "accountId": id}, "selector", "accountId")),
	}, "id", "when", "nodes", "cc")
	return c.Object(map[string]*c.Schema{
		"groupName": c.Text(), "icon": templateIconSchema(), "summaryFields": arrayOf(c.Text()),
		"templateCode": c.Text(), "title": c.Text(), "organizationIds": arrayOf(id), "fields": arrayOf(&c.Schema{AnyOf: []*c.Schema{simple, table}}), "branches": arrayOf(branch),
	}, "templateCode", "title", "organizationIds", "fields", "branches")
}

func templateIconSchema() *c.Schema {
	// Keep the library index out of the repeated Runtime action and provider schemas.
	return c.Str(1, 64)
}

//go:embed generated/lucide.txt
var lucideIndex string

var lucideNames = strings.Fields(lucideIndex)

func validateTemplatePresentation(design map[string]any) error {
	if icon, ok := design["icon"].(string); ok {
		// Older designs use unqualified names, some of which have a different glyph.
		if _, found := slices.BinarySearch(lucideNames, strings.TrimPrefix(icon, "lucide:")); !found {
			return c.Invalid("approvalIcon", "design.icon", "")
		}
	}
	return validateSummaryFields(design)
}
