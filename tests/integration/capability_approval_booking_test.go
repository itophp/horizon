//go:build integration

package tests

import (
	"context"
	"testing"
	"time"

	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/approval"
	"horizon/foundation/kernel/audit"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/eventhub"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/foundation/system/notifications"
	"horizon/internal/repository/dbgen"
)

// TestAutomationApprovalBooking proves that an automation origin can book an
// approval card for a high risk capability, and that approving the card executes
// exactly the reviewed payload. It covers the path the seeded-row approval test
// skipped: the real insert inside the booking transaction.
func TestAutomationApprovalBooking(t *testing.T) {
	_, pool, root := iamFixture(t)
	assignNotificationDepartment(t, pool, root.ID)
	ctx := context.Background()

	iam := identity.New(pool, false)
	core := governance.New(pool, iam, governance.Options{
		EncryptionKey:   []byte("01234567890123456789012345678901"),
		StorageRoot:     t.TempDir(),
		PublicWorkspace: "tenant-a",
	})
	catalog := registry.New(notifications.New(core).Entries())
	iam.BindAuthorizationCatalog(catalog)
	if err := catalog.Err(); err != nil {
		t.Fatalf("catalog invalid: %v", err)
	}
	dispatcher := gateway.New(gateway.Options{
		Registry: catalog, Identity: iam, Pool: pool,
		Approvals: approval.NewStore(pool), Audit: audit.NewStore(pool), Events: eventhub.NewStore(pool),
	})
	principal, err := iam.PrincipalForTask(ctx, "tenant-a", root.ID)
	if err != nil {
		t.Fatal(err)
	}
	callCtx := identity.WithPrincipal(ctx, principal)
	input := contracts.Input{
		"targets":  []any{map[string]any{"kind": "account", "id": float64(root.ID)}},
		"title":    "automation booking",
		"markdown": "booked by an agent",
		"fileIds":  []any{},
		"email":    false,
	}
	send := func(key string) (*contracts.Result, error) {
		return dispatcher.Invoke(callCtx, gateway.Request{
			Name: "notification.send", Version: "1.0.0", Input: input,
			IdempotencyKey: key, Origin: contracts.OriginAgent,
			CorrelationID: "trace-booking", CausationID: "run:1",
		})
	}

	booked, err := send("run:1:notification.send:digest")
	if err != nil {
		t.Fatalf("agent send must book a card, got error: %v", err)
	}
	if booked.Status != contracts.StatusAwaitingApproval || booked.ApprovalID == 0 {
		t.Fatalf("agent send must await approval, got %+v", booked)
	}
	card, err := approval.NewStore(pool).Get(ctx, "tenant-a", booked.ApprovalID)
	if err != nil {
		t.Fatalf("booked card is unreadable: %v", err)
	}
	if card.Status != approval.Pending || card.Kind != string(contracts.ApprovalConfirm) {
		t.Fatalf("unexpected card: status=%s kind=%s", card.Status, card.Kind)
	}
	// The invocation must be audited even though nothing executed yet.
	if _, err = dispatcher.Invocation(callCtx, booked.InvocationID); err != nil {
		t.Fatalf("booked invocation is missing from the audit trail: %v", err)
	}
	again, err := send("run:2:notification.send:digest")
	if err != nil {
		t.Fatalf("rebooking reused the card but still failed: %v", err)
	}
	if again.ApprovalID != booked.ApprovalID {
		t.Fatalf("same payload must reuse the open card: %d vs %d", again.ApprovalID, booked.ApprovalID)
	}
	var sentCount int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM gov_announcements WHERE tenant_id = 'tenant-a' AND sender_id = $1`, root.ID).Scan(&sentCount); err != nil || sentCount != 0 {
		t.Fatalf("notification was sent before approval: %d, %v", sentCount, err)
	}

	reviewerID, err := dbgen.New(pool).IAMCreateAccount(ctx, dbgen.IAMCreateAccountParams{
		TenantID: "tenant-a", Username: "notification-approver", Status: "active", PasswordHash: "unusable",
	})
	if err != nil {
		t.Fatal(err)
	}
	seedTenantRole(t, pool, "tenant-a", "notification-approver", root.ID, reviewerID,
		[]*genidentity.PermissionGrant{{Permission: "capability:approve", Effect: "allow", Scope: "ALL"}})
	reviewer, err := iam.PrincipalForTask(ctx, "tenant-a", reviewerID)
	if err != nil {
		t.Fatal(err)
	}
	executed, err := dispatcher.Decide(identity.WithPrincipal(ctx, reviewer), booked.ApprovalID, true, "approve")
	if err != nil {
		t.Fatalf("approving the card failed: %v", err)
	}
	if executed.Status != contracts.StatusSucceeded {
		t.Fatalf("approved send did not execute: %+v", executed)
	}
	if _, err = dispatcher.Decide(identity.WithPrincipal(ctx, reviewer), booked.ApprovalID, true, "retry decision"); contracts.Code(err) != "conflict" {
		t.Fatalf("approval executed a second time: %v", err)
	}
	inbox, err := dispatcher.Invoke(callCtx, gateway.Request{
		Name: "notification.inbox.read", Version: "1.0.0", Input: contracts.Input{},
		Origin: contracts.OriginAgent, CorrelationID: "trace-booking",
	})
	if err != nil {
		t.Fatal(err)
	}
	messages, ok := inbox.Data.([]*notifications.InboxMessage)
	if !ok || len(messages) != 1 || messages[0].Title != input["title"] || messages[0].Markdown != input["markdown"] {
		t.Fatalf("approved payload did not produce exactly one inbox item: %+v", inbox.Data)
	}

	t.Run("expiry", func(t *testing.T) {
		input["title"] = "expiry before rebooking"
		first, err := send("probe-1")
		if err != nil || first.ApprovalID == 0 {
			t.Fatal(err)
		}
		_, err = pool.Exec(ctx, "UPDATE cap_approvals SET expires_at = now() WHERE id=$1", first.ApprovalID)
		if err != nil {
			t.Fatal(err)
		}
		fresh, err := send("probe-2")
		if err != nil {
			t.Fatal(err)
		}
		replay, err := send("probe-1")
		if err != nil {
			t.Fatal(err)
		}
		var status, invocation string
		err = pool.QueryRow(ctx, "SELECT a.status,i.status FROM cap_approvals a JOIN cap_invocations i USING (tenant_id,invocation_id) WHERE a.id=$1", first.ApprovalID).Scan(&status, &invocation)
		if err != nil {
			t.Fatal(err)
		}
		if first.ApprovalID == fresh.ApprovalID || status != "expired" || invocation != "cancelled" || replay.Status != contracts.StatusCancelled || replay.ErrorCode != "expired" {
			t.Fatalf("expired card=%d, new card=%d statuses=%s/%s replay=%+v", first.ApprovalID, fresh.ApprovalID, status, invocation, replay)
		}
		if _, err = pool.Exec(ctx, "UPDATE cap_approvals SET expires_at = now() WHERE id=$1", fresh.ApprovalID); err != nil {
			t.Fatal(err)
		}
		replay, err = send("probe-2")
		if err != nil || replay.Status != contracts.StatusCancelled || replay.ErrorCode != "expired" {
			t.Fatalf("replay before listing expired card: %+v %v", replay, err)
		}
	})
	t.Run("parallel", func(t *testing.T) {
		input["title"] = "parallel booking"
		block, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer block.Rollback(ctx)
		if _, err = block.Exec(ctx, "LOCK TABLE cap_approvals IN SHARE MODE"); err != nil {
			t.Fatal(err)
		}
		type response struct {
			r *contracts.Result
			e error
		}
		out := make(chan response, 2)
		for _, key := range []string{"parallel-1", "parallel-2"} {
			go func() { r, e := send(key); out <- response{r, e} }()
		}
		wait, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		for {
			var n int
			if err = pool.QueryRow(wait, "SELECT count(*) FROM pg_locks WHERE relation='cap_approvals'::regclass AND mode='RowExclusiveLock' AND NOT granted AND database=(SELECT oid FROM pg_database WHERE datname=current_database())").Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n == 2 {
				break
			}
			select {
			case <-ticker.C:
			case <-wait.Done():
				t.Fatal(wait.Err())
			}
		}
		if err = block.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
		a, b := <-out, <-out
		if a.e != nil || b.e != nil {
			t.Fatal(a.e, b.e)
		}
		if a.r.ApprovalID == 0 || a.r.ApprovalID != b.r.ApprovalID || a.r.InvocationID != b.r.InvocationID || a.r.TraceID != b.r.TraceID {
			t.Fatalf("different bookings: %+v / %+v", a.r, b.r)
		}
		r, err := dispatcher.Decide(callCtx, a.r.ApprovalID, false, "cancel test")
		if err != nil {
			t.Fatal(err)
		}
		var open, closed int
		err = pool.QueryRow(ctx, "SELECT count(*) FILTER (WHERE status='awaiting_approval'),count(*) FILTER (WHERE status='cancelled') FROM cap_invocations WHERE approval_id=$1", a.r.ApprovalID).Scan(&open, &closed)
		if err != nil {
			t.Fatal(err)
		}
		if open != 0 || closed != 1 || r.Status != contracts.StatusCancelled {
			t.Fatalf("decision=%s, awaiting=%d cancelled=%d", r.Status, open, closed)
		}
		var reserved int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM cap_invocations WHERE tenant_id='tenant-a' AND idempotency_key IN ('parallel-1','parallel-2')`).Scan(&reserved); err != nil || reserved != 1 {
			t.Fatalf("expected one reservation, got %d: %v", reserved, err)
		}
	})
}
