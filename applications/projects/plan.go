package projects

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"

	"github.com/jackc/pgx/v5"
)

// planTransitions maps a target state to the states it may be entered from.
var planTransitions = map[string][]string{
	"in_progress": {"pending", "done"},
	"done":        {"in_progress"},
	"cancelled":   {"pending", "in_progress"},
}

// Check the owner in a fresh statement after taking the same project lock as
// member removal. A concurrent removal must either see the plan or finish first.
func lockPlanOwner(ctx context.Context, q *dbgen.Queries, p *identity.Principal, projectID, ownerID int64) error {
	if _, err := q.ProjectLockMembership(ctx, dbgen.ProjectLockMembershipParams{TenantID: p.TenantID, ID: projectID, ActorID: p.Account.ID}); err != nil {
		return problem(err)
	}
	member, err := q.ProjectMemberExists(ctx, dbgen.ProjectMemberExistsParams{
		TenantID: p.TenantID, ProjectID: projectID, AccountID: ownerID,
	})
	if err != nil {
		return err
	}
	if !member {
		return contracts.Invalid("projectMember", "ownerId", "")
	}
	return nil
}

func (m *Module) createPlan(ctx context.Context, q *dbgen.Queries, p *identity.Principal, in contracts.Input) (contracts.Output, error) {
	projectID, ownerID := integer(in, "projectId"), integer(in, "ownerId")
	title := text(in, "title")
	planType := text(in, "planType")
	if planType == "" {
		planType = "phase"
	}
	if projectID < 1 {
		return contracts.Output{}, contracts.Invalid("minimum", "projectId", "1")
	}
	if ownerID < 1 {
		return contracts.Output{}, contracts.Invalid("minimum", "ownerId", "1")
	}
	if title == "" {
		return contracts.Output{}, contracts.Invalid("required", "title", "")
	}
	if !allowed(planType, planTypes...) {
		return contracts.Output{}, contracts.Invalid("enum", "planType", strings.Join(planTypes, ", "))
	}
	priority := text(in, "priority")
	if priority == "" {
		priority = "normal"
	}
	if !allowed(priority, priorities...) {
		return contracts.Output{}, contracts.Invalid("enum", "priority", strings.Join(priorities, ", "))
	}
	due, err := dateValue(in, "dueDate")
	if err != nil {
		return contracts.Output{}, err
	}
	if err := lockPlanOwner(ctx, q, p, projectID, ownerID); err != nil {
		return contracts.Output{}, err
	}
	id, err := q.ProjectPlanCreate(ctx, dbgen.ProjectPlanCreateParams{
		TenantID: p.TenantID, ProjectID: projectID, PlanType: planType, Title: title,
		Content: text(in, "content"), Priority: priority, DueDate: due,
		OwnerID: ownerID, CreatedBy: p.Account.ID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// Membership and the responsible member were checked above, so the only
		// remaining reason for no row is an archived project.
		return contracts.Output{}, contracts.Problem("conflict")
	}
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	return contracts.Output{
		Data:    map[string]any{"id": id},
		Summary: fmt.Sprintf("plan=%d project=%d", id, projectID),
		Events: event(PlanCreatedEvent, "project_plan", id, map[string]any{
			"planId": id, "projectId": projectID, "title": title, "ownerId": ownerID,
		}),
	}, nil
}

func (m *Module) getPlan(ctx context.Context, q *dbgen.Queries, p *identity.Principal, in contracts.Input) (contracts.Output, error) {
	row, err := q.ProjectPlanGet(ctx, dbgen.ProjectPlanGetParams{
		TenantID: p.TenantID, ID: integer(in, "id"), AccountID: p.Account.ID,
	})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	return contracts.Output{
		Data: map[string]any{
			"id": row.ID, "projectId": row.ProjectID, "planType": row.PlanType,
			"title": row.Title, "content": row.Content, "status": row.Status,
			"priority": row.Priority, "dueDate": dateText(row.DueDate),
			"ownerId": row.OwnerID, "ownerName": optText(row.OwnerName),
			"createdAt": timeText(row.CreatedAt), "updatedAt": timeText(row.UpdatedAt),
		},
		Summary: fmt.Sprintf("plan=%d", row.ID),
	}, nil
}

func (m *Module) listPlans(ctx context.Context, q *dbgen.Queries, p *identity.Principal, in contracts.Input) (contracts.Output, error) {
	projectID := integer(in, "projectId")
	if _, err := q.ProjectGet(ctx, dbgen.ProjectGetParams{TenantID: p.TenantID, ID: projectID, AccountID: p.Account.ID}); err != nil {
		return contracts.Output{}, problem(err)
	}
	rows, err := q.ProjectPlanList(ctx, dbgen.ProjectPlanListParams{
		TenantID: p.TenantID, ProjectID: projectID, AccountID: p.Account.ID,
		MaxRows: boundedLimit(in, 50, 100),
	})
	if err != nil {
		return contracts.Output{}, err
	}
	items := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		items = append(items, map[string]any{
			"id": row.ID, "projectId": row.ProjectID, "planType": row.PlanType,
			"title": row.Title, "status": row.Status, "priority": row.Priority,
			"dueDate": dateText(row.DueDate), "ownerId": row.OwnerID, "ownerName": optText(row.OwnerName),
			"createdAt": timeText(row.CreatedAt), "updatedAt": timeText(row.UpdatedAt),
		})
	}
	return contracts.Output{Data: map[string]any{"items": items}, Summary: fmt.Sprintf("plans=%d", len(items))}, nil
}

func (m *Module) updatePlan(ctx context.Context, q *dbgen.Queries, p *identity.Principal, in contracts.Input) (contracts.Output, error) {
	id, ownerID := integer(in, "id"), integer(in, "ownerId")
	title := text(in, "title")
	if id < 1 {
		return contracts.Output{}, contracts.Invalid("minimum", "id", "1")
	}
	if ownerID < 1 {
		return contracts.Output{}, contracts.Invalid("minimum", "ownerId", "1")
	}
	if title == "" {
		return contracts.Output{}, contracts.Invalid("required", "title", "")
	}
	planType := text(in, "planType")
	if planType == "" {
		planType = "phase"
	}
	priority := text(in, "priority")
	if priority == "" {
		priority = "normal"
	}
	if !allowed(planType, planTypes...) {
		return contracts.Output{}, contracts.Invalid("enum", "planType", strings.Join(planTypes, ", "))
	}
	if !allowed(priority, priorities...) {
		return contracts.Output{}, contracts.Invalid("enum", "priority", strings.Join(priorities, ", "))
	}
	due, err := dateValue(in, "dueDate")
	if err != nil {
		return contracts.Output{}, err
	}
	current, err := q.ProjectPlanGet(ctx, dbgen.ProjectPlanGetParams{TenantID: p.TenantID, ID: id, AccountID: p.Account.ID})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	if err := lockPlanOwner(ctx, q, p, current.ProjectID, ownerID); err != nil {
		return contracts.Output{}, err
	}
	rows, err := q.ProjectPlanUpdate(ctx, dbgen.ProjectPlanUpdateParams{
		PlanType: planType, Title: title, Content: text(in, "content"), Priority: priority,
		DueDate: due, OwnerID: ownerID, TenantID: p.TenantID, ID: id, ActorID: p.Account.ID,
	})
	if err != nil {
		return contracts.Output{}, err
	}
	if rows != 1 {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	return contracts.Output{
		Data:    map[string]any{"id": id},
		Summary: fmt.Sprintf("plan=%d", id),
		Events: event(PlanUpdatedEvent, "project_plan", id, map[string]any{
			"planId": id, "projectId": current.ProjectID, "title": title, "ownerId": ownerID,
		}),
	}, nil
}

func (m *Module) changePlanStatus(ctx context.Context, q *dbgen.Queries, p *identity.Principal, in contracts.Input) (contracts.Output, error) {
	id, from, to := integer(in, "id"), text(in, "from"), text(in, "status")
	if id < 1 {
		return contracts.Output{}, contracts.Invalid("minimum", "id", "1")
	}
	if !allowed(from, planStates...) {
		return contracts.Output{}, contracts.Invalid("enum", "from", strings.Join(planStates, ", "))
	}
	if !allowed(to, planStates...) {
		return contracts.Output{}, contracts.Invalid("enum", "status", strings.Join(planStates, ", "))
	}
	if !reachable(planTransitions, from, to) {
		return contracts.Output{}, contracts.Invalid("transition", "status", from+" → "+to)
	}
	rows, err := q.ProjectPlanStatusChange(ctx, dbgen.ProjectPlanStatusChangeParams{
		ToStatus: to, TenantID: p.TenantID, ID: id, FromStatus: from, ActorID: p.Account.ID,
	})
	if err != nil {
		return contracts.Output{}, err
	}
	if rows != 1 {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	return contracts.Output{
		Data:    map[string]any{"id": id, "status": to},
		Summary: fmt.Sprintf("plan=%d status=%s", id, to),
		Events:  event(PlanStatusEvent, "project_plan", id, map[string]any{"planId": id, "from": from, "status": to}),
	}, nil
}
