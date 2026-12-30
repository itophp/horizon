package registry

import (
	"context"
	"strings"
	"testing"

	"horizon/foundation/kernel/capability/contracts"
)

func definition(name, version string) contracts.Definition {
	return contracts.Definition{Layer: contracts.LayerAtomic,
		Name: name, Version: version, Title: name, Description: name,
		Domain: "example", Entity: "example_record", Authorization: contracts.AuthorizationAuthenticated,
		Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto, ReadOnly: true,
		Executor: "go:test", Input: contracts.Object(nil),
	}
}

func handler() contracts.Handler {
	return contracts.Handler{Execute: func(context.Context, contracts.Input) (contracts.Output, error) {
		return contracts.Output{}, nil
	}}
}

func TestNewRejectsInvalidCatalogs(t *testing.T) {
	valid := definition("example.record.list", "1.0.0")
	if err := New([]Entry{{Definition: valid, Handler: handler()}}).Err(); err != nil {
		t.Fatalf("valid catalog rejected: %v", err)
	}
	if err := New([]Entry{{Definition: valid}}).Err(); err == nil {
		t.Fatal("entry without a handler must not register")
	}
	if err := New([]Entry{
		{Definition: valid, Handler: handler()},
		{Definition: valid, Handler: handler()},
	}).Err(); err == nil {
		t.Fatal("duplicate key must not register")
	}
	collision := definition("example_record_list", "1.0.0")
	if err := New([]Entry{
		{Definition: valid, Handler: handler()},
		{Definition: collision, Handler: handler()},
	}).Err(); err == nil {
		t.Fatal("tool name collision must not register")
	}
}

func TestWorkflowExecutorRequiresAPinnedDefinitionAndNoGoHandler(t *testing.T) {
	d := definition("example.composition.list", "1.0.0")
	d.Layer = contracts.LayerOrchestration
	d.Permission = "example:read"
	d.Authorization = contracts.AuthorizationAuthorized
	d.Output = contracts.Object(nil)
	d.Executor = "workflow:list-records@2.0.0"
	d.WorkflowHash = strings.Repeat("b", 64)
	child := definition("example.data.list", "1.0.0")
	child.Authorization = ""
	child.Tags = []string{"internal-only", "parent:" + d.Key()}
	r := New([]Entry{{Definition: d}, {Definition: child, Handler: handler()}})
	if r.Err() != nil {
		t.Fatal(r.Err())
	}
	_, b, ok := r.ResolveExecution(d.Name, d.Version)
	if !ok || !b.Plan.OwnedWorkflow || b.Plan.Mode != "workflow" || b.Plan.ImplementationRef != "list-records@2.0.0" || b.Plan.WorkflowHash != d.WorkflowHash {
		t.Fatalf("unexpected workflow binding: %+v", b)
	}
	discovered := r.Discover(contracts.Caller{Grants: []string{d.Name}})
	if len(discovered) != 1 || discovered[0].Key() != d.Key() {
		t.Fatalf("manual discovery exposed a private workflow step: %+v", discovered)
	}

	for name, change := range map[string]func(*Entry){
		"also has Go handler": func(e *Entry) { e.Handler = handler() },
		"unresolved digest":   func(e *Entry) { e.Definition.WorkflowHash = "" },
		"unpinned reference":  func(e *Entry) { e.Definition.Executor = "workflow:list-records" },
		"machine callable":    func(e *Entry) { e.Definition.MachineCallable = true },
		"transient result":    func(e *Entry) { e.Definition.TransientResult = true },
	} {
		t.Run(name, func(t *testing.T) {
			entry := Entry{Definition: d}
			change(&entry)
			if err := New([]Entry{entry}).Err(); err == nil || !strings.Contains(err.Error(), d.Key()) {
				t.Fatalf("expected diagnostic for %s, got %v", d.Key(), err)
			}
		})
	}
}

func TestAnonymousCapabilityRequiresAnExplicitPublicContract(t *testing.T) {
	public := definition("example.visitor.list", "1.0.0")
	if public.AllowsOrigin(contracts.OriginAnonymous) {
		t.Fatal("default origins must exclude anonymous callers")
	}
	public.AllowedOrigins = []contracts.Origin{contracts.OriginAnonymous}
	public.Authorization = contracts.AuthorizationAnonymous
	public.Output = contracts.Object(nil)
	catalog := New([]Entry{{Definition: public, Handler: handler()}})
	if catalog.Err() != nil || len(catalog.DiscoverAutomated(contracts.Caller{})) != 0 {
		t.Fatal("an explicitly public read must register outside the automated catalog")
	}
	for name, modify := range map[string]func(*contracts.Definition){
		"permission":        func(d *contracts.Definition) { d.Permission = "example:read" },
		"risk":              func(d *contracts.Definition) { d.Risk = contracts.RiskHigh },
		"approval":          func(d *contracts.Definition) { d.Approval = contracts.ApprovalConfirm },
		"multiple origins":  func(d *contracts.Definition) { d.AllowedOrigins = append(d.AllowedOrigins, contracts.OriginHumanUI) },
		"unscoped response": func(d *contracts.Definition) { d.Output = nil },
		"system only":       func(d *contracts.Definition) { d.Tags = []string{"system-only"} },
		"uncontrolled write": func(d *contracts.Definition) {
			d.ReadOnly = false
			d.Idempotency.Required = true
			d.SuccessEvents = []string{"example.visitor.submitted"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			invalid := public
			modify(&invalid)
			if err := New([]Entry{{Definition: invalid, Handler: handler()}}).Err(); err == nil {
				t.Fatal("invalid anonymous definition registered")
			}
		})
	}
}

func TestInternalCapabilityRequiresPinnedOrchestrationParent(t *testing.T) {
	parent := definition("example.composition.list", "1.0.0")
	parent.Layer = contracts.LayerOrchestration
	child := definition("example.data.list", "1.0.0")
	child.Authorization = ""
	child.Tags = []string{"internal-only", "parent:example.composition.list@1.0.0"}
	if err := New([]Entry{{Definition: parent, Handler: handler()}, {Definition: child, Handler: handler()}}).Err(); err != nil {
		t.Fatalf("valid parent rejected: %v", err)
	}
	for _, tags := range [][]string{{"internal-only"}, {"parent:example.composition.list@1.0.0"}, {"internal-only", "parent:example.composition.list@2.0.0"}} {
		child.Tags = tags
		if err := New([]Entry{{Definition: parent, Handler: handler()}, {Definition: child, Handler: handler()}}).Err(); err == nil {
			t.Fatalf("unsafe tags accepted: %v", tags)
		}
	}
}

func TestResolveSelectsNewestVersion(t *testing.T) {
	registry := New([]Entry{
		{Definition: definition("example.record.list", "1.0.0"), Handler: handler()},
		{Definition: definition("example.record.list", "2.0.0"), Handler: handler()},
		{Definition: definition("example.record.list", "1.10.0"), Handler: handler()},
	})
	if registry.Err() != nil {
		t.Fatal(registry.Err())
	}
	entry, ok := registry.Resolve("example.record.list", "")
	if !ok || entry.Definition.Version != "2.0.0" {
		t.Fatalf("newest version expected, got %+v", entry.Definition.Version)
	}
	if entry, ok := registry.Resolve("example.record.list", "1.10.0"); !ok || entry.Definition.Version != "1.10.0" {
		t.Fatal("exact version must resolve")
	}
	if _, ok := registry.Resolve("example.record.list", "9.9.9"); ok {
		t.Fatal("unknown version must not resolve")
	}
	if _, ok := registry.Resolve("missing", ""); ok {
		t.Fatal("unknown capability must not resolve")
	}
}

func TestDiscoverFiltersByPermission(t *testing.T) {
	read := definition("example.record.list", "1.0.0")
	write := definition("example.record.archive", "1.0.0")
	write.Permission = "example.record.archive"
	write.Authorization = contracts.AuthorizationAuthorized
	write.ReadOnly = false
	write.Idempotency = contracts.Idempotency{Required: true}
	write.SuccessEvents = []string{"example.record.archived"}
	registry := New([]Entry{
		{Definition: read, Handler: handler()},
		{Definition: write, Handler: handler()},
	})
	discovered := registry.Discover(contracts.Caller{Grants: []string{"example.read"}})
	if len(discovered) != 1 || discovered[0].Name != read.Name {
		t.Fatalf("unexpected discovery %+v", discovered)
	}
	if all := registry.Discover(contracts.Caller{Admin: true}); len(all) != 2 {
		t.Fatalf("administrator must see both, got %d", len(all))
	}
}

func TestDiscoverAutomatedUsesPermissionsAndSourceRestrictions(t *testing.T) {
	read := definition("example.read", "1.0.0")
	read.Permission = "example.record.list"
	read.Authorization = contracts.AuthorizationAuthorized
	write := definition("example.write", "1.0.0")
	write.Permission = "example:write"
	write.Authorization = contracts.AuthorizationAuthorized
	private := definition("example.private", "1.0.0")
	private.Tags = []string{contracts.TagPrivateContext}
	worker := definition("example.worker", "1.0.0")
	worker.Tags = []string{"system-only"}
	worker.Authorization = ""
	parent := definition("example.parent", "1.0.0")
	parent.Layer = contracts.LayerOrchestration
	child := definition("example.child", "1.0.0")
	child.Authorization = ""
	child.Tags = []string{"internal-only", "parent:example.parent@1.0.0"}
	r := New([]Entry{{Definition: read, Handler: handler()}, {Definition: write, Handler: handler()},
		{Definition: private, Handler: handler()}, {Definition: worker, Handler: handler()}, {Definition: parent, Handler: handler()}, {Definition: child, Handler: handler()}})
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, d := range r.DiscoverAutomated(contracts.Caller{Grants: []string{"example.read"}}) {
		names[d.Name] = true
	}
	if !names[read.Name] || !names[parent.Name] || names[write.Name] || names[worker.Name] || names[child.Name] || names[private.Name] {
		t.Fatalf("unexpected automated catalog: %v", names)
	}
	names = map[string]bool{}
	for _, d := range r.DiscoverAutomated(contracts.Caller{Grants: []string{"example.write"}}) {
		names[d.Name] = true
	}
	if names[read.Name] || !names[write.Name] {
		t.Fatalf("grant change not reflected: %v", names)
	}
}

func TestEntitiesAreDerived(t *testing.T) {
	create := definition("example.record.create", "1.0.0")
	create.ReadOnly = false
	create.Idempotency = contracts.Idempotency{Required: true}
	create.SuccessEvents = []string{"example.record.created"}
	registry := New([]Entry{{Definition: create, Handler: handler()}})
	entities := registry.Entities()
	if len(entities) != 1 {
		t.Fatalf("expected one entity, got %+v", entities)
	}
	entity := entities[0]
	if entity.Name != "example_record" || len(entity.Capabilities) != 1 || len(entity.Events) != 1 {
		t.Fatalf("unexpected entity metadata %+v", entity)
	}
	if !registry.EntitySet()["example_record"] {
		t.Fatal("entity set must contain the entity")
	}
}

func TestRegisterEntitiesMergesDerivedCapabilities(t *testing.T) {
	catalog := New([]Entry{{Definition: definition("example.record.list", "1.0.0"), Handler: handler()}})
	catalog.RegisterEntities([]contracts.Entity{{
		Name: "example_record", Table: "example_records", Key: "id",
		Attributes: []contracts.Attribute{{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger}},
	}})
	if err := catalog.Err(); err != nil {
		t.Fatalf("valid declaration rejected: %v", err)
	}
	entities := catalog.Entities()
	if len(entities) != 1 {
		t.Fatalf("entities = %v", entities)
	}
	entity := entities[0]
	if entity.Table != "example_records" {
		t.Fatalf("declaration lost: %+v", entity)
	}
	if len(entity.Capabilities) != 1 || entity.Capabilities[0] != "example.record.list" {
		t.Fatalf("capabilities not derived: %v", entity.Capabilities)
	}
	if entity.Domain != "example" {
		t.Fatalf("domain not derived: %q", entity.Domain)
	}
}

func TestRegisterEntitiesRejectsBadDeclarations(t *testing.T) {
	catalog := New([]Entry{{Definition: definition("example.record.list", "1.0.0"), Handler: handler()}})
	catalog.RegisterEntities([]contracts.Entity{
		{Name: "broken", Table: "example_records", Attributes: []contracts.Attribute{{Name: "x", Kind: "nonsense", Type: contracts.TypeString}}},
		{Name: "dupe", Table: "example_records"},
		{Name: "dupe", Table: "example_records"},
	})
	if err := catalog.Err(); err == nil {
		t.Fatal("invalid declarations must fail the catalog")
	}
	if len(catalog.EntityProblems()) < 2 {
		t.Fatalf("expected problems to be reported: %v", catalog.EntityProblems())
	}
}

func TestEntitiesKeepsUndeclaredNames(t *testing.T) {
	catalog := New([]Entry{{Definition: definition("example.record.list", "1.0.0"), Handler: handler()}})
	entities := catalog.Entities()
	if len(entities) != 1 || entities[0].Name != "example_record" {
		t.Fatalf("undeclared entity should still be listed: %v", entities)
	}
	if entities[0].Table != "" {
		t.Fatalf("underived entity must not invent a table: %+v", entities[0])
	}
}

func TestUndeclaredEntitiesUsesEveryEntityOfACapability(t *testing.T) {
	multi := definition("example.record.touch", "1.0.0")
	multi.Entity = "example_record"
	multi.Entities = []string{"example_record", "file"}
	catalog := New([]Entry{{Definition: multi, Handler: handler()}})
	if got := strings.Join(catalog.UndeclaredEntities(), ","); got != "example_record,file" {
		t.Fatalf("undeclared = %q", got)
	}
	catalog.RegisterEntities([]contracts.Entity{{Name: "example_record", Table: "example_records", Key: "id"}})
	if got := strings.Join(catalog.UndeclaredEntities(), ","); got != "file" {
		t.Fatalf("undeclared after declaration = %q", got)
	}
}

func TestRegisterEntitiesKeepsMultiEntityCapabilitiesReachable(t *testing.T) {
	multi := definition("example.record.touch", "1.0.0")
	multi.Entity = "example_record"
	multi.Entities = []string{"example_record", "file"}
	catalog := New([]Entry{{Definition: multi, Handler: handler()}})
	catalog.RegisterEntities([]contracts.Entity{
		{Name: "example_record", Table: "example_records", Key: "id"},
		{Name: "file", Table: "gov_files", Key: "id"},
	})
	entities := catalog.Entities()
	if len(entities) != 2 {
		t.Fatalf("entities = %v", entities)
	}
	for _, entity := range entities {
		if len(entity.Capabilities) != 1 || entity.Capabilities[0] != "example.record.touch" {
			t.Fatalf("%s capabilities = %v", entity.Name, entity.Capabilities)
		}
	}
}

func TestDiscoverNewestEligibleVersion(t *testing.T) {
	older := definition("example.record.read", "1.9.0")
	newer := definition(older.Name, "1.10.0")
	newer.Permission = "example:read"
	newer.Authorization = contracts.AuthorizationAuthorized
	r := New([]Entry{{Definition: older, Handler: handler()}, {Definition: newer, Handler: handler()}})
	for _, discover := range []func(contracts.Caller) []contracts.Definition{r.Discover, r.DiscoverAutomated} {
		got := discover(contracts.Caller{Grants: []string{older.Name}})
		if len(got) != 1 || got[0].Key() != newer.Key() {
			t.Fatalf("expected %s, got %v", newer.Key(), got)
		}
		if len(discover(contracts.Caller{})) != 0 {
			t.Fatal("discovery must not downgrade after permission denial")
		}
	}
}

func TestUnboundCapabilityHasNoEmptyResource(t *testing.T) {
	d := definition("example.parse", "1.0.0")
	d.Entity = ""
	r := New([]Entry{{Definition: d, Handler: handler()}})
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	if len(r.UndeclaredEntities()) != 0 || len(r.All()[0].Reads) != 0 {
		t.Fatal("empty entity name appeared as an undeclared resource")
	}
}
