// Package legacyhrm owns read-only access to the original HRM installation.
package legacyhrm

import (
	"context"
	_ "embed"

	ar "horizon/foundation/kernel/applicationruntime"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/plugin"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

//go:embed plugin.yaml
var manifest []byte

type Plugin struct{ Core *governance.Core }

func (Plugin) Manifest() plugin.Manifest {
	m, err := plugin.ParseManifest(manifest)
	if err != nil {
		panic(err)
	}
	return m
}
func (Plugin) Start(context.Context) error { return nil }
func (Plugin) Stop(context.Context) error  { return nil }

func (p Plugin) Register(_ context.Context, r *plugin.Registrar) error {
	r.Capabilities(p.Entries())
	m := p.Manifest()
	v := &ar.ApplicationV3{ID: "legacyhrm", Source: m.Installation, Version: m.Version, SchemaVersion: "3.0", RuntimeCompatibility: "3.0", LabelKey: "attendance:legacyHrm", Permission: ar.AuthenticatedPermission, Route: "/legacyhrm", Pages: []ar.PageV3{}}
	r.Applications(ar.ApplicationV2{Protocol: v, ID: v.ID, Source: v.Source, Version: v.Version, SchemaVersion: v.SchemaVersion, RuntimeCompatibility: v.RuntimeCompatibility, MetadataVersion: "1", LabelKey: v.LabelKey, Permission: v.Permission, Route: v.Route})
	return nil
}

func (p Plugin) Entries() []registry.Entry {
	const name = "legacyHrm.attLog.list"
	item := c.Object(map[string]*c.Schema{"id": c.Text(), "employeeNo": c.Text(), "deviceSn": c.Text(), "punchedAt": c.Text(), "verify": c.Text(), "workCode": c.Text()}, "id", "employeeNo", "deviceSn", "punchedAt", "verify", "workCode")
	d := c.Definition{Name: name, Version: "1.0.0", Domain: "legacyhrm", Title: "Read legacy HRM clock punches", Description: "Read original device observations for one employee in the current workspace.",
		Layer: c.LayerAtomic, Kind: c.KindExternal, Executor: "go:" + name, Risk: c.RiskLow, Approval: c.ApprovalAuto, ReadOnly: true, TransientResult: true,
		Entity: "attendance_punch", Permission: "legacyhrm:read", AllowedOrigins: []c.Origin{c.OriginCapability}, Tags: []string{"internal-only", "parent:attendance.hrm.sync@1.0.0"},
		Input:  c.Object(map[string]*c.Schema{"no": c.ConfidentialField(c.Text()), "startTime": c.Text(), "endTime": c.Text()}, "no"),
		Output: c.Object(map[string]*c.Schema{"total": c.Int(0, 1<<53-1), "items": c.ConfidentialField(&c.Schema{Type: "array", Items: item})}, "total", "items")}
	return []registry.Entry{{Definition: d, Handler: c.Handler{Execute: p.list}}}
}

func (p Plugin) list(ctx context.Context, in c.Input) (c.Output, error) {
	principal, err := identity.Current(ctx)
	if err != nil {
		return c.Output{}, err
	}
	values, err := p.Core.Values(ctx, principal.TenantID, []string{"workspace:0"})
	if err != nil {
		return c.Output{}, err
	}
	base, err := governance.String(values["legacyhrm.baseUrl"].Raw)
	if err != nil {
		return c.Output{}, err
	}
	no, _ := in["no"].(string)
	start, _ := in["startTime"].(string)
	end, _ := in["endTime"].(string)
	items, err := readLog(ctx, base, no, start, end)
	if err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: map[string]any{"total": len(items), "items": items}}, nil
}
