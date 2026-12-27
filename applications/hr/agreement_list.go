package hr

import (
	"context"
	ar "horizon/foundation/kernel/applicationruntime"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

var ledgerStates = []string{"active", "upcoming", "expired", "terminated", "history", "pending", "cancelled"}

func agreementFilters() (*c.Schema, []ar.ListFilterField) {
	var options []ar.ListFilterOption
	for _, s := range ledgerStates {
		options = append(options, ar.ListFilterOption{Value: s, LabelKey: "hr:agreement.states." + s})
	}
	config := []ar.ListFilterField{
		{Key: "keyword", LabelKey: "hr:agreement.search", ValueType: "string", Conditions: []string{"contains"}, DefaultCondition: "contains", DefaultVisible: true},
		{Key: "status", LabelKey: "hr:agreement.status", ValueType: "enum", Conditions: []string{"eq"}, DefaultCondition: "eq", Options: options, DefaultVisible: true},
		{Key: "endDate", LabelKey: "hr:agreement.endDate", ValueType: "date", Conditions: []string{"eq", "gte", "lte"}, DefaultCondition: "eq", DefaultVisible: true},
	}
	return c.ListFilters(map[string]c.ListFilterRule{
		"keyword": {Value: c.Str(1, 255), Conditions: config[0].Conditions},
		"status":  {Value: c.Enum(ledgerStates...), Conditions: config[1].Conditions},
		"endDate": {Value: dateSchema(), Conditions: config[2].Conditions},
	}), config
}

func (p Plugin) agreementListEntry() registry.Entry {
	filters, _ := agreementFilters()
	row := c.Object(fields{"id": caseKey(), "employeeId": caseKey(), "name": c.Text(), "agreementNo": c.Text(), "category": c.Text(), "employer": c.Text(),
		"startDate": dateSchema(), "endDate": c.Text(), "effectiveDate": dateSchema(), "signedDate": c.Text(), "terminatedOn": c.Text(),
		"status": c.Enum(ledgerStates...), "kind": c.Enum("sign", "renew", "amend", "terminate"), "employeeStatus": c.Text()},
		"id", "employeeId", "name", "agreementNo", "category", "employer", "status", "kind", "startDate")
	num := c.Int(0, 1<<53-1)
	out := c.Object(fields{"items": c.ConfidentialField(many(row)), "page": number(), "pageSize": number(), "total": num, "active": num, "expiring": num, "expired": num, "pending": num},
		"items", "page", "pageSize", "total", "active", "expiring", "expired", "pending")
	return entry(agreementListName, "Browse contract versions and upcoming expirations", "read",
		c.Object(fields{"page": c.Int(1, 1000000), "pageSize": c.Int(1, 100), "filters": c.ConfidentialField(filters)}), out, c.Handler{Execute: p.agreementList})
}

// Scope, filters, counters and the page share the same database snapshot.
const ledgerQuery = `WITH versions AS (
 SELECT x.id,e.id::text AS "employeeId",e.assignment->>'name' AS name,e.status AS "employeeStatus",
 x.agreement_no AS "agreementNo",x.category,x.employer,x.kind,x.start_date AS "startDate",
 x.end_date AS "endDate",x.effective_date AS "effectiveDate",x.signed_date AS "signedDate",
 x.terminated_on AS "terminatedOn",x.created_at,
 CASE WHEN x.stage='cancelled' THEN 'cancelled' WHEN x.stage<>'applied' THEN 'pending'
 WHEN ` + agreementHistory + ` THEN 'history' WHEN x.terminated_on IS NOT NULL THEN 'terminated'
 WHEN x.start_date>$6::text::date THEN 'upcoming' WHEN x.end_date<$6::text::date THEN 'expired' ELSE 'active' END AS status
 ` + agreementEmployee + ` WHERE ` + staffScope + `
), filtered AS MATERIALIZED (
 SELECT * FROM versions WHERE NOT EXISTS (
 SELECT 1 FROM jsonb_to_recordset($5::jsonb) f(key text,condition text,value text)
 WHERE NOT COALESCE(CASE f.key
 WHEN 'keyword' THEN position(lower(f.value) in lower(concat_ws(' ',name,"agreementNo",category,employer)))>0
 WHEN 'status' THEN status=f.value
 WHEN 'endDate' THEN CASE f.condition WHEN 'gte' THEN "endDate">=f.value::date
 WHEN 'lte' THEN "endDate"<=f.value::date ELSE "endDate"=f.value::date END
 END,false))
)
SELECT count(*), count(*) FILTER(WHERE status='active'),
 count(*) FILTER(WHERE status='active' AND "endDate"<=$6::text::date+90),
 count(*) FILTER(WHERE status='expired'),count(*) FILTER(WHERE status='pending'),
 COALESCE((SELECT jsonb_agg(jsonb_strip_nulls(to_jsonb(page)-'created_at')) FROM (
 SELECT * FROM filtered ORDER BY created_at DESC,id LIMIT $7 OFFSET $8) page),'[]'::jsonb)
 FROM filtered`

func (p Plugin) agreementList(ctx context.Context, in c.Input) (c.Output, error) {
	args, err := p.rosterArgs(ctx, agreementListName, in)
	if err != nil {
		return c.Output{}, err
	}
	today, err := p.today(ctx, args[0].(string))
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
	var total, active, expiring, expired, pending int64
	var items []object
	args = append(args, today, size, (page-1)*size)
	err = p.Core.Pool.QueryRow(ctx, ledgerQuery, args...).Scan(&total, &active, &expiring, &expired, &pending, &items)
	if err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"items": items, "total": total, "active": active, "expiring": expiring, "expired": expired, "pending": pending, "page": page, "pageSize": size}}, nil
}
