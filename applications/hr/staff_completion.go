package hr

import (
	"context"
	"errors"
	"maps"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/internal/repository/dbgen"
)

const completeEmployeeName = "hr.employee.complete"

func (p Plugin) completeEmployeeEntry() registry.Entry {
	assignment := c.Object(fields{
		"departmentId": number(), "supervisorId": number(), "jobId": number(),
		"job": c.Str(1, 255), "employment": c.Str(1, 255),
	})
	input := changeInput(fields{"actualDate": dateSchema(), "assignment": c.ConfidentialField(assignment)}, "actualDate", "assignment")
	return entry(completeEmployeeName, "Complete missing employment details for an imported employee", "write",
		input, ack(), c.Handler{ExecuteTx: p.completeEmployee}, "hr.employee.completed")
}

// Only fill absent values. A transfer may have established some or all of the
// assignment since import. Changing those values requires a personnel change.
func completedAssignment(current, patch object) (object, error) {
	result := maps.Clone(current)
	for key, value := range patch {
		if str(current, key) != "" || integer(current, key) != 0 || key == "jobId" && str(current, "job") != "" {
			return nil, c.Problem("conflict")
		}
		if key == "job" || key == "employment" {
			value = str(patch, key)
		}
		result[key] = value
	}
	for _, key := range []string{"departmentId", "supervisorId", "job", "employment"} {
		if str(result, key) == "" && integer(result, key) == 0 {
			return nil, c.Invalid("required", "assignment."+key, "")
		}
	}
	return result, nil
}

func (p Plugin) completeEmployee(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	service := p.Core.Identity.WithReadQueries(dbgen.New(tx))
	s, err := authorizeHR(ctx, service, completeEmployeeName)
	if err != nil {
		return c.Output{}, err
	}
	for _, name := range []string{staffGetName, rosterImportName} {
		scope, err := authorizeHR(ctx, service, name)
		if err != nil {
			return c.Output{}, err
		}
		s.all = s.all && scope.all
	}
	day := str(in, "actualDate")
	var id, revision int64
	var current object
	var datesOK bool
	err = tx.QueryRow(ctx, `SELECT e.id,e.revision,e.assignment,
 (e.probation_due IS NULL OR e.probation_due >= $6::text::date)
 AND NOT EXISTS (SELECT 1 FROM hr_changes x WHERE x.tenant_id=e.tenant_id AND x.employee_id=e.id
   AND x.stage='applied' AND x.effective_date < $6::text::date)
 FROM hr_employees e WHERE `+staffScope+` AND e.id::text=$5 AND e.actual_date IS NULL
 AND e.onboarding_id IS NULL AND e.account_id IS NOT NULL FOR UPDATE OF e`,
		s.tenant, s.all, s.actor, s.org, str(in, "id"), day).Scan(&id, &revision, &current, &datesOK)
	if err != nil {
		return c.Output{}, readError(err)
	}
	if revision != integer(in, "revision") {
		return c.Output{}, c.Problem("conflict")
	}
	if !datesOK {
		return c.Output{}, c.Invalid("hrArrivalAfterChange", "actualDate", "")
	}
	patch := in["assignment"].(object)
	assignment, err := completedAssignment(current, patch)
	if err != nil {
		return c.Output{}, err
	}
	if err = p.checkReferences(ctx, tx, patch); err != nil {
		return c.Output{}, err
	}
	if err = p.validateCatalog(ctx, tx, assignment, current, "assignment"); err != nil {
		return c.Output{}, err
	}
	err = tx.QueryRow(ctx, `UPDATE hr_employees e SET actual_date=$7::text::date,assignment=$8,
 revision=revision+1,assignment_revision=revision+1,
 history=jsonb_build_array(jsonb_build_object('actorId',$3::bigint,'event','complete','at',now(),'effectiveDate',$7::text))||history
 WHERE `+staffScope+` AND e.id=$5 AND e.revision=$6 AND e.actual_date IS NULL
 AND EXISTS (SELECT 1 FROM identity_departments d WHERE d.tenant_id=e.tenant_id
   AND d.organization_id=e.organization_id AND d.id=$9 AND d.status='active')
 RETURNING revision`, s.tenant, s.all, s.actor, s.org, id, revision, day, assignment, integer(assignment, "departmentId")).Scan(&revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{}, c.Invalid("hrReference", "assignment.departmentId", "")
	}
	if err != nil {
		return c.Output{}, err
	}
	return employeeEvent(id, revision, "hr.employee.completed"), nil
}
