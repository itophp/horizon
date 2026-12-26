-- name: CapQueueDelivery :exec
INSERT INTO cap_event_deliveries(tenant_id,event_id,consumer_key,consumer_version,status)
VALUES ($1,$2,$3,$4,'pending');

-- name: AITriggerEnqueue :exec
INSERT INTO ai_trigger_executions(tenant_id,event_id,policy_tenant,policy_id,policy_version,policy_digest,delivery_protocol,status,error_code,finished_at)
VALUES ($1,$2,$3,$4,$5,$6,2,sqlc.arg(status),sqlc.arg(error_code),
        CASE WHEN sqlc.arg(status)::text='skipped' THEN now() END);

-- Discover *all* due tenants on every poll. There is no high-water mark:
-- another transaction can commit a lower ID after the last batch.
-- name: CapDeliveryTenants :many
SELECT d.tenant_id FROM cap_event_deliveries d
WHERE d.consumer_key=sqlc.arg(consumer_key) AND d.consumer_version=sqlc.arg(consumer_version)
 AND ((d.status IN ('pending','retry') AND d.available_at<=now()) OR (d.status='leased' AND d.lease_until<=now()))
UNION
SELECT x.tenant_id FROM ai_trigger_executions x
WHERE x.delivery_protocol=2 AND x.status='queued' AND x.run_id IS NULL AND x.review_reason=''
 AND x.available_at<=now() AND (x.lease_until IS NULL OR x.lease_until<=now())
ORDER BY 1;

-- Serialize only a tenant's short admission transactions, never its handlers.
-- name: CapDeliveryAdmission :one
SELECT pg_try_advisory_xact_lock(hashtextextended('delivery:' || current_schema() || ':' || sqlc.arg(tenant_id)::text,0))::boolean;

-- name: CapDeliveryInFlight :one
SELECT (SELECT count(*) FROM cap_event_deliveries d WHERE d.tenant_id=sqlc.arg(tenant_id)
         AND d.status='leased' AND d.lease_until>now())
     + (SELECT count(*) FROM ai_trigger_executions x WHERE x.tenant_id=sqlc.arg(tenant_id)
         AND x.delivery_protocol=2 AND x.review_reason=''
         AND ((x.status='queued' AND x.lease_until>now()) OR x.status='running')) AS in_flight;

-- name: CapDeliveryClaim :one
WITH picked AS (
 SELECT d.tenant_id,d.event_id,d.consumer_key FROM cap_event_deliveries d
 WHERE d.tenant_id=sqlc.arg(tenant_id) AND d.consumer_key=sqlc.arg(consumer_key)
   AND d.consumer_version=sqlc.arg(consumer_version)
   AND ((d.status IN ('pending','retry') AND d.available_at<=now()) OR (d.status='leased' AND d.lease_until<=now()))
 ORDER BY d.available_at,d.event_id LIMIT 1 FOR UPDATE SKIP LOCKED
)
UPDATE cap_event_deliveries d SET status='leased',attempts=d.attempts+1,lease_epoch=d.lease_epoch+1,
 lease_until=clock_timestamp()+sqlc.arg(lease_ms)::bigint*interval '1 millisecond'
FROM picked p WHERE (d.tenant_id,d.event_id,d.consumer_key)=(p.tenant_id,p.event_id,p.consumer_key)
RETURNING d.event_id,d.attempts,d.lease_epoch;

-- name: CapDeliveryRenew :execrows
UPDATE cap_event_deliveries SET lease_until=clock_timestamp()+sqlc.arg(lease_ms)::bigint*interval '1 millisecond'
WHERE tenant_id=$1 AND event_id=$2 AND consumer_key=$3 AND lease_epoch=$4
 AND status='leased' AND lease_until>clock_timestamp();

-- name: CapDeliverySettle :execrows
UPDATE cap_event_deliveries
SET status=sqlc.arg(status),last_error_code=sqlc.arg(last_error_code),lease_until=NULL,
    available_at=clock_timestamp()+sqlc.arg(delay_ms)::bigint*interval '1 millisecond',
    finished_at=CASE WHEN sqlc.arg(status)::text<>'retry' THEN now() END
WHERE tenant_id=$1 AND event_id=$2 AND consumer_key=$3 AND lease_epoch=$4
 AND status='leased' AND lease_until>clock_timestamp();

-- name: CapDeliveryEvent :one
SELECT event_type,aggregate_type,aggregate_id,payload,invocation_id,account_id,correlation_id,causation_id,
 trigger_depth,COALESCE(identity_binding_id::text,'')::text AS binding,created_at
FROM cap_events WHERE tenant_id=$1 AND event_id=$2 AND delivery_protocol=2;

-- name: AITriggerPick :one
SELECT id,event_id,policy_tenant,policy_id,policy_version,policy_digest,agent_mode,agent_ref,agent_digest,
       attempts,lease_epoch,disposition_revision
FROM ai_trigger_executions WHERE tenant_id=$1 AND delivery_protocol=2 AND status='queued' AND run_id IS NULL
 AND review_reason='' AND available_at<=now() AND (lease_until IS NULL OR lease_until<=now())
ORDER BY available_at,id LIMIT 1 FOR UPDATE SKIP LOCKED;

-- name: AITriggerPolicyAtVersion :one
SELECT event_type,agent,mode,instruction,max_depth FROM ai_trigger_policies
WHERE tenant_id=$1 AND policy_id=$2 AND version=$3 AND enabled FOR SHARE;

-- name: AITriggerPin :execrows
UPDATE ai_trigger_executions SET lease_epoch=lease_epoch+1,attempts=attempts+1,
 lease_until=clock_timestamp()+sqlc.arg(lease_ms)::bigint*interval '1 millisecond',
 agent_mode=sqlc.arg(agent_mode),agent_ref=sqlc.arg(agent_ref),agent_digest=sqlc.arg(agent_digest)
WHERE tenant_id=$1 AND id=$2 AND delivery_protocol=2 AND status='queued' AND run_id IS NULL
 AND lease_epoch=$3 AND disposition_revision=$4 AND review_reason=''
 AND (lease_until IS NULL OR lease_until<=now());

-- name: AITriggerRenew :execrows
UPDATE ai_trigger_executions SET lease_until=clock_timestamp()+sqlc.arg(lease_ms)::bigint*interval '1 millisecond'
WHERE tenant_id=$1 AND id=$2 AND lease_epoch=$3 AND delivery_protocol=2 AND status='queued' AND run_id IS NULL
 AND lease_until>clock_timestamp() AND review_reason='' AND disposition_revision=$4;

-- name: AITriggerSettleClaim :execrows
UPDATE ai_trigger_executions SET status=sqlc.arg(status),error_code=sqlc.arg(error_code),lease_until=NULL,
 review_reason=sqlc.arg(reason),disposition_revision=disposition_revision+1,
 available_at=clock_timestamp()+sqlc.arg(delay_ms)::bigint*interval '1 millisecond',
 finished_at=CASE WHEN sqlc.arg(status)::text<>'queued' THEN now() END
WHERE tenant_id=$1 AND id=$2 AND delivery_protocol=2 AND status='queued' AND run_id IS NULL
 AND lease_epoch=$3 AND lease_until>clock_timestamp() AND disposition_revision=$4 AND review_reason='';

-- name: AITriggerFence :one
SELECT x.policy_tenant,x.policy_version,x.policy_digest,x.agent_mode,x.agent_ref,x.agent_digest,e.event_type
FROM ai_trigger_executions x JOIN cap_events e ON e.tenant_id=x.tenant_id AND e.event_id=x.event_id
WHERE x.tenant_id=$1 AND x.id=$2 AND x.policy_id=$3 AND x.event_id=$4 AND x.delivery_protocol=2
 AND x.lease_epoch=$5 AND x.disposition_revision=$6 AND x.status='queued' AND x.run_id IS NULL
 AND x.lease_until>clock_timestamp() AND x.review_reason='' AND e.delivery_protocol=2
 AND e.account_id=sqlc.arg(account_id) AND e.identity_binding_id IS NOT DISTINCT FROM NULLIF(sqlc.arg(binding)::text,'')::uuid
FOR UPDATE OF x;

-- name: AITriggerStartLeased :execrows
UPDATE ai_trigger_executions SET status='running',started_at=clock_timestamp(),run_id=sqlc.arg(run_id),lease_until=NULL,error_code=''
WHERE tenant_id=$1 AND id=$2 AND lease_epoch=$3 AND disposition_revision=$4 AND delivery_protocol=2
 AND status='queued' AND run_id IS NULL AND lease_until>clock_timestamp() AND review_reason='';

-- Only durable, source-matched terminal evidence may settle a started run.
-- name: AITriggerReconcileLeased :execrows
UPDATE ai_trigger_executions x SET
 status=CASE WHEN r.status IN ('completed','awaiting_approval') THEN 'completed' ELSE 'failed' END,
 error_code=r.error_code,finished_at=r.finished_at,review_reason='',disposition_revision=x.disposition_revision+1
FROM ai_runs r,cap_events e
WHERE x.delivery_protocol=2 AND x.status='running' AND x.review_reason IN ('','run_unconfirmed')
 AND x.tenant_id=r.tenant_id AND x.run_id=r.id AND x.event_id=r.event_id AND x.policy_id=r.trigger_policy
 AND e.tenant_id=x.tenant_id AND e.event_id=x.event_id AND e.delivery_protocol=2
 AND e.account_id=r.account_id AND e.identity_binding_id IS NOT DISTINCT FROM r.identity_binding_id
 AND r.origin='event' AND r.finished_at IS NOT NULL AND r.status IN ('completed','awaiting_approval','failed','cancelled')
 AND (sqlc.arg(only_run)::bigint=0 OR (r.tenant_id=sqlc.arg(tenant_id) AND r.id=sqlc.arg(only_run)));

-- name: AITriggerFlagInterrupted :execrows
UPDATE ai_trigger_executions SET review_reason='run_unconfirmed',disposition_revision=disposition_revision+1
WHERE delivery_protocol=2 AND status='running' AND review_reason=''
 AND started_at<=now()-sqlc.arg(age_ms)::bigint*interval '1 millisecond';

-- name: CapDeliveryStats :many
WITH jobs AS (
 SELECT d.tenant_id,d.consumer_key AS consumer,d.attempts,d.available_at,
 d.status IN ('pending','retry') AS waiting,d.status='quarantined' AS review
 FROM cap_event_deliveries d WHERE d.tenant_id=sqlc.arg(tenant_id)
 UNION ALL
 SELECT x.tenant_id,'ai:'||x.policy_id,x.attempts,x.available_at,
 x.status='queued' AND x.review_reason='',x.review_reason<>''
 FROM ai_trigger_executions x WHERE x.tenant_id=sqlc.arg(tenant_id) AND x.delivery_protocol=2
)
SELECT consumer::text,count(*) FILTER (WHERE waiting) AS waiting_count,
 greatest(0,extract(epoch FROM now()-min(available_at) FILTER (WHERE waiting)))::bigint AS oldest_seconds,
 sum(greatest(attempts-1,0))::bigint AS retries,count(*) FILTER (WHERE review) AS review_count
FROM jobs GROUP BY consumer ORDER BY consumer;

-- name: CapLegacyInventory :one
SELECT (SELECT count(*) FROM cap_events e WHERE e.tenant_id=$1 AND e.delivery_protocol=1) AS published,
 (SELECT count(*) FROM ai_trigger_executions x WHERE x.tenant_id=$1 AND x.delivery_protocol=1 AND status='queued') AS queued,
 (SELECT count(*) FROM cap_outbox o WHERE o.tenant_id=$1 AND status='failed') AS dead;
