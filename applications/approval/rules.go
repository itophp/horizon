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

// Empty/filled predicates on a calculated field must see the same result
// throughout simulation, draft evaluation and submission. Keep input rows
// intact: computed table projections only contain row IDs and formula cells.
func (e *applyEncoding) ruleValues(values map[string]any) map[string]any {
	if len(e.computed) == 0 {
		return values
	}
	out := make(map[string]any, len(values)+len(e.computed))
	maps.Copy(out, values)
	for key, result := range e.computed {
		if text, ok := result.(string); ok {
			out[key] = text
		}
	}
	return out
}

func (p Plugin) validateRules(ctx context.Context, d applyDesign, authority string) error {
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
		options, err := templateReferences(ctx, p.Core, authority, directory, "", ids)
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
	inSchema := syncObject(map[string]*c.Schema{
		"templateCode": c.Text(), "version": id, "departmentId": id, "values": {Type: "object", AdditionalProperties: true, Confidential: true},
	})
	addSelectionFields(inSchema)
	inSchema.Properties["nodeId"] = c.Text()
	inSchema.Properties["searchCc"] = c.Bool()
	inSchema.Properties["search"] = &c.Schema{Type: "string", Confidential: true}
	inSchema.Properties["ids"] = c.Array(id, 0, 200)
	inSchema.Properties["ids"].Confidential = true
	step := c.Object(map[string]*c.Schema{
		"selector": c.Text(), "name": c.Text(), "nodeId": c.Text(), "mode": c.Enum("single", "any", "all"),
		"conditional": c.Bool(), "part": id, "parts": id, "names": arrayOf(c.Text()), "issue": c.Text(), "issueDetail": c.Text(),
	}, "selector", "mode", "names")
	copies := c.ConfidentialField(arrayOf(syncObject(map[string]*c.Schema{"id": id, "label": c.Text()})))
	outSchema := syncObject(map[string]*c.Schema{
		"requiredKeys":  arrayOf(c.Text()),
		"approverNodes": arrayOf(syncObject(map[string]*c.Schema{"nodeId": c.Text(), "name": c.Text(), "step": id, "mode": c.Enum("any", "all", "single")})),
		"routeNodes":    c.ConfidentialField(arrayOf(step)), "applicantName": c.ConfidentialField(c.Text()),
		"templateCc": copies, "additionalCc": copies,
	})
	outSchema.Properties["branchName"] = c.Text()
	outSchema.Properties["computedValues"] = c.ConfidentialField(c.FreeObject())
	outSchema.Properties["routeIssue"] = c.Text()
	outSchema.Properties["routeIssueDetail"] = c.Text()
	outSchema.Properties["ccIssue"] = c.Text()
	outSchema.Properties["candidates"] = arrayOf(syncObject(map[string]*c.Schema{"id": id, "label": c.Text(), "code": c.Text()}))
	outSchema.Properties["candidates"].Confidential = true
	def := syncDefinition("draft.evaluate", "Evaluate form requirements, approval steps and copy recipients", inSchema, outSchema)
	def.Entity = "approval_template_version"
	return registry.Entry{Definition: def, Handler: c.Handler{Execute: func(ctx context.Context, in c.Input) (c.Output, error) {
		a, err := approvalMember(ctx)
		if err != nil {
			return c.Output{}, err
		}
		var req struct {
			applyRequest
			NodeID, Search string
			SearchCc       bool
			IDs            []int64
		}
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
		enc := applyEncoding{ids: live.FieldIDs, zone: live.connection.Timezone()}
		if _, err = enc.encode(d.Fields, req.Values, "", "values"); err != nil {
			return c.Output{}, err
		}
		if _, err = p.applicationFiles(ctx, p.Core.Pool, a, live.VersionID, d, enc.files); err != nil {
			return c.Output{}, err
		}
		f := d.facts(enc.ruleValues(req.Values), a.Account.ID, req.DepartmentID, live.OrganizationID)
		f.ApproverChoices, f.AdditionalCcAccountIDs = req.ApproverChoices, req.AdditionalCcAccountIDs
		route, err := routing.EvaluateApplication(ctx, p.participantDirectory(p.Core.Pool), f, d.Branches)
		var issue *c.ValidationIssue
		if err != nil {
			// A partial form can lack a matching branch. Keep calculating
			// required fields without granting an unscoped directory lookup.
			issue = c.IssueOf(err)
			if issue == nil || (issue.Reason != "noMatchingBranch" && issue.Reason != "emptyApprovalPath" && issue.Reason != "ambiguousBranch") {
				return c.Output{}, err
			}
		}
		if req.SearchCc && (req.NodeID != "" || route.BranchID == "") {
			return c.Output{}, c.Invalid("approvalChoiceMismatch", "searchCc", "")
		}
		if req.NodeID != "" && !slices.ContainsFunc(route.Nodes, func(node routing.EvaluatedNode) bool {
			return node.ChoiceID() == req.NodeID
		}) {
			return c.Output{}, c.Invalid("approvalChoiceMismatch", "nodeId", "")
		}
		ids := []int64{a.Account.ID}
		for _, n := range route.Nodes {
			ids = append(ids, n.AccountIDs...)
		}
		ids = append(ids, route.TemplateCC...)
		ids = append(ids, route.AdditionalCC...)
		names, err := participantNames(ctx, p.Core.Pool, a.TenantID, ids)
		if err != nil {
			return c.Output{}, err
		}
		data := displayRoute(route, names, issue)
		if len(enc.computed) > 0 {
			data["computedValues"] = enc.computed
		}
		data["requiredKeys"] = d.requirements(f)
		data["applicantName"] = names[a.Account.ID]
		if req.SearchCc || req.NodeID != "" {
			options, err := p.searchParticipants(ctx, a, f.Organization, f.Department, req.Search, req.IDs, req.SearchCc)
			if err != nil {
				return c.Output{}, err
			}
			data["candidates"] = options
		}
		return c.Output{Data: data}, nil
	}}}
}

// Only project the selected route. Never return rule expressions, arbitrary
// account identifiers sent by the client, or assignment/role lookups.
func displayRoute(route routing.Evaluation, names map[int64]string, issue *c.ValidationIssue) map[string]any {
	steps := make([]map[string]any, 0, len(route.Nodes))
	choices := []map[string]any{}
	for _, n := range route.Nodes {
		nodeID := n.NodeID
		if choiceID := n.ChoiceID(); choiceID != "" {
			nodeID = choiceID
			choices = append(choices, map[string]any{"nodeId": choiceID, "name": n.Name, "mode": n.Mode, "step": n.Step})
		}
		labels := make([]string, len(n.AccountIDs))
		for i, id := range n.AccountIDs {
			labels[i] = names[id]
		}
		item := map[string]any{"selector": n.Selector, "mode": n.Mode, "names": labels, "conditional": n.Conditional}
		if nodeID != "" {
			item["nodeId"] = nodeID
		}
		if n.Name != "" {
			item["name"] = n.Name
		}
		if n.Part > 0 {
			item["part"], item["parts"] = n.Part, n.Parts
		}
		if n.Issue != nil {
			item["issue"] = n.Issue.Reason
			if n.Issue.Constraint != "" {
				item["issueDetail"] = n.Issue.Constraint
			}
		}
		steps = append(steps, item)
	}
	copies := func(ids []int64) []map[string]any {
		items := make([]map[string]any, len(ids))
		for i, id := range ids {
			items[i] = map[string]any{"id": id, "label": names[id]}
		}
		return items
	}
	data := map[string]any{"routeNodes": steps, "approverNodes": choices, "templateCc": copies(route.TemplateCC), "additionalCc": copies(route.AdditionalCC)}
	if route.BranchName != "" {
		data["branchName"] = route.BranchName
	}
	if route.CCIssue != nil {
		data["ccIssue"] = route.CCIssue.Reason
	}
	if issue != nil {
		data["routeIssue"] = issue.Reason
		if issue.Constraint != "" {
			data["routeIssueDetail"] = issue.Constraint
		}
	}
	return data
}

// Simulate only the supplied design and sample values. Do not impersonate an employee,
// read an employee's assignments, resolve approvers or contact a channel.
func (p Plugin) simulateEntry() registry.Entry {
	id := c.Int(1, 1<<53-1)
	def := templateDefinition("simulate", "Simulate conditional steps", syncObject(map[string]*c.Schema{
		"design": designSchema(), "departmentId": id, "applicantId": id, "values": {Type: "object", AdditionalProperties: true, Confidential: true},
	}), syncObject(map[string]*c.Schema{"branchId": c.Text(), "indices": arrayOf(c.Int(0, 1<<53-1)), "requiredKeys": arrayOf(c.Text()), "missing": arrayOf(c.Text())}))
	def.Permission = "approval:design"
	def.Output.Properties["computedValues"] = c.ConfidentialField(c.FreeObject())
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
		if err := p.validateRules(ctx, d, def.Name); err != nil {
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
		f := d.facts(enc.ruleValues(req.Values), req.ApplicantID, req.DepartmentID, req.Design.OrganizationIDs[0])
		b, indices, err := routing.Select(d.Branches, f)
		if err != nil {
			return c.Output{}, err
		}
		required := d.requirements(f)
		missing := []string{}
		for _, field := range d.Fields {
			if field.Type != "tips" && (field.Required || slices.Contains(required, field.Key)) && routing.Empty(f.Values[field.Key]) {
				missing = append(missing, field.Key)
			}
		}
		data := map[string]any{"branchId": b.ID, "indices": indices, "requiredKeys": required, "missing": missing}
		if len(enc.computed) > 0 {
			data["computedValues"] = enc.computed
		}
		return c.Output{Data: data}, nil
	}}}
}
