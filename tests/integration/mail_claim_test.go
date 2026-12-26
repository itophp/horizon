//go:build integration

package tests

import (
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"horizon/internal/repository/dbgen"
	"testing"
	"time"
)

func TestMailClaimRechecksEligibility(t *testing.T) {
	h := newMailHarness(t)
	owner := h.account(t, "claim-mail-owner", "mail:send", "mail:sync")
	box := h.mailbox(t, owner, "owner@example.test", true)
	ctx := t.Context()
	q := dbgen.New(h.pool)
	for _, status := range []string{"queued", "ambiguous", "failed", "disabled"} {
		data := h.ok(t, owner, "mail.message.send", map[string]any{"clientKey": "claim-" + status, "mailboxId": box, "subject": "fixture", "to": []any{map[string]any{"address": "nobody@example.test"}}, "html": "<p>isolated</p>"})
		id := decodePayload[struct{ DeliveryID int64 }](t, data.Data).DeliveryID
		scan := func() bool {
			ids, err := q.MailOutboundDueIDs(ctx, dbgen.MailOutboundDueIDsParams{TenantID: "tenant-a", Limit: 20})
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range ids {
				if d == id {
					return true
				}
			}
			return false
		}
		if !scan() || !scan() {
			t.Fatal("fixture not yet due")
		}
		claim := func(worker string) error {
			_, err := q.MailOutboundClaim(ctx, dbgen.MailOutboundClaimParams{TenantID: "tenant-a", ID: id, LeaseOwner: worker})
			return err
		}
		if status == "disabled" {
			if _, err := h.pool.Exec(ctx, `UPDATE mail_mailboxes SET status='disabled' WHERE tenant_id='tenant-a' AND id=$1`, box); err != nil {
				t.Fatal(err)
			}
		} else {
			if err := claim("worker-a"); err != nil {
				t.Fatal(err)
			}
			if err := claim("worker-b"); !errors.Is(err, pgx.ErrNoRows) {
				t.Fatalf("duplicate claim: %v", err)
			}
			next := time.Now().Add(-time.Minute)
			if status == "queued" {
				next = time.Now().Add(time.Hour)
			}
			n, err := q.MailOutboundFinishRetryable(ctx, dbgen.MailOutboundFinishRetryableParams{Status: status, ErrorCode: "timeout", TenantID: "tenant-a", ID: id, NextAttemptAt: pgtype.Timestamptz{Time: next, Valid: true}})
			if err != nil || n != 1 {
				t.Fatal(n, err)
			}
		}
		if scan() {
			t.Fatal("delivery still due")
		}
		if err := claim("worker-b"); !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("stale worker acquired %s: %v", status, err)
		}
	}
}
