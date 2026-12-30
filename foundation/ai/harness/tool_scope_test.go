package harness

import (
	"context"
	"slices"
	"testing"

	"github.com/cloudwego/eino/components/tool"
	"horizon/foundation/ai/configuration"
	"horizon/foundation/ai/tools"
	gen "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/identity"
)

func TestRunToolsUsesLivePermissionsAndPreservesExplicitLimits(t *testing.T) {
	catalog := registry.New(append((&TaskModule{}).Entries(), Entries()...))
	if err := catalog.Err(); err != nil {
		t.Fatal(err)
	}
	gw := gateway.New(gateway.Options{Registry: catalog})
	p, err := identity.NewPrincipal(&gen.AccountRecord{ID: 42}, "tenant-a", []*gen.PermissionGrant{{Permission: "assistant:use", Effect: "allow", Scope: "ALL"}})
	if err != nil {
		t.Fatal(err)
	}
	p.TokenHash = "session"
	ctx := identity.WithPrincipal(t.Context(), p)
	s := &Service{gateway: gw}
	provider := false
	s.ToolProvider = func(context.Context, *gateway.Gateway, gateway.TaskReference, string) ([]tool.BaseTool, func(), error) {
		provider = true
		return nil, nil, nil
	}
	load := func(ctx context.Context, profile *configuration.Agent, plan *taskPlan, expectProvider bool) []string {
		t.Helper()
		provider = false
		items, _, err := s.runTools(ctx, &tools.Adapter{Gateway: gw}, &Run{plan: plan}, profile)
		if err != nil || provider != expectProvider {
			t.Fatalf("external provider called=%t, err=%v", provider, err)
		}
		var keys []string
		for _, item := range items {
			keys = append(keys, item.(interface{ Definition() contracts.Definition }).Definition().Key())
		}
		slices.Sort(keys)
		return keys
	}
	const read = "ai.task.get@1.0.0"
	const write = "ai.conversation.delete@1.0.0"
	all := &configuration.Agent{AllTools: true}
	builtin := load(ctx, nil, nil, true)
	if !slices.Equal(builtin, load(ctx, all, nil, true)) || !slices.Contains(builtin, read) || !slices.Contains(builtin, write) {
		t.Fatalf("published tools diverged from built-in actions: %v", builtin)
	}
	for _, name := range []string{"ai.job.list", "ai.job.get", "ai.job.cancel", "ai.team.get", "ai.team.cancel"} {
		if !slices.Contains(builtin, name+"@"+taskVersion) {
			t.Errorf("missing session action: %s", name)
		}
	}
	for _, name := range []string{jobStart, jobRetry, taskChoose, taskCancel} {
		if slices.Contains(builtin, name+"@"+taskVersion) {
			t.Errorf("exposed trusted input: %s", name)
		}
	}
	if got := load(ctx, &configuration.Agent{}, nil, false); len(got) != 0 {
		t.Fatalf("empty selection inherited tools: %v", got)
	}
	pinned := &configuration.Agent{Tools: []string{read, write, "ai.job.start@1.0.0", "ai.team.cancel@2.0.0"}}
	if got := load(ctx, pinned, nil, false); !slices.Equal(got, []string{write, read}) {
		t.Fatalf("pinned catalog changed the requested versions or origins: %v", got)
	}
	if got := load(ctx, all, &taskPlan{strict: true}, false); len(got) != 0 {
		t.Fatalf("unproven continuation acquired tools: %v", got)
	}
	p.TokenHash = ""
	if got := load(ctx, all, nil, true); slices.Contains(got, "ai.job.get@1.0.0") || !slices.Contains(got, write) {
		t.Fatalf("background task inherited an interactive session or lost business tools: %v", got)
	}
	job := context.WithValue(ctx, jobActiveKey{}, func(context.Context) error { return nil })
	if got := load(job, pinned, nil, false); !slices.Equal(got, []string{read}) {
		t.Fatalf("read-only team job exceeded its delegation: %v", got)
	}
}

func TestSpecialistWritesRequireExactSharedDelegationAndLiveOwner(t *testing.T) {
	write := contracts.Definition{Name: "sample.create", Version: "1.0.0"}
	member := configuration.SubAgent{Ref: "member@1", AllowWrites: true}
	profile := configuration.Agent{Tools: []string{write.Key()}}
	team := teamRun{profile: &profile, members: map[string]configuration.Agent{member.Ref: profile}, principal: &identity.Principal{TokenHash: "session"}, run: &Run{Origin: string(contracts.OriginHumanUI)}}
	if !team.allows(member, write) {
		t.Fatal("explicitly delegated write unavailable")
	}
	member.AllowWrites = false
	if team.allows(member, write) {
		t.Fatal("read-only specialist received write authority")
	}
	member.AllowWrites = true
	team.principal.TokenHash = ""
	if team.allows(member, write) {
		t.Fatal("lost session still permitted specialist writes")
	}
	team.principal.TokenHash = "session"
	profile.Tools = []string{"sample.create@2.0.0"}
	if team.allows(member, write) {
		t.Fatal("different version inherited write authority")
	}
	team.run.Origin = string(contracts.OriginAutomation)
	profile.Tools = []string{write.Key()}
	external := write
	external.ReadOnly, external.Kind = true, contracts.KindExternal
	if team.allows(member, write) || team.allows(member, external) || teamJobTool(external) {
		t.Fatal("background team exceeded the local read-only assignment")
	}
}
