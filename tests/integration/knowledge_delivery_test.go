//go:build integration

package tests

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"horizon/foundation/ai/knowledge"
	"horizon/foundation/ai/triggers"
	"horizon/foundation/kernel/eventhub"
	"horizon/foundation/kernel/outbox"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

// Observe real Redis key removal before reindexing can hide a missed event.
// The empty version is the original generation of a just-created document.
func verifyKnowledgeDelivery(t *testing.T, pool *pgxpool.Pool, url string, id int64, current string) {
	t.Helper()
	ctx := t.Context()
	options, err := redis.ParseURL(url)
	if err != nil {
		t.Fatal(err)
	}
	client := redis.NewClient(options)
	defer client.Close()
	suffix := "tenant-a-" + itoa(id) + "-" + current + "-0"
	keys := client.Scan(ctx, 0, "kb-model-*:"+suffix, 100).Iterator()
	if !keys.Next(ctx) {
		t.Fatal("missing current vector generation", keys.Err())
	}
	currentKey := keys.Val()
	prefix := strings.TrimSuffix(currentKey, suffix)
	if keys.Next(ctx) || keys.Err() != nil {
		t.Fatal("ambiguous current generation", keys.Err())
	}
	document := prefix + "tenant-a-" + itoa(id) + "-"
	prior := []string{document + "0", document + "1", document + "2"}
	assertCount := func(expected int64, keys ...string) {
		t.Helper()
		n, err := client.Exists(ctx, keys...).Result()
		if err != nil || n != expected {
			t.Fatalf("vector count=%d want=%d err=%v", n, expected, err)
		}
	}
	assertCount(3, prior...)
	otherTenant := prefix + "tenant-b-" + itoa(id) + "-0"
	otherDocument := prefix + "tenant-a-" + itoa(id+1) + "-0"
	for _, key := range []string{otherTenant, otherDocument} {
		if created, err := client.SetNX(ctx, key, "guard", 0).Result(); err != nil || !created {
			t.Fatalf("guard key unavailable: %v", err)
		}
		defer func() {
			if err := client.Del(ctx, key).Err(); err != nil {
				t.Error(err)
			}
		}()
	}
	iam := identity.New(pool, false)
	core := governance.New(pool, iam, governance.Options{PublicWorkspace: "tenant-a", EncryptionKey: []byte("01234567890123456789012345678901"), StorageRoot: t.TempDir()})
	store := &knowledge.Store{Q: dbgen.New(pool), Core: core}
	h := &projectHarness{pool: pool, iam: iam}
	relay := outbox.NewDurableRelay(pool, nil, triggers.Registrar{})
	if _, err := relay.Once(ctx); err != nil {
		t.Fatal(err)
	}
	deliveryCheck(t, h, `SELECT count(*)=1 AND bool_and(d.status='pending' AND e.payload->>'previousVersion'='') FROM cap_event_deliveries d JOIN cap_events e USING(tenant_id,event_id) WHERE d.tenant_id='tenant-a' AND event_type='knowledge.document_updated'`)
	worker := deliveryFixture(t, h, nil, store)
	if n, err := worker.Once(ctx); err != nil || n != 1 {
		t.Fatalf("vector delivery processed=%d err=%v", n, err)
	}
	deliveryCheck(t, h, `SELECT count(*)=1 AND bool_and(status='completed' AND attempts=1) FROM cap_event_deliveries WHERE tenant_id='tenant-a'`)
	assertCount(0, prior...)
	// Exercise retry safety using the same committed source, without changing
	// the lifecycle state of the completed delivery.
	if err := store.CleanupPreviousVersion(ctx, eventhub.Event{TenantID: "tenant-a", Type: knowledge.DocumentUpdated, AggregateType: "knowledge_document", AggregateID: itoa(id), Payload: map[string]any{"previousVersion": ""}}); err != nil {
		t.Fatal(err)
	}
	assertCount(3, currentKey, otherTenant, otherDocument)
}
