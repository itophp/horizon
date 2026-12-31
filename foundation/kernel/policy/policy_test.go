package policy

import (
	"testing"

	"horizon/foundation/kernel/capability/contracts"
)

func definition(risk contracts.Risk, approval contracts.Approval) contracts.Definition {
	return contracts.Definition{Layer: contracts.LayerAtomic,
		Name: "test.action", Version: "1.0", Permission: "test:write",
		Risk: risk, Approval: approval, Idempotency: contracts.Idempotency{Required: true},
		SuccessEvents: []string{"test.happened"},
	}
}

func TestHumanClicksRunDirectly(t *testing.T) {
	caller := contracts.Caller{Grants: []string{"test.action"}}
	high := definition(contracts.RiskHigh, contracts.ApprovalConfirm)
	decision := Admit(high, caller, contracts.OriginHumanUI)
	if !decision.Allowed || decision.Approval != contracts.ApprovalAuto {
		t.Fatalf("a human click is the confirmation: %+v", decision)
	}
}

func TestAutomationMustConfirmHighRisk(t *testing.T) {
	caller := contracts.Caller{Grants: []string{"test.action"}}
	high := definition(contracts.RiskHigh, contracts.ApprovalConfirm)
	for _, origin := range []contracts.Origin{contracts.OriginCapability, contracts.OriginWorkflow, contracts.OriginEvent, contracts.OriginAPI, contracts.OriginAutomation} {
		decision := Admit(high, caller, origin)
		if !decision.Allowed || decision.Approval != contracts.ApprovalConfirm {
			t.Fatalf("%s must confirm: %+v", origin, decision)
		}
	}
}

func TestSameMediumRiskCapabilityUsesOriginPolicy(t *testing.T) {
	caller := contracts.Caller{Grants: []string{"test.action"}}
	medium := definition(contracts.RiskMedium, contracts.ApprovalConfirm)

	if decision := Admit(medium, caller, contracts.OriginHumanUI); !decision.Allowed || decision.Approval != contracts.ApprovalAuto {
		t.Fatalf("a direct human call is the confirmation: %+v", decision)
	}
	if decision := Admit(medium, caller, contracts.OriginAgent); decision != Admit(medium, caller, contracts.OriginHumanUI) {
		t.Fatalf("Agent received a different decision: %+v", decision)
	}
}

func TestCriticalIsClosedToAutomation(t *testing.T) {
	caller := contracts.Caller{Grants: []string{"test.action"}}
	critical := definition(contracts.RiskCritical, contracts.ApprovalFourEyes)
	if decision := Admit(critical, caller, contracts.OriginAgent); !decision.Allowed || decision.Approval != contracts.ApprovalFourEyes {
		t.Fatal("Agent must obtain an independent second approval")
	}
	if decision := Admit(critical, caller, contracts.OriginEvent); decision.Allowed {
		t.Fatal("events must never auto-execute critical capabilities")
	}
	if decision := Admit(critical, caller, contracts.OriginAutomation); decision.Allowed {
		t.Fatal("scheduled automation must never auto-execute critical capabilities")
	}
	if decision := Admit(critical, caller, contracts.OriginHumanUI); !decision.Allowed || decision.Approval != contracts.ApprovalFourEyes {
		t.Fatalf("a human call needs a second approver: %+v", decision)
	}
	if decision := Admit(critical, caller, contracts.OriginApproval); !decision.Allowed || decision.Approval != contracts.ApprovalAuto {
		t.Fatalf("an approved call may resume: %+v", decision)
	}
}

func TestPermissionAndForbiddenPolicy(t *testing.T) {
	high := definition(contracts.RiskHigh, contracts.ApprovalConfirm)
	if decision := Admit(high, contracts.Caller{}, contracts.OriginHumanUI); decision.Allowed || decision.Code != "forbidden" {
		t.Fatalf("missing grant must be denied: %+v", decision)
	}
	forbidden := definition(contracts.RiskLow, contracts.ApprovalForbidden)
	if decision := Admit(forbidden, contracts.Caller{Admin: true}, contracts.OriginHumanUI); decision.Allowed {
		t.Fatal("forbidden stays closed to everyone")
	}
}

func TestAgentUsesSameBusinessApproval(t *testing.T) {
	caller := contracts.Caller{Grants: []string{"test.action"}}
	for _, approval := range []contracts.Approval{contracts.ApprovalAuto, contracts.ApprovalConfirm, contracts.ApprovalForbidden, contracts.ApprovalFourEyes} {
		high := definition(contracts.RiskHigh, approval)
		if Admit(high, caller, contracts.OriginAgent) != Admit(high, caller, contracts.OriginHumanUI) {
			t.Fatalf("mismatched approval %s", approval)
		}
		if Admit(high, contracts.Caller{}, contracts.OriginAgent).Allowed {
			t.Fatal("grant required")
		}
	}
	secure := definition(contracts.RiskHigh, contracts.ApprovalConfirm)
	secure.SecureInputFields = []string{"password"}
	if decision := Admit(secure, caller, contracts.OriginAgent); !decision.Allowed || decision != Admit(secure, caller, contracts.OriginHumanUI) {
		t.Fatal("credential collection must not add business approval")
	}
}
