package aiusage

import (
	"encoding/json"
	"slices"
	"testing"

	"horizon/foundation/ai/usage"
	genidentity "horizon/foundation/gen/identity"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	service "horizon/foundation/system/applicationruntime"
	"horizon/foundation/system/identity"
)

func TestHistoricalNameFilterIsVersionedAndRequestOnly(t *testing.T) {
	for _, version := range []string{"1.0.1", "1.0.2"} {
		manifest := Plugin{}.Manifest()
		manifest.Version = version
		for _, source := range runtimeApplication(manifest).Protocol.Providers {
			mapped := slices.ContainsFunc(source.Input, func(m ar.Mapping) bool { return m.Target == "unverifiedOnly" })
			if mapped != (source.ID == "requests" && version == "1.0.2") {
				t.Fatalf("unexpected historical name filter in %s / %s", version, source.ID)
			}
		}
	}
}

func TestUsagePageBindsSectionsAndProjectsIndependentGrants(t *testing.T) {
	registerComponents()
	entries := usage.Entries(nil)
	var definitions []contracts.Definition
	byKey := map[string]contracts.Definition{}
	for _, entry := range entries {
		definitions = append(definitions, entry.Definition)
		byKey[entry.Definition.Key()] = entry.Definition
	}
	apps, err := ar.Assemble([]ar.ApplicationV2{runtimeApplication(Plugin{}.Manifest())}, nil, definitions)
	if err != nil {
		t.Fatal(err)
	}
	root := apps[0].Protocol.Pages[0].Root
	bound := map[string]string{}
	for _, source := range apps[0].Protocol.Providers {
		bound[source.ID] = source.Capability.Name + "@" + source.Capability.Version
	}
	for region, capability := range map[string]string{
		"metrics": "summary", "trend": "series", "top-agents": "breakdown", "distribution": "breakdown",
		"rankings": "breakdown", "runs": "breakdown", "requests": "list",
	} {
		c, bindings := ar.FindAIComponent(root, "usage-"+region)
		if c == nil || c.Kind != "ai-usage-"+region || bound[bindings[c.Data].Provider] != "ai.usage."+capability+"@1.0.0" {
			t.Errorf("region %s must consume its authorized %s provider", region, capability)
		}
	}

	iam := identity.New(nil, false)
	iam.BindAuthorizationCatalog(registry.New(entries))
	principal, err := iam.NewPrincipal(&genidentity.AccountRecord{ID: 1}, "tenant", []*genidentity.PermissionGrant{
		{Permission: summaryPermission, Effect: "allow"},
	})
	if err != nil {
		t.Fatal(err)
	}
	module := service.Module{Applications: apps, Definitions: byKey}
	for _, entry := range module.Entries() {
		if entry.Definition.Name != "application.runtime.resolve" {
			continue
		}
		result, err := entry.Handler.Execute(identity.WithPrincipal(t.Context(), principal), contracts.Input{"applicationId": appID})
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(result.Data)
		if err != nil {
			t.Fatal(err)
		}
		var projected ar.ApplicationV2
		if err := json.Unmarshal(encoded, &projected); err != nil {
			t.Fatal(err)
		}
		p := projected.Protocol
		if p == nil || len(p.Pages) != 1 || len(p.Providers) != 1 || p.Providers[0].Capability.Name != summaryPermission {
			t.Fatal("a summary-only viewer must retain the reporting page and only the summary provider")
		}
		filters, _ := ar.FindAIComponent(p.Pages[0].Root, "usage-filters")
		if filters == nil || len(filters.Events) != 1 || filters.Events[0].Target != inputData {
			t.Fatal("a summary-only viewer must be able to filter without receiving the export action")
		}
		return
	}
	t.Fatal("runtime resolve entry missing")
}
