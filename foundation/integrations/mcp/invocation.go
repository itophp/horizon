package mcp

import (
	"context"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

type invocationAccessKey struct{}

type invocationAccess struct {
	tokenID int64
	refs    []string
}

// withInvocationAccess binds the authenticated credential and its currently
// authorized business versions. Neither can be selected by the caller.
func withInvocationAccess(ctx context.Context, tokenID int64, refs []string) context.Context {
	access := invocationAccess{tokenID: tokenID, refs: refs}
	return context.WithValue(gateway.WithRemoteMCP(ctx), invocationAccessKey{}, access)
}

func (s *Service) invocationEntries() []registry.Entry {
	receipt := contracts.Object(map[string]*contracts.Schema{
		"invocationId": contracts.Text(), "name": contracts.Text(), "version": contracts.Text(),
		"status": contracts.Text(), "traceId": contracts.Text(), "approvalId": {Type: "integer"},
		"errorCode": contracts.Text(), "createdAt": contracts.Text(), "finishedAt": contracts.Text(),
	}, "invocationId", "name", "version", "status", "traceId", "createdAt")
	def := contracts.Definition{
		Layer: contracts.LayerAtomic, Version: version,
		Domain: "mcp", Entity: "mcp_audit", Authorization: contracts.AuthorizationAuthenticated,
		Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto, ReadOnly: true, TransientResult: true,
		AllowedOrigins: []contracts.Origin{contracts.OriginAgent},
		Tags:           []string{"mcp", "read", contracts.TagRemoteMCPRequired, contracts.OrganizationScopedTag},
	}
	get, list := def, def
	get.Name = "mcp.invocation.get"
	get.Title = "Get remote invocation status"
	get.Description = "Read a capability receipt for this MCP token without the original input or result."
	get.Executor = "go:" + get.Name
	get.Input = contracts.Object(map[string]*contracts.Schema{"invocationId": contracts.Str(1, 120)}, "invocationId")
	get.Output = receipt
	list.Name = "mcp.invocation.list"
	list.Title = "List remote invocations"
	list.Description = "List recent capability receipts for this MCP token, newest first."
	list.Executor = "go:" + list.Name
	list.Input = contracts.Object(map[string]*contracts.Schema{"limit": contracts.Int(1, 100)})
	list.Output = contracts.Object(map[string]*contracts.Schema{"items": contracts.Array(receipt, 0, 100)}, "items")
	return []registry.Entry{
		{Definition: get, Handler: contracts.Handler{Execute: s.getInvocation}},
		{Definition: list, Handler: contracts.Handler{Execute: s.listInvocations}},
	}
}

func (s *Service) readInvocations(ctx context.Context, id string, limit int32) ([]dbgen.MCPInvocationsRow, error) {
	access, ok := ctx.Value(invocationAccessKey{}).(invocationAccess)
	if !ok {
		return nil, contracts.Problem("forbidden")
	}
	p, err := identity.Current(ctx)
	if err != nil {
		return nil, err
	}
	if s.pool == nil {
		return nil, contracts.Problem("unavailable")
	}
	rows, err := dbgen.New(s.pool).MCPInvocations(ctx, dbgen.MCPInvocationsParams{
		TenantID: p.TenantID, AccountID: p.Account.ID, Binding: p.IdentityBindingID,
		TokenID: access.tokenID, Refs: access.refs, InvocationID: id, MaxRows: limit,
	})
	if err != nil {
		return nil, contracts.Problem("unavailable")
	}
	return rows, nil
}

func invocationReceipt(row dbgen.MCPInvocationsRow) map[string]any {
	out := map[string]any{
		"invocationId": row.InvocationID, "name": row.Capability, "version": row.CapabilityVersion,
		"status": row.Status, "traceId": row.TraceID, "createdAt": governance.Time(row.CreatedAt),
	}
	if row.ApprovalID != 0 {
		out["approvalId"] = row.ApprovalID
	}
	if row.ErrorCode != "" {
		out["errorCode"] = row.ErrorCode
	}
	if row.FinishedAt.Valid {
		out["finishedAt"] = governance.Time(row.FinishedAt)
	}
	return out
}

func (s *Service) getInvocation(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	var args struct{ InvocationID string }
	if err := contracts.Bind(in, &args); err != nil {
		return contracts.Output{}, err
	}
	rows, err := s.readInvocations(ctx, args.InvocationID, 1)
	if err != nil {
		return contracts.Output{}, err
	}
	if len(rows) == 0 {
		return contracts.Output{}, contracts.Problem("not_found")
	}
	return contracts.Output{Data: invocationReceipt(rows[0])}, nil
}

func (s *Service) listInvocations(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	// Match the existing personal invocation list's default page size.
	args := struct{ Limit int32 }{Limit: 30}
	if err := contracts.Bind(in, &args); err != nil {
		return contracts.Output{}, err
	}
	rows, err := s.readInvocations(ctx, "", args.Limit)
	if err != nil {
		return contracts.Output{}, err
	}
	items := make([]any, 0, len(rows))
	for _, row := range rows {
		items = append(items, invocationReceipt(row))
	}
	return contracts.Output{Data: map[string]any{"items": items}}, nil
}
