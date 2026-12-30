//go:build integration

package tests

import (
	"errors"
	"io/fs"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"horizon/applications/digitalemployees"
	"horizon/deployment/database"
)

func TestDigitalEmployeeUpgradePreservesTrials(t *testing.T) {
	ctx := t.Context()
	dsn := isolatedIAMDatabase(t)
	if _, err := database.Initialize(ctx, dsn, database.Options{SkipAdministrator: true}); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	plugin := digitalemployees.Plugin{Module: digitalemployees.New(pool)}
	first, err := fs.ReadFile(plugin.SchemaSource(), "00001_digital_employees.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, string(first)); err != nil {
		t.Fatal(err)
	}
	// Same business references in different tenants. An existing enabled
	// observation trigger is not consent to start taking business actions.
	seeded, err := pool.Exec(ctx, `
		WITH staff AS (
			INSERT INTO digital_employees (tenant_id,name,role,owner,scope,revision)
			VALUES ('tenant-a','小满','试点','张主管','甲厂',3), ('tenant-b','小满','试点','周主管','乙厂',5)
			RETURNING tenant_id,id
		), duties AS (
			INSERT INTO digital_employee_duties (tenant_id,employee_id,source,version,goal,criteria,agent_ref,enabled)
			SELECT s.tenant_id,s.id,v.source,v.version,'核查','仅供试运行',v.agent_ref,v.enabled
			FROM staff s CROSS JOIN (VALUES ('mail',1,'reader@1',false), ('mail',2,'reader@2',true), ('order',1,'',true))
				AS v(source,version,agent_ref,enabled)
			RETURNING tenant_id,id,source
		), items AS (
			INSERT INTO digital_employee_items
				(tenant_id,duty_id,object_ref,event_key,sample,observed_at,review_at,reviewed,action,reason,gap)
			SELECT tenant_id,id,'msg-1','m-01','H01','2025-01-01T01:00:00Z'::timestamptz,NULL::timestamptz,false,
				'propose_intake','fresh_application',NULL::bigint FROM duties WHERE source='mail'
			UNION ALL
			SELECT tenant_id,id,'SO-217','f-01','F01','2025-01-01T01:00:00Z','2025-01-01T06:00:00Z',true,
				'follow_up','shortfall',20 FROM duties WHERE source='order'
			RETURNING tenant_id,duty_id,id,object_ref,event_key,sample,observed_at,review_at,reviewed,action,reason,gap
		)
		INSERT INTO digital_employee_records
			(tenant_id,duty_id,item_id,kind,object_ref,event_key,sample,observed_at,review_at,action,reason,gap)
		SELECT tenant_id,duty_id,id,'signal',object_ref,event_key,sample,observed_at,review_at,action,reason,gap FROM items
		UNION ALL
		SELECT tenant_id,duty_id,id,'review',object_ref,event_key,sample,observed_at,review_at,'review','no_update',NULL
		FROM items WHERE reviewed`)
	if err != nil || seeded.RowsAffected() != 8 {
		t.Fatalf("legacy trial history: %d rows, %v", seeded.RowsAffected(), err)
	}
	// Compare every original column without treating new columns as data drift.
	snapshot := func() string {
		t.Helper()
		var result string
		if err := pool.QueryRow(ctx, `
			SELECT jsonb_build_array(
				(SELECT jsonb_agg((id,tenant_id,name,role,owner,scope,revision,created_at) ORDER BY id) FROM digital_employees),
				(SELECT jsonb_agg((id,tenant_id,employee_id,source,version,goal,criteria,agent_ref,enabled,created_at)
					ORDER BY id) FROM digital_employee_duties),
				(SELECT jsonb_agg((id,tenant_id,duty_id,object_ref,event_key,sample,observed_at,review_at,reviewed,action,reason,gap,created_at)
					ORDER BY id) FROM digital_employee_items),
				(SELECT jsonb_agg((id,tenant_id,duty_id,item_id,kind,object_ref,event_key,sample,observed_at,review_at,action,reason,gap,created_at)
					ORDER BY id) FROM digital_employee_records)
			)::text`).Scan(&result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	before := snapshot()
	for i := 1; i <= 2; i++ {
		if err := plugin.Start(ctx); err != nil {
			t.Fatalf("plugin start %d: %v", i, err)
		}
		if snapshot() != before {
			t.Fatalf("plugin start %d changed prior employee data, trigger versions or history", i)
		}
		var untouched bool
		if err := pool.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM digital_employee_approvals)
			AND NOT EXISTS (SELECT 1 FROM digital_employee_tasks)
			AND NOT EXISTS (SELECT 1 FROM digital_employee_receipts)`).Scan(&untouched); err != nil || !untouched {
			t.Fatalf("plugin start %d must not approve, queue or file historical observations: %v", i, err)
		}
	}
	_, err = pool.Exec(ctx, "UPDATE digital_employee_records SET tenant_id='tenant-b' WHERE tenant_id='tenant-a'")
	var violation *pgconn.PgError
	if !errors.As(err, &violation) || violation.Code != "23503" {
		t.Fatalf("upgraded history allowed a cross-tenant reference or failed unexpectedly: %v", err)
	}
}
