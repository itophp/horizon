package attendance

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

const (
	checkinRuleEntity     = "attendance_checkin_rule"
	checkinRevisionEntity = "attendance_checkin_rule_revision"
	checkinRuleSaved      = "attendance.checkinRule.saved"
	checkinRulePrefix     = "attendance.checkinRule."
	checkinConfigVersion  = 1
)

func (p Plugin) checkinRuleEntries() []registry.Entry {
	config := c.ConfidentialField(checkinConfigSchema())
	ack := required(fields{"id": number(), "revision": number()})
	rangeInput := c.ConfidentialField(checkinRangeSchema())
	page := func(extra fields, keys ...string) *c.Schema {
		extra["page"], extra["pageSize"] = number(), c.Int(1, 200)
		return c.Object(extra, keys...)
	}
	rows := fields{"id": number(), "name": c.Text()}
	revisions := paged(fields{"revision": number(), "updatedAt": c.Text(), "author": c.Text()})
	list := paged(fields{"id": number(), "revision": number(), "name": c.Text(), "grouptype": c.Int(1, 3), "updatedAt": c.Text(), "scopeName": c.Text(), "timeSummary": c.Text()})
	action := func(name, title string, input, output *c.Schema, handler c.Handler, deps ...string) registry.Entry {
		var events []string
		if handler.ExecuteTx != nil {
			events = []string{checkinRuleSaved}
		}
		e := related(checkinRuleEntity, entry(checkinRulePrefix+name, title, "manage", input, output, handler, events...), deps...)
		e.Definition.Entities = e.Definition.Reads
		if handler.ExecuteTx != nil {
			e.Definition.Writes = []string{checkinRuleEntity, checkinRevisionEntity}
		}
		return e
	}
	return []registry.Entry{
		action("list", "List local check-in rule summaries", page(fields{"keyword": c.Str(0, 160)}), list, c.Handler{Execute: p.listCheckinRules}, checkinRevisionEntity),
		action("get", "Read a complete local check-in rule revision", c.Object(fields{"id": number(), "revision": number()}, "id"), required(fields{"id": number(), "revision": number(), "config": config}), c.Handler{Execute: p.getCheckinRule}, checkinRevisionEntity),
		action("revisions", "List the revision history of a local check-in rule", page(fields{"id": number()}, "id"), revisions, c.Handler{Execute: p.checkinRevisions}, checkinRevisionEntity, "account"),
		action("members", "List employees within a proposed check-in scope", page(fields{"range": rangeInput, "keyword": c.Str(0, 160)}, "range"), paged(rows), c.Handler{Execute: p.checkinMembers}, "hr_employee", "department"),
		action("references", "Look up selected employee or department labels", required(fields{"kind": c.Enum("people", "departments"), "ids": c.ConfidentialField(many(number()))}), required(fields{"items": c.ConfidentialField(many(required(rows)))}), c.Handler{Execute: p.checkinReferences}, "hr_employee", "department"),
		action("save", "Save a complete local check-in rule without activating it", c.Object(fields{"id": number(), "expectedRevision": number(), "config": config}, "config"), ack, c.Handler{ExecuteTx: p.saveCheckinRule}, checkinRevisionEntity, "hr_employee", "department"),
	}
}

func checkinPage(in c.Input) (int64, int64) {
	page, size := max(1, integer(in, "page")), integer(in, "pageSize")
	if size == 0 {
		size = 20
	}
	return page, size
}

func checkinPageResult(items []object, total, page, size int64) c.Output {
	return c.Output{Data: object{"items": items, "total": total, "page": page, "pageSize": size}}
}

func checkinSummary(config object) string {
	clock := func(sec int64) string { return fmt.Sprintf("%02d:%02d", sec/3600, sec/60%60) }
	var parts []string
	switch integer(config, "grouptype") {
	case 1:
		for _, group := range config["checkindate"].([]any) {
			for _, slot := range group.(object)["checkintime"].([]any) {
				parts = append(parts, clock(integer(slot.(object), "work_sec"))+"–"+clock(integer(slot.(object), "off_work_sec")))
			}
			break
		}
	case 2:
		for _, shift := range config["schedulelist"].([]any) {
			parts = append(parts, str(shift.(object), "schedule_name"))
		}
	case 3:
		d := integer(config, "standard_work_duration")
		if d == -1 {
			return "∞"
		}
		return clock(d)
	}
	return strings.Join(parts, ", ")
}

func (p Plugin) listCheckinRules(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.authorize(ctx, checkinRulePrefix+"list")
	if err != nil {
		return c.Output{}, err
	}
	page, size := checkinPage(in)
	var total int64
	var items []object
	err = p.Core.Pool.QueryRow(ctx, `WITH matches AS (
 SELECT r.id,r.revision,v.schema_version,v.created_at,v.config
 FROM attendance_checkin_rules r JOIN attendance_checkin_rule_revisions v
 ON v.tenant_id=r.tenant_id AND v.organization_id=r.organization_id AND v.rule_id=r.id AND v.revision=r.revision
 WHERE r.tenant_id=$1 AND r.organization_id=$2 AND strpos(lower(v.config->>'groupname'),lower($3::text))>0
)
SELECT (SELECT count(*) FROM matches),coalesce(jsonb_agg(jsonb_build_object(
 'id',id,'revision',revision,'updatedAt',created_at,'schemaVersion',schema_version,
 'name',config->'groupname','grouptype',config->'grouptype',
 'scopeName',concat(jsonb_array_length(config#>'{range,userid}'),' / ',jsonb_array_length(config#>'{range,party_id}')),
 'checkindate',config->'checkindate','schedulelist',config->'schedulelist','standard_work_duration',config->'standard_work_duration'
) ORDER BY created_at DESC,id DESC),'[]'::jsonb)
FROM (SELECT * FROM matches ORDER BY created_at DESC,id DESC LIMIT $4 OFFSET $5) p`, s.tenant, s.org, str(in, "keyword"), size, (page-1)*size).Scan(&total, &items)
	if err != nil {
		return c.Output{}, err
	}
	for _, item := range items {
		if integer(item, "schemaVersion") != checkinConfigVersion {
			return c.Output{}, c.Invalid("attendanceRuleSchema", "config", "")
		}
		item["timeSummary"] = checkinSummary(item)
		for _, k := range []string{"schemaVersion", "checkindate", "schedulelist", "standard_work_duration"} {
			delete(item, k)
		}
	}
	return checkinPageResult(items, total, page, size), nil
}

func (p Plugin) getCheckinRule(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.authorize(ctx, checkinRulePrefix+"get")
	if err != nil {
		return c.Output{}, err
	}
	id := integer(in, "id")
	var config object
	var revision, schema int64
	err = p.Core.Pool.QueryRow(ctx, `SELECT revision,schema_version,config FROM attendance_checkin_rule_revisions
WHERE tenant_id=$1 AND organization_id=$2 AND rule_id=$3 AND ($4::bigint=0 OR revision=$4)
ORDER BY revision DESC LIMIT 1`, s.tenant, s.org, id, integer(in, "revision")).Scan(&revision, &schema, &config)
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{}, c.Problem("not_found")
	}
	if err != nil {
		return c.Output{}, err
	}
	if schema != checkinConfigVersion {
		return c.Output{}, c.Invalid("attendanceRuleSchema", "config", "")
	}
	return c.Output{Data: object{"id": id, "revision": revision, "config": config}}, nil
}

func (p Plugin) checkinRevisions(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.authorize(ctx, checkinRulePrefix+"revisions")
	if err != nil {
		return c.Output{}, err
	}
	page, size := checkinPage(in)
	var total int64
	var items []object
	err = p.Core.Pool.QueryRow(ctx, `WITH versions AS (
 SELECT v.revision,v.created_at AS "updatedAt",a.username AS author
 FROM attendance_checkin_rule_revisions v JOIN iam_accounts a ON a.tenant_id=v.tenant_id AND a.id=v.created_by
 WHERE v.tenant_id=$1 AND v.organization_id=$2 AND v.rule_id=$3
)
SELECT (SELECT count(*) FROM versions),coalesce(jsonb_agg(to_jsonb(p) ORDER BY revision DESC),'[]'::jsonb)
FROM (SELECT * FROM versions ORDER BY revision DESC LIMIT $4 OFFSET $5) p`, s.tenant, s.org, integer(in, "id"), size, (page-1)*size).Scan(&total, &items)
	if err != nil {
		return c.Output{}, err
	}
	if total == 0 {
		return c.Output{}, c.Problem("not_found")
	}
	return checkinPageResult(items, total, page, size), nil
}

func (p Plugin) saveCheckinRule(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.writeScope(ctx, tx, "checkinRule.save")
	if err != nil {
		return c.Output{}, err
	}
	id, expected := integer(in, "id"), integer(in, "expectedRevision")
	if (id == 0) != (expected == 0) {
		return c.Output{}, c.Invalid("attendanceRuleRevision", "expectedRevision", "")
	}
	config := in["config"].(object)
	if id != 0 {
		var current, schema int64
		var zone string
		err = tx.QueryRow(ctx, `SELECT r.revision,v.schema_version,v.config->>'timezone'
FROM attendance_checkin_rules r JOIN attendance_checkin_rule_revisions v
 ON v.tenant_id=r.tenant_id AND v.organization_id=r.organization_id AND v.rule_id=r.id AND v.revision=r.revision
WHERE r.tenant_id=$1 AND r.organization_id=$2 AND r.id=$3 FOR UPDATE OF r`, s.tenant, s.org, id).Scan(&current, &schema, &zone)
		if errors.Is(err, pgx.ErrNoRows) {
			return c.Output{}, c.Problem("not_found")
		}
		if err != nil {
			return c.Output{}, err
		}
		if current != expected {
			return c.Output{}, c.Problem("conflict")
		}
		if schema != checkinConfigVersion {
			return c.Output{}, c.Invalid("attendanceRuleSchema", "config", "")
		}
		if config["timezone"] != zone {
			return c.Output{}, c.Invalid("attendanceRuleZone", "config.timezone", "")
		}
	}
	if err = validateCheckinConfig(config); err != nil {
		return c.Output{}, err
	}
	if err = checkinDirectory(ctx, tx, s, config); err != nil {
		return c.Output{}, err
	}
	revision := expected + 1
	if id == 0 {
		err = tx.QueryRow(ctx, `INSERT INTO attendance_checkin_rules (tenant_id,organization_id,revision,created_by) VALUES($1,$2,1,$3) RETURNING id`, s.tenant, s.org, s.actor).Scan(&id)
	} else {
		err = tx.QueryRow(ctx, `UPDATE attendance_checkin_rules SET revision=revision+1 WHERE tenant_id=$1 AND organization_id=$2 AND id=$3 AND revision=$4 RETURNING revision`, s.tenant, s.org, id, expected).Scan(&revision)
		if errors.Is(err, pgx.ErrNoRows) {
			return c.Output{}, c.Problem("conflict")
		}
	}
	if err != nil {
		return c.Output{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO attendance_checkin_rule_revisions (tenant_id,organization_id,rule_id,revision,schema_version,config,created_by) VALUES($1,$2,$3,$4,$5,$6,$7)`, s.tenant, s.org, id, revision, checkinConfigVersion, config, s.actor)
	if err != nil {
		return c.Output{}, err
	}
	out := receipt(id, checkinRuleEntity, checkinRuleSaved)
	out.Data = object{"id": id, "revision": revision}
	return out, nil
}
