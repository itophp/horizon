package attendance

import (
	"testing"
	"time"

	approval "horizon/applications/approval/port"
	"horizon/applications/attendance/engine"
)

func TestRequestEvidence(t *testing.T) {
	const date = "2026-08-08"
	start, err := time.Parse(time.DateOnly, date)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"leave", "field", "travel", "overtime", "correction"} {
		in := object{"date": date, "kind": kind, "period": "am", "reason": "business"}
		if kind == "correction" {
			in["time"], in["direction"] = "09:01", "in"
		} else if kind != "overtime" {
			in["exempt"] = true
		}
		r, err := requestFrom(in)
		if err != nil {
			t.Fatal(err)
		}
		r.binding = object{"values": r.values("a"), "templateCode": requestTemplate}
		if !r.matchesValues() {
			t.Fatal("fresh binding mismatched", kind)
		}
		d := engine.Day{Date: start, PayType: "monthly", Ready: true, SplitMinute: 13 * 60}
		for range 2 {
			if err = r.apply(&d); err != nil {
				t.Fatal(err)
			}
		}
		if (d.Exempt == "am") != (in["exempt"] == true) {
			t.Fatal("unapproved exemption", kind)
		}
		if kind == "correction" && len(d.Cards) != 1 {
			t.Fatal("duplicate correction", d)
		}
		res, err := engine.Calculate(d)
		if err != nil || res.EffectiveDays != 0 || res.Minutes != 0 || res.Pending != (kind != "leave") {
			t.Fatal(kind, res, err)
		}
		r.period = "pm"
		if r.matchesValues() {
			t.Fatal("changed period matched", kind)
		}
		if r.exempt {
			if err = r.apply(&d); err != nil || d.Exempt != "full" {
				t.Fatal(err, d)
			}
		}
	}
}

func TestRequestVerification(t *testing.T) {
	for _, invalid := range []object{
		{"kind": "field", "time": "10:00"},
		{"kind": "correction", "direction": "in", "time": "28:80"},
		{"kind": "correction", "direction": "unknown", "time": "11:30"},
		{"kind": "overtime", "exempt": true},
		{"kind": "correction", "exempt": true, "direction": "in", "time": "10:30"},
	} {
		invalid["reason"] = "test"
		if _, err := requestFrom(invalid); err == nil {
			t.Fatal("accepted", invalid)
		}
	}
	r := employeeRequest{key: "bound"}
	for _, check := range []struct {
		submission, sync, business string
		sequence                   int64
		want                       string
	}{
		{"unknown", "", "", 0, "unknown"},
		{"failed", "", "", 0, "failed"},
		{"accepted", "pending", "approved", 1, "submitted"},
		{"accepted", "failed", "approved", 1, "submitted"},
		{"accepted", "synced", "approved", 0, "submitted"},
		{"accepted", "synced", "approved", 1, "approved"},
		{"accepted", "synced", "rejected", 1, "rejected"},
		{"accepted", "synced", "revoked", 2, "revoked"},
		{"accepted", "synced", "deleted", 3, "revoked"},
		{"accepted", "synced", "canceled", 4, "revoked"},
	} {
		r.receipt = approval.Receipt{Submission: check.submission, Sync: check.sync, Business: check.business, Sequence: check.sequence}
		if got := r.stage(); got != check.want {
			t.Fatalf("%+v got %s", check, got)
		}
	}
}
