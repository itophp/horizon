-- name: AIModelUsageStart :exec
INSERT INTO ai_model_usage (id, tenant_id, account_id, department_id, identity_binding_id, organization_id, portal,
    agent, agent_version, origin, scene, run_ref, session_ref, invocation_id, provider, model, model_configuration, started_at, status, agent_source, purpose)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,'running',$19,$20)
ON CONFLICT (id) DO NOTHING;

-- name: AIModelUsageFinish :exec
INSERT INTO ai_model_usage (id, tenant_id, account_id, department_id, identity_binding_id, organization_id, portal,
    agent, agent_version, origin, scene, run_ref, session_ref, invocation_id, provider, model, model_configuration, started_at,
    finished_at, status, input_tokens, output_tokens, total_tokens, cached_tokens, reasoning_tokens, http_status, agent_source, purpose)
VALUES (sqlc.arg(id), sqlc.arg(tenant_id), sqlc.arg(account_id), sqlc.arg(department_id), sqlc.arg(identity_binding_id),
    sqlc.arg(organization_id),sqlc.arg(portal),sqlc.arg(agent),sqlc.arg(agent_version),sqlc.arg(origin),
    sqlc.arg(scene),sqlc.arg(run_ref),sqlc.arg(session_ref),sqlc.arg(invocation_id),sqlc.arg(provider),sqlc.arg(model),sqlc.arg(model_configuration),
    sqlc.arg(started_at),sqlc.arg(finished_at),sqlc.arg(status),sqlc.narg(input_tokens),sqlc.narg(output_tokens),
    sqlc.narg(total_tokens),sqlc.narg(cached_tokens),sqlc.narg(reasoning_tokens),sqlc.narg(http_status),sqlc.arg(agent_source),sqlc.arg(purpose))
ON CONFLICT(id) DO UPDATE SET finished_at=EXCLUDED.finished_at, status=EXCLUDED.status, model=EXCLUDED.model,
    input_tokens=EXCLUDED.input_tokens, output_tokens=EXCLUDED.output_tokens, total_tokens=EXCLUDED.total_tokens,
    cached_tokens=EXCLUDED.cached_tokens, reasoning_tokens=EXCLUDED.reasoning_tokens,http_status=EXCLUDED.http_status
WHERE ai_model_usage.status='running';

-- Keep all dimensions and authorization filters in the same SQL predicate.
-- name: AIModelUsageRows :many
SELECT u.* FROM ai_model_usage u
WHERE u.tenant_id=sqlc.arg(tenant)
  AND (sqlc.arg(tenant_wide)::boolean OR (u.account_id=sqlc.arg(account)::bigint AND u.identity_binding_id=sqlc.arg(binding)::text AND u.organization_id=sqlc.arg(organization)::bigint AND u.portal=sqlc.arg(portal)::text))
  AND u.started_at >= sqlc.arg(from_at) AND u.started_at < sqlc.arg(to_at)
  AND (sqlc.arg(agent_filter)::text='' OR u.agent=sqlc.arg(agent_filter))
  AND (NOT sqlc.arg(agent_only)::boolean OR u.agent<>'')
  AND (sqlc.arg(version_filter)::text='' OR u.agent_version=sqlc.arg(version_filter))
  AND (sqlc.arg(origin_filter)::text='' OR u.origin=sqlc.arg(origin_filter))
  AND (sqlc.arg(model_filter)::text='' OR u.model=sqlc.arg(model_filter))
  AND (sqlc.arg(provider_filter)::text='' OR u.provider=sqlc.arg(provider_filter))
  AND (sqlc.arg(status_filter)::text='' OR u.status=sqlc.arg(status_filter))
  AND (sqlc.arg(scene_filter)::text='' OR u.scene=sqlc.arg(scene_filter))
  AND (sqlc.arg(department_filter)::bigint=0 OR u.department_id=sqlc.arg(department_filter))
  AND (sqlc.arg(organization_filter)::bigint=0 OR u.organization_id=sqlc.arg(organization_filter))
  AND (sqlc.arg(account_filter)::bigint=0 OR u.account_id=sqlc.arg(account_filter))
  AND (sqlc.arg(usage_filter)::text='' OR CASE
    WHEN u.input_tokens IS NOT NULL AND u.output_tokens IS NOT NULL AND u.total_tokens IS NOT NULL THEN 'reported'
    WHEN u.input_tokens IS NOT NULL OR u.output_tokens IS NOT NULL OR u.total_tokens IS NOT NULL THEN 'partial'
    ELSE 'unknown' END=sqlc.arg(usage_filter))
  AND (sqlc.arg(run_filter)::text='' OR u.run_ref=sqlc.arg(run_filter))
  -- Exclude both confirmed labels and access-restricted versions *before*
  -- cursor pagination. An absent ID alone says nothing about its history.
  AND (NOT sqlc.arg(unverified_only)::boolean OR (
    u.agent NOT IN ('','workspace_agent') AND u.agent_source<>'direct'
    AND NOT (u.origin='workflow' AND strpos(u.agent,'/')>0)
    AND NOT ((u.agent || '@' || u.agent_version)=ANY(sqlc.arg(excluded_agent_refs)::text[]))
  ))
  AND (sqlc.narg(request_filter)::uuid IS NULL OR u.id=sqlc.narg(request_filter))
  AND (sqlc.narg(cursor_at)::timestamptz IS NULL
    OR (sqlc.arg(sort_order)::text='sequence' AND (u.started_at,u.id)>(sqlc.narg(cursor_at)::timestamptz,sqlc.narg(cursor_id)::uuid))
    OR (sqlc.arg(sort_order)::text<>'sequence' AND (CASE WHEN sqlc.arg(sort_order)::text='tokens' THEN COALESCE(u.total_tokens,-1) ELSE 0 END, u.started_at, u.id) < (sqlc.arg(cursor_tokens)::bigint, sqlc.narg(cursor_at)::timestamptz, sqlc.narg(cursor_id)::uuid)))
ORDER BY CASE WHEN sqlc.arg(sort_order)::text='tokens' THEN COALESCE(u.total_tokens,-1) ELSE 0 END DESC,
  CASE WHEN sqlc.arg(sort_order)::text='sequence' THEN u.started_at END ASC,
  CASE WHEN sqlc.arg(sort_order)::text='sequence' THEN u.id END ASC, u.started_at DESC, u.id DESC
LIMIT sqlc.arg(max_rows)::int;

-- name: AIModelUsageBuckets :many
WITH matched AS (
    SELECT u.* FROM ai_model_usage u
    WHERE u.tenant_id=sqlc.arg(tenant)
      AND (sqlc.arg(tenant_wide)::boolean OR (u.account_id=sqlc.arg(account)::bigint AND u.identity_binding_id=sqlc.arg(binding)::text AND u.organization_id=sqlc.arg(organization)::bigint AND u.portal=sqlc.arg(portal)::text))
      AND u.started_at >= sqlc.arg(from_at) AND u.started_at < sqlc.arg(to_at)
      AND (sqlc.arg(agent_filter)::text='' OR u.agent=sqlc.arg(agent_filter))
  AND (NOT sqlc.arg(agent_only)::boolean OR u.agent<>'')
      AND (sqlc.arg(version_filter)::text='' OR u.agent_version=sqlc.arg(version_filter))
      AND (sqlc.arg(origin_filter)::text='' OR u.origin=sqlc.arg(origin_filter))
      AND (sqlc.arg(model_filter)::text='' OR u.model=sqlc.arg(model_filter))
      AND (sqlc.arg(provider_filter)::text='' OR u.provider=sqlc.arg(provider_filter))
      AND (sqlc.arg(status_filter)::text='' OR u.status=sqlc.arg(status_filter))
      AND (sqlc.arg(scene_filter)::text='' OR u.scene=sqlc.arg(scene_filter))
      AND (sqlc.arg(department_filter)::bigint=0 OR u.department_id=sqlc.arg(department_filter))
  AND (sqlc.arg(organization_filter)::bigint=0 OR u.organization_id=sqlc.arg(organization_filter))
      AND (sqlc.arg(account_filter)::bigint=0 OR u.account_id=sqlc.arg(account_filter))
      AND (sqlc.arg(usage_filter)::text='' OR CASE
        WHEN u.input_tokens IS NOT NULL AND u.output_tokens IS NOT NULL AND u.total_tokens IS NOT NULL THEN 'reported'
        WHEN u.input_tokens IS NOT NULL OR u.output_tokens IS NOT NULL OR u.total_tokens IS NOT NULL THEN 'partial'
        ELSE 'unknown' END=sqlc.arg(usage_filter))
      AND (sqlc.arg(run_filter)::text='' OR u.run_ref=sqlc.arg(run_filter))
), dimensions AS (
    SELECT *,
      CASE WHEN sqlc.arg(group_mode)::text='time'
        THEN date_trunc(sqlc.arg(grain)::text, started_at, sqlc.arg(zone)::text)
        ELSE sqlc.arg(from_at)::timestamptz END AS bucket,
      CASE sqlc.arg(group_mode)::text
        WHEN 'agent' THEN agent
        WHEN 'version' THEN agent
        WHEN 'origin' THEN origin
        WHEN 'model' THEN model
        WHEN 'run' THEN run_ref
        ELSE '' END AS dimension,
      CASE WHEN sqlc.arg(group_mode)::text='version' THEN agent_version ELSE '' END AS version,
      (cached_tokens BETWEEN 0 AND input_tokens) AS cache_measured
    FROM matched
), attribution AS (
    -- One group can include multiple agents or versions. Only project an
    -- identity when the filtered set proves it is unique.
    SELECT bucket, dimension, version,
      -- For the cross-version Agent ranking, label the group with its
      -- most recently observed version. Never use that label for a request.
      (array_agg(agent_version ORDER BY started_at DESC, id DESC) FILTER (WHERE agent<>''))[1] AS label_version,
      COUNT(DISTINCT NULLIF(agent,'')) AS agent_count,
      COUNT(DISTINCT (agent,agent_version)) FILTER (WHERE agent<>'') AS version_count,
      COUNT(*) FILTER (WHERE agent_source='direct') AS direct_requests,
      COUNT(*) FILTER (WHERE agent='' AND agent_source<>'direct') AS unattributed_requests,
      CASE WHEN COUNT(DISTINCT NULLIF(agent,''))=1 THEN min(NULLIF(agent,'')) END AS run_agent,
      CASE WHEN COUNT(DISTINCT (agent,agent_version)) FILTER (WHERE agent<>'')=1
        THEN min(agent_version) FILTER (WHERE agent<>'') END AS run_version
    FROM dimensions WHERE sqlc.arg(group_mode)::text IN ('run','agent','version')
    GROUP BY bucket,dimension,version
), per_run AS (
    SELECT bucket, dimension, version, run_ref,
      COUNT(*) AS requests, COUNT(total_tokens) AS measured, COUNT(input_tokens) AS input_measured, COUNT(output_tokens) AS output_measured,
      COUNT(*) FILTER (WHERE input_tokens IS NOT NULL AND output_tokens IS NOT NULL AND total_tokens IS NOT NULL) AS reported,
      COUNT(*) FILTER (WHERE status='failed') AS failures,
      SUM(input_tokens)::bigint AS input_count, SUM(output_tokens)::bigint AS output_count,
      SUM(total_tokens)::bigint AS token_count,
      COUNT(*) FILTER (WHERE cache_measured) AS cache_measured_requests,
      SUM(input_tokens) FILTER (WHERE cache_measured)::bigint AS cache_input_count,
      SUM(cached_tokens) FILTER (WHERE cache_measured)::bigint AS cached_count,
      SUM(total_tokens) FILTER (WHERE status='failed')::bigint AS failure_tokens,
      max(started_at) AS last_at, min(started_at) AS first_at,
      CASE WHEN min(origin)=max(origin) THEN min(origin) END AS run_origin,
      CASE WHEN min(scene)=max(scene) THEN min(scene) END AS run_scene,
      CASE WHEN min(model)=max(model) THEN min(model) END AS run_model, max(finished_at) AS finished_at,
      string_agg(DISTINCT status, ',' ORDER BY status) AS outcomes
    FROM dimensions GROUP BY bucket, dimension, version, run_ref
)
SELECT r.bucket, r.dimension, r.version, COUNT(*)::bigint AS runs, SUM(requests)::bigint AS requests,
  SUM(measured)::bigint AS measured, SUM(input_measured)::bigint AS input_measured, SUM(output_measured)::bigint AS output_measured, SUM(reported)::bigint AS reported, SUM(failures)::bigint AS failures,
  COALESCE(SUM(input_count),0)::bigint AS input_tokens, COALESCE(SUM(output_count),0)::bigint AS output_tokens,
  COALESCE(SUM(token_count),0)::bigint AS total_tokens, COALESCE(SUM(failure_tokens),0)::bigint AS failed_tokens,
  SUM(cache_measured_requests)::bigint AS cache_measured_requests,
  COALESCE(SUM(cache_input_count),0)::bigint AS cache_input_tokens,
  COALESCE(SUM(cached_count),0)::bigint AS cached_tokens,
  COALESCE(AVG(token_count) FILTER (WHERE reported=requests),0)::double precision AS average_run_tokens,
  COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY token_count) FILTER (WHERE reported=requests),0)::double precision AS p95_run_tokens,
  COUNT(*) FILTER (WHERE reported=requests)::bigint AS measured_runs,
  max(last_at)::timestamptz AS last_at,
  min(first_at)::timestamptz AS first_at, max(finished_at)::timestamptz AS finished_at,
  COALESCE(min(a.run_agent),'')::text AS run_agent, COALESCE(min(a.run_version),'')::text AS run_version,
  COALESCE(min(a.label_version),'')::text AS label_version,
  COALESCE(min(a.agent_count),0)::bigint AS agent_count, COALESCE(min(a.version_count),0)::bigint AS version_count,
  COALESCE(min(a.direct_requests),0)::bigint AS direct_requests, COALESCE(min(a.unattributed_requests),0)::bigint AS unattributed_requests,
  COALESCE(min(run_origin),'')::text AS run_origin, COALESCE(min(run_scene),'')::text AS run_scene,
  COALESCE(min(run_model),'')::text AS run_model, COALESCE(min(outcomes),'')::text AS outcomes
FROM per_run r LEFT JOIN attribution a USING (bucket,dimension,version) GROUP BY r.bucket, r.dimension, r.version
ORDER BY
  CASE WHEN sqlc.arg(group_mode)::text='time' THEN r.bucket END ASC,
  CASE WHEN sqlc.arg(group_mode)::text = 'run' THEN min(first_at) END DESC,
  CASE WHEN sqlc.arg(group_mode)::text NOT IN ('time','run') THEN COALESCE(SUM(token_count),0) END DESC,
  r.dimension ASC, r.version ASC
LIMIT sqlc.arg(max_rows)::int OFFSET sqlc.arg(offset_rows)::int;

-- name: AIModelUsageLegacy :one
WITH cutover AS (
  SELECT COALESCE(min(first_usage.started_at), 'infinity'::timestamptz) AS first_recorded
  FROM ai_model_usage first_usage WHERE first_usage.tenant_id=sqlc.arg(tenant)
), historical AS (
  SELECT r.prompt_tokens, r.completion_tokens
  FROM ai_runs r CROSS JOIN cutover c
  WHERE r.tenant_id=sqlc.arg(tenant)
    AND (sqlc.arg(tenant_wide)::boolean OR (sqlc.arg(organization)::bigint=0 AND sqlc.arg(portal)::text='' AND r.account_id=sqlc.arg(account)::bigint AND COALESCE(r.identity_binding_id::text,'')=sqlc.arg(binding)::text))
    AND r.created_at >= sqlc.arg(from_at) AND r.created_at < sqlc.arg(to_at) AND r.created_at<c.first_recorded
    AND NOT EXISTS (SELECT 1 FROM ai_model_usage u WHERE u.tenant_id=r.tenant_id AND u.run_ref='ai:'||r.id::text)
    AND (sqlc.arg(agent_filter)::text='' OR r.agent=sqlc.arg(agent_filter))
    AND (sqlc.arg(version_filter)::text='' OR r.instruction_version=sqlc.arg(version_filter))
    AND (sqlc.arg(origin_filter)::text='' OR r.origin=sqlc.arg(origin_filter) OR (sqlc.arg(origin_filter)='workbench' AND r.origin='human-ui'))
    AND (sqlc.arg(model_filter)::text='' OR r.model=sqlc.arg(model_filter))
    AND (sqlc.arg(department_filter)::bigint=0 OR r.department_id=sqlc.arg(department_filter))
    AND (sqlc.arg(account_filter)::bigint=0 OR r.account_id=sqlc.arg(account_filter))
    AND (r.prompt_tokens>0 OR r.completion_tokens>0)
  UNION ALL
  SELECT o.prompt_tokens,o.completion_tokens
  FROM runtime_ai_observations o
  JOIN cap_invocations i USING (tenant_id,invocation_id)
  JOIN cap_execution_records e USING (tenant_id,invocation_id)
  CROSS JOIN cutover c
  WHERE o.tenant_id=sqlc.arg(tenant)
    AND (sqlc.arg(tenant_wide)::boolean OR (i.account_id=sqlc.arg(account)::bigint
      AND COALESCE(i.identity_binding_id::text,'')=sqlc.arg(binding)::text
      AND COALESCE(e.actor_context->>'actingOrganizationId','0')=sqlc.arg(organization)::bigint::text
      AND COALESCE(e.actor_context->>'portal','')=sqlc.arg(portal)::text))
    AND i.created_at >= sqlc.arg(from_at) AND i.created_at < sqlc.arg(to_at) AND i.created_at<c.first_recorded
    AND NOT EXISTS (SELECT 1 FROM ai_model_usage u WHERE u.tenant_id=i.tenant_id AND u.invocation_id=i.invocation_id)
    AND (NOT sqlc.arg(agent_only)::boolean OR o.configuration_version ~ ':[a-z][a-z0-9_-]*@[1-9][0-9]*$')
    AND (sqlc.arg(agent_filter)::text='' OR substring(o.configuration_version FROM ':([a-z][a-z0-9_-]*)@[1-9][0-9]*$')=sqlc.arg(agent_filter))
    AND (sqlc.arg(version_filter)::text='' OR substring(o.configuration_version FROM ':[a-z][a-z0-9_-]*@([1-9][0-9]*)$')=sqlc.arg(version_filter))
    AND (sqlc.arg(origin_filter)::text='' OR sqlc.arg(origin_filter)='component')
    AND (sqlc.arg(model_filter)::text='' OR o.model=sqlc.arg(model_filter))
    AND sqlc.arg(department_filter)::bigint=0
    AND (sqlc.arg(account_filter)::bigint=0 OR i.account_id=sqlc.arg(account_filter))
    AND (o.prompt_tokens>0 OR o.completion_tokens>0)
)
SELECT COUNT(*)::bigint AS runs, COALESCE(SUM(prompt_tokens),0)::bigint AS input_tokens,
  COALESCE(SUM(completion_tokens),0)::bigint AS output_tokens FROM historical;

-- Candidate references come from the caller's visible published versions.
-- Search names only within observed versions, before applying the option limit.
-- name: AIModelUsageAgentOptions :many
SELECT DISTINCT u.agent,u.agent_version
FROM ai_model_usage u
WHERE u.tenant_id=sqlc.arg(tenant)
  AND (sqlc.arg(tenant_wide)::boolean OR (u.account_id=sqlc.arg(account)::bigint AND u.identity_binding_id=sqlc.arg(binding)::text AND u.organization_id=sqlc.arg(organization)::bigint AND u.portal=sqlc.arg(portal)::text))
  AND u.started_at >= sqlc.arg(from_at) AND u.started_at < sqlc.arg(to_at)
  AND (sqlc.arg(agent_filter)::text='' OR u.agent=sqlc.arg(agent_filter))
  AND (u.agent='workspace_agent' OR (u.agent || '@' || u.agent_version)=ANY(sqlc.arg(agent_refs)::text[]))
ORDER BY u.agent, u.agent_version;

-- name: AIModelUsageOptions :many
WITH choices AS (
    SELECT DISTINCT CASE sqlc.arg(field_name)::text
        WHEN 'version' THEN u.agent_version
        WHEN 'model' THEN u.model
        WHEN 'provider' THEN u.provider
        WHEN 'scene' THEN u.scene
        WHEN 'account' THEN u.account_id::text
        WHEN 'department' THEN u.department_id::text
        WHEN 'organization' THEN u.organization_id::text
        ELSE u.origin END::text AS value,
      CASE sqlc.arg(field_name)
        WHEN 'account' THEN coalesce(a.username,'')
        WHEN 'department' THEN coalesce(d.name,'')
        WHEN 'organization' THEN coalesce(o.name,'')
        ELSE '' END::text AS label
    FROM ai_model_usage u
    LEFT JOIN iam_accounts a ON sqlc.arg(field_name)='account' AND (a.tenant_id,a.id)=(u.tenant_id,u.account_id)
    LEFT JOIN identity_departments d ON sqlc.arg(field_name)='department' AND (d.tenant_id,d.id)=(u.tenant_id,u.department_id)
    LEFT JOIN identity_organizations o ON sqlc.arg(field_name)='organization' AND (o.tenant_id,o.id)=(u.tenant_id,u.organization_id)
    WHERE u.tenant_id=sqlc.arg(tenant)
      AND (sqlc.arg(tenant_wide)::boolean OR (u.account_id=sqlc.arg(account)::bigint AND u.identity_binding_id=sqlc.arg(binding)::text AND u.organization_id=sqlc.arg(organization)::bigint AND u.portal=sqlc.arg(portal)::text))
      AND u.started_at >= sqlc.arg(from_at) AND u.started_at < sqlc.arg(to_at)
      AND (sqlc.arg(agent_filter)::text='' OR u.agent=sqlc.arg(agent_filter))
), named AS (
    SELECT value, COALESCE(NULLIF(label,''),value)::text AS label
    FROM choices WHERE value<>'' AND (sqlc.arg(field_name) NOT IN ('account','department','organization') OR label<>'')
)
SELECT value,label FROM named
WHERE value=sqlc.arg(selected_value)::text OR strpos(lower(label), lower(sqlc.arg(keyword)::text)) > 0
ORDER BY (value=sqlc.arg(selected_value)::text) DESC, label,value LIMIT 40;
