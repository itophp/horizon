//go:build integration

package tests

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/settings"
)

// Seed the historical state directly. Loading a retired application to produce
// this state would make the upgrade test depend on an obsolete executable.
func seedRetiredApplications(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	_, err := pool.Exec(t.Context(), `
		INSERT INTO runtime_installations(tenant_id,plugin_id,version,status)
		VALUES ('tenant-a','builtin:articles','2.0.0','enabled'),('tenant-a','com.horizon.drive','1.0.0','disabled');
		INSERT INTO runtime_application_states(tenant_id,application_id,plugin_id)
		VALUES ('tenant-a','articles','builtin:articles'),('tenant-a','drive','com.horizon.drive');
		INSERT INTO runtime_deployment_snapshots(digest,plugin_id,plugin_version,application_id,base_version,definition,contracts_digest)
		VALUES ('historic-articles','builtin:articles','2.0.0','articles','2.0.0.0','{}','historic');
		INSERT INTO runtime_application_heads(tenant_id,application_id,plugin_id,published_version,base_digest)
		VALUES ('tenant-a','articles','builtin:articles','','historic-articles');
		INSERT INTO runtime_application_versions(tenant_id,application_id,version,base_digest,definition,digest,source,created_by)
		VALUES ('tenant-a','articles','2.0.0.0','historic-articles','{}','historic-articles','deployment',0);
		UPDATE runtime_application_heads SET published_version='2.0.0.0' WHERE tenant_id='tenant-a' AND application_id='articles';
		INSERT INTO gov_scopes(tenant_id,scope_key,kind,entity_id) VALUES ('tenant-a','workspace:0','workspace',0) ON CONFLICT DO NOTHING;
		INSERT INTO gov_values(tenant_id,scope_key,config_key,value_json)
		VALUES ('tenant-a','workspace:0','articles.blockedWords','"retired-word"'),
		('tenant-a','workspace:0','drive.maxBytes','1024'),('tenant-a','workspace:0','drive.quotaBytes','4096'),
		('tenant-a','workspace:0','drive.blockedExtensions','"retired-extension"');`)
	if err != nil {
		t.Fatal(err)
	}
}

func TestRetiredApplicationsRejectOldEntrypoints(t *testing.T) {
	handler, pool, root := iamFixture(t)
	seedRetiredApplications(t, pool)
	var id int64
	if err := pool.QueryRow(t.Context(), `INSERT INTO articles(tenant_id,created_by,title,body) VALUES('tenant-a',$1,'Historical article','Preserved article body') RETURNING id`, root.ID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	current := loginTenantIAM(t, handler, root.Username, "tenant-a")
	for _, app := range []string{"articles", "drive"} {
		for _, action := range []string{"application.runtime.resolve", "settings.workspace.read"} {
			response := current.invoke(t, action, map[string]any{"applicationId": app}, true)
			checkStatus(t, response, 200)
			if result := decodeBody[contracts.Result](t, response); result.ErrorCode != "not_found" {
				t.Fatalf("%s/%s: %+v", app, action, result)
			}
		}
	}
	for _, action := range []string{"article.list", "drive.space.list"} {
		checkStatus(t, current.invoke(t, action, map[string]any{}, true), 404)
	}
	catalog := checkIAMInvocation(t, current.invoke(t, "application.runtime.list", map[string]any{}, true))
	for _, item := range catalog["items"].([]any) {
		id := item.(map[string]any)["id"]
		if id == "articles" || id == "drive" {
			t.Fatal("retired navigation entry", id)
		}
	}
	installed := decodeData[ar.InstallationCatalog](t, current.invoke(t, "application.runtime.installation.list", map[string]any{}, true))
	for _, item := range installed.Items {
		if item.PluginID == "builtin:articles" || item.PluginID == "com.horizon.drive" {
			t.Fatal("retired installation", item)
		}
	}
	for _, item := range installed.Applications {
		if item.ApplicationID == "articles" || item.ApplicationID == "drive" {
			t.Fatal("retired app", item)
		}
	}
	for _, action := range []string{"settings.workspace.read", "settings.export.read", "settings.effective.read"} {
		res := current.invoke(t, action, map[string]any{}, true)
		checkSucceeded(t, res)
		for _, hidden := range []string{"articles.blockedWords", "drive.", "retired-word", "retired-extension"} {
			if strings.Contains(res.Body.String(), hidden) {
				t.Fatalf("%s exposed %s", action, hidden)
			}
		}
	}
	public := decodeData[settings.SettingsWorkspace](t, current.invoke(t, "settings.workspace.read", map[string]any{}, true))
	keys := map[string]bool{}
	for _, def := range public.Definitions {
		keys[def.Key] = true
	}
	for _, key := range []string{"security.initialStatus", "temporary.allowedMinutes", "temporary.maximumMinutes", "temporary.reasonMin", "templates.requested.en.body", "smtp.host", "files.maxBytes"} {
		if !keys[key] {
			t.Fatal("missing platform policy", key)
		}
	}
	var title string
	if err := pool.QueryRow(t.Context(), "SELECT title FROM articles WHERE tenant_id=$1 AND id=$2", "tenant-a", id).Scan(&title); err != nil || title != "Historical article" {
		t.Fatalf("article data was not preserved: %q (%v)", title, err)
	}
	var count int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM gov_values WHERE tenant_id='tenant-a' AND (config_key LIKE 'drive.%' OR config_key='articles.blockedWords')`).Scan(&count); err != nil || count != 4 {
		t.Fatalf("historical settings changed: %d %v", count, err)
	}
}

// Exercise the generic pagination and field projection boundaries on a current application.
func TestApplicationRuntimeProjectQueries(t *testing.T) {
	handler, pool, root := iamFixture(t)
	client := loginTenantIAM(t, handler, root.Username, "tenant-a")
	checkSucceeded(t, client.invoke(t, "application.runtime.resolve", map[string]any{"applicationId": "projects"}, true))
	_, err := pool.Exec(t.Context(), `
		WITH created AS (
			INSERT INTO projects(tenant_id,code,name,owner_id,created_by)
			SELECT 'tenant-a','PG'||i,'Page '||lpad(i::text,3,'0'),$1,$1 FROM generate_series(1,106)i
			RETURNING tenant_id,id,code
		)
		INSERT INTO project_members(tenant_id,project_id,account_id)
		SELECT tenant_id,id,$1 FROM created WHERE code<>'PG106'`, root.ID)
	if err != nil {
		t.Fatal(err)
	}
	result := decodeData[struct {
		Total int              `json:"total"`
		Items []map[string]any `json:"items"`
	}](t, client.invoke(t, "project.list", map[string]any{"page": 6, "pageSize": 20, "sort": "name:asc", "keyword": "Page"}, true))
	if result.Total != 105 || len(result.Items) != 5 || result.Items[0]["name"] != "Page 101" {
		t.Fatalf("invalid scoped page: %+v", result)
	}
	for _, item := range result.Items {
		if _, ok := item["tenantId"]; ok {
			t.Fatal("private scope field exposed")
		}
	}
	for _, input := range []map[string]any{{"pageSize": 101}, {"sort": "createdBy:asc"}, {"select": []any{"tenantId"}}, {"tenantId": "tenant-b"}} {
		response := client.invoke(t, "project.list", input, true)
		if response.Code == 200 && decodeBody[contracts.Result](t, response).Status == contracts.StatusSucceeded {
			t.Fatal("unsafe query accepted", input)
		}
	}
}
