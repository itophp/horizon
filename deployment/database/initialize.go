package database

import (
	"context"
	"embed"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

//go:embed init.sql runtime_table_columns.sql runtime_menu_orders.sql runtime_menu_placements.sql runtime_menu_visits.sql runtime_home_layout.sql runtime_permission_versions.sql capability_anonymous_origin.sql runtime_knowledge.sql runtime_ai_observations.sql mcp_outbound.sql runtime_mcp_settings.sql runtime_mcp_toolbar.sql storage_file_department.sql workbench_conversation_deletion.sql ai_model_usage.sql ai_usage_attribution.sql notification_sender_scope.sql runtime_ai_usage.sql
//go:embed runtime_project_create_workflow.sql identity_reporting.sql runtime_project_column_agent.sql runtime_project_requirements.sql settings_schedule_department.sql runtime_version_policy.sql runtime_capability_authorization.sql workbench_tasks.sql runtime_event_delivery.sql agent_jobs.sql agent_branches.sql memory_projection_queue.sql
//go:embed mcp_app_tokens.sql
var Files embed.FS

type Options struct {
	Tenant                 string
	Username               string
	PasswordHash           string
	SkipAdministrator      bool
	ApplyApplicationSchema func(context.Context, pgx.Tx) error
}

// Initialize installs the deployment baseline once in the connection's current
// schema. Schema creation and administrator provisioning commit together.
func Initialize(ctx context.Context, url string, options Options) (bool, error) {
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		return false, err
	}
	defer conn.Close(ctx)

	var initialized bool
	err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('horizon:init:' || current_schema(), 0))"); err != nil {
			return err
		}
		var baselineExists, schemaInUse bool
		if err := tx.QueryRow(ctx, `
			SELECT to_regclass(format('%I.horizon_database_initialized', current_schema())) IS NOT NULL,
			       to_regclass(format('%I.iam_accounts', current_schema())) IS NOT NULL
		`).Scan(&baselineExists, &schemaInUse); err != nil {
			return err
		}
		if baselineExists {
			return applySchemaUpdates(ctx, tx, options)
		}
		if schemaInUse {
			return errors.New("Horizon initialization requires an empty database schema")
		}

		skipAdministrator := "off"
		if options.SkipAdministrator {
			skipAdministrator = "on"
		}
		if _, err := tx.Exec(ctx, `
			SELECT set_config('horizon.bootstrap_tenant', $1, true),
			       set_config('horizon.bootstrap_username', $2, true),
			       set_config('horizon.bootstrap_password_hash', $3, true),
			       set_config('horizon.bootstrap_skip_administrator', $4, true)
		`, options.Tenant, options.Username, options.PasswordHash, skipAdministrator); err != nil {
			return err
		}
		baseline, err := Files.ReadFile("init.sql")
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(baseline)); err != nil {
			return fmt.Errorf("apply initialization SQL: %w", err)
		}
		if err := applySchemaUpdates(ctx, tx, options); err != nil {
			return err
		}
		initialized = true
		return nil
	})
	return initialized && err == nil, err
}

func applySchemaUpdates(ctx context.Context, tx pgx.Tx, options Options) error {
	// Only the initial baseline needs extension objects on the connection's
	// search path. A missing platform table must abort the whole update,
	// even if another installation contains a table with the same name.
	if _, err := tx.Exec(ctx, "SELECT set_config('search_path', quote_ident(current_schema()) || ', pg_temp', true)"); err != nil {
		return fmt.Errorf("isolate deployment schema updates: %w", err)
	}
	for _, name := range []string{"runtime_table_columns.sql", "runtime_menu_orders.sql", "runtime_menu_placements.sql", "runtime_menu_visits.sql", "runtime_home_layout.sql", "runtime_permission_versions.sql", "capability_anonymous_origin.sql", "runtime_knowledge.sql", "runtime_ai_observations.sql", "mcp_outbound.sql", "runtime_mcp_settings.sql", "runtime_mcp_toolbar.sql", "storage_file_department.sql", "workbench_conversation_deletion.sql", "ai_model_usage.sql", "ai_usage_attribution.sql", "notification_sender_scope.sql", "runtime_ai_usage.sql", "runtime_project_create_workflow.sql", "identity_reporting.sql", "runtime_project_column_agent.sql", "runtime_project_requirements.sql", "settings_schedule_department.sql", "runtime_version_policy.sql", "runtime_capability_authorization.sql", "workbench_tasks.sql", "runtime_event_delivery.sql", "agent_jobs.sql", "agent_branches.sql", "memory_projection_queue.sql", "mcp_app_tokens.sql"} {
		sql, err := Files.ReadFile(name)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(sql)); err != nil {
			return fmt.Errorf("apply %s: %w", name, err)
		}
	}
	if options.ApplyApplicationSchema != nil {
		return options.ApplyApplicationSchema(ctx, tx)
	}
	return nil
}
