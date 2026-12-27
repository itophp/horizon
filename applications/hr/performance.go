package hr

import (
	"context"
	"errors"
	"maps"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

// Compute the editing head and the currently effective version independently.
// All filters apply after ranking, so a search never resurrects an old name.
const performanceVersions = `WITH versions AS (
 SELECT *, max(revision) OVER (PARTITION BY record_id) AS latest,
 coalesce(max(revision) FILTER(WHERE released) OVER (PARTITION BY record_id),0) AS active
 FROM hr_performance_versions
 WHERE tenant_id=$1 AND organization_id=$2 AND kind=$3`

const performanceStatus = `CASE WHEN revision=active THEN 'active' WHEN revision=latest THEN 'draft'
 WHEN released THEN 'superseded' ELSE 'historical' END`
const performanceSummary = `jsonb_strip_nulls(jsonb_build_object(
 'id',record_id,'kind',kind,'name',definition->>'name','scope',definition->>'scope',
 'cycle',definition->>'cycle','direction',definition->>'direction',
 'revision',revision,'activeRevision',active,'status',` + performanceStatus + `,'updatedAt',created_at))`

func (p performanceService) list(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.orgAccess(ctx, "hr."+p.kind+".list")
	if err != nil {
		return c.Output{}, err
	}
	filters, err := c.ListFiltersJSON(in)
	if err != nil {
		return c.Output{}, err
	}
	page, size := integer(in, "page"), integer(in, "pageSize")
	if page == 0 {
		page = 1
	}
	if size == 0 {
		size = rosterPageSize
	}
	var total int64
	var items []object
	err = p.Core.Pool.QueryRow(ctx, performanceVersions+`), visible AS (
 SELECT * FROM versions WHERE revision=latest AND NOT EXISTS (
  SELECT 1 FROM jsonb_to_recordset($4::jsonb) f(value text)
  WHERE position(lower(f.value) in lower((definition->>'name')||' '||(definition->>'scope')))=0
 ))
 SELECT count(*),coalesce((SELECT jsonb_agg(`+performanceSummary+` ORDER BY id DESC)
 FROM (SELECT * FROM visible ORDER BY id DESC LIMIT $5 OFFSET $6) page),'[]'::jsonb)
 FROM visible`, s.tenant, s.org, p.kind, filters, size, (page-1)*size).Scan(&total, &items)
	if err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"kind": p.kind, "page": page, "pageSize": size, "total": total, "items": items}}, nil
}

func (p performanceService) get(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.orgAccess(ctx, "hr."+p.kind+".get")
	if err != nil {
		return c.Output{}, err
	}
	var data object
	err = p.Core.Pool.QueryRow(ctx, performanceVersions+` AND record_id=$4)
 SELECT definition || `+performanceSummary+` || jsonb_build_object(
   'versionId',v.id,'latestRevision',latest,
   'author',(SELECT coalesce(person.full_name,'') FROM account_profile_directory person WHERE person.tenant_id=$1 AND person.id=v.created_by),
   'versions',(SELECT jsonb_agg(jsonb_build_object('revision',revision,'status',`+performanceStatus+`) ORDER BY revision DESC) FROM versions))
 || CASE WHEN kind='performanceTemplate' THEN jsonb_build_object(
   'totalWeight',(SELECT trim_scale(coalesce(sum((item->>'weightBps')::numeric),0)/100)::text||'%'
                  FROM jsonb_array_elements(v.definition->'indicators') item),
   'indicators',(SELECT coalesce(jsonb_agg(item || jsonb_build_object(
     'name',i.definition->>'name','revision',i.revision,
     'weight',trim_scale((item->>'weightBps')::numeric/100)::text||'%') ORDER BY pos),'[]'::jsonb)
    FROM jsonb_array_elements(v.definition->'indicators') WITH ORDINALITY t(item,pos)
    JOIN hr_performance_versions i ON i.tenant_id=$1 AND i.organization_id=$2
      AND i.kind='indicator' AND i.id=(item->>'versionId')::bigint))
 ELSE jsonb_build_object('weight',trim_scale((definition->>'weightBps')::numeric/100)::text||'%') END
 FROM versions v WHERE CASE WHEN $5='' THEN revision=latest ELSE revision::text=$5 END`,
		s.tenant, s.org, p.kind, str(in, "id"), str(in, "viewRevision")).Scan(&data)
	if err != nil {
		return c.Output{}, readError(err)
	}
	return c.Output{Data: data}, nil
}

func (p performanceService) options(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.orgAccess(ctx, "hr.indicator.options")
	if err != nil {
		return c.Output{}, err
	}
	var req struct {
		IDs    []int64
		Search string
	}
	if err = c.Bind(in, &req); err != nil {
		return c.Output{}, err
	}
	var items []object
	err = p.Core.Pool.QueryRow(ctx, performanceVersions+`)
 SELECT coalesce(jsonb_agg(jsonb_build_object('id',id,'label',definition->>'name',
 'code',(definition->>'scope')||' · v'||revision,'weightBps',definition->'weightBps') ORDER BY definition->>'name',id),'[]'::jsonb)
 FROM (SELECT * FROM versions WHERE CASE WHEN cardinality($4::bigint[])>0 THEN id=ANY($4)
 ELSE revision=latest AND position(lower($5) in lower(definition->>'name'))>0 END
 ORDER BY definition->>'name',id LIMIT 100) opts`, s.tenant, s.org, p.kind, req.IDs, req.Search).Scan(&items)
	if err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"items": items}}, nil
}

func (p performanceService) validate(ctx context.Context, tx pgx.Tx, s access, definition object) error {
	keys := []string{"name", "scope"}
	if p.kind == indicatorKind {
		keys = append(keys, indicatorText...)
	}
	for _, key := range keys {
		value := str(definition, key)
		if value == "" {
			return c.Invalid("required", "definition."+key, "")
		}
		definition[key] = value
	}
	if p.kind == indicatorKind {
		if _, err := p.authorize(ctx, referenceName); err != nil {
			return err
		}
		id := integer(definition, "ownerId")
		refs, err := p.Core.Identity.WithReadQueries(dbgen.New(tx)).ReferenceOptions(ctx, "accounts", "", id)
		if err != nil {
			return err
		}
		if len(refs) != 1 || refs[0].ID != id {
			return c.Invalid("hrReference", "definition.ownerId", "")
		}
		definition["owner"] = refs[0].Label
		return nil
	}
	if _, err := p.orgAccessWith(ctx, tx, "hr.indicator.options"); err != nil {
		return err
	}
	// The selected version remains valid even after the indicator is revised.
	// Count distinct stable records to reject mixing two versions of one item.
	var total, distinct int
	err := tx.QueryRow(ctx, `SELECT count(*),count(DISTINCT i.record_id)
 FROM jsonb_array_elements($3::jsonb) item
 JOIN hr_performance_versions i ON i.tenant_id=$1 AND i.organization_id=$2
 AND i.kind='indicator' AND i.id=(item->>'versionId')::bigint`, s.tenant, s.org, definition["indicators"]).Scan(&total, &distinct)
	if err != nil {
		return err
	}
	if total != len(array(definition, "indicators")) {
		return c.Invalid("hrPerformanceSelection", "definition.indicators", "")
	}
	if distinct != total {
		return c.Invalid("hrPerformanceDuplicate", "definition.indicators", "")
	}
	return nil
}

func (p performanceService) create(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	return p.save(ctx, tx, in, "create", "created")
}
func (p performanceService) update(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	return p.save(ctx, tx, in, "update", "updated")
}
func (p performanceService) activate(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	return p.save(ctx, tx, in, "activate", "activated")
}

func (p performanceService) save(ctx context.Context, tx pgx.Tx, in c.Input, action, event string) (c.Output, error) {
	prefix := "hr." + p.kind + "."
	s, err := p.orgAccessWith(ctx, tx, prefix+action)
	if err != nil {
		return c.Output{}, err
	}
	id, revision := str(in, "id"), integer(in, "revision")
	var definition object
	if action != "create" {
		var latest int64
		var released bool
		err = tx.QueryRow(ctx, `SELECT revision,released,definition FROM hr_performance_versions
 WHERE tenant_id=$1 AND organization_id=$2 AND kind=$3 AND record_id=$4 ORDER BY revision DESC LIMIT 1`, s.tenant, s.org, p.kind, id).Scan(&latest, &released, &definition)
		if err != nil {
			return c.Output{}, readError(err)
		}
		if latest != revision || (action == "activate" && released) {
			return c.Output{}, c.Problem("conflict")
		}
	}
	if action == "activate" {
		// The draft is immutable and was validated on save. Do not trust a
		// client-supplied aggregate or recompute from the live indicator list.
		var total int64
		for _, item := range array(definition, "indicators") {
			total += integer(item.(object), "weightBps")
		}
		if total != 10000 {
			return c.Output{}, c.Invalid("hrPerformanceWeight", "revision", "")
		}
	} else {
		definition = maps.Clone(in["definition"].(object))
		if err = p.validate(ctx, tx, s, definition); err != nil {
			return c.Output{}, err
		}
	}
	// The composite unique constraint serializes competing edits and
	// activations of the same base revision, including the first publication.
	err = tx.QueryRow(ctx, `INSERT INTO hr_performance_versions
 (tenant_id,organization_id,kind,record_id,revision,released,definition,created_by)
 VALUES ($1,$2,$3,coalesce(nullif($4,''),gen_random_uuid()::text),$5,$6,$7,$8)
 RETURNING record_id,revision`, s.tenant, s.org, p.kind, id, revision+1, p.kind == indicatorKind || action == "activate", definition, s.actor).Scan(&id, &revision)
	var issue *pgconn.PgError
	if errors.As(err, &issue) && issue.Code == "23505" {
		return c.Output{}, c.Problem("conflict")
	}
	if err != nil {
		return c.Output{}, err
	}
	out := changed(id, revision, prefix+event)
	out.Events[0].AggregateType = performanceEntity
	return out, nil
}
