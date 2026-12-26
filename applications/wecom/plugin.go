// Package wecom owns the WeCom installation and the shared transport lifecycle.
package wecom

import (
	"context"
	_ "embed"
	"time"

	"horizon/applications/wecom/channel"
	"horizon/foundation/ai/harness"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/plugin"
	"horizon/foundation/runtime/app"
	"horizon/foundation/system/governance"
)

//go:embed plugin.yaml
var manifest []byte

type Plugin struct {
	Store *channel.Store
}

func New(core *governance.Core) Plugin {
	return Plugin{Store: &channel.Store{Core: core}}
}

func (Plugin) Manifest() plugin.Manifest {
	m, err := plugin.ParseManifest(manifest)
	if err != nil {
		panic(err)
	}
	return m
}
func (p Plugin) Register(_ context.Context, r *plugin.Registrar) error {
	r.Capabilities(p.Entries())
	m := p.Manifest()
	// This application has no standalone workbench or configuration page.
	v := &ar.ApplicationV3{ID: "wecom", Source: m.Installation, Version: m.Version, SchemaVersion: "3.0", RuntimeCompatibility: "3.0", LabelKey: "wecom:heading", Permission: ar.AuthenticatedPermission, Route: "/wecom", Pages: []ar.PageV3{}}
	r.Applications(ar.ApplicationV2{Protocol: v, ID: v.ID, Source: v.Source, Version: v.Version, SchemaVersion: v.SchemaVersion, RuntimeCompatibility: v.RuntimeCompatibility, MetadataVersion: "1", LabelKey: v.LabelKey, Permission: v.Permission, Route: v.Route})
	return nil
}
func (Plugin) Start(context.Context) error { return nil }
func (Plugin) Stop(context.Context) error  { return nil }
func (p Plugin) Workers() []app.Worker {
	if p.Store == nil || p.Store.Core.Pool == nil {
		return nil
	}
	return []app.Worker{func(ctx context.Context, _ *gateway.Gateway, _ *harness.Service) {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				p.Store.ExpireTokens(now)
			}
		}
	}}
}
