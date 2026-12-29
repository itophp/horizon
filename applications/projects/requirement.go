package projects

import (
	"context"
	"encoding/json"
	"fmt"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen/projectdb"

	"github.com/jackc/pgx/v5"
)

const (
	RequirementSavedEvent     = "project.requirement.saved"
	RequirementConfirmedEvent = "project.requirement.baseline.confirmed"
	requirementManifest       = "project_requirement_manifest"
	requirementItem           = "project_requirement_item_revision"
	requirementEntry          = "project_requirement_manifest_item"
	requirementBaseline       = "project_requirement_baseline"
)

func (m *Module) requirementEntries() []registry.Entry {
	plans := readBase("project.requirement.planSearch", "Find requirement plans",
		"Find project plans by title within the caller's project membership.", "project_plan")
	plans.Reads = []string{"project_plan", "project_member"}
	plans.Input = contracts.Object(map[string]*contracts.Schema{
		"projectId": projectIDSchema(), "query": contracts.Text(),
	}, "projectId")
	plans.Output = contracts.Object(map[string]*contracts.Schema{
		"items": {Type: "array", Items: contracts.Object(map[string]*contracts.Schema{
			"id": projectIDSchema(), "title": contracts.Text(),
		}, "id", "title")},
	}, "items")
	plans.Loggable = []string{"projectId"}

	get := readBase("project.requirement.workspaceGet", "Read requirement workspace",
		"Read the current plan draft and its confirmed requirement snapshots.", requirementManifest)
	get.Reads = []string{requirementManifest, requirementItem, requirementEntry, requirementBaseline, "project_plan", "project_member"}
	get.Input = contracts.Object(map[string]*contracts.Schema{
		"projectId": projectIDSchema(), "planId": projectIDSchema(),
	}, "projectId", "planId")
	get.Output = contracts.Object(map[string]*contracts.Schema{
		"revision": contracts.Int(0, 1<<53), "document": contracts.Text(),
		"baselines": {Type: "array", Items: contracts.Object(map[string]*contracts.Schema{
			"id": projectIDSchema(), "revision": projectIDSchema(), "document": contracts.Text(),
			"confirmedBy": projectIDSchema(), "confirmedAt": contracts.Text(),
		}, "id", "revision", "document", "confirmedBy", "confirmedAt")},
	}, "revision", "document", "baselines")
	get.Loggable = []string{"projectId", "planId"}

	save := writeBase("project.requirement.batchApply", "Save plan requirements",
		"Atomically append a validated plan draft if the expected revision is still current.",
		requirementManifest, WritePermission, RequirementSavedEvent)
	save.Reads = []string{"project", "project_member", "project_plan", requirementManifest, requirementEntry, requirementItem}
	save.Writes = []string{requirementManifest, requirementEntry, requirementItem}
	save.Entities = save.Writes
	save.Input = contracts.Object(map[string]*contracts.Schema{
		"projectId": projectIDSchema(), "planId": projectIDSchema(),
		"expectedRevision": contracts.Int(0, 1<<53), "document": contracts.Text(),
	}, "projectId", "planId", "expectedRevision", "document")
	save.Output = contracts.Object(map[string]*contracts.Schema{"revision": projectIDSchema()}, "revision")
	save.Loggable = []string{"projectId", "planId", "expectedRevision"}

	confirm := writeBase("project.requirement.baselineConfirm", "Confirm requirement baseline",
		"Pin the submitted plan revision as an immutable baseline. This does not release a feature.",
		requirementBaseline, WritePermission, RequirementConfirmedEvent)
	confirm.Reads = []string{"project", "project_member", "project_plan", requirementManifest}
	confirm.Writes = []string{requirementBaseline}
	confirm.Input = contracts.Object(map[string]*contracts.Schema{
		"projectId": projectIDSchema(), "planId": projectIDSchema(), "expectedRevision": projectIDSchema(),
	}, "projectId", "planId", "expectedRevision")
	confirm.Output = contracts.Object(map[string]*contracts.Schema{
		"revision": projectIDSchema(), "id": projectIDSchema(),
	}, "revision", "id")
	confirm.Loggable = []string{"projectId", "planId", "expectedRevision"}

	return append(m.libraryEntries(),
		registry.Entry{Definition: plans, Handler: contracts.Handler{Execute: m.requirementPlans}},
		registry.Entry{Definition: get, Handler: contracts.Handler{Execute: m.readRequirements}},
		registry.Entry{Definition: save, Handler: contracts.Handler{ExecuteTx: applyRequirements}},
		registry.Entry{Definition: confirm, Handler: contracts.Handler{ExecuteTx: confirmRequirements}},
	)
}

func (m *Module) requirementPlans(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return contracts.Output{}, contracts.Problem("unauthenticated")
	}
	rows, err := projectdb.New(m.Pool).RequirementPlans(ctx, projectdb.RequirementPlansParams{
		TenantID: p.TenantID, ProjectID: integer(in, "projectId"), AccountID: p.Account.ID, Keyword: text(in, "query"),
	})
	if err != nil {
		return contracts.Output{}, err
	}
	if len(rows) == 0 {
		return contracts.Output{}, contracts.Problem("not_found")
	}
	items := make([]any, 0, len(rows))
	for _, row := range rows {
		if row.ID.Valid {
			items = append(items, map[string]any{"id": row.ID.Int64, "title": row.Title.String})
		}
	}
	return contracts.Output{Data: map[string]any{"items": items}, Summary: fmt.Sprintf("plans=%d", len(items))}, nil
}

func (m *Module) readRequirements(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return contracts.Output{}, contracts.Problem("unauthenticated")
	}
	rows, err := projectdb.New(m.Pool).RequirementWorkspace(ctx, projectdb.RequirementWorkspaceParams{
		TenantID: p.TenantID, ProjectID: integer(in, "projectId"), PlanID: integer(in, "planId"), AccountID: p.Account.ID,
	})
	if err != nil {
		return contracts.Output{}, err
	}
	if len(rows) == 0 {
		return contracts.Output{}, contracts.Problem("not_found")
	}
	baselines := make([]any, 0, len(rows))
	var draft string
	for i, row := range rows {
		if row.Revision == 0 {
			continue
		}
		sections := map[string]json.RawMessage{"schemaVersion": json.RawMessage("1")}
		for _, kind := range requirementKinds {
			sections[kind] = json.RawMessage("[]")
		}
		if err := json.Unmarshal(row.Sections, &sections); err != nil {
			return contracts.Output{}, err
		}
		raw, err := json.Marshal(sections)
		if err != nil {
			return contracts.Output{}, err
		}
		if i == 0 {
			draft = string(raw)
		}
		if row.BaselineID.Valid {
			baselines = append(baselines, map[string]any{
				"id": row.BaselineID.Int64, "revision": row.Revision, "document": string(raw),
				"confirmedBy": row.ConfirmedBy.Int64, "confirmedAt": timeText(row.ConfirmedAt),
			})
		}
	}
	return contracts.Output{Data: map[string]any{
		"revision": rows[0].Revision, "document": draft, "baselines": baselines,
	}, Summary: fmt.Sprintf("revision=%d", rows[0].Revision)}, nil
}

// A lock on the plan covers the first insert as well as subsequent saves.
// The locks on the project and membership hold authorization until commit.
func lockRequirements(ctx context.Context, q *projectdb.Queries, in contracts.Input) (projectdb.RequirementLockPlanParams, error) {
	var scope projectdb.RequirementLockPlanParams
	p, err := identity.Current(ctx)
	if err != nil {
		return scope, contracts.Problem("unauthenticated")
	}
	scope = projectdb.RequirementLockPlanParams{
		TenantID: p.TenantID, ProjectID: integer(in, "projectId"), PlanID: integer(in, "planId"), AccountID: p.Account.ID,
	}
	status, err := q.RequirementLockPlan(ctx, scope)
	if err != nil {
		return scope, problem(err)
	}
	if status == "archived" {
		return scope, contracts.Problem("conflict")
	}
	revision, err := q.RequirementHead(ctx, projectdb.RequirementHeadParams{
		TenantID: scope.TenantID, ProjectID: scope.ProjectID, PlanID: scope.PlanID,
	})
	if err != nil {
		return scope, err
	}
	if revision != integer(in, "expectedRevision") {
		return scope, contracts.Problem("conflict")
	}
	return scope, nil
}

func applyRequirements(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	q := projectdb.New(tx)
	scope, err := lockRequirements(ctx, q, in)
	if err != nil {
		return contracts.Output{}, err
	}
	document := []byte(in["document"].(string))
	if err := validateRequirementDocument(document); err != nil {
		return contracts.Output{}, err
	}
	revision := integer(in, "expectedRevision") + 1
	id, err := q.RequirementAppendManifest(ctx, projectdb.RequirementAppendManifestParams{
		TenantID: scope.TenantID, ProjectID: scope.ProjectID, PlanID: scope.PlanID, Revision: revision, CreatedBy: scope.AccountID,
	})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	if err := q.RequirementAppendItems(ctx, projectdb.RequirementAppendItemsParams{
		TenantID: scope.TenantID, ProjectID: scope.ProjectID, PlanID: scope.PlanID, Revision: revision, Document: document,
	}); err != nil {
		return contracts.Output{}, problem(err)
	}
	return contracts.Output{
		Data: map[string]any{"revision": revision}, Summary: fmt.Sprintf("saved revision=%d", revision),
		Events: event(RequirementSavedEvent, requirementManifest, id, map[string]any{
			"projectId": scope.ProjectID, "planId": scope.PlanID, "revision": revision,
		}),
	}, nil
}

func confirmRequirements(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	q := projectdb.New(tx)
	scope, err := lockRequirements(ctx, q, in)
	if err != nil {
		return contracts.Output{}, err
	}
	revision := integer(in, "expectedRevision")
	id, err := q.RequirementConfirm(ctx, projectdb.RequirementConfirmParams{
		TenantID: scope.TenantID, ProjectID: scope.ProjectID, PlanID: scope.PlanID, Revision: revision, ConfirmedBy: scope.AccountID,
	})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	return contracts.Output{
		Data: map[string]any{"revision": revision, "id": id}, Summary: fmt.Sprintf("confirmed baseline=%d", id),
		Events: event(RequirementConfirmedEvent, requirementBaseline, id, map[string]any{
			"projectId": scope.ProjectID, "planId": scope.PlanID, "revision": revision, "baselineId": id,
		}),
	}, nil
}
