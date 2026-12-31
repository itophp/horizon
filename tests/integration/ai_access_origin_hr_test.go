//go:build integration && hrintegration

package tests

import (
	"testing"

	c "horizon/foundation/kernel/capability/contracts"
)

func TestAIAccessOriginHROnboarding(t *testing.T) {
	f := newHire(t)
	draft := f.run(t, "hr.onboarding.create", hrObj{"profile": f.profile()})
	checkOriginList(t, f.projectHarness, "hr.onboarding.list", "hr_onboarding", c.Input{"id": draft["id"]}, "caseNo", draft["id"])
}
