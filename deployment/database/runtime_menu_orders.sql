-- A tenant row stores one application menu's position. The catalog owns menu content.
CREATE TABLE IF NOT EXISTS runtime_menu_orders (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    menu_id text NOT NULL,
    sort_value integer NOT NULL,
    updated_by bigint NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT runtime_menu_orders_tenant_id_menu_id_key UNIQUE (tenant_id, menu_id),
    CONSTRAINT runtime_menu_orders_menu_id_check CHECK (char_length(menu_id) BETWEEN 1 AND 200),
    CONSTRAINT runtime_menu_orders_sort_value_check CHECK (sort_value BETWEEN 1 AND 1000000)
);
