//go:build integration

package tests

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"horizon/deployment/database"
	"horizon/foundation/ai/knowledge"
	"horizon/foundation/kernel/eventhub"
	"horizon/foundation/kernel/outbox"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

// Exercise the actual upgrade path with pre-protocol rows. Building a new
// baseline avoids removing any columns or tables to simulate an old server.
func TestDurableUpgradeKeepsLegacyWorkInactive(t *testing.T) {
	ctx := t.Context()
	dsn, err := url.Parse(isolatedIAMDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	query := dsn.Query()
	schema, _, _ := strings.Cut(query.Get("search_path"), ",")
	if !strings.HasPrefix(schema, "iam_") {
		t.Fatal("expected a fresh fixture schema")
	}
	raw, err := database.Files.ReadFile("init.sql")
	if err != nil {
		t.Fatal(err)
	}
	// Only the initial baseline needs the shared pg_trgm operator class.
	conn, err := pgx.Connect(ctx, dsn.String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		var current string
		if err := tx.QueryRow(ctx, "SELECT current_schema()").Scan(&current); err != nil {
			return err
		}
		if current != schema {
			t.Fatal("unexpected baseline schema")
		}
		if _, err := tx.Exec(ctx, "SET LOCAL horizon.bootstrap_skip_administrator = 'on'"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, string(raw))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	query.Set("search_path", schema)
	dsn.RawQuery = query.Encode()
	pool, err := pgxpool.New(ctx, dsn.String())
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	h := &projectHarness{pool: pool, iam: identity.New(pool, false)}
	deliveryCheck(t, h, `SELECT current_schema()=$1 AND NOT EXISTS (
		SELECT 1 FROM pg_attribute WHERE attrelid IN ('cap_events'::regclass,'ai_trigger_executions'::regclass)
		AND attname='delivery_protocol')`, schema)
	deliverySQL(t, h, `INSERT INTO cap_events (tenant_id,event_id,event_type,aggregate_type,aggregate_id,account_id)
		VALUES ('tenant-a','old','project.task.assigned','project_task','41',1);
		INSERT INTO ai_trigger_executions(tenant_id,event_id,policy_id,policy_version,status)
		VALUES ('tenant-a','old','project-task-brief',1,'queued');
		INSERT INTO cap_outbox(tenant_id,event_id,event_type,aggregate_type,aggregate_id,status,attempts)
		VALUES ('tenant-a','dead','project.task.assigned','project_task','42','failed',5)`)
	checkDeliveryUpgradeIsolation(t, h, *dsn, schema)
	upgrade := func() {
		t.Helper()
		if created, err := database.Initialize(ctx, dsn.String(), database.Options{SkipAdministrator: true}); err != nil || created {
			t.Fatalf("expected upgrade: created=%v err=%v", created, err)
		}
	}
	upgrade()
	q := dbgen.New(pool)
	inventory := func(published int64) {
		t.Helper()
		got, err := q.CapLegacyInventory(ctx, "tenant-a")
		if err != nil || got != (dbgen.CapLegacyInventoryRow{Published: published, Queued: 1, Dead: 1}) {
			t.Fatalf("legacy inventory: %+v %v", got, err)
		}
		deliveryCheck(t, h, `SELECT x.delivery_protocol=1 AND e.delivery_protocol=1 AND x.status='queued'
			AND x.run_id IS NULL AND x.attempts=0 AND x.lease_epoch=0 AND x.agent_mode='unclaimed'
			FROM ai_trigger_executions x JOIN cap_events e USING (tenant_id,event_id)
			WHERE x.tenant_id='tenant-a' AND x.event_id='old'`)
		deliveryCheck(t, h, `SELECT status='failed' AND attempts=5 FROM cap_outbox WHERE event_id='dead'`)
	}
	inventory(1)
	// Old and new publishers coexist. A restart may discover only the latter.
	old := outbox.NewEvent("tenant-a", knowledge.DocumentUpdated, "knowledge_document", "7", map[string]any{"previousVersion": "v1"}, outbox.Meta{})
	if err := outbox.AppendTx(ctx, q, old); err != nil {
		t.Fatal(err)
	}
	if n, err := outbox.NewRelay(pool, nil).Once(ctx); err != nil || n != 1 {
		t.Fatalf("legacy publisher: %d %v", n, err)
	}
	fresh := outbox.NewEvent("tenant-a", knowledge.DocumentUpdated, "knowledge_document", "8", map[string]any{"previousVersion": "v1"}, outbox.Meta{})
	publishWithoutHub(t, h, fresh)
	upgrade()
	calls := 0
	worker := deliveryFixture(t, h, nil, testCleanup(func(_ context.Context, event eventhub.Event) error {
		calls++
		if event.EventID != fresh.EventID {
			t.Fatal("legacy cleanup replayed")
		}
		return nil
	}))
	for _, want := range []int{1, 0} {
		if n, err := worker.Once(ctx); err != nil || n != want {
			t.Fatalf("poll: got %d want %d: %v", n, want, err)
		}
	}
	inventory(2)
	if calls != 1 {
		t.Fatalf("unexpected cleanup calls: %d", calls)
	}
	deliveryCheck(t, h, `SELECT count(*)=1 AND bool_and(event_id=$1 AND status='completed') FROM cap_event_deliveries`, fresh.EventID)
}

// Both paths in this failure injection refer exclusively to fresh schemas.
// Simulate an incomplete installation followed by another installation that
// happens to own the missing table. The first ALTER must also be rolled back.
func checkDeliveryUpgradeIsolation(t *testing.T, h *projectHarness, target url.URL, schema string) {
	t.Helper()
	other, err := url.Parse(isolatedIAMDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	neighbor, _, _ := strings.Cut(other.Query().Get("search_path"), ",")
	if !strings.HasPrefix(neighbor, "iam_") || neighbor == schema {
		t.Fatal("expected two independent fixtures")
	}
	table := func(s string) string {
		return pgx.Identifier{s, "ai_trigger_executions"}.Sanitize()
	}
	deliverySQL(t, h, "ALTER TABLE "+table(schema)+" SET SCHEMA "+pgx.Identifier{neighbor}.Sanitize())
	query := target.Query()
	query.Set("search_path", schema+","+neighbor)
	target.RawQuery = query.Encode()
	var missing *pgconn.PgError
	if created, err := database.Initialize(t.Context(), target.String(), database.Options{SkipAdministrator: true}); created || !errors.As(err, &missing) || missing.Code != "42P01" || !strings.Contains(err.Error(), "runtime_event_delivery.sql") {
		t.Fatalf("expected missing local event table to abort upgrade: created=%v err=%v", created, err)
	}
	deliveryCheck(t, h, `SELECT NOT EXISTS (SELECT 1 FROM pg_attribute
		WHERE attrelid IN ('cap_events'::regclass, to_regclass($1)) AND attname='delivery_protocol')
		AND to_regclass('cap_event_deliveries') IS NULL`, table(neighbor))
	deliverySQL(t, h, "ALTER TABLE "+table(neighbor)+" SET SCHEMA "+pgx.Identifier{schema}.Sanitize())
}
