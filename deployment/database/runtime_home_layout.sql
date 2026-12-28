-- Only widget references and sizes belong to a personal layout. Widget
-- definitions, permissions and data stay with the contributing application.
CREATE TABLE IF NOT EXISTS runtime_home_layouts (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    account_id bigint NOT NULL,
    identity_binding_id text NOT NULL,
    acting_organization_id bigint NOT NULL,
    portal text NOT NULL,
    items jsonb NOT NULL CHECK (jsonb_typeof(items) = 'array'),
    revision bigint NOT NULL CHECK (revision > 0),
    CONSTRAINT runtime_home_layouts_owner UNIQUE
        (tenant_id, account_id, identity_binding_id, acting_organization_id, portal)
);
