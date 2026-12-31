package attendance

import (
	"context"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
)

func checkinIDs(values []any) []int64 {
	ids := make([]int64, len(values))
	for i, v := range values {
		ids[i] = integer(object{"id": v}, "id")
	}
	return ids
}

func (p Plugin) checkinReferences(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.authorize(ctx, checkinRulePrefix+"references")
	if err != nil {
		return c.Output{}, err
	}
	ids := checkinIDs(in["ids"].([]any))
	var items []object
	// Missing and out-of-scope references are indistinguishable. Never resolve
	// names using a different tenant or a stale client-supplied label.
	err = p.Core.Pool.QueryRow(ctx, `SELECT coalesce(jsonb_agg(to_jsonb(d) ORDER BY d.id),'[]'::jsonb) FROM (`+policyDirectory(str(in, "kind"))+` AND id=ANY($3::bigint[])) d`, s.tenant, s.org, ids).Scan(&items)
	if err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"items": items}}, nil
}

func (p Plugin) checkinMembers(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.authorize(ctx, checkinRulePrefix+"members")
	if err != nil {
		return c.Output{}, err
	}
	r := in["range"].(object)
	if len(r["tagid"].([]any)) != 0 {
		return c.Output{}, c.Invalid("attendanceRuleReference", "range.tagid", "")
	}
	users, depts := checkinIDs(r["userid"].([]any)), checkinIDs(r["party_id"].([]any))
	page, size := checkinPage(in)
	var total int64
	var items []object
	err = p.Core.Pool.QueryRow(ctx, `WITH departments AS (
 `+policyDirectory("departments")+` AND id=ANY($4::bigint[])
), choices AS (
 SELECT * FROM (`+policyDirectory("people")+` AND
 (id=ANY($3::bigint[]) OR (assignment->>'departmentId')::bigint IN (SELECT id FROM departments))) m
 WHERE strpos(lower(m.name),lower($5::text))>0
)
SELECT (SELECT count(*) FROM choices),coalesce(jsonb_agg(to_jsonb(p) ORDER BY name,id),'[]'::jsonb)
FROM (SELECT * FROM choices ORDER BY name,id LIMIT $6 OFFSET $7) p`, s.tenant, s.org, users, depts, str(in, "keyword"), size, (page-1)*size).Scan(&total, &items)
	if err != nil {
		return c.Output{}, err
	}
	return checkinPageResult(items, total, page, size), nil
}

// Lock and check only referenced rows. Direct employee selections and
// department selections remain distinct even when their membership overlaps.
func checkinDirectory(ctx context.Context, tx pgx.Tx, s access, config object) error {
	r := config["range"].(object)
	if len(r["tagid"].([]any)) > 0 {
		return c.Invalid("attendanceRuleReference", "config.range.tagid", "")
	}
	depts := checkinIDs(r["party_id"].([]any))
	users := checkinIDs(r["userid"].([]any))
	if len(users)+len(depts) == 0 {
		return c.Invalid("required", "config.range", "")
	}
	if len(depts) > 0 {
		var valid []int64
		err := tx.QueryRow(ctx, `SELECT coalesce(array_agg(d.id),'{}') FROM (`+policyDirectory("departments")+` AND id=ANY($3::bigint[]) ORDER BY id FOR SHARE) d`, s.tenant, s.org, depts).Scan(&valid)
		if err != nil {
			return err
		}
		if len(valid) != len(depts) {
			return c.Invalid("attendanceRuleReference", "config.range.party_id", "")
		}
	}
	refs := map[int64]string{}
	add := func(ids []int64, field string) error {
		seen := map[int64]bool{}
		for i, id := range ids {
			path := fmt.Sprintf("config.%s[%d]", field, i)
			if seen[id] {
				return c.Invalid("attendanceRuleDuplicate", path, "")
			}
			seen[id] = true
			refs[id] = path
		}
		return nil
	}
	if err := add(users, "range.userid"); err != nil {
		return err
	}
	for _, name := range []string{"white_users", "managers", "schedule_managers"} {
		if err := add(checkinIDs(config[name].([]any)), name); err != nil {
			return err
		}
	}
	var reporters []int64
	for i, item := range config["reporterinfo"].(object)["reporters"].([]any) {
		user := integer(item.(object), "userid")
		if user == 0 || integer(item.(object), "tagid") != 0 {
			return c.Invalid("attendanceRuleReference", fmt.Sprintf("config.reporterinfo.reporters[%d]", i), "")
		}
		reporters = append(reporters, user)
	}
	if err := add(reporters, "reporterinfo.reporters"); err != nil {
		return err
	}
	roster := config["roster"].([]any)
	for i, item := range roster {
		id := integer(item.(object), "employeeId")
		if _, ok := refs[id]; !ok {
			refs[id] = fmt.Sprintf("config.roster[%d].employeeId", i)
		}
	}
	if len(refs) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(refs))
	for id := range refs {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	rows, err := tx.Query(ctx, `SELECT id,coalesce((assignment->>'departmentId')::bigint,0) FROM hr_employees
WHERE tenant_id=$1 AND organization_id=$2 AND id=ANY($3::bigint[]) ORDER BY id FOR SHARE`, s.tenant, s.org, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	eligible := map[int64]bool{}
	for _, id := range users {
		eligible[id] = true
	}
	for rows.Next() {
		var id, dept int64
		if err = rows.Scan(&id, &dept); err != nil {
			return err
		}
		delete(refs, id)
		if slices.Contains(depts, dept) {
			eligible[id] = true
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if field, ok := refs[id]; ok {
			return c.Invalid("attendanceRuleReference", field, "")
		}
	}
	for i, item := range roster {
		if !eligible[integer(item.(object), "employeeId")] {
			return c.Invalid("attendanceRuleReference", fmt.Sprintf("config.roster[%d].employeeId", i), "")
		}
	}
	return nil
}
