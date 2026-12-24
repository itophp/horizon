package approval

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"horizon/applications/approval/routing"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/identity"
)

func ruleSchema() *c.Schema {
	match := c.Enum("any", "all")
	predicate := c.Object(map[string]*c.Schema{
		"source": c.Enum("field", "applicant", "department", "organization"),
		"field":  c.Text(), "op": c.Text(), "values": arrayOf(c.Text()), "ids": arrayOf(c.Int(0, 1<<53-1)),
	}, "source", "op")
	group := c.Object(map[string]*c.Schema{"match": match, "conditions": arrayOf(predicate)}, "match", "conditions")
	return c.Object(map[string]*c.Schema{"match": match, "groups": arrayOf(group)}, "match", "groups")
}

func (d applyDesign) facts(values map[string]any, applicant, department, org int64) routing.Facts {
	f := routing.Facts{Applicant: applicant, Department: department, Organization: org, Values: values, Fields: map[string]routing.Field{}}
	for _, field := range d.Fields {
		meta := routing.Field{Kind: field.Type}
		for _, o := range field.Options {
			meta.Options = append(meta.Options, o.Key)
		}
		f.Fields[field.Key] = meta
	}
	return f
}

func (p Plugin) validateRules(ctx context.Context, d applyDesign) error {
	fields := d.facts(nil, 0, 0, 0).Fields
	refs := map[string][]int64{}
	for i, field := range d.Fields {
		path := fmt.Sprintf("design.fields[%d].requiredWhen", i)
		for _, child := range field.Children {
			if child.RequiredWhen != nil {
				return c.Invalid("approvalRule", path, "")
			}
		}
		if (field.Required || field.Type == "tips") && field.RequiredWhen != nil {
			return c.Invalid("approvalRule", path, "")
		}
		if err := field.RequiredWhen.Validate(path, field.Key, fields, refs); err != nil {
			return err
		}
	}
	seen := map[string]bool{}
	for i, b := range d.Branches {
		path := fmt.Sprintf("design.branches[%d]", i)
		if err := b.Condition.Validate(path+".condition", "", fields, refs); err != nil {
			return err
		}
		for j, n := range b.Nodes {
			np := fmt.Sprintf("%s.nodes[%d]", path, j)
			if n.NodeID != "" {
				if seen[n.NodeID] || strings.TrimSpace(n.NodeID) == "" {
					return c.Invalid("approvalRule", np+".nodeId", "")
				}
				seen[n.NodeID] = true
			} else if n.Condition != nil || n.Name != "" {
				return c.Invalid("required", np+".nodeId", "")
			}
			if err := n.Condition.Validate(np+".condition", "", fields, refs); err != nil {
				return err
			}
		}
	}
	for source, ids := range refs {
		directory := map[string]string{"applicant": "accounts", "department": "departments", "organization": "organizations"}[source]
		options, err := p.Core.Identity.ReferenceOptions(ctx, directory, "", ids...)
		if err != nil {
			return err
		}
		visible := map[int64]bool{}
		for _, o := range options {
			visible[o.ID] = true
		}
		for _, id := range ids {
			if !visible[id] {
				return c.Invalid("approvalRuleReference", "design", source)
			}
		}
	}
	return nil
}

// A rule can contain protected directory IDs. Never expose its operands to applicants.
func publicFields(fields []any, required []string) []any {
	result := make([]any, len(fields))
	for i, v := range fields {
		field := maps.Clone(v.(map[string]any))
		if _, ok := field["requiredWhen"]; ok {
			delete(field, "requiredWhen")
			field["required"] = slices.Contains(required, field["key"].(string))
		}
		if children, ok := field["children"].([]any); ok {
			field["children"] = publicFields(children, nil)
		}
		result[i] = field
	}
	return result
}

func (d applyDesign) requirements(f routing.Facts) []string {
	keys := []string{}
	for _, field := range d.Fields {
		if field.RequiredWhen != nil && field.RequiredWhen.Matches(f) {
			keys = append(keys, field.Key)
		}
	}
	return keys
}

func (p Plugin) evaluateEntry() registry.Entry {
	id := c.Int(1, 1<<53-1)
	def := syncDefinition("draft.evaluate", "Evaluate field requirements", syncObject(map[string]*c.Schema{
		"templateCode": c.Text(), "version": id, "departmentId": id, "values": {Type: "object", AdditionalProperties: true, Confidential: true},
	}), syncObject(map[string]*c.Schema{"requiredKeys": arrayOf(c.Text())}))
	def.Entity = "approval_template_version"
	def.Permission = "approval:apply"
	return registry.Entry{Definition: def, Handler: c.Handler{Execute: func(ctx context.Context, in c.Input) (c.Output, error) {
		a, err := identity.Current(ctx)
		if err != nil || !a.Can(def.Name) || !a.Can("approval.template.available") {
			return c.Output{}, c.Problem("forbidden")
		}
		var req applyRequest
		if err = c.Bind(in, &req); err != nil {
			return c.Output{}, err
		}
		live, err := p.activeTemplate(ctx, p.Core.Pool, a.TenantID, a.Account.ID, req.TemplateCode, req.Version, req.DepartmentID)
		if err != nil {
			return c.Output{}, err
		}
		var d applyDesign
		if err = c.Bind(live.Design, &d); err != nil {
			return c.Output{}, err
		}
		enc := applyEncoding{ids: live.FieldIDs, zone: p.Timezone}
		if _, err = enc.encode(d.Fields, req.Values, "", "values"); err != nil {
			return c.Output{}, err
		}
		if _, err = p.applicationFiles(ctx, p.Core.Pool, a, live.VersionID, d, enc.files); err != nil {
			return c.Output{}, err
		}
		f := d.facts(req.Values, a.Account.ID, req.DepartmentID, live.OrganizationID)
		return c.Output{Data: map[string]any{"requiredKeys": d.requirements(f)}}, nil
	}}}
}

// Simulate only the supplied design and sample values. Do not impersonate an employee,
// read an employee's assignments, resolve approvers or contact a channel.
func (p Plugin) simulateEntry() registry.Entry {
	id := c.Int(1, 1<<53-1)
	def := templateDefinition("simulate", "Simulate conditional steps", syncObject(map[string]*c.Schema{
		"design": designSchema(), "departmentId": id, "applicantId": id, "values": {Type: "object", AdditionalProperties: true, Confidential: true},
	}), syncObject(map[string]*c.Schema{"branchId": c.Text(), "indices": arrayOf(c.Int(0, 1<<53-1)), "requiredKeys": arrayOf(c.Text()), "missing": arrayOf(c.Text())}))
	def.Permission = "approval:design"
	return registry.Entry{Definition: def, Handler: c.Handler{Execute: func(ctx context.Context, in c.Input) (c.Output, error) {
		if _, err := designer(ctx, "simulate"); err != nil {
			return c.Output{}, err
		}
		var req struct {
			Design struct {
				Fields          []publishedField
				OrganizationIDs []int64
			}
			DepartmentID, ApplicantID int64
			Values                    map[string]any
		}
		if err := c.Bind(in, &req); err != nil {
			return c.Output{}, err
		}
		var d applyDesign
		if err := c.Bind(in["design"].(map[string]any), &d); err != nil {
			return c.Output{}, err
		}
		if len(req.Design.OrganizationIDs) != 1 {
			return c.Output{}, c.Invalid("branchCondition", "design.organizationIds", "")
		}
		if err := p.validateRules(ctx, d); err != nil {
			return c.Output{}, err
		}
		ids, err := validateFields(req.Design.Fields)
		if err != nil {
			return c.Output{}, err
		}
		enc := applyEncoding{ids: ids, zone: time.UTC, simulation: true}
		if _, err = enc.encode(d.Fields, req.Values, "", "values"); err != nil {
			return c.Output{}, err
		}
		f := d.facts(req.Values, req.ApplicantID, req.DepartmentID, req.Design.OrganizationIDs[0])
		b, indices, err := routing.Select(d.Branches, f)
		if err != nil {
			return c.Output{}, err
		}
		required := d.requirements(f)
		missing := []string{}
		for _, field := range d.Fields {
			if field.Type != "tips" && (field.Required || slices.Contains(required, field.Key)) && routing.Empty(req.Values[field.Key]) {
				missing = append(missing, field.Key)
			}
		}
		return c.Output{Data: map[string]any{"branchId": b.ID, "indices": indices, "requiredKeys": required, "missing": missing}}, nil
	}}}
}
