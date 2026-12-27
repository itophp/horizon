//go:build integration

package tests

import (
	"context"
	"fmt"
	"testing"
	"time"

	"horizon/foundation/ai/automation"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/foundation/system/notifications"
)

func TestAnnouncementBulkPreferences(t *testing.T) {
	ctx := t.Context()
	handler, pool, root := iamFixture(t)
	admin := loginTenantIAM(t, handler, root.Username, "tenant-a")
	visible := createIAMGovernanceUser(t, admin, "batch-visible")
	muted := createIAMGovernanceUser(t, admin, "batch-muted")
	for _, account := range []int64{visible, muted} {
		seedTenantRole(t, pool, "tenant-a", fmt.Sprintf("batch-reader-%d", account), root.ID, account, []*genidentity.PermissionGrant{
			{Permission: "notification.inbox.mark_read", Effect: "allow", Scope: "OWN"},
		})
	}
	dept := assignNotificationDepartment(t, pool, visible)
	if _, err := pool.Exec(ctx, `INSERT INTO identity_department_memberships(tenant_id,account_id,organization_id,department_id)
		SELECT tenant_id,$1,organization_id,id FROM identity_departments WHERE tenant_id='tenant-a' AND id=$2`, muted, dept); err != nil {
		t.Fatal(err)
	}
	reader := loginTenantIAM(t, handler, "batch-muted", "tenant-a")
	checkSucceeded(t, reader.invoke(t, "settings.preferences.update", map[string]any{
		"changes": []map[string]string{{"key": "notifications.inApp", "operation": "set", "value": "false"}},
	}, true))
	for i := range 5 {
		sent := decodeData[notifications.SentNotification](t, admin.invoke(t, "notification.send", map[string]any{
			"title": "Batch", "clientKey": fmt.Sprintf("batch-notice-%d", i), "markdown": "Read me", "email": true,
			"targets": []map[string]any{{"kind": "department", "id": dept}, {"kind": "account", "id": muted}},
		}, true))
		if sent.RecipientCount != 2 {
			t.Fatalf("wrong audience size: %d", sent.RecipientCount)
		}
	}
	var enabled, disabled, pending int
	err := pool.QueryRow(ctx, `SELECT
		count(*) FILTER (WHERE n.recipient_id=$1 AND n.payload->>'inApp'='true' AND d.channel='in_app' AND d.status='sent'),
		count(*) FILTER (WHERE n.recipient_id=$2 AND n.payload->>'inApp'='false' AND d.channel='in_app' AND d.status='skipped' AND d.error_code='preference_disabled'),
		count(*) FILTER (WHERE d.channel='smtp' AND d.status='pending')
		FROM gov_notifications n JOIN gov_deliveries d ON d.tenant_id=n.tenant_id AND d.message_id=n.id
		WHERE n.tenant_id='tenant-a' AND n.announcement_id IS NOT NULL`, visible, muted).Scan(&enabled, &disabled, &pending)
	if err != nil || enabled != 5 || disabled != 5 || pending != 10 {
		t.Fatalf("in-app enabled=%d disabled=%d smtp=%d error=%v", enabled, disabled, pending, err)
	}
	history := decodeData[[]notifications.SentNotification](t, admin.invoke(t, "notification.sent.read", map[string]any{}, true))
	if len(history) != 5 || history[0].ID <= history[4].ID || history[0].Attachments == nil {
		t.Fatalf("bad announcement list: %+v", history)
	}

	// Recipients have no email address. Every attempt must be skipped locally.
	worker := notifications.New(governance.New(pool, identity.New(pool, false), governance.Options{}))
	runCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	done := make(chan struct{})
	go func() { defer close(done); worker.Run(runCtx) }()
	defer func() { cancel(); <-done }()
	for {
		var finished int
		err := pool.QueryRow(ctx, `SELECT count(*) FROM gov_deliveries
			WHERE tenant_id='tenant-a' AND channel='smtp' AND status='skipped' AND attempts=1`).Scan(&finished)
		if err != nil {
			t.Fatal(err)
		}
		if finished == pending {
			return
		}
		select {
		case <-runCtx.Done():
			t.Fatalf("delivery refill stalled after %d of %d", finished, pending)
		case <-time.After(25 * time.Millisecond):
		}
	}
}

func TestAutomationDrainsDueBatchesAndRefillsSlots(t *testing.T) {
	_, pool, owner := iamFixture(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `INSERT INTO automation_tasks(tenant_id,owner_id,name,description,schedule_kind,run_at,timezone,next_run_at)
		SELECT 'tenant-a',$1,'test-'||i,'No external model','once',now(),'UTC',now() FROM generate_series(1,13) AS i`, owner.ID); err != nil {
		t.Fatal(err)
	}
	// A service-only worker must persist an unavailable result for each
	// personal job. No actual model or gateway operation is needed.
	worker := automation.NewWorker(pool, nil, identity.New(pool, false))
	worker.Gateway = &gateway.Gateway{}
	runCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	done := make(chan struct{})
	go func() { defer close(done); worker.Run(runCtx) }()
	defer func() { cancel(); <-done }()
	for {
		var finished int
		if err := pool.QueryRow(ctx, `SELECT count(DISTINCT task_id) FROM automation_runs
			WHERE tenant_id='tenant-a' AND status='failed' AND error_code='unavailable'`).Scan(&finished); err != nil {
			t.Fatal(err)
		}
		if finished == 13 {
			return
		}
		select {
		case <-runCtx.Done():
			t.Fatalf("only %d of 13 jobs finished before the next scheduled sweep", finished)
		case <-time.After(25 * time.Millisecond):
		}
	}
}
