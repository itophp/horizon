package hr

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
	"strconv"
)

const payerAccessSQL = `SELECT payer_id AS id FROM hr_payer_grants
 WHERE tenant_id=$1 AND organization_id=$2 AND account_id=$3 AND granted`

func payerAllowed(ctx context.Context, db dbgen.DBTX, s access, payerID int64) error {
	var id int64
	err := db.QueryRow(ctx, payerAccessSQL+" AND payer_id=$4 FOR SHARE", s.tenant, s.org, s.actor, payerID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Problem("forbidden")
	}
	return err
}

func (p Plugin) payerOptions(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.orgAccess(ctx, payerOptionsName)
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
	err = p.Core.Pool.QueryRow(ctx, `SELECT coalesce(jsonb_agg(v ORDER BY v.code),'[]'::jsonb)
 FROM (SELECT id,name AS label,code,true AS active FROM hr_payers
 WHERE tenant_id=$1 AND organization_id=$2 AND id IN (`+payerAccessSQL+`)
 AND CASE WHEN cardinality($4::bigint[])>0 THEN id=ANY($4) ELSE position(lower($5) in lower(name||' '||code))>0 END
 ORDER BY code LIMIT 100) v`, s.tenant, s.org, s.actor, req.IDs, req.Search).Scan(&items)
	return c.Output{Data: object{"items": items}}, err
}

func (p Plugin) createPayer(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.orgAccessWith(ctx, tx, payerCreateName)
	if err != nil {
		return c.Output{}, err
	}
	if err = catalogFields(in); err != nil {
		return c.Output{}, err
	}
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO hr_payers(tenant_id,organization_id,code,name,created_by)
 VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING RETURNING id`, s.tenant, s.org, str(in, "code"), str(in, "name"), s.actor).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{}, c.Invalid("hrCatalogCode", "code", "")
	}
	if err != nil {
		return c.Output{}, err
	}
	return payChange(id, 1, payerEntity, "hr.payer.created"), nil
}

func payChange(id, revision int64, entity, event string) c.Output {
	out := changed(strconv.FormatInt(id, 10), revision, event)
	out.Events[0].AggregateType = entity
	return out
}

func (p Plugin) authorizePayer(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.orgAccessWith(ctx, tx, payerGrantName)
	if err != nil {
		return c.Output{}, err
	}
	account := integer(in, "accountId")
	if in["granted"] == true {
		if _, err = p.authorize(ctx, referenceName); err != nil {
			return c.Output{}, err
		}
		refs, err := p.Core.Identity.WithReadQueries(dbgen.New(tx)).ReferenceOptions(ctx, "accounts", "", account)
		if err != nil {
			return c.Output{}, err
		}
		if len(refs) != 1 || refs[0].ID != account {
			return c.Output{}, c.Invalid("hrReference", "accountId", "")
		}
	}
	var id, revision int64
	err = tx.QueryRow(ctx, `INSERT INTO hr_payer_grants(tenant_id,organization_id,payer_id,account_id,granted,changed_by)
 SELECT tenant_id,organization_id,id,$4,$5,$6 FROM hr_payers p
 WHERE tenant_id=$1 AND organization_id=$2 AND id=$3
 AND ($5 OR EXISTS(SELECT 1 FROM hr_payer_grants g WHERE g.tenant_id=p.tenant_id AND g.payer_id=p.id AND g.account_id=$4))
 ON CONFLICT (tenant_id,organization_id,account_id,payer_id)
 DO UPDATE SET granted=excluded.granted,revision=hr_payer_grants.revision+1,changed_at=now(),changed_by=excluded.changed_by
 WHERE hr_payer_grants.granted<>excluded.granted RETURNING id,revision`, s.tenant, s.org, integer(in, "payerId"), account, in["granted"], s.actor).Scan(&id, &revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{}, c.Problem("conflict")
	}
	if err != nil {
		return c.Output{}, err
	}
	return payChange(id, revision, payerGrantEntity, "hr.payer.authorizationChanged"), nil
}

func (p Plugin) listPayers(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.orgAccess(ctx, payerListName)
	if err != nil {
		return c.Output{}, err
	}
	var items []object
	err = p.Core.Pool.QueryRow(ctx, `SELECT coalesce(jsonb_agg(v ORDER BY code),'[]'::jsonb) FROM (
 SELECT p.id::text AS id,p.name,p.code,count(g.id) AS operators FROM hr_payers p
 LEFT JOIN hr_payer_grants g ON g.tenant_id=p.tenant_id AND g.payer_id=p.id AND g.granted
 WHERE p.tenant_id=$1 AND p.organization_id=$2 GROUP BY p.id) v`, s.tenant, s.org).Scan(&items)
	if err != nil {
		return c.Output{}, err
	}
	out := object{"items": items}
	if err = p.payerPeople(ctx, s, out, ""); err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: out}, nil
}

func (p Plugin) getPayer(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.orgAccess(ctx, payerGetName)
	if err != nil {
		return c.Output{}, err
	}
	var result object
	err = p.Core.Pool.QueryRow(ctx, `SELECT jsonb_build_object('id',p.id::text,'name',p.name,'code',p.code,
 'grants',coalesce((SELECT jsonb_agg(jsonb_build_object('id',g.account_id,'name',a.full_name,'code',a.username,'changedAt',g.changed_at) ORDER BY g.id)
 FROM hr_payer_grants g JOIN account_profile_directory a ON a.tenant_id=g.tenant_id AND a.id=g.account_id
 WHERE g.tenant_id=p.tenant_id AND g.payer_id=p.id AND g.granted),'[]'::jsonb))
 FROM hr_payers p WHERE p.tenant_id=$1 AND p.organization_id=$2 AND p.id::text=$3`, s.tenant, s.org, str(in, "id")).Scan(&result)
	if err != nil {
		return c.Output{}, readError(err)
	}
	if err = p.payerPeople(ctx, s, result, str(in, "id")); err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: result}, nil
}
