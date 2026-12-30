package wecom

import (
	"context"
	"errors"
	"strings"

	"horizon/applications/identity/port"
	"horizon/applications/wecom/channel"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

func (p Plugin) DirectoryForTenant(ctx context.Context, db dbgen.DBTX, tenant string) (port.Directory, error) {
	if err := directoryEnabled(ctx, db, tenant); err != nil {
		return nil, err
	}
	cfg, err := p.Store.Resolve(ctx, db, tenant)
	if err != nil {
		return nil, c.Problem("unavailable")
	}
	return cfg.Directory(), nil
}

func (p Plugin) WriterForTenant(ctx context.Context, db dbgen.DBTX, tenant string) (port.MemberWriter, error) {
	if err := directoryEnabled(ctx, db, tenant); err != nil {
		return nil, err
	}
	writer, err := p.Store.ResolveWriter(ctx, db, tenant)
	if err != nil {
		return nil, c.Problem("unavailable")
	}
	return writer, nil
}

// The address book sync credential can edit members but cannot be assumed
// to read their names. Verify the member using the application credential.
type memberRemoval struct {
	reader, writer *channel.Connection
}

func (m memberRemoval) CorpKey() string { return m.writer.CorpKey() }
func (m memberRemoval) Lookup(ctx context.Context, id string) (port.Member, bool, error) {
	member, found, err := m.reader.Lookup(ctx, id)
	var api *channel.APIError
	if errors.As(err, &api) {
		return port.Member{}, false, &port.MemberDeleteError{Code: api.Code, TokenRequest: api.TokenRequest}
	}
	return member, found, err
}
func (m memberRemoval) DeleteMember(ctx context.Context, id string) error {
	return m.writer.DeleteMember(ctx, id)
}

func (p Plugin) RemovalForTenant(ctx context.Context, db dbgen.DBTX, tenant string) (port.MemberRemover, error) {
	if err := directoryEnabled(ctx, db, tenant); err != nil {
		return nil, err
	}
	cfg, err := p.Store.Resolve(ctx, db, tenant)
	if err != nil {
		return nil, c.Problem("unavailable")
	}
	writer, err := p.Store.ResolveWriter(ctx, db, tenant)
	if err != nil || cfg.Directory().Key() != writer.Key() {
		return nil, c.Problem("unavailable")
	}
	return memberRemoval{reader: cfg.Directory(), writer: writer}, nil
}

func directoryEnabled(ctx context.Context, db dbgen.DBTX, tenant string) error {
	rows, err := dbgen.New(db).RuntimeScopeStamp(ctx, tenant)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.PluginID == "builtin:wecom" && r.ApplicationID == "wecom" && r.Status == "enabled" && r.Enabled && r.PublishedVersion != "" && r.DefinitionCompatibility == "compatible" {
			return nil
		}
	}
	return c.Problem("unavailable")
}

func (p Plugin) directoryEntry() registry.Entry {
	const name = "wecom.directory.check"
	d := c.Definition{Layer: c.LayerAtomic, Kind: c.KindService, Name: name, Version: "1.0.0", Domain: "wecom",
		Title: "Check WeCom directory access", Description: "Check visible departments and direct members without returning identities.",
		Permission: "wecom:check", Risk: c.RiskLow, Approval: c.ApprovalAuto, ReadOnly: true, TransientResult: true, Executor: "go:" + name, Tags: []string{"wecom", "read"},
		Input:  c.Object(map[string]*c.Schema{}),
		Output: c.Object(map[string]*c.Schema{"valid": c.Bool(), "stage": c.Text(), "code": {Type: "integer"}, "departments": {Type: "integer"}, "members": {Type: "integer"}, "namesAvailable": c.Bool(), "departmentsAvailable": c.Bool(), "mainDepartmentsAvailable": c.Bool()}, "valid")}
	return registry.Entry{Definition: d, Handler: c.Handler{Execute: p.checkDirectory}}
}

func (p Plugin) checkDirectory(ctx context.Context, _ c.Input) (c.Output, error) {
	actor, err := identity.Current(ctx)
	if err != nil {
		return c.Output{}, err
	}
	if p.Store == nil || p.Store.Core.Pool == nil {
		return c.Output{}, c.Problem("unavailable")
	}
	cfg, err := p.Store.Resolve(ctx, p.Store.Core.Pool, actor.TenantID)
	if err != nil {
		return c.Output{}, c.Problem("unavailable")
	}
	return probeDirectory(ctx, cfg.Directory())
}

type contactReader interface {
	Departments(context.Context) ([]port.Department, error)
	DepartmentMembers(context.Context, int64) ([]channel.DirectoryMember, error)
}

func probeDirectory(ctx context.Context, conn contactReader) (c.Output, error) {
	failure := func(stage string, err error) (c.Output, error) {
		if ctx.Err() != nil {
			return c.Output{}, ctx.Err()
		}
		data := map[string]any{"valid": false, "stage": stage}
		var api *channel.APIError
		if errors.As(err, &api) {
			data["code"] = api.Code
			if api.TokenRequest {
				data["stage"] = "getToken"
			}
		}
		return c.Output{Data: data}, nil
	}
	departments, err := conn.Departments(ctx)
	if err != nil {
		return failure("departments", err)
	}
	seen := map[string]bool{}
	names, assigned, main := true, true, true
	for _, d := range departments {
		users, err := conn.DepartmentMembers(ctx, d.ID)
		if err != nil {
			return failure("members", err)
		}
		for _, u := range users {
			seen[strings.ToLower(u.UserID)] = true
			names = names && strings.TrimSpace(u.Name) != ""
			assigned = assigned && len(u.Departments) > 0
			main = main && u.MainDepartment > 0
		}
	}
	data := map[string]any{"valid": true, "departments": len(departments), "members": len(seen)}
	if len(seen) > 0 {
		data["namesAvailable"] = names
		data["departmentsAvailable"] = assigned
		data["mainDepartmentsAvailable"] = main
	}
	return c.Output{Data: data}, nil
}
