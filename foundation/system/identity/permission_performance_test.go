package identity

import (
	"fmt"
	"slices"
	"testing"

	"github.com/casbin/casbin/v2"
	"github.com/casbin/casbin/v2/model"
	gen "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
)

func TestPermissionDecisionsStayWithLoadedPrincipal(t *testing.T) {
	service := New(nil, false)
	d := contracts.Definition{Name: "task.read", Version: "1.0.0", Permission: "task:read"}
	service.BindCapabilityDefinitions([]contracts.Definition{d})
	account := &gen.AccountRecord{ID: 12}
	allow := &gen.PermissionGrant{Permission: d.Name, Effect: "allow"}
	deny := &gen.PermissionGrant{Permission: d.Name, Effect: "deny"}
	for _, tt := range []struct {
		tenant string
		grants []*gen.PermissionGrant
		want   bool
	}{
		{"one", []*gen.PermissionGrant{allow}, true},
		{"one", []*gen.PermissionGrant{allow, deny}, false},
		{"two", nil, false},
		{"one", nil, false},
	} {
		p, err := service.NewPrincipal(account, tt.tenant, tt.grants)
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if p.Can(d.Name) != tt.want || slices.Contains(p.Effective(), d.Name) != tt.want || p.Can("unknown") {
				t.Fatal("decision escaped the principal or ignored a deny")
			}
		}
		result := profile(p)
		if *result.AuthorizationVersion != AuthorizationVersion(p) {
			t.Fatal("profile version changed")
		}
	}
	service.BindCapabilityDefinitions(nil)
	if slices.Contains(service.permissionCodes(), d.Name) {
		t.Fatal("removed permission remained in catalog")
	}
}

func BenchmarkFreshSessionProfile(b *testing.B) {
	codes := make([]string, 352)
	for i := range codes {
		codes[i] = fmt.Sprintf("example.action.%d", i)
	}
	for _, count := range []int{8, len(codes)} {
		grants := make([]*gen.PermissionGrant, count)
		for i := range grants {
			grants[i] = &gen.PermissionGrant{Permission: codes[i], Effect: "allow", Scope: "ALL"}
		}
		b.Run(fmt.Sprintf("grants-%d", count), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				p, err := newPrincipal(&gen.AccountRecord{ID: 7}, "tenant", "", grants, codes)
				if err != nil || len(profile(p).Permissions) != count {
					b.Fatal("unexpected effective profile", err)
				}
			}
		})
	}
}

// Compare the indexed matcher with the original per-grant Casbin model,
// including overlap, order, temporary allow and an out-of-catalog permission.
func TestIndexedGrantsMatchCasbinRows(t *testing.T) {
	const original = `[request_definition]
r = sub, permission
[policy_definition]
p = sub, permission, eft
[policy_effect]
e = some(where (p.eft == allow)) && !some(where (p.eft == deny))
[matchers]
m = r.sub == p.sub && r.permission == p.permission`
	for _, effects := range [][]string{nil, {"allow"}, {"deny"}, {"allow", "deny"}, {"deny", "allow"}, {"deny", "deny"}, {"allow", "allow"}} {
		for _, temporary := range []bool{false, true} {
			m, err := model.NewModelFromString(original)
			if err != nil {
				t.Fatal(err)
			}
			old, err := casbin.NewEnforcer(m)
			if err != nil {
				t.Fatal(err)
			}
			grants := []*gen.PermissionGrant{{Permission: "other", Effect: "allow"}, {Permission: "unknown", Effect: "allow"}}
			for _, effect := range effects {
				grants = append(grants, &gen.PermissionGrant{Permission: "target", Effect: effect})
			}
			p, err := newPrincipal(&gen.AccountRecord{ID: 1}, "tenant", "subject", grants, []string{"target", "other", "absent"})
			if err != nil {
				t.Fatal(err)
			}
			if temporary {
				grant := &gen.PermissionGrant{Permission: "target", Effect: "allow"}
				p.indexGrant(grant)
				p.Grants = append(p.Grants, grant)
				grants = append(grants, grant)
			}
			if p.CanPermanent("target") != (slices.Contains(effects, "allow") && !slices.Contains(effects, "deny")) {
				t.Fatalf("temporary permission changed permanent grants for %v", effects)
			}
			for _, grant := range grants {
				if _, err := old.AddPolicy("subject", grant.Permission, grant.Effect); err != nil {
					t.Fatal(err)
				}
			}
			for _, code := range []string{"target", "other", "absent", "unknown"} {
				allowed, err := old.Enforce("subject", code)
				if err != nil {
					t.Fatal(err)
				}
				if want := allowed && code != "unknown"; p.Can(code) != want || slices.Contains(p.Effective(), code) != want {
					t.Fatalf("effects %v temporary=%t code=%s: expected %t", effects, temporary, code, want)
				}
			}
		}
	}
}
