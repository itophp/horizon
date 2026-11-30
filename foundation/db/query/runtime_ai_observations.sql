-- name: RuntimeAIObserve :exec
INSERT INTO runtime_ai_observations (
    tenant_id, invocation_id, application_id, page_id, component_id, component_kind, scene_id, configuration_version,
    phase, outcome, model, model_configuration, model_duration_ms, prompt_tokens, completion_tokens,
    submit_capability, submit_version, suggested_fields
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)
ON CONFLICT (tenant_id, invocation_id) DO NOTHING;

-- name: RuntimeAIRecordFeedback :one
UPDATE runtime_ai_observations AS observation
SET feedback = observation.feedback || sqlc.arg(patch)::jsonb
FROM cap_invocations AS source
JOIN cap_execution_records AS identity ON identity.tenant_id = source.tenant_id
    AND identity.invocation_id = source.invocation_id
WHERE observation.tenant_id = sqlc.arg(tenant_id)
    AND observation.invocation_id = sqlc.arg(invocation_id)
    AND source.tenant_id = observation.tenant_id
    AND source.invocation_id = observation.invocation_id
    AND source.status = 'succeeded'
    AND source.account_id = sqlc.arg(account_id)
    AND source.identity_binding_id IS NOT DISTINCT FROM NULLIF(sqlc.arg(binding)::text, '')::uuid
    AND COALESCE(identity.actor_context->>'actingOrganizationId', '0') = sqlc.arg(organization)::text
    AND COALESCE(identity.actor_context->>'portal', '') = sqlc.arg(portal)::text
    AND (sqlc.arg(component_kind)::text = '' OR observation.component_kind = sqlc.arg(component_kind))
    AND sqlc.arg(fields)::text[] <@ observation.suggested_fields
    AND (sqlc.arg(submission_id)::text = '' OR EXISTS (
        SELECT 1 FROM cap_invocations AS submission
        JOIN cap_execution_records AS submitted_identity ON submitted_identity.tenant_id = submission.tenant_id
            AND submitted_identity.invocation_id = submission.invocation_id
        WHERE submission.tenant_id = source.tenant_id
            AND submission.invocation_id = sqlc.arg(submission_id)
            AND submission.account_id = source.account_id
            AND submission.identity_binding_id IS NOT DISTINCT FROM source.identity_binding_id
            AND submitted_identity.actor_context = identity.actor_context
            AND submission.status = 'succeeded'
            AND submission.capability = observation.submit_capability
            AND submission.capability_version = observation.submit_version
            AND submission.correlation_id = source.correlation_id
            AND submission.created_at >= source.created_at
    ))
RETURNING observation.invocation_id;

-- name: RuntimeAIListObservations :many
SELECT observation.invocation_id, observation.application_id, observation.page_id, observation.component_id,
       observation.component_kind, observation.scene_id, observation.configuration_version, observation.phase,
       observation.outcome, observation.model, observation.model_configuration, observation.model_duration_ms,
       observation.prompt_tokens, observation.completion_tokens, observation.feedback, source.capability,
       source.trace_id, source.status, source.error_code, source.duration_ms, source.created_at
FROM cap_invocations AS source
JOIN runtime_ai_observations AS observation USING (tenant_id, invocation_id)
JOIN cap_execution_records AS identity USING (tenant_id, invocation_id)
WHERE source.tenant_id = sqlc.arg(tenant_id)
    AND source.account_id = sqlc.arg(account_id)
    AND source.identity_binding_id IS NOT DISTINCT FROM NULLIF(sqlc.arg(binding)::text, '')::uuid
    AND COALESCE(identity.actor_context->>'actingOrganizationId', '0') = sqlc.arg(organization)::text
    AND COALESCE(identity.actor_context->>'portal', '') = sqlc.arg(portal)::text
    AND (sqlc.arg(component_kind)::text = '' OR observation.component_kind = sqlc.arg(component_kind))
    AND (sqlc.arg(application_id)::text = '' OR observation.application_id = sqlc.arg(application_id))
    AND (sqlc.arg(page_id)::text = '' OR observation.page_id = sqlc.arg(page_id))
    AND (sqlc.arg(component_id)::text = '' OR observation.component_id = sqlc.arg(component_id))
    AND (sqlc.arg(scene_id)::text = '' OR observation.scene_id = sqlc.arg(scene_id))
    AND (sqlc.arg(configuration_version)::text = '' OR observation.configuration_version = sqlc.arg(configuration_version))
ORDER BY source.id DESC
LIMIT 100;
