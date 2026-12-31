package hr

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"
	"horizon/foundation/ai/workbook"
	ar "horizon/foundation/kernel/applicationruntime"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/internal/repository/dbgen"
)

// One worksheet row is reserved for column names.
const rosterMaxRows = workbook.MaxRows - 1

func rosterImportFields() []ar.FieldV2 {
	return []ar.FieldV2{
		{Name: "employeeNo", LabelKey: "hr:fields.employeeNo", Type: "string", Component: "string", ComponentVersion: "2.0", Required: true, MinLength: 1, MaxLength: 255},
		{Name: "name", LabelKey: "hr:fields.name", Type: "string", Component: "string", ComponentVersion: "2.0", Required: true, MinLength: 1, MaxLength: 255},
		{Name: "actualDate", LabelKey: "hr:actualDate", Type: "date", Component: "date", ComponentVersion: "2.0", Required: true},
		{Name: "departmentId", LabelKey: "hr:roster.department", Type: "reference", Component: "reference", ComponentVersion: "2.0", Reference: "departments", Required: true},
		{Name: "job", LabelKey: "hr:roster.job", Type: "string", Component: "string", ComponentVersion: "2.0", Required: true, MinLength: 1, MaxLength: 255},
		{Name: "supervisorId", LabelKey: "hr:fields.supervisorId", Type: "reference", Component: "reference", ComponentVersion: "2.0", Reference: "accounts", Required: true},
		{Name: "employment", LabelKey: "hr:fields.employment", Type: "string", Component: "string", ComponentVersion: "2.0", Required: true, MinLength: 1, MaxLength: 255},
		{Name: "category", LabelKey: "hr:fields.category", Type: "string", Component: "string", ComponentVersion: "2.0", MaxLength: 255},
		{Name: "grade", LabelKey: "hr:roster.grade", Type: "string", Component: "string", ComponentVersion: "2.0", MaxLength: 255},
		{Name: "workplace", LabelKey: "hr:fields.workplace", Type: "string", Component: "string", ComponentVersion: "2.0", MaxLength: 255},
		{Name: "employer", LabelKey: "hr:fields.employer", Type: "string", Component: "string", ComponentVersion: "2.0", MaxLength: 255},
	}
}

func (p Plugin) rosterImportEntry() registry.Entry {
	values := fields{}
	var required []string
	for _, field := range rosterImportFields() {
		switch field.Type {
		case "reference":
			values[field.Name] = number()
		case "date":
			values[field.Name] = dateSchema()
		default:
			values[field.Name] = c.Str(field.MinLength, field.MaxLength)
		}
		if field.Required {
			required = append(required, field.Name)
		}
	}
	request := c.Object(fields{"rowId": number(), "values": c.ConfidentialField(c.Object(values, required...))}, "rowId", "values")
	receipt := c.Object(fields{"rowId": number(), "employeeId": caseKey()}, "rowId", "employeeId")
	return entry(rosterImportName, "Import verified existing employees without provisioning accounts", "write",
		c.Object(fields{"rows": c.Array(request, 1, rosterMaxRows)}, "rows"),
		c.Object(fields{"rows": c.Array(receipt, 1, rosterMaxRows)}, "rows"),
		c.Handler{ExecuteTx: p.importRoster}, "hr.employees.imported")
}

// ReferenceOptions reads the authorized identity snapshot and returns at most
// 200 matches. Resolve repeated departments and supervisors once per batch.
func (p Plugin) checkRosterDirectory(ctx context.Context, tx pgx.Tx, rows []any) error {
	directory := p.Core.Identity.WithReadQueries(dbgen.New(tx))
	for _, field := range rosterImportFields() {
		if field.Reference == "" {
			continue
		}
		ids := make([]int64, 0, len(rows))
		first := make(map[int64]int)
		for i, raw := range rows {
			id := integer(raw.(object)["values"].(object), field.Name)
			if _, seen := first[id]; !seen {
				ids = append(ids, id)
				first[id] = i
			}
		}
		for group := range slices.Chunk(ids, 200) {
			options, err := directory.ReferenceOptions(ctx, field.Reference, "", group...)
			if err != nil {
				return err
			}
			for _, option := range options {
				delete(first, option.ID)
			}
			for _, id := range group {
				if row, absent := first[id]; absent {
					return c.Invalid("hrReference", fmt.Sprintf("rows[%d].values.%s", row, field.Name), "")
				}
			}
		}
	}
	return nil
}

// No synthetic onboarding, third-party lookup or account creation is involved.
// Directory references and the final insert are checked in the same transaction.
func (p Plugin) importRoster(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	scope, err := p.authorize(ctx, rosterImportName)
	if err != nil {
		return c.Output{}, err
	}
	rows := array(in, "rows")
	if err := p.checkRosterDirectory(ctx, tx, rows); err != nil {
		return c.Output{}, err
	}
	fields := rosterImportFields()
	receipts := make([]object, 0, len(rows))
	events := make([]c.Event, 0, len(rows))
	seen := make(map[int64]bool, len(rows))
	for index, raw := range rows {
		row := raw.(object)
		key := integer(row, "rowId")
		if seen[key] {
			return c.Output{}, c.Invalid("duplicate", fmt.Sprintf("rows[%d].rowId", index), "")
		}
		seen[key] = true
		values := row["values"].(object)
		assignment := object{}
		for _, field := range fields {
			if field.Type == "reference" {
				assignment[field.Name] = integer(values, field.Name)
				continue
			}
			value := str(values, field.Name)
			if value == "" {
				if field.Required {
					return c.Output{}, c.Invalid("required", fmt.Sprintf("rows[%d].values.%s", index, field.Name), "")
				}
				continue
			}
			if field.Name != "employeeNo" && field.Name != "actualDate" {
				assignment[field.Name] = value
			}
		}
		var id *int64
		err = tx.QueryRow(ctx, `WITH authorized AS (
 SELECT o.tenant_id,o.id
 FROM identity_organizations o JOIN identity_departments d ON d.tenant_id=o.tenant_id AND d.organization_id=o.id
 WHERE o.tenant_id=$1 AND o.status='active' AND ($6::bigint=0 OR o.id=$6) AND d.id=$7 AND d.status='active'
 ), imported AS (
 INSERT INTO hr_employees
 (tenant_id,employee_no,actual_date,confirmed_by,owner_id,organization_id,assignment,provision)
 SELECT tenant_id,$2,$3::text::date,$4,$4,id,$5::jsonb,'{"state":"none"}'::jsonb FROM authorized
 ON CONFLICT (tenant_id,lower(employee_no)) DO NOTHING RETURNING id
 ) SELECT (SELECT id FROM imported) FROM authorized`,
			scope.tenant, str(values, "employeeNo"), str(values, "actualDate"), scope.actor, assignment, scope.org, integer(values, "departmentId")).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return c.Output{}, c.Invalid("hrReference", fmt.Sprintf("rows[%d].values.departmentId", index), "")
		}
		if numberOccupied(err) {
			return c.Output{}, c.Problem("conflict")
		}
		if err != nil {
			return c.Output{}, err
		}
		if id == nil {
			return c.Output{}, c.Problem("conflict")
		}
		employeeID := strconv.FormatInt(*id, 10)
		receipts = append(receipts, object{"rowId": key, "employeeId": employeeID})
		events = append(events, c.Event{Type: "hr.employees.imported", AggregateType: employee, AggregateID: employeeID, Payload: object{"id": employeeID, "revision": 1}})
	}
	return c.Output{Data: object{"rows": receipts}, Events: events}, nil
}

func rosterImportPage() ar.PageV3 {
	fields := rosterImportFields()
	submitKey := ar.Path("event.operationKey")
	events := []ar.EventBinding{
		action("parse", workbook.ParseCapability, false, "content", "sheet"),
		{Event: "submit", Action: "invoke", Target: rosterImportName + "@" + version, Payload: ar.Expression{Kind: "object", Fields: []ar.Mapping{ar.Bind("rows", "event.rows")}}, IdempotencyKey: &submitKey},
		nav("success", "hr.staff"), nav("cancel", "hr.staff"),
	}
	for _, field := range fields {
		if field.Reference != "" {
			events = append(events, ar.EventBinding{Event: "search-" + field.Name, Action: "invoke", Target: referenceName + "@" + version, Payload: ar.Expression{Kind: "object", Fields: []ar.Mapping{
				ar.Const("source", strconv.Quote(field.Reference)), ar.Bind("search", "event.keyword"),
			}}})
		}
	}
	upload := region("existing-staff", "batch-import", "", object{
		"fields": ar.Canonical(fields), "uniqueField": "employeeNo", "templatePath": "/templates/hr-employees.xlsx",
		"headers": object{"工号": "employeeNo", "姓名": "name", "实际入职日": "actualDate", "所在部门": "departmentId", "岗位": "job", "直属主管": "supervisorId", "用工形式": "employment", "人员类别": "category", "职级": "grade", "工作地点": "workplace", "用工主体": "employer"},
		"maxRows": rosterMaxRows, "maxFileBytes": workbook.MaxFile, "commitHintKey": "hr:roster.importHint", "conflictKey": "hr:roster.importConflict",
	}, events...)
	upload.Layout.Props.ColumnSpan = new(12)
	result := page("hr.staffImport", "/hr/import", "roster.import", rosterImportName, "", nil, []ar.Node{upload})
	result.Root.Layout.Data = nil
	return result
}
