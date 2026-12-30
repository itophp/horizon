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

func TestDigitalEmployeeUpgradeRetiresTrials(t *testing.T) {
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
	for _, name := range []string{"00001_digital_employees.sql", "00002_trial_handling.sql", "00003_agent_work.sql"} {
		raw, err := fs.ReadFile(plugin.SchemaSource(), name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, string(raw)); err != nil {
			t.Fatalf("apply %s: %v", name, err)
		}
	}
	// Use generated references, never replay records from an installed tenant.
	_, err = pool.Exec(ctx, `
        INSERT INTO digital_employees(tenant_id,name,role,owner,scope)
          SELECT gen_random_uuid()::text,'legacy','retired','owner','scope' FROM generate_series(1,2);
        INSERT INTO digital_employee_duties(tenant_id,employee_id,source,version,goal,criteria,agent_ref,enabled)
          SELECT tenant_id,id,'mail',1,'goal','criteria','',true FROM digital_employees;
        INSERT INTO digital_employee_items(tenant_id,duty_id,object_ref,event_key,sample,observed_at,review_at,action,reason)
          SELECT tenant_id,id,gen_random_uuid()::text,gen_random_uuid()::text,gen_random_uuid()::text,now(),now(),'review','legacy'
          FROM digital_employee_duties;
        INSERT INTO digital_employee_records(tenant_id,duty_id,item_id,kind,object_ref,event_key,sample,observed_at,action,reason)
          SELECT tenant_id,duty_id,id,'signal',object_ref,event_key,sample,observed_at,action,reason FROM digital_employee_items;
        INSERT INTO digital_employee_approvals(tenant_id,duty_id,approved_by)
          SELECT tenant_id,id,1 FROM digital_employee_duties;
        INSERT INTO digital_employee_receipts(tenant_id,item_id,object_ref,part,sample,event_key,automatic,actor_id)
          SELECT tenant_id,id,object_ref,1,sample,event_key,false,1 FROM digital_employee_items;
        INSERT INTO digital_employee_tasks(tenant_id,item_id,duty_id,event_key,sample,part,kind,state,approval_id,receipt_id)
          SELECT i.tenant_id,i.id,i.duty_id,i.event_key,i.sample,1,'intake','open',a.id,r.id
          FROM digital_employee_items i
          JOIN digital_employee_approvals a ON (a.tenant_id,a.duty_id)=(i.tenant_id,i.duty_id)
          JOIN digital_employee_receipts r ON (r.tenant_id,r.item_id)=(i.tenant_id,i.id);
        INSERT INTO digital_employee_posts(tenant_id,config,agents,enabled)
          SELECT tenant_id,jsonb_build_object('name',name,'source','mail'),'[]',true FROM digital_employees;
        INSERT INTO digital_employee_runs(tenant_id,post_id,revision,config,agents,actor_id,binding_id,trigger_kind,reason,sample,next_scan_at,state)
          SELECT tenant_id,id,revision,config,agents,actor_id,binding_id,'event','retired',gen_random_uuid()::text,now(),'queued'
          FROM digital_employee_posts;
        INSERT INTO digital_employee_drafts(tenant_id,run_id,content)
          SELECT tenant_id,id,gen_random_uuid()::text FROM digital_employee_runs;`)
	if err != nil {
		t.Fatal(err)
	}
	assertCounts := func(legacy, current int) {
		t.Helper()
		tables := []string{"digital_employees", "digital_employee_duties", "digital_employee_items", "digital_employee_records", "digital_employee_approvals", "digital_employee_receipts", "digital_employee_tasks", "digital_employee_posts", "digital_employee_runs", "digital_employee_drafts"}
		for _, table := range tables {
			want := legacy
			switch table {
			case "digital_employee_posts", "digital_employee_runs", "digital_employee_drafts":
				want = current
			}
			var count int
			if err := pool.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&count); err != nil || count != want {
				t.Fatalf("%s rows=%d want %d: %v", table, count, want, err)
			}
		}
	}
	assertCounts(2, 2)
	if err = plugin.Start(ctx); err != nil {
		t.Fatal(err)
	}
	assertCounts(0, 0)
	// A subsequent startup must preserve new work and its exact identity.
	var run int64
	err = pool.QueryRow(ctx, `
        WITH post AS (
          INSERT INTO digital_employee_posts(tenant_id,config,agents,enabled,enabled_at,next_poll_at)
          VALUES ('current',jsonb_build_object('source','project.list@1.0.0','allow',jsonb_build_array('project.list@1.0.0')),'[]',true,now(),now())
          RETURNING *
        ), execution AS (
          INSERT INTO digital_employee_runs(tenant_id,post_id,revision,config,agents,actor_id,binding_id,trigger_kind,reason,observation_digest,state)
          SELECT tenant_id,id,revision,config,agents,actor_id,binding_id,'manual','ready',gen_random_uuid()::text,'succeeded' FROM post
          RETURNING *
        ) INSERT INTO digital_employee_drafts(tenant_id,run_id,content)
          SELECT tenant_id,id,observation_digest FROM execution RETURNING run_id`).Scan(&run)
	if err != nil {
		t.Fatal(err)
	}
	if err = plugin.Start(ctx); err != nil {
		t.Fatal(err)
	}
	assertCounts(0, 1)
	var preserved bool
	err = pool.QueryRow(ctx, `SELECT p.enabled AND p.enabled_at IS NOT NULL AND p.next_poll_at IS NOT NULL
        AND r.state='succeeded' AND r.observation_digest=d.content AND p.config=r.config
        FROM digital_employee_posts p
        JOIN digital_employee_runs r ON (r.tenant_id,r.post_id)=(p.tenant_id,p.id)
        JOIN digital_employee_drafts d ON (d.tenant_id,d.run_id)=(r.tenant_id,r.id)
        WHERE r.id=$1`, run).Scan(&preserved)
	if err != nil || !preserved {
		t.Fatalf("live data changed after restart: %v", err)
	}
	_, err = pool.Exec(ctx, "UPDATE digital_employee_drafts SET tenant_id='other' WHERE run_id=$1", run)
	var violation *pgconn.PgError
	if !errors.As(err, &violation) || violation.Code != "23503" {
		t.Fatalf("cross-tenant draft must fail its foreign key: %v", err)
	}
}

func TestDigitalEmployeeWorkspaceUpgrade(t *testing.T) {
	type data = map[string]any
	handler, pool, admin := iamFixture(t)
	if err := (digitalemployees.Plugin{Module: digitalemployees.New(pool)}).Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	client := loginTenantIAM(t, handler, admin.Username, "tenant-a")
	const plugin = "com.horizon.digitalemployees"
	call := func(action string, params data) {
		t.Helper()
		params["pluginId"] = plugin
		checkSucceeded(t, client.invoke(t, "application.runtime.installation."+action, params, true))
	}
	call("install", data{"version": "1.1.0"})
	call("enable", data{"revision": 1})
	call("upgrade", data{"version": "1.2.0", "revision": 2})
	inst := decodeData[data](t, client.invoke(t, "application.runtime.installation.get", data{"pluginId": plugin}, true))["installation"].(map[string]any)
	if inst["version"] != "1.2.0" || inst["status"] != "enabled" {
		t.Fatalf("upgrade did not keep the workspace enabled: %v", inst)
	}
	checkSucceeded(t, client.invoke(t, "digitalEmployee.post.list", data{}, true))
}
