package projects

import (
	"context"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	workflow "horizon/foundation/kernel/workflow/spec"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"

	"github.com/jackc/pgx/v5"
)

const (
	projectCreateVersion          = "2.0.0"
	projectCreateWorkflow         = "project-create"
	projectCreateWorkflowVersion  = "1.0.0"
	projectCreateValidateCode     = "project.create.validateCode"
	projectCreatePersist          = "project.create.persist"
	projectCreationCompletedEvent = "project.creation.completed"
)

// Workflows are the projects application's durable flows. They travel with
// the application; the kernel workflow engine only executes definitions the
// deployment assembles from plugins.
func Workflows() []workflow.Definition {
	return []workflow.Definition{
		createWorkflow(),
		workflow.RuntimeAnalysis("project", "projects", "project.detail", "project.task.list@1.0.0"),
	}
}

func createWorkflowDefinition() contracts.Definition {
	d := createDefinition()
	d.Version = projectCreateVersion
	d.Layer = contracts.LayerOrchestration
	d.Executor = "workflow:" + projectCreateWorkflow + "@" + projectCreateWorkflowVersion
	d.Tags = append(d.Tags, contracts.TagCreatesOwnedResource)
	d.SuccessEvents = []string{projectCreationCompletedEvent}
	return d
}

func (m *Module) createWorkflowEntries() []registry.Entry {
	owner := createWorkflowDefinition()
	privateTags := []string{"internal-only", "parent:" + owner.Key()}
	origins := []contracts.Origin{contracts.OriginCapability}

	validate := base(projectCreateValidateCode, "Validate project code", "Reject project codes containing Han characters.", "project")
	validate.Tags = privateTags
	validate.AllowedOrigins = origins
	validate.ReadOnly = true
	validate.Input = contracts.Object(map[string]*contracts.Schema{"code": owner.Input.Properties["code"]}, "code")
	validate.Output = validate.Input

	persist := createDefinition()
	persist.Name = projectCreatePersist
	persist.Title = "Persist new project"
	persist.Executor = "go:projects." + projectCreatePersist
	persist.Permission = ""
	persist.Risk = contracts.RiskLow
	persist.Tags = privateTags
	persist.AllowedOrigins = origins

	return []registry.Entry{
		{Definition: owner},
		{Definition: validate, Handler: contracts.Handler{Execute: func(_ context.Context, in contracts.Input) (contracts.Output, error) {
			code := text(in, "code")
			if err := validateProjectCode(code); err != nil {
				return contracts.Output{}, err
			}
			return contracts.Output{Data: map[string]any{"code": code}}, nil
		}}},
		{Definition: persist, Handler: contracts.Handler{ExecuteTx: func(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
			p, err := identity.Current(ctx)
			if err != nil {
				return contracts.Output{}, err
			}
			return m.createProject(ctx, dbgen.New(tx), p, in)
		}}},
	}
}

func createWorkflow() workflow.Definition {
	const validate, persist = "validate_code", "create_project"
	id := workflow.Mapping{From: persist, Field: "id"}
	return workflow.Definition{
		Name:    projectCreateWorkflow,
		Version: projectCreateWorkflowVersion,
		Input:   createWorkflowDefinition().Input,
		Steps: []workflow.Step{
			{ID: validate, Capability: projectCreateValidateCode, Version: "1.0.0", Input: map[string]workflow.Mapping{
				"code": {From: "input", Field: "code"},
			}},
			{ID: persist, Capability: projectCreatePersist, Version: "1.0.0", Input: map[string]workflow.Mapping{
				"code": {From: validate, Field: "code"}, "name": {From: "input", Field: "name"},
				"priority": {From: "input", Field: "priority"}, "dueDate": {From: "input", Field: "dueDate"},
			}},
		},
		Result: map[string]workflow.Mapping{"id": id},
		SuccessEvents: []workflow.SuccessEvent{{
			Type: projectCreationCompletedEvent, AggregateType: "project", AggregateID: id,
			Payload: map[string]workflow.Mapping{"projectId": id},
		}},
	}
}
