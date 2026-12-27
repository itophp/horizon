-- name: CreateOnboarding :one
INSERT INTO hr_onboardings(tenant_id,organization_id,owner_id,department_id,profile)
SELECT org.tenant_id,org.id,sqlc.arg(owner_id)::bigint,nullif(sqlc.arg(department_id)::bigint,0),sqlc.arg(profile)::jsonb
FROM identity_organizations org
WHERE org.tenant_id=sqlc.arg(tenant_id) AND org.status='active'
AND (sqlc.arg(acting_org)::bigint=0 OR org.id=sqlc.arg(acting_org))
RETURNING id,revision;

-- name: UpdateOnboarding :one
UPDATE hr_onboardings SET
  department_id=nullif(sqlc.arg(department_id)::bigint,0), profile=sqlc.arg(profile),
  stage=sqlc.arg(stage),approval=sqlc.arg(approval),appointments=sqlc.arg(appointments),
  history=history || sqlc.arg(entry)::jsonb,updated_at=now(),revision=revision+1
WHERE tenant_id=sqlc.arg(tenant_id) AND id=sqlc.arg(id) AND revision=sqlc.arg(expected_revision)
  AND (sqlc.arg(full_access)::boolean OR owner_id=sqlc.arg(actor_id))
  AND (sqlc.arg(acting_org)::bigint=0 OR organization_id=sqlc.arg(acting_org))
RETURNING revision;

-- name: LockOnboarding :one
SELECT id FROM hr_onboardings
WHERE tenant_id=sqlc.arg(tenant_id) AND id=sqlc.arg(id)
  AND (sqlc.arg(full_access)::boolean OR owner_id=sqlc.arg(actor_id))
  AND (sqlc.arg(acting_org)::bigint=0 OR organization_id=sqlc.arg(acting_org))
FOR UPDATE;

-- name: ConfirmEmployee :one
INSERT INTO hr_employees(tenant_id,onboarding_id,employee_no,actual_date,confirmed_by,provision,organization_id,owner_id,assignment)
SELECT h.tenant_id,h.id,sqlc.arg(employee_no)::text,sqlc.arg(actual_date)::text::date,sqlc.arg(confirmed_by)::bigint,
       '{"state":"pending"}',h.organization_id,h.owner_id,
       jsonb_strip_nulls(jsonb_build_object(
           'name',h.profile->'name','departmentId',h.profile->'departmentId',
           'job',h.profile->'job','jobId',h.profile->'jobId',
           'grade',h.profile->'grade','gradeId',h.profile->'gradeId','supervisorId',h.profile->'supervisorId',
           'workplace',h.profile->'workplace','employer',h.profile->'employer',
           'employment',h.profile->'employment','category',h.profile->'category'))
FROM hr_onboardings h WHERE h.tenant_id=sqlc.arg(tenant_id)::text AND h.id=sqlc.arg(onboarding_id)::text
ON CONFLICT DO NOTHING RETURNING id;

-- name: BindDocument :exec
INSERT INTO hr_documents(tenant_id,onboarding_id,category,file_id)
VALUES ($1,$2,$3,$4);

-- name: DocumentList :many
SELECT d.file_id,d.category,f.name,f.mime,f.size,d.created_at,d.verification,coalesce(d.verified_by,0)::bigint AS verifier,d.verified_at
FROM hr_documents d JOIN gov_files f ON f.tenant_id=d.tenant_id AND f.id=d.file_id
WHERE d.tenant_id=$1 AND d.onboarding_id=$2 AND f.purpose='hr_document' AND f.deleted_at IS NULL
ORDER BY d.id;

-- name: VerifyDocument :execrows
UPDATE hr_documents SET verification=sqlc.arg(verification),verified_by=sqlc.arg(verified_by)::bigint,verified_at=now()
WHERE tenant_id=sqlc.arg(tenant_id) AND onboarding_id=sqlc.arg(onboarding_id) AND file_id=sqlc.arg(file_id)
AND verification<>sqlc.arg(verification);

-- name: DocumentFile :one
SELECT d.category,f.owner_id FROM hr_documents d JOIN gov_files f ON f.tenant_id=d.tenant_id AND f.id=d.file_id
WHERE d.tenant_id=$1 AND d.onboarding_id=$2 AND d.file_id=$3 AND f.purpose='hr_document' AND f.deleted_at IS NULL;

-- name: RecordProvision :execrows
UPDATE hr_employees SET provision=sqlc.arg(provision),account_id=nullif(sqlc.arg(account_id)::bigint,0)
WHERE tenant_id=sqlc.arg(tenant_id) AND onboarding_id=sqlc.arg(onboarding_id)::text AND id=sqlc.arg(id)
AND account_id IS NULL;
