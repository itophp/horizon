-- Personal shortcuts count successful activations by UTC day and work identity.
-- The catalog owns names and routes. Only its stable menu key is retained.
CREATE TABLE IF NOT EXISTS runtime_menu_visits (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    account_id bigint NOT NULL,
    identity_binding_id text NOT NULL,
    acting_organization_id bigint NOT NULL,
    portal text NOT NULL,
    visited_on date NOT NULL,
    menu_id text NOT NULL,
    visit_count bigint NOT NULL CHECK (visit_count > 0),
    last_visited_at timestamptz NOT NULL,
    CONSTRAINT runtime_menu_visits_daily UNIQUE
        (tenant_id, account_id, identity_binding_id, acting_organization_id, portal, visited_on, menu_id)
);
