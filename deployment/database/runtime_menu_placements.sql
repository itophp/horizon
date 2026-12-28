-- Overrides reference the catalog by stable menu key. Empty or inactive groups
-- never publish a menu by themselves. A single revision covers each tenant.
CREATE TABLE IF NOT EXISTS runtime_menu_placements (
    tenant_id text PRIMARY KEY,
    placements jsonb NOT NULL CHECK (jsonb_typeof(placements) = 'object'),
    revision bigint NOT NULL CHECK (revision > 0),
    updated_by bigint NOT NULL,
    updated_at timestamp with time zone NOT NULL DEFAULT now()
);
