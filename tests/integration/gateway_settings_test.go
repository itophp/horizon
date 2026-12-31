//go:build integration

package tests

import (
	"slices"
	"testing"

	"horizon/foundation/kernel/approval"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/identity"
	"horizon/foundation/system/settings"
)

func TestGatewaySettingsDraftUsesProofOnlyForSensitiveChanges(t *testing.T) {
	handler, pool, root := iamFixture(t)
	h := projectHarnessForPool(t, pool, root)
	owner := loginTenantIAM(t, handler, root.Username, "tenant-a")
	p, err := h.iam.Authenticate(t.Context(), owner.cookie.Value)
	if err != nil {
		t.Fatal(err)
	}
	ctx := identity.WithPrincipal(t.Context(), p)
	task := gateway.WithTaskReference(ctx, gateway.TaskReference{RunID: 102, TenantID: p.TenantID, AccountID: p.Account.ID, IdentityBindingID: p.IdentityBindingID})
	workspace := func(t *testing.T) settings.SettingsWorkspace {
		t.Helper()
		return decodeData[settings.SettingsWorkspace](t, owner.invoke(t, "settings.workspace.read", map[string]any{
			"targetKind": "workspace", "targetId": 0,
		}, true))
	}
	for _, tc := range []struct {
		key, value string
		sensitive  bool
	}{
		{"branding.name", `"Gateway workspace"`, false},
		{"security.lockAttempts", "7", true},
	} {
		t.Run(tc.key, func(t *testing.T) {
			revision := workspace(t).Revision
			draft := decodeData[settings.ChangeRecord](t, owner.invoke(t, "settings.draft.create", map[string]any{
				"target": map[string]any{"kind": "workspace", "id": 0}, "baseRevision": revision,
				"reason":  "Verify the draft's live credential requirements",
				"changes": []map[string]any{{"key": tc.key, "operation": "set", "value": tc.value}},
			}, true))
			request := gateway.Request{
				Name: "settings.draft.publish", Version: "1.0.0", Origin: contracts.OriginAgent,
				Input: contracts.Input{"id": draft.ID, "baseRevision": revision}, IdempotencyKey: "publish-" + tc.key,
			}
			result, err := h.gw.Invoke(task, request)
			if err != nil {
				t.Fatal(err)
			}
			if tc.sensitive {
				if result.Status != contracts.StatusAwaitingApproval || result.ApprovalID == 0 || result.Data != nil {
					t.Fatalf("sensitive publication did not pause for the original session: %s", result.Status)
				}
				card, err := approval.NewStore(pool).Get(ctx, p.TenantID, result.ApprovalID)
				if err != nil {
					t.Fatal(err)
				}
				if fields, protected := h.gw.SecureApprovalFields(card, p); !protected || !slices.Equal(fields, []string{"password"}) {
					t.Fatal("expected a single password control")
				}
				other := loginTenantIAM(t, handler, root.Username, p.TenantID)
				actor, err := h.iam.Authenticate(ctx, other.cookie.Value)
				if err != nil {
					t.Fatal(err)
				}
				credential := map[string]string{"password": "TestOnly!2026Secure"}
				if _, err = h.gw.DecideWithSecureInput(identity.WithPrincipal(ctx, actor), card.ID, true, "", credential); contracts.Code(err) != "forbidden" {
					t.Fatalf("a second login could submit this form: %v", err)
				}
				if _, err = h.gw.Decide(ctx, card.ID, true, ""); contracts.Code(err) != "invalid" {
					t.Fatalf("accepted confirmation without a password: %v", err)
				}
				if workspace(t).Revision != revision {
					t.Fatal("sensitive change was committed before credential verification")
				}
				result, err = h.gw.DecideWithSecureInput(ctx, card.ID, true, "", credential)
				if err != nil {
					t.Fatal(err)
				}
				if result.InvocationID != card.InvocationID {
					t.Fatal("verification started a different publication")
				}
			} else if result.ApprovalID != 0 {
				t.Fatal("ordinary branding change required an extra confirmation")
			}
			if result.Status != contracts.StatusSucceeded {
				t.Fatalf("publication failed: %s %s", result.Status, result.ErrorCode)
			}
			after := workspace(t)
			if after.Revision != revision+1 || !slices.ContainsFunc(after.Entries, func(entry *settings.ConfigEntry) bool {
				return entry.Key == tc.key && entry.Value == tc.value
			}) {
				t.Fatal("the workspace does not reflect the single authorized publication")
			}
			var verifications int
			if err = pool.QueryRow(ctx, `SELECT count(*) FROM cap_invocations WHERE tenant_id=$1 AND account_id=$2
				AND capability='settings.password.verify' AND status='succeeded'`, p.TenantID, p.Account.ID).Scan(&verifications); err != nil {
				t.Fatal(err)
			}
			if (!tc.sensitive && verifications != 0) || (tc.sensitive && verifications != 1) {
				t.Fatalf("unexpected password verification count: %d", verifications)
			}
		})
	}
}
