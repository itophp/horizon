-- name: WecomImportAccounts :many
SELECT w.account_id, w.wecom_userid, w.department_ids, coalesce(w.main_department_id,0)::bigint AS main_id,
       a.username, a.status, p.display_name, p.email
FROM identity_wecom_accounts w
JOIN iam_accounts a ON a.tenant_id=w.tenant_id AND a.id=w.account_id
JOIN identity_account_profiles p ON p.tenant_id=w.tenant_id AND p.account_id=w.account_id
WHERE w.tenant_id=$1 AND w.corp_key=$2
ORDER BY w.account_id;

-- Login usernames are global. Return only occupied candidates from the trusted snapshot.
-- name: WecomOccupiedLogins :many
SELECT username FROM iam_login_accounts
WHERE username=ANY(sqlc.arg(candidates)::text[]) ORDER BY username;

-- name: WecomImportAssignments :many
SELECT m.account_id, m.department_id,
       coalesce(m.wecom_corp_key = w.corp_key, false)::boolean AS managed,
       (m.overrides <> '[]'::jsonb OR
        EXISTS (SELECT 1 FROM identity_department_membership_roles r
            WHERE r.tenant_id=m.tenant_id AND r.account_id=m.account_id AND r.department_id=m.department_id) OR
        EXISTS (SELECT 1 FROM identity_department_managers g
            WHERE g.tenant_id=m.tenant_id AND g.manager_account_id=m.account_id AND g.department_id=m.department_id) OR
        EXISTS (SELECT 1 FROM identity_assignment_supervisors s
            WHERE s.tenant_id=m.tenant_id AND s.department_id=m.department_id
            AND (s.account_id=m.account_id OR s.supervisor_account_id=m.account_id)))::boolean AS protected
FROM identity_department_memberships m
JOIN identity_wecom_accounts w USING (tenant_id,account_id)
WHERE w.tenant_id=$1 AND w.corp_key=$2
ORDER BY m.account_id,m.department_id;

-- name: SaveWecomAccount :execrows
INSERT INTO identity_wecom_accounts(tenant_id,account_id,corp_key,wecom_userid,department_ids,main_department_id)
VALUES ($1,$2,$3,$4,$5,NULLIF(sqlc.arg(main_id)::bigint,0))
ON CONFLICT (tenant_id,corp_key,account_id) DO UPDATE SET
 wecom_userid=excluded.wecom_userid,department_ids=excluded.department_ids,main_department_id=excluded.main_department_id
WHERE lower(identity_wecom_accounts.wecom_userid)=lower(excluded.wecom_userid);

-- name: MarkWecomAssignment :execrows
UPDATE identity_department_memberships SET wecom_corp_key=sqlc.arg(corp_key)::text
WHERE tenant_id=sqlc.arg(tenant_id) AND account_id=sqlc.arg(account_id)
  AND department_id=sqlc.arg(department_id) AND wecom_corp_key IS NULL;
