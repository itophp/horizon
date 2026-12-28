package projects

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/identity"
	"horizon/foundation/system/memory"
	"horizon/internal/repository/dbgen"
	"horizon/internal/repository/dbgen/projectdb"
)

// Memory contributes the project scope to the platform memory catalog.
// Its parent uses the project's Gateway binding for membership authorization.
type Memory struct{ *Module }

func (m Memory) Entries() []registry.Entry {
	var entries []registry.Entry
	for _, d := range projectMemoryDefinitions() {
		memory.ApplyEntryPolicy(&d)
		name := d.Name
		var handler contracts.Handler
		switch {
		case d.Layer == contracts.LayerOrchestration:
			handler.Execute = func(ctx context.Context, in contracts.Input) (contracts.Output, error) {
				if err := memory.AuthorizeConfirmation(ctx, in); err != nil {
					return contracts.Output{}, err
				}
				return m.projectFlow(ctx, name, in)
			}
		case d.ReadOnly:
			handler.Execute = func(ctx context.Context, in contracts.Input) (contracts.Output, error) {
				return m.readProjectData(ctx, name, in)
			}
		default:
			handler.ExecuteTx = func(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
				out, err := m.writeProjectData(ctx, tx, name, in)
				return memory.CheckConfirmation(ctx, tx, in, out, err)
			}
		}
		entries = append(entries, registry.Entry{Definition: d, Handler: handler})
	}
	return entries
}

func projectMemoryDefinitions() []contracts.Definition {
	partition := &contracts.Schema{Type: "string", Enum: []string{"agent", "activity", "exception", "business", "knowledge", "execution"}}
	projectID := contracts.Int(1, 1<<53)
	createInput := contracts.Object(map[string]*contracts.Schema{"projectId": projectID, "partition": memory.WritablePartition(), "memoryType": contracts.Str(1, 100), "title": contracts.Str(1, 200), "summary": contracts.Str(0, 4000), "sourceEventId": contracts.Str(1, 256)}, "projectId", "partition", "memoryType", "title", "summary")
	memory.AddValiditySchema(createInput)
	listInput := contracts.Object(map[string]*contracts.Schema{"projectId": projectID, "partition": partition, "beforeId": contracts.Int(0, 1<<53), "limit": contracts.Int(1, 100)}, "projectId")
	memory.AddListFilterSchema(listInput)
	getInput := contracts.Object(map[string]*contracts.Schema{"projectId": projectID, "id": contracts.Int(1, 1<<53)}, "projectId", "id")
	changeInput := contracts.Object(map[string]*contracts.Schema{"projectId": projectID, "id": contracts.Int(1, 1<<53), "version": contracts.Int(1, 1<<53)}, "projectId", "id", "version")
	correctInput := contracts.Object(map[string]*contracts.Schema{"projectId": projectID, "id": contracts.Int(1, 1<<53), "version": contracts.Int(1, 1<<53), "title": contracts.Str(1, 200), "summary": contracts.Str(0, 4000)}, "projectId", "id", "version", "title", "summary")
	listOutput := contracts.Object(map[string]*contracts.Schema{"items": {Type: "array", Items: memory.ItemSchema()}}, "items")
	source := contracts.Object(map[string]*contracts.Schema{"eventId": contracts.Str(1, 256), "eventType": contracts.Str(1, 256), "occurredAt": contracts.Str(1, 64), "correlationId": {Type: "string"}}, "eventId", "eventType", "occurredAt", "correlationId")
	sourcesOutput := contracts.Object(map[string]*contracts.Schema{"sources": {Type: "array", Items: source}}, "sources")
	eventsInput := contracts.Object(map[string]*contracts.Schema{
		"projectId": projectID, "eventType": contracts.Str(1, 256),
		"beforeId": contracts.Int(0, 1<<53), "limit": contracts.Int(1, 100),
	}, "projectId")
	event := contracts.Object(map[string]*contracts.Schema{
		"id": contracts.Int(1, 1<<53), "eventId": contracts.Str(1, 256), "eventType": contracts.Str(1, 256),
		"occurredAt": contracts.Str(1, 64), "correlationId": {Type: "string"},
		"resourceType": {Type: "string", Enum: []string{"project", "project_task"}}, "resourceId": contracts.Str(1, 256),
	}, "id", "eventId", "eventType", "occurredAt", "correlationId", "resourceType", "resourceId")
	eventsOutput := contracts.Object(map[string]*contracts.Schema{"events": {Type: "array", Items: event}}, "events")
	outer := func(name, permission string, input, output *contracts.Schema, read bool) contracts.Definition {
		d := contracts.Definition{Layer: contracts.LayerOrchestration, Name: name, Version: "1.0.0", Title: name, Description: "Authorize the project and manage its memory through registered capabilities.", Domain: "memory", Entity: "memory_item", Permission: permission, Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto, ReadOnly: read, TransientResult: read, Executor: "go:" + name, Input: input, Output: output, Loggable: []string{"projectId", "beforeId", "limit"}}
		if !read {
			d.Risk = contracts.RiskMedium
			d.Idempotency = contracts.Idempotency{Required: true, Scope: "tenant+operation+key"}
			d.SuccessEvents = []string{name + ".completed"}
			d.Loggable = []string{"projectId"}
		}
		return d
	}
	data := func(name, parent, permission string, input, output *contracts.Schema, read bool) contracts.Definition {
		d := contracts.Definition{Layer: contracts.LayerAtomic, Name: name, Version: "1.0.0", Title: name, Description: "Internal tenant and project scoped memory operation authorized by its parent.", Domain: "memory", Entity: "memory_item", Permission: permission, Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto, ReadOnly: read, TransientResult: read, Tags: []string{"internal-only", "parent:" + parent + "@1.0.0"}, Executor: "go:" + name, Input: input, Output: output, Loggable: []string{"projectId", "beforeId", "limit"}}
		if read {
			d.Entities = []string{"memory_item", "memory_access_audit"}
		} else {
			d.Risk = contracts.RiskMedium
			d.Idempotency = contracts.Idempotency{Required: true, Scope: "tenant+operation+key"}
			d.SuccessEvents = []string{name + ".completed"}
			d.Loggable = []string{"projectId"}
		}
		return d
	}
	type operation struct {
		name          string
		input, output *contracts.Schema
		read          bool
	}
	ops := []operation{{"create", createInput, memory.MutationSchema(), false}, {"list", listInput, listOutput, true}, {"get", getInput, memory.ItemSchema(), true}, {"sources", getInput, sourcesOutput, true}, {"events", eventsInput, eventsOutput, true}, {"correct", correctInput, memory.MutationSchema(), false}, {"archive", changeInput, memory.MutationSchema(), false}, {"delete", changeInput, memory.MutationSchema(), false}}
	result := make([]contracts.Definition, 0, len(ops)*2)
	for _, op := range ops {
		parent := "memory.project." + op.name
		permission := "memory:write"
		if op.read {
			permission = "memory:read"
		}
		a := outer(parent, permission, op.input, op.output, op.read)
		b := data("memory.project.data."+op.name, parent, permission, op.input, op.output, op.read)
		switch op.name {
		case "events":
			a.Description = "Discover events eligible to serve as memory sources for a project."
			a.Entity, b.Entity = "memory_event", "memory_event"
			a.Entities = []string{"memory_event", "project", "project_task", "project_member"}
			b.Entities = []string{"memory_event", "project_task", "project_member", "memory_access_audit"}
			b.Reads = []string{"memory_event", "project_task", "project_member"}
		case "create":
			a.Entities = []string{"memory_item", "memory_source"}
			b.Entities = []string{"memory_item", "memory_source"}
		case "correct":
			a.Entities = []string{"memory_item", "memory_correction"}
			b.Entities = []string{"memory_item", "memory_correction"}
		case "delete":
			a.Entities = []string{"memory_item", "memory_source", "memory_relation", "memory_correction"}
			b.Entities = []string{"memory_item", "memory_source", "memory_relation", "memory_correction"}
		}
		result = append(result, a, b)
	}
	return result
}

// projectFlow composes existing project authorization with memory operations.
// It never accesses business storage directly; Gateway preserves principal,
// correlation, depth and a stable child idempotency key.
func (m *Module) projectFlow(ctx context.Context, name string, in contracts.Input) (contracts.Output, error) {
	if m.Invoke == nil {
		return contracts.Output{}, contracts.Problem("unavailable")
	}
	p, err := identity.Current(ctx)
	if err != nil {
		return contracts.Output{}, contracts.Problem("unauthenticated")
	}
	read := name == "memory.project.list" || name == "memory.project.get" || name == "memory.project.sources" || name == "memory.project.events"
	if !read && !p.Can("project.update") {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	projectID := memory.ValueInt(in["projectId"])
	if err := m.authorizeProject(ctx, projectID); err != nil {
		return contracts.Output{}, err
	}
	child := strings.Replace(name, "memory.project.", "memory.project.data.", 1)
	result, err := m.Invoke(ctx, child, "1.0.0", in, gateway.ChildKey(ctx, "project-memory"))
	if err != nil {
		return contracts.Output{}, err
	}
	if result.Status != contracts.StatusSucceeded {
		if result.ErrorCode == "" {
			return contracts.Output{}, contracts.Problem("unavailable")
		}
		return contracts.Output{}, result.Problem()
	}
	if read {
		// A membership revoked while the data was fetched must not be returned.
		if err := m.authorizeProject(ctx, projectID); err != nil {
			return contracts.Output{}, err
		}
		return contracts.Output{Data: result.Data}, nil
	}
	return contracts.Output{Data: result.Data, Events: []contracts.Event{{Type: name + ".completed", AggregateType: "project", AggregateID: strconv.FormatInt(projectID, 10), Payload: map[string]any{}}}}, nil
}

func (m *Module) authorizeProject(ctx context.Context, id int64) error {
	result, err := m.Invoke(ctx, "project.get", "1.0.0", contracts.Input{"id": id}, "")
	if err != nil {
		return err
	}
	if result.Status != contracts.StatusSucceeded {
		if result.ErrorCode == "" {
			return contracts.Problem("unavailable")
		}
		return result.Problem()
	}
	return nil
}

func (m *Module) readProjectData(ctx context.Context, name string, in contracts.Input) (contracts.Output, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return contracts.Output{}, contracts.Problem("unauthenticated")
	}
	if !p.Can(name) {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	if m.Pool == nil {
		return contracts.Output{}, contracts.Problem("unavailable")
	}
	q := projectdb.New(m.Pool)
	scope := strconv.FormatInt(memory.ValueInt(in["projectId"]), 10)
	if name == "memory.project.data.events" {
		limit := memory.ValueInt(in["limit"])
		if limit == 0 {
			limit = 30
		}
		eventType, _ := in["eventType"].(string)
		rows, err := q.MemoryListProjectEvents(ctx, projectdb.MemoryListProjectEventsParams{
			TenantID: p.TenantID, AccountID: p.Account.ID, ProjectID: memory.ValueInt(in["projectId"]),
			EventType: eventType, BeforeID: memory.ValueInt(in["beforeId"]), MaxRows: int32(limit),
		})
		if err != nil {
			return contracts.Output{}, err
		}
		events := make([]map[string]any, 0, len(rows))
		for _, row := range rows {
			events = append(events, map[string]any{
				"id": row.ID, "eventId": row.EventID, "eventType": row.EventType,
				"occurredAt": row.OccurredAt.Time.UTC().Format(time.RFC3339Nano), "correlationId": row.CorrelationID,
				"resourceType": row.ResourceType, "resourceId": row.ResourceID,
			})
		}
		return memory.AuditedRead(ctx, dbgen.New(m.Pool), p, "memory.project.events", memory.ValueInt(in["projectId"]), map[string]any{"events": events})
	}
	if name == "memory.project.data.get" || name == "memory.project.data.sources" {
		id := memory.ValueInt(in["id"])
		row, err := q.MemoryGetProject(ctx, projectdb.MemoryGetProjectParams{RecallOnly: memory.IsRecall(ctx), TenantID: p.TenantID, AccountID: p.Account.ID, ScopeID: scope, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return contracts.Output{}, contracts.Problem("not_found")
		}
		if err != nil {
			return contracts.Output{}, err
		}
		if name == "memory.project.data.get" {
			return memory.AuditedRead(ctx, dbgen.New(m.Pool), p, "memory.project.get", id, memory.ItemProjection(row.ID, row.Partition, row.MemoryType, row.Title, row.Summary, row.Status, row.VerificationStatus, row.Version, row.Sensitivity, row.ValidFrom, row.ValidTo))
		}
		rows, err := q.MemoryListProjectSources(ctx, projectdb.MemoryListProjectSourcesParams{TenantID: p.TenantID, AccountID: p.Account.ID, ScopeID: scope, MemoryID: id})
		if err != nil {
			return contracts.Output{}, err
		}
		sources := make([]map[string]any, 0, len(rows))
		for _, r := range rows {
			sources = append(sources, map[string]any{"eventId": r.EventID, "eventType": r.EventType, "occurredAt": r.OccurredAt.Time.UTC().Format(time.RFC3339Nano), "correlationId": r.CorrelationID})
		}
		return memory.AuditedRead(ctx, dbgen.New(m.Pool), p, "memory.project.sources", id, map[string]any{"sources": sources})
	}
	if name != "memory.project.data.list" {
		return contracts.Output{}, contracts.Problem("not_found")
	}
	limit := memory.ValueInt(in["limit"])
	if limit == 0 {
		limit = 30
	}
	partition, _ := in["partition"].(string)
	status, from, before, err := memory.ListFilters(in)
	if err != nil {
		return contracts.Output{}, err
	}
	rows, err := q.MemoryListProject(ctx, projectdb.MemoryListProjectParams{RecallOnly: memory.IsRecall(ctx), TenantID: p.TenantID, AccountID: p.Account.ID, OwnerFilter: memory.ValueInt(in["ownerId"]), ScopeID: scope, PartitionFilter: partition, StatusFilter: status, CreatedFrom: from, CreatedBefore: before, BeforeID: memory.ValueInt(in["beforeId"]), MaxRows: int32(limit)})
	if err != nil {
		return contracts.Output{}, err
	}
	items := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		items = append(items, memory.ItemProjection(r.ID, r.Partition, r.MemoryType, r.Title, r.Summary, r.Status, r.VerificationStatus, r.Version, r.Sensitivity, r.ValidFrom, r.ValidTo))
	}
	return memory.AuditedRead(ctx, dbgen.New(m.Pool), p, "memory.project.list", 0, map[string]any{"items": items})
}

func (m *Module) createProjectData(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return contracts.Output{}, contracts.Problem("unauthenticated")
	}
	if !p.Can("memory.project.data.create") || !p.Can("project.update") {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	partition, _ := in["partition"].(string)
	kind, _ := in["memoryType"].(string)
	title, _ := in["title"].(string)
	summary, _ := in["summary"].(string)
	from, to, err := memory.Validity(in)
	if err != nil {
		return contracts.Output{}, err
	}
	projectID := memory.ValueInt(in["projectId"])
	if err := lockProjectMembership(ctx, projectdb.New(tx), p, projectID); err != nil {
		return contracts.Output{}, err
	}
	row, err := projectdb.New(tx).MemoryCreateProject(ctx, projectdb.MemoryCreateProjectParams{VerificationStatus: memory.Verification(in), TenantID: p.TenantID, Partition: partition, MemoryType: kind, ScopeID: strconv.FormatInt(projectID, 10), OwnerID: p.Account.ID, Title: title, Summary: summary, ValidFrom: from, ValidTo: to})
	if errors.Is(err, pgx.ErrNoRows) {
		return contracts.Output{}, contracts.Problem("not_found")
	}
	if err != nil {
		return contracts.Output{}, err
	}
	if source, ok := in["sourceEventId"].(string); ok {
		count, err := projectdb.New(tx).MemoryAttachProjectEvent(ctx, projectdb.MemoryAttachProjectEventParams{TenantID: p.TenantID, AccountID: p.Account.ID, ScopeID: strconv.FormatInt(projectID, 10), MemoryID: row.ID, EventID: source})
		if err != nil {
			return contracts.Output{}, err
		}
		if count != 1 {
			return contracts.Output{}, contracts.Problem("not_found")
		}
	}
	return contracts.Output{Data: map[string]any{"id": row.ID, "version": row.Version, "status": "active"}, Events: []contracts.Event{{Type: "memory.project.data.create.completed", AggregateType: "memory_item", AggregateID: strconv.FormatInt(row.ID, 10), Payload: map[string]any{"projectId": projectID, "id": row.ID}}}}, nil
}

func (m *Module) writeProjectData(ctx context.Context, tx pgx.Tx, name string, in contracts.Input) (contracts.Output, error) {
	if name == "memory.project.data.create" {
		return m.createProjectData(ctx, tx, in)
	}
	p, err := identity.Current(ctx)
	if err != nil {
		return contracts.Output{}, contracts.Problem("unauthenticated")
	}
	if !p.Can(name) || !p.Can("project.update") {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	q := projectdb.New(tx)
	id, version := memory.ValueInt(in["id"]), memory.ValueInt(in["version"])
	scope := strconv.FormatInt(memory.ValueInt(in["projectId"]), 10)
	if err := lockProjectMembership(ctx, q, p, memory.ValueInt(in["projectId"])); err != nil {
		return contracts.Output{}, err
	}
	old, err := q.MemoryLockProject(ctx, projectdb.MemoryLockProjectParams{TenantID: p.TenantID, AccountID: p.Account.ID, ScopeID: scope, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return contracts.Output{}, contracts.Problem("not_found")
	}
	if err != nil {
		return contracts.Output{}, err
	}
	if old.Version != version {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	var affected int64
	status := "active"
	switch name {
	case "memory.project.data.correct":
		if old.Status != "active" {
			return contracts.Output{}, contracts.Problem("conflict")
		}
		count, err := q.MemoryRecordCorrection(ctx, projectdb.MemoryRecordCorrectionParams{ScopeID: scope, TenantID: p.TenantID, ActorID: p.Account.ID, MemoryID: id, PreviousVersion: version})
		if err != nil {
			return contracts.Output{}, err
		}
		if count != 1 {
			return contracts.Output{}, contracts.Problem("conflict")
		}
		title, _ := in["title"].(string)
		summary, _ := in["summary"].(string)
		affected, err = q.MemoryCorrectProject(ctx, projectdb.MemoryCorrectProjectParams{VerificationStatus: memory.Verification(in), TenantID: p.TenantID, AccountID: p.Account.ID, ScopeID: scope, ID: id, Version: version, Title: title, Summary: summary})
	case "memory.project.data.archive":
		status = "archived"
		affected, err = q.MemoryArchiveProject(ctx, projectdb.MemoryArchiveProjectParams{TenantID: p.TenantID, AccountID: p.Account.ID, ScopeID: scope, ID: id, Version: version})
	case "memory.project.data.delete":
		status = "deleted"
		affected, err = q.MemoryDeleteProject(ctx, projectdb.MemoryDeleteProjectParams{TenantID: p.TenantID, AccountID: p.Account.ID, ScopeID: scope, ID: id, Version: version})
		if err == nil && affected == 1 {
			err = q.MemoryDeleteSources(ctx, projectdb.MemoryDeleteSourcesParams{ScopeID: scope, TenantID: p.TenantID, MemoryID: id, ActorID: p.Account.ID})
		}
		if err == nil && affected == 1 {
			err = q.MemoryDeleteCorrections(ctx, projectdb.MemoryDeleteCorrectionsParams{ScopeID: scope, TenantID: p.TenantID, MemoryID: id, ActorID: p.Account.ID})
		}
		if err == nil && affected == 1 {
			err = q.MemoryDeleteRelations(ctx, projectdb.MemoryDeleteRelationsParams{ScopeID: scope, TenantID: p.TenantID, MemoryID: id, ActorID: p.Account.ID})
		}
	default:
		return contracts.Output{}, contracts.Problem("not_found")
	}
	if err != nil {
		return contracts.Output{}, err
	}
	if affected != 1 {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	version++
	return contracts.Output{Data: map[string]any{"id": id, "version": version, "status": status}, Events: []contracts.Event{{Type: name + ".completed", AggregateType: "memory_item", AggregateID: strconv.FormatInt(id, 10), Payload: map[string]any{"id": id, "version": version, "status": status}}}}, nil
}

func lockProjectMembership(ctx context.Context, q *projectdb.Queries, p *identity.Principal, projectID int64) error {
	_, err := q.MemoryLockProjectMembership(ctx, projectdb.MemoryLockProjectMembershipParams{TenantID: p.TenantID, AccountID: p.Account.ID, ScopeID: strconv.FormatInt(projectID, 10)})
	if errors.Is(err, pgx.ErrNoRows) {
		return contracts.Problem("not_found")
	}
	return err
}
