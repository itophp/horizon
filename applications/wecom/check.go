package wecom

import (
	"context"
	"errors"

	"horizon/applications/wecom/channel"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/identity"
)

func (p Plugin) Entries() []registry.Entry {
	const name = "wecom.configuration.check"
	def := c.Definition{
		Layer: c.LayerAtomic, Kind: c.KindService, Name: name, Version: "1.0.0",
		Title: "Check WeCom configuration", Description: "Check the current tenant's published CorpID, AgentId and application Secret locally. Does not test external credentials or network access.",
		Domain: "wecom", Permission: "wecom:check", Risk: c.RiskLow, Approval: c.ApprovalAuto,
		ReadOnly: true, TransientResult: true, Executor: "go:" + name, Tags: []string{"wecom", "read"},
		Input:  c.Object(map[string]*c.Schema{}),
		Output: c.Object(map[string]*c.Schema{"valid": c.Bool(), "field": c.Text()}, "valid"),
	}
	return []registry.Entry{{Definition: def, Handler: c.Handler{Execute: p.check}}, p.directoryEntry()}
}

func (p Plugin) check(ctx context.Context, _ c.Input) (c.Output, error) {
	actor, err := identity.Current(ctx)
	if err != nil {
		return c.Output{}, err
	}
	if p.Store == nil || p.Store.Core.Pool == nil {
		return c.Output{}, c.Problem("unavailable")
	}
	data := map[string]any{"valid": true}
	if err = p.Store.Check(ctx, actor.TenantID); err != nil {
		var issue channel.Issue
		if !errors.As(err, &issue) {
			return c.Output{}, c.Problem("unavailable")
		}
		data["valid"] = false
		data["field"] = "wecom." + string(issue)
	}
	return c.Output{Data: data}, nil
}
