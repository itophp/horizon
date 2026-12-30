package hr

import (
	"context"
	"errors"
	"testing"

	"horizon/applications/identity/port"
)

type removalProbe struct {
	member             port.Member
	readErr, deleteErr error
	deleted            []string
}

func (m *removalProbe) CorpKey() string { return "corp" }
func (m *removalProbe) Lookup(context.Context, string) (port.Member, bool, error) {
	return m.member, m.member.UserID != "", m.readErr
}
func (m *removalProbe) DeleteMember(_ context.Context, id string) error {
	m.deleted = append(m.deleted, id)
	return m.deleteErr
}

func TestDepartureWeComBindingIdentity(t *testing.T) {
	b := removalBinding{employee: 21, account: 35, binding: 12, links: 1, corp: "corp", user: "USR"}
	before := b.digest("tenant", "change")
	if before == "" || before == b.digest("other", "change") || before == b.digest("tenant", "other") {
		t.Fatal("missing tenant or departure isolation")
	}
	for _, alter := range []func(*removalBinding){
		func(b *removalBinding) { b.employee++ }, func(b *removalBinding) { b.account++ }, func(b *removalBinding) { b.binding++ },
		func(b *removalBinding) { b.corp = "different" }, func(b *removalBinding) { b.user = "different" },
	} {
		mutated := b
		alter(&mutated)
		if before == mutated.digest("tenant", "change") {
			t.Fatal("binding change did not invalidate target")
		}
	}
	for _, links := range []int{0, 2} {
		b.links = links
		if b.digest("tenant", "change") != "" {
			t.Fatal("an absent or ambiguous membership received a target")
		}
	}
	b.links, b.binding = 1, 0
	if b.digest("tenant", "change") != "" {
		t.Fatal("an incomplete link received a target")
	}
}

func TestDepartureWeComDelivery(t *testing.T) {
	same := port.Member{UserID: "EMP01", Name: "Departing"}
	for _, tc := range []struct {
		label                string
		remote               port.Member
		read, write          error
		wantState, wantIssue string
		code, writes         int
	}{
		{"no visibility", same, errors.New("private"), nil, "failed", "unavailable", 0, 0},
		{"no read permission", same, &port.MemberDeleteError{Code: 60011}, nil, "failed", "permission", 60011, 0},
		{"token rejected", same, &port.MemberDeleteError{Code: 40013, TokenRequest: true}, nil, "failed", "configuration", 40013, 0},
		{"absent", port.Member{}, nil, nil, "unknown", "notFound", 0, 0},
		{"reused", port.Member{UserID: "EMP01", Name: "Another"}, nil, nil, "failed", "changed", 0, 0},
		{"moved", port.Member{UserID: "EMP02", Name: "Departing"}, nil, nil, "failed", "changed", 0, 0},
		{"success", same, nil, nil, "removed", "", 0, 1},
		{"missing after lookup", same, nil, &port.MemberDeleteError{Code: 60111}, "unknown", "notFound", 60111, 1},
		{"founder", same, nil, &port.MemberDeleteError{Code: 301005}, "failed", "creator", 301005, 1},
		{"wrong scope", same, nil, &port.MemberDeleteError{Code: 60011}, "failed", "permission", 60011, 1},
		{"timeout", same, nil, port.ErrRemovalUncertain, "unknown", "uncertain", 0, 1},
	} {
		t.Run(tc.label, func(t *testing.T) {
			w := &removalProbe{member: tc.remote, readErr: tc.read, deleteErr: tc.write}
			a := removalSend{writer: w, binding: removalBinding{user: "EMP01", employeeName: "Departing"}}
			a.deliver(t.Context())
			if a.state != tc.wantState || a.issue != tc.wantIssue || a.code != tc.code || len(w.deleted) != tc.writes || tc.writes > 0 && w.deleted[0] != "EMP01" {
				t.Fatalf("%s %s %d, writes %v", a.state, a.issue, a.code, w.deleted)
			}
		})
	}
}
