package hr

import (
	"context"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	c "horizon/foundation/kernel/capability/contracts"
)

const catalogRow = `jsonb_build_object('id',id::text,'kind',kind,'name',name,'code',code,'active',active,
 'status',CASE WHEN active THEN 'active' ELSE 'disabled' END,'revision',revision,'updatedAt',updated_at)`

func (p catalogService) catalogList(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.orgAccess(ctx, catalogName(p.kind, "list"))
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
	kind := p.kind
	var total, active int64
	var items []object
	err = p.Core.Pool.QueryRow(ctx, `WITH visible AS (
  SELECT * FROM hr_catalog_entries x WHERE tenant_id=$1 AND organization_id=$2 AND kind=$3
  AND NOT EXISTS (SELECT 1 FROM jsonb_to_recordset($4::jsonb) f(key text,value text)
    WHERE NOT CASE f.key
     WHEN 'keyword' THEN position(lower(f.value) in lower(x.code||' '||x.name))>0
     WHEN 'status' THEN x.active=(f.value='active')
    END)
 ) SELECT count(*),count(*) FILTER(WHERE active),
 coalesce((SELECT jsonb_agg(`+catalogRow+` ORDER BY code,id) FROM (SELECT * FROM visible ORDER BY code,id LIMIT $5 OFFSET $6) r),'[]'::jsonb)
 FROM visible`, s.tenant, s.org, kind, filters, size, (page-1)*size).Scan(&total, &active, &items)
	if err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"kind": kind, "items": items, "page": page, "pageSize": size, "total": total, "active": active, "disabled": total - active}}, nil
}

func (p catalogService) catalogGet(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.orgAccess(ctx, catalogName(p.kind, "get"))
	if err != nil {
		return c.Output{}, err
	}
	var item object
	err = p.Core.Pool.QueryRow(ctx, "SELECT "+catalogRow+` FROM hr_catalog_entries
 WHERE tenant_id=$1 AND organization_id=$2 AND id::text=$3 AND kind=$4`, s.tenant, s.org, str(in, "id"), p.kind).Scan(&item)
	if err != nil {
		return c.Output{}, readError(err)
	}
	return c.Output{Data: item}, nil
}

func (p catalogService) catalogOptions(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.authorize(ctx, catalogName(p.kind, "options"))
	if err != nil {
		return c.Output{}, err
	}
	var req struct {
		Search string
		IDs    []int64
	}
	if err = c.Bind(in, &req); err != nil {
		return c.Output{}, err
	}
	var items []object
	err = p.Core.Pool.QueryRow(ctx, `SELECT coalesce(jsonb_agg(jsonb_build_object(
  'id',id,'code',code,'label',name,'active',active) ORDER BY name,code),'[]'::jsonb)
 FROM (SELECT x.id,x.code,x.name,x.active FROM hr_catalog_entries x
 JOIN identity_organizations o ON o.tenant_id=x.tenant_id AND o.id=x.organization_id AND o.status='active'
 WHERE x.tenant_id=$1 AND ($2::bigint=0 OR x.organization_id=$2) AND x.kind=$3
 AND CASE WHEN cardinality($4::bigint[])>0 THEN x.id=ANY($4)
   ELSE x.active AND position(lower($5::text) in lower(x.code||' '||x.name))>0 END
 ORDER BY x.name,x.code LIMIT 100) options`, s.tenant, s.org, p.kind, req.IDs, req.Search).Scan(&items)
	if err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"items": items}}, nil
}

func catalogResult(row pgx.Row, event string) (c.Output, error) {
	var id, revision int64
	err := row.Scan(&id, &revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{}, c.Problem("conflict")
	}
	var issue *pgconn.PgError
	if errors.As(err, &issue) && issue.Code == "23505" {
		return c.Output{}, c.Invalid("hrCatalogCode", "code", "")
	}
	if err != nil {
		return c.Output{}, err
	}
	out := changed(strconv.FormatInt(id, 10), revision, event)
	out.Events[0].AggregateType = catalogEntity
	return out, nil
}

func catalogFields(in c.Input) error {
	for _, key := range []string{"code", "name"} {
		if str(in, key) == "" {
			return c.Invalid("required", key, "")
		}
	}
	return nil
}

func (p catalogService) catalogCreate(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.orgAccessWith(ctx, tx, catalogName(p.kind, "create"))
	if err != nil {
		return c.Output{}, err
	}
	if err = catalogFields(in); err != nil {
		return c.Output{}, err
	}
	return catalogResult(tx.QueryRow(ctx, `INSERT INTO hr_catalog_entries(tenant_id,organization_id,kind,code,name)
 VALUES($1,$2,$3,$4,$5) RETURNING id,revision`, s.tenant, s.org, p.kind, str(in, "code"), str(in, "name")), "hr.catalog.created")
}
func (p catalogService) catalogUpdate(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.orgAccessWith(ctx, tx, catalogName(p.kind, "update"))
	if err != nil {
		return c.Output{}, err
	}
	if err = catalogFields(in); err != nil {
		return c.Output{}, err
	}
	return catalogResult(tx.QueryRow(ctx, `UPDATE hr_catalog_entries SET code=$5,name=$6,updated_at=now(),revision=revision+1
 WHERE tenant_id=$1 AND organization_id=$2 AND id::text=$3 AND revision=$4 AND kind=$7 RETURNING id,revision`,
		s.tenant, s.org, str(in, "id"), integer(in, "revision"), str(in, "code"), str(in, "name"), p.kind), "hr.catalog.updated")
}
func (p catalogService) catalogSetActive(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.orgAccessWith(ctx, tx, catalogName(p.kind, "setActive"))
	if err != nil {
		return c.Output{}, err
	}
	return catalogResult(tx.QueryRow(ctx, `UPDATE hr_catalog_entries SET active=$5,updated_at=now(),revision=revision+1
 WHERE tenant_id=$1 AND organization_id=$2 AND id::text=$3 AND revision=$4 AND active<>$5 AND kind=$6 RETURNING id,revision`,
		s.tenant, s.org, str(in, "id"), integer(in, "revision"), in["active"], p.kind), "hr.catalog.activationChanged")
}

// Validate newly selected references under the same transaction as the case.
// Unchanged historical bindings keep their original text after a rename or
// deactivation. A changed label with the same ID must still be a valid choice.
func (p Plugin) validateCatalog(ctx context.Context, tx pgx.Tx, values, previous object, path string) error {
	for _, kind := range []string{"job", "grade"} {
		key := kind + "Id"
		id := integer(values, key)
		if id == 0 || (id == integer(previous, key) && str(values, kind) == str(previous, kind)) {
			continue
		}
		scope, err := p.authorize(ctx, catalogName(kind, "options"))
		if err != nil {
			return err
		}
		var label string
		err = tx.QueryRow(ctx, `SELECT x.name FROM hr_catalog_entries x
   JOIN identity_organizations o ON o.tenant_id=x.tenant_id AND o.id=x.organization_id AND o.status='active'
   WHERE x.tenant_id=$1 AND ($2::bigint=0 OR x.organization_id=$2) AND x.id=$3 AND x.kind=$4 AND x.active FOR SHARE OF x`,
			scope.tenant, scope.org, id, kind).Scan(&label)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && label != str(values, kind)) {
			return c.Invalid("hrCatalogSelection", path+"."+kind, "")
		}
		if err != nil {
			return err
		}
	}
	return nil
}
