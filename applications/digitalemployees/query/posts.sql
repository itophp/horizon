-- name: CreatePost :one
INSERT INTO digital_employee_posts(tenant_id,config,agents) VALUES($1,$2,$3) RETURNING id;

-- name: Post :one
SELECT * FROM digital_employee_posts WHERE tenant_id=$1 AND id=$2;

-- name: LockPost :one
SELECT * FROM digital_employee_posts WHERE tenant_id=$1 AND id=$2 FOR UPDATE;

-- name: ChangePost :exec
UPDATE digital_employee_posts SET revision=revision+1,config=$3,agents=$4,enabled=$5,actor_id=$6,binding_id=$7,
 enabled_at=CASE WHEN $5 THEN clock_timestamp() END, next_poll_at=$8
WHERE tenant_id=$1 AND id=$2;

-- name: PostCount :one
SELECT count(*) FROM digital_employee_posts r WHERE r.tenant_id=$1 AND (sqlc.arg(filter_state)::text IN ('','all') OR sqlc.arg(filter_state)::text=CASE WHEN r.enabled THEN 'enabled' ELSE 'paused' END)
  AND (strpos(lower((r.config->>'name')||' '||(r.config->>'role')),lower(sqlc.arg(keyword)::text))>0
       OR EXISTS (SELECT 1 FROM jsonb_array_elements(r.agents) member
                  WHERE strpos(lower((member->>'name')||' '||(member->>'ref')),lower(sqlc.arg(keyword)::text))>0));

-- name: Posts :many
SELECT r.* FROM digital_employee_posts r WHERE r.tenant_id=$1 AND (sqlc.arg(filter_state)::text IN ('','all') OR sqlc.arg(filter_state)::text=CASE WHEN r.enabled THEN 'enabled' ELSE 'paused' END)
  AND (strpos(lower((r.config->>'name')||' '||(r.config->>'role')),lower(sqlc.arg(keyword)::text))>0
       OR EXISTS (SELECT 1 FROM jsonb_array_elements(r.agents) member
                  WHERE strpos(lower((member->>'name')||' '||(member->>'ref')),lower(sqlc.arg(keyword)::text))>0))
ORDER BY r.id DESC LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset);

-- name: CreateRun :one
INSERT INTO digital_employee_runs(tenant_id,post_id,revision,config,agents,actor_id,binding_id,trigger_kind,reason,trigger_depth,event_key,object_ref,observed_at,next_scan_at,review_at,state)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16) RETURNING id;

-- name: RunByID :one
SELECT * FROM digital_employee_runs WHERE tenant_id=$1 AND id=$2;

-- name: RunCount :one
SELECT count(*) FROM digital_employee_runs r WHERE r.tenant_id=$1 AND (sqlc.arg(filter_state)::text IN ('','all') OR sqlc.arg(filter_state)::text=r.state)
  AND (strpos(lower((r.config->>'name')||' '||(r.config->>'role')),lower(sqlc.arg(keyword)::text))>0
       OR EXISTS (SELECT 1 FROM jsonb_array_elements(r.steps) member
                  WHERE strpos(lower((member->>'name')||' '||(member->>'ref')),lower(sqlc.arg(keyword)::text))>0));

-- name: Runs :many
SELECT sqlc.embed(r), d.run_id IS NOT NULL AS has_draft
FROM digital_employee_runs r LEFT JOIN digital_employee_drafts d ON d.tenant_id=r.tenant_id AND d.run_id=r.id
WHERE r.tenant_id=$1 AND (sqlc.arg(filter_state)::text IN ('','all') OR sqlc.arg(filter_state)::text=r.state)
  AND (strpos(lower((r.config->>'name')||' '||(r.config->>'role')),lower(sqlc.arg(keyword)::text))>0
       OR EXISTS (SELECT 1 FROM jsonb_array_elements(r.steps) member
                  WHERE strpos(lower((member->>'name')||' '||(member->>'ref')),lower(sqlc.arg(keyword)::text))>0)) ORDER BY r.id DESC LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset);

-- name: RunForEvent :one
SELECT * FROM digital_employee_runs WHERE tenant_id=$1 AND post_id=$2 AND trigger_kind='event' AND event_key=$3;

-- name: LatestEvent :one
SELECT * FROM digital_employee_runs WHERE tenant_id=$1 AND post_id=$2 AND revision=$3 AND trigger_kind='event' AND object_ref=$4
ORDER BY observed_at DESC,id ASC LIMIT 1;

-- name: ActiveRun :one
SELECT EXISTS (SELECT 1 FROM digital_employee_runs r
JOIN digital_employee_posts p ON p.tenant_id=r.tenant_id AND p.id=r.post_id AND p.revision=r.revision
JOIN runtime_installations i ON i.tenant_id=r.tenant_id AND i.plugin_id='com.horizon.digitalemployees' AND i.status='enabled'
JOIN runtime_application_states a ON a.tenant_id=i.tenant_id AND a.plugin_id=i.plugin_id AND a.application_id='digitalemployees' AND a.enabled
WHERE r.tenant_id=$1 AND r.id=$2 AND r.state='running' AND (p.enabled OR r.trigger_kind='test')
AND NOT EXISTS (SELECT 1 FROM digital_employee_runs e WHERE e.tenant_id=r.tenant_id AND e.post_id=r.post_id
AND e.revision=r.revision AND e.trigger_kind='event' AND e.object_ref=r.object_ref AND e.observed_at>r.observed_at));

-- name: SupersedeEvent :exec
UPDATE digital_employee_runs SET next_scan_at=NULL, review_at=NULL
WHERE tenant_id=$1 AND post_id=$2 AND revision=$3 AND object_ref=$4 AND trigger_kind='event' AND (next_scan_at IS NOT NULL OR review_at IS NOT NULL);

-- name: EndSchedules :exec
UPDATE digital_employee_runs SET next_scan_at=NULL,review_at=NULL
WHERE tenant_id=$1 AND post_id=$2 AND (next_scan_at IS NOT NULL OR review_at IS NOT NULL);

-- name: SetSchedule :exec
UPDATE digital_employee_runs SET next_scan_at=$3, review_at=$4 WHERE tenant_id=$1 AND id=$2;

-- name: PreviousObservation :one
SELECT observation_digest FROM digital_employee_runs
WHERE tenant_id=$1 AND post_id=$2 AND revision=$3 AND object_ref=$4 AND state IN ('succeeded','unchanged') AND observation_digest<>'' AND trigger_kind IN ('event','interval','review')
ORDER BY id DESC LIMIT 1;

-- name: SaveDigest :exec
UPDATE digital_employee_runs SET observation_digest=$3 WHERE tenant_id=$1 AND id=$2;

-- name: ListIncoming :many
SELECT p.tenant_id,p.id,p.revision,e.event_id,e.event_type,e.aggregate_type,e.aggregate_id,o.created_at,e.trigger_depth
FROM digital_employee_posts p
JOIN runtime_installations i ON i.tenant_id=p.tenant_id AND i.plugin_id='com.horizon.digitalemployees' AND i.status='enabled'
JOIN runtime_application_states a ON a.tenant_id=i.tenant_id AND a.plugin_id=i.plugin_id AND a.application_id='digitalemployees' AND a.enabled
JOIN cap_events e ON e.tenant_id=p.tenant_id AND e.created_at>=p.enabled_at
 AND e.aggregate_type=p.config->>'sourceEntity' AND e.aggregate_id<>'' AND p.config->'events' ? e.event_type
 AND (p.config#>>'{parameters,id}' IS NULL OR p.config#>>'{parameters,id}'=e.aggregate_id)
-- Publication can be delayed. A write made before delegation must not
-- become eligible just because the relay caught up after activation.
JOIN cap_outbox o ON o.tenant_id=e.tenant_id AND o.event_id=e.event_id AND o.created_at>=p.enabled_at
-- Only a committed invocation of the exact producer version qualifies. Apply
-- the route before pagination so unrelated records cannot starve a subscriber.
JOIN cap_invocations v ON v.tenant_id=o.tenant_id AND v.invocation_id=o.invocation_id
 AND (sqlc.arg(routes)::jsonb -> (p.config->>'source') -> e.event_type) ? (v.capability || '@' || v.capability_version)
WHERE p.enabled AND NOT EXISTS (
 SELECT 1 FROM digital_employee_runs r WHERE r.tenant_id=p.tenant_id AND r.post_id=p.id
 AND r.trigger_kind='event' AND r.event_key=e.event_id)
ORDER BY e.id,p.id LIMIT 100;

-- name: SourceProducer :one
SELECT o.event_type,v.capability,v.capability_version
FROM cap_outbox o
JOIN cap_invocations v ON v.tenant_id=o.tenant_id AND v.invocation_id=o.invocation_id
WHERE o.tenant_id=$1 AND o.event_id=$2 AND o.aggregate_type=$3 AND o.aggregate_id=$4;

-- name: DuePosts :many
SELECT p.tenant_id,p.id,p.revision FROM digital_employee_posts p
JOIN runtime_installations i ON i.tenant_id=p.tenant_id AND i.plugin_id='com.horizon.digitalemployees' AND i.status='enabled'
JOIN runtime_application_states a ON a.tenant_id=i.tenant_id AND a.plugin_id=i.plugin_id AND a.application_id='digitalemployees' AND a.enabled
WHERE p.enabled AND p.next_poll_at<=now()
 AND NOT EXISTS (SELECT 1 FROM digital_employee_runs r WHERE r.tenant_id=p.tenant_id AND r.post_id=p.id
 AND r.revision=p.revision AND r.trigger_kind='interval' AND r.state IN ('queued','running'))
ORDER BY p.next_poll_at,p.id LIMIT 100;

-- name: SetPoll :exec
UPDATE digital_employee_posts SET next_poll_at=$3 WHERE tenant_id=$1 AND id=$2;

-- name: RemoveDrafts :exec
DELETE FROM digital_employee_drafts d USING digital_employee_runs r
WHERE d.tenant_id=r.tenant_id AND d.run_id=r.id AND r.tenant_id=$1 AND r.post_id=$2;

-- name: RemoveRuns :exec
DELETE FROM digital_employee_runs WHERE tenant_id=$1 AND post_id=$2;

-- name: RemovePost :exec
DELETE FROM digital_employee_posts WHERE tenant_id=$1 AND id=$2;

-- name: ListRunWork :many
SELECT r.tenant_id,r.id,r.state FROM digital_employee_runs r
JOIN runtime_installations i ON i.tenant_id=r.tenant_id AND i.plugin_id='com.horizon.digitalemployees' AND i.status='enabled'
JOIN runtime_application_states a ON a.tenant_id=i.tenant_id AND a.plugin_id=i.plugin_id AND a.application_id='digitalemployees' AND a.enabled
WHERE r.state='queued' OR (r.state='running' AND r.updated_at < now()-interval '5 minutes')
ORDER BY r.id LIMIT 16;

-- name: ListRunSchedules :many
SELECT r.tenant_id,r.id FROM digital_employee_runs r
JOIN runtime_installations i ON i.tenant_id=r.tenant_id AND i.plugin_id='com.horizon.digitalemployees' AND i.status='enabled'
JOIN runtime_application_states a ON a.tenant_id=i.tenant_id AND a.plugin_id=i.plugin_id AND a.application_id='digitalemployees' AND a.enabled
WHERE r.review_at<=now()
ORDER BY r.review_at,r.id LIMIT 100;

-- name: ClaimRun :exec
UPDATE digital_employee_runs SET started_at=now(),updated_at=now(),state='running' WHERE tenant_id=$1 AND id=$2;

-- name: RecordStep :exec
UPDATE digital_employee_runs SET updated_at=now(), steps=steps||sqlc.arg(step)::jsonb WHERE tenant_id=$1 AND id=$2;

-- name: EndRun :exec
UPDATE digital_employee_runs SET updated_at=now(),state=$3,failure=$4 WHERE tenant_id=$1 AND id=$2;

-- name: CreateDraft :exec
INSERT INTO digital_employee_drafts(tenant_id,run_id,content) VALUES ($1,$2,$3);

-- name: Draft :one
SELECT * FROM digital_employee_drafts WHERE tenant_id=$1 AND run_id=$2;

-- name: ReviewDraft :one
UPDATE digital_employee_drafts SET review=$3,note=$4,reviewed_by=sqlc.arg(actor)::bigint,reviewed_at=now()
WHERE tenant_id=$1 AND run_id=$2 AND review='pending' RETURNING run_id;
