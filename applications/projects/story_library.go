package projects

import (
	"context"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen/projectdb"
)

const libraryName = "project_requirement_library"
const libraryRead = "project.requirement.libraryGet"
const librarySave = "project.requirement.librarySave"
const libraryEvent = "project.requirement.library.saved"

func libraryEntity() contracts.Entity {
	return contracts.Entity{Name: libraryName, Domain: "projects", Table: "project_requirement_libraries", Key: "id", Description: "A saved revision of a project's stories and requirements, independent of scheduling.",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "projectId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "revision", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "document", Kind: contracts.AttributeBusiness, Type: contracts.TypeJSON, Shape: "object", Required: true, Sensitive: true},
			{Name: "createdBy", Kind: contracts.AttributeSystem, Type: contracts.TypeReference, Required: true},
			{Name: "createdAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true},
		},
		Relations: []contracts.Relation{
			{Name: "project", Target: "project", Kind: "one", Via: "project_id", Required: true},
			{Name: "author", Target: "account", Kind: "one", Via: "created_by", Required: true},
		},
	}
}

func (m *Module) libraryEntries() []registry.Entry {
	get := readBase(libraryRead, "Read project requirements", "Read the project's stories, requirements and linked processes without selecting a plan.", libraryName)
	get.Reads = []string{libraryName, "project_member"}
	get.Input = contracts.Object(map[string]*contracts.Schema{"projectId": projectIDSchema()}, "projectId")
	get.Output = contracts.Object(map[string]*contracts.Schema{"revision": contracts.Int(0, 1<<53), "document": contracts.Text()}, "revision", "document")
	get.Loggable = []string{"projectId"}
	save := writeBase(librarySave, "Save project requirements", "Save stories, requirements and linked processes in a project without changing any plan.", libraryName, WritePermission, libraryEvent)
	save.Reads = []string{"project", "project_member", libraryName}
	save.Writes = []string{libraryName}
	save.Entities = save.Writes
	save.Input = contracts.Object(map[string]*contracts.Schema{"projectId": projectIDSchema(), "expectedRevision": contracts.Int(0, 1<<53), "document": contracts.Text()}, "projectId", "expectedRevision", "document")
	save.Output = contracts.Object(map[string]*contracts.Schema{"revision": projectIDSchema()}, "revision")
	save.Loggable = []string{"projectId", "expectedRevision"}
	return []registry.Entry{
		{Definition: get, Handler: contracts.Handler{Execute: m.getLibrary}},
		{Definition: save, Handler: contracts.Handler{ExecuteTx: saveLibrary}},
	}
}
func (m *Module) getLibrary(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return contracts.Output{}, contracts.Problem("unauthenticated")
	}
	r, err := projectdb.New(m.Pool).ProjectLibraryRead(ctx, projectdb.ProjectLibraryReadParams{TenantID: p.TenantID, ProjectID: integer(in, "projectId"), AccountID: p.Account.ID})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	return contracts.Output{Data: map[string]any{"revision": r.Revision, "document": r.Document}, Summary: fmt.Sprintf("revision=%d", r.Revision)}, nil
}
func saveLibrary(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return contracts.Output{}, contracts.Problem("unauthenticated")
	}
	q := projectdb.New(tx)
	id := integer(in, "projectId")
	status, err := q.ProjectLibraryLock(ctx, projectdb.ProjectLibraryLockParams{TenantID: p.TenantID, ProjectID: id, AccountID: p.Account.ID})
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	if status == "archived" {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	doc := []byte(in["document"].(string))
	if err := validateWorkspace(doc, libraryDocumentSchema); err != nil {
		return contracts.Output{}, err
	}
	r, err := q.ProjectLibraryAppend(ctx, projectdb.ProjectLibraryAppendParams{TenantID: p.TenantID, ProjectID: id, CreatedBy: p.Account.ID, ExpectedRevision: integer(in, "expectedRevision"), Document: doc})
	if errors.Is(err, pgx.ErrNoRows) {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	if err != nil {
		return contracts.Output{}, problem(err)
	}
	return contracts.Output{Data: map[string]any{"revision": r.Revision}, Summary: fmt.Sprintf("saved revision=%d", r.Revision), Events: event(libraryEvent, libraryName, r.ID, map[string]any{"projectId": id, "revision": r.Revision})}, nil
}
