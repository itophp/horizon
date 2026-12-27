package hr

import (
	c "horizon/foundation/kernel/capability/contracts"
	"testing"
)

func TestAgreementTermsAndDates(t *testing.T) {
	var r agreement
	r.kind, r.start, r.end, r.effectiveDate = "sign", "2026-04-01", "2026-03-01", "2026-04-01"
	r.code, r.category, r.employer, r.note = "private-number", "Fixed term", "Workshop", "internal note"
	r.before = object{"name": "Employee", "job": "Engineer", "department": "Production", "supervisor": "Supervisor", "employeeNo": "private"}
	if err := r.checkDates(); c.Code(err) != "invalid" {
		t.Fatal("accepted an inverted term")
	}
	r.end = ""
	if err := r.checkDates(); err != nil {
		t.Fatalf("open-ended agreement: %v", err)
	}
	if len(r.terms()) != 7 || r.terms()["changeSummary"] != "合同新签\nFixed term\n签约主体　Workshop\n合同期限　2026-04-01 → 无固定到期日" {
		t.Fatalf("unexpected preview: %+v", r.terms())
	}
	r.kind = "terminate"
	r.effectiveDate = "2026-03-01"
	if err := r.checkDates(); c.Code(err) != "invalid" {
		t.Fatal("termination before the contract starts")
	}
}

func TestAgreementVersionProjection(t *testing.T) {
	var r agreement
	r.start, r.end, r.stage, r.note = "2026-03-01", "2026-06-01", "applied", "HR only"
	for _, test := range []struct{ day, status string }{
		{"2026-02-28", "upcoming"}, {"2026-03-01", "active"}, {"2026-06-01", "active"}, {"2026-06-02", "expired"},
	} {
		item := r.view(test.day, true)
		if item["status"] != test.status || item["approval"] != nil || item["note"] != nil || item["revision"] != nil {
			t.Fatalf("self-service projection: %+v", item)
		}
	}
	r.terminated = "2026-04-01"
	if r.view("2026-09-01", false)["status"] != "terminated" {
		t.Fatal("natural expiry obscured termination")
	}
	r.historical = true
	if r.view("2026-09-01", true)["status"] != "history" {
		t.Fatal("superseded version is still shown as current")
	}
}
