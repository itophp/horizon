-- Keep source changes durable across crashes and out-of-order commits. No
-- prompts, results or event payloads are copied to the work queue.
CREATE TABLE IF NOT EXISTS memory_projection_queue (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    source_kind text NOT NULL CHECK (source_kind IN ('invocation', 'run')),
    source_id bigint NOT NULL,
    UNIQUE (tenant_id, source_kind, source_id)
);

-- The deployment updater pins the search path to this installation's schema.
CREATE OR REPLACE FUNCTION memory_enqueue_change() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF TG_TABLE_NAME = 'cap_events' THEN
        INSERT INTO memory_event_inbox (source_event_id,tenant_id,event_id)
        VALUES (NEW.id,NEW.tenant_id,NEW.event_id) ON CONFLICT DO NOTHING;
    ELSIF TG_OP = 'INSERT' OR NEW.finished_at IS NOT NULL THEN
        -- Intermediate state transitions have no result to project.
        -- A concurrent consumer holds the row until the projections commit.
        -- DO NOTHING could miss a terminal update just before a claim.
        INSERT INTO memory_projection_queue (tenant_id,source_kind,source_id)
        VALUES (NEW.tenant_id,TG_ARGV[0],NEW.id)
        ON CONFLICT (tenant_id,source_kind,source_id)
        DO UPDATE SET source_id=EXCLUDED.source_id;
    END IF;
    RETURN NULL;
END $$;

CREATE OR REPLACE TRIGGER memory_capture_event AFTER INSERT ON cap_events
FOR EACH ROW EXECUTE FUNCTION memory_enqueue_change();
CREATE OR REPLACE TRIGGER memory_capture_invocation AFTER INSERT OR UPDATE OF status,finished_at ON cap_invocations
FOR EACH ROW EXECUTE FUNCTION memory_enqueue_change('invocation');
CREATE OR REPLACE TRIGGER memory_capture_run AFTER INSERT OR UPDATE OF status,finished_at ON ai_runs
FOR EACH ROW EXECUTE FUNCTION memory_enqueue_change('run');

-- Repair gaps from before the triggers existed. This is also used by the
-- infrequent consistency check. Never reset a failed, delayed or replayed inbox.
CREATE OR REPLACE FUNCTION memory_reconcile_projections(batch_size integer) RETURNS void
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    INSERT INTO memory_projection_queue (tenant_id,source_kind,source_id)
    SELECT i.tenant_id,'invocation',i.id FROM cap_invocations i
    WHERE EXISTS (
        SELECT 1 FROM (VALUES ('inv:'),('agent-tool:')) AS prefixes(prefix)
        CROSS JOIN (VALUES ('started'),(i.status)) AS phases(phase)
        WHERE (prefix='inv:' OR i.origin='agent')
          AND (phase='started' OR (i.finished_at IS NOT NULL AND phase IN ('succeeded','failed','cancelled')))
          AND NOT EXISTS (SELECT 1 FROM memory_events m WHERE m.tenant_id=i.tenant_id
            AND m.event_id=prefix||i.invocation_id||':'||phase)
    )
    ORDER BY i.id LIMIT batch_size ON CONFLICT DO NOTHING;

    INSERT INTO memory_projection_queue (tenant_id,source_kind,source_id)
    SELECT r.tenant_id,'run',r.id FROM ai_runs r
    WHERE NOT EXISTS (SELECT 1 FROM memory_events m WHERE m.tenant_id=r.tenant_id AND m.event_id='run:'||r.id::text||':started')
       OR (r.finished_at IS NOT NULL AND r.status IN ('completed','failed','cancelled') AND
           NOT EXISTS (SELECT 1 FROM memory_events m WHERE m.tenant_id=r.tenant_id AND m.event_id='run:'||r.id::text||':'||r.status))
    ORDER BY r.id LIMIT batch_size ON CONFLICT DO NOTHING;
END $$;

INSERT INTO memory_event_inbox (source_event_id, tenant_id, event_id)
SELECT e.id,e.tenant_id,e.event_id FROM cap_events e
WHERE NOT EXISTS (SELECT 1 FROM memory_event_inbox i WHERE i.source_event_id=e.id)
ON CONFLICT DO NOTHING;
SELECT memory_reconcile_projections(NULL);
