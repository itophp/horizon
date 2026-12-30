package digitalemployees

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"horizon/foundation/kernel/capability/contracts"

	db "horizon/internal/repository/dbgen/digitalemployeedb"
)

func timestamp(v pgtype.Timestamptz) string { return v.Time.UTC().Format(time.RFC3339Nano) }
func employeeData(e db.EmployeeRow) map[string]any {
	return map[string]any{"id": e.ID, "name": e.Name, "role": e.Role, "scope": e.Scope, "owner": e.Owner, "revision": e.Revision, "createdAt": timestamp(e.CreatedAt)}
}

func (m *Module) read(ctx context.Context, name string, in contracts.Input) (contracts.Output, error) {
	principal, err := trialPrincipal(ctx, name)
	if err != nil {
		return contracts.Output{}, err
	}
	tenant := principal.TenantID
	filter := struct {
		ID, EmployeeID int64
		TaskID         int64
		State, Keyword string
		Page, PageSize int32
	}{Page: 1, PageSize: 20}
	if err = contracts.Bind(in, &filter); err != nil {
		return contracts.Output{}, err
	}
	q := db.New(m.Pool)
	offset, size := (filter.Page-1)*filter.PageSize, filter.PageSize
	items := make([]map[string]any, 0, size)
	var total int64
	switch name {
	case prefix + "employee.get":
		row, e := q.Employee(ctx, db.EmployeeParams{TenantID: tenant, ID: filter.ID})
		if e != nil {
			return contracts.Output{}, publicError(e)
		}
		return contracts.Output{Data: employeeData(row)}, nil
	case prefix + "employee.list":
		if total, err = q.EmployeeCount(ctx, tenant); err != nil {
			break
		}
		rows, e := q.Employees(ctx, db.EmployeesParams{TenantID: tenant, PageSize: size, PageOffset: offset})
		if e != nil {
			return contracts.Output{}, publicError(e)
		}
		for _, row := range rows {
			items = append(items, employeeData(db.EmployeeRow(row)))
		}
	case prefix + "duty.list":
		if total, err = q.DutyCount(ctx, db.DutyCountParams{TenantID: tenant, EmployeeID: filter.EmployeeID}); err != nil {
			break
		}
		rows, e := q.Duties(ctx, db.DutiesParams{TenantID: tenant, EmployeeID: filter.EmployeeID, PageSize: size, PageOffset: offset})
		if e != nil {
			return contracts.Output{}, publicError(e)
		}
		for _, d := range rows {
			row := map[string]any{"id": d.ID, "employeeId": d.EmployeeID, "employeeName": d.EmployeeName,
				"version": d.Version, "source": d.Source, "goal": d.Goal, "criteria": d.Criteria, "agentRef": d.AgentRef,
				"agentLinked": d.AgentRef != "", "enabled": d.Enabled, "createdAt": timestamp(d.CreatedAt), "autoEnabled": d.ApprovalID.Valid}
			if d.ApprovalID.Valid {
				row["approvalId"] = d.ApprovalID.Int64
			}
			items = append(items, row)
		}
	case prefix + "item.list":
		if total, err = q.ItemCount(ctx, tenant); err != nil {
			break
		}
		rows, e := q.Items(ctx, db.ItemsParams{TenantID: tenant, PageSize: size, PageOffset: offset})
		if e != nil {
			return contracts.Output{}, publicError(e)
		}
		for _, i := range rows {
			data := map[string]any{"id": i.ID, "employeeName": i.EmployeeName, "dutyId": i.DutyID, "version": i.Version, "source": i.Source,
				"objectRef": i.ObjectRef, "sample": i.Sample, "observedAt": timestamp(i.ObservedAt), "action": i.Action, "reason": i.Reason, "reviewed": i.Reviewed}
			if i.ReviewAt.Valid {
				data["reviewAt"] = timestamp(i.ReviewAt)
			}
			if i.Gap.Valid {
				data["gap"] = i.Gap.Int64
			}
			items = append(items, data)
		}
	case prefix + "record.list":
		if total, err = q.RecordCount(ctx, tenant); err != nil {
			break
		}
		rows, e := q.Records(ctx, db.RecordsParams{TenantID: tenant, PageSize: size, PageOffset: offset})
		if e != nil {
			return contracts.Output{}, publicError(e)
		}
		for _, r := range rows {
			data := map[string]any{"id": r.ID, "employeeName": r.EmployeeName, "dutyId": r.DutyID, "version": r.Version, "source": r.Source,
				"objectRef": r.ObjectRef, "sample": r.Sample, "observedAt": timestamp(r.ObservedAt), "eventKey": r.EventKey,
				"action": r.Action, "reason": r.Reason, "createdAt": timestamp(r.CreatedAt), "itemId": r.ItemID}
			if r.Gap.Valid {
				data["gap"] = r.Gap.Int64
			}
			items = append(items, data)
		}
	default:
		items, total, err = readTrial(ctx, q, tenant, principal.Account.ID, name, filter.State, filter.TaskID, filter.Keyword, size, offset)
	}
	if err != nil {
		return contracts.Output{}, publicError(err)
	}
	return contracts.Output{Data: map[string]any{"items": items, "total": total}}, nil
}
