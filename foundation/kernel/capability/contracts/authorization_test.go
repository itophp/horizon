package contracts

import "testing"

func TestAuthorizationIsDeclaredPerVersion(t *testing.T) {
	d := Definition{
		Name: "widget.mine", Version: "1.0.0", Permission: "widget:read",
		Risk: RiskLow, Approval: ApprovalAuto, Layer: LayerAtomic, ReadOnly: true,
		Executor: "go:widget.mine", Input: Object(nil), Output: Object(nil),
	}
	if err := d.Validate(); err != nil || d.Normalized().Authorization != AuthorizationAuthorized || d.Authority() != d.Name {
		t.Fatalf("policy group did not preserve the grant: %v", err)
	}
	d.Version, d.Permission, d.Authorization = "2.0.0", "", AuthorizationAuthenticated
	if err := d.Validate(); err != nil || d.Normalized().Authorization != AuthorizationAuthenticated || d.Authority() != "" {
		t.Fatalf("member access generated a grant: %v", err)
	}
	for name, change := range map[string]func(*Definition){
		"unspecified":              func(d *Definition) { d.Authorization = "" },
		"unknown":                  func(d *Definition) { d.Authorization = "all" },
		"no policy":                func(d *Definition) { d.Authorization = AuthorizationAuthorized },
		"conflicting policy":       func(d *Definition) { d.Permission = "widget:read" },
		"anonymous without origin": func(d *Definition) { d.Authorization = AuthorizationAnonymous },
		"anonymous member":         func(d *Definition) { d.AllowedOrigins = []Origin{OriginAnonymous} },
		"internal member":          func(d *Definition) { d.Tags = []string{"internal-only"} },
		"system member":            func(d *Definition) { d.Tags = []string{"system-only"} },
		"machine member":           func(d *Definition) { d.MachineCallable = true },
	} {
		t.Run(name, func(t *testing.T) {
			invalid := d
			change(&invalid)
			if err := invalid.Normalized().Validate(); err == nil {
				t.Fatal("invalid access policy was accepted")
			}
		})
	}
	d.Version, d.Authorization, d.AllowedOrigins = "3.0.0", "", []Origin{OriginAnonymous}
	if err := d.Validate(); err != nil || d.Normalized().Authorization != AuthorizationAnonymous || d.Authority() != "" {
		t.Fatalf("explicit public origin was not preserved: %v", err)
	}
}
