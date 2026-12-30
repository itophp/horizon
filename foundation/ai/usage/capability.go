package usage

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

const maxExport = 5000

func Entries(core *governance.Core) []registry.Entry {
	zero, one := 0.0, 1.0
	nameStatus := contracts.Enum("published", "builtin", "workflow", "direct", "unrecorded", "unverified", "restricted", "error", "multiple")
	bucket := contracts.Object(map[string]*contracts.Schema{
		"bucket": contracts.Text(), "dimension": contracts.Text(), "version": contracts.Text(),
		"runs": contracts.Int(0, 1<<53), "requests": contracts.Int(0, 1<<53),
		"measured": contracts.Int(0, 1<<53), "inputMeasured": contracts.Int(0, 1<<53), "outputMeasured": contracts.Int(0, 1<<53), "reported": contracts.Int(0, 1<<53), "failures": contracts.Int(0, 1<<53),
		"inputTokens": contracts.Int(0, 1<<53), "outputTokens": contracts.Int(0, 1<<53),
		"totalTokens": contracts.Int(0, 1<<53), "failedTokens": contracts.Int(0, 1<<53),
		"cachedTokens": contracts.Int(0, 1<<53), "uncachedTokens": contracts.Int(0, 1<<53),
		"cacheMeasuredRequests": contracts.Int(0, 1<<53), "cacheRate": {Type: "number", Minimum: &zero, Maximum: &one},
		"averageRunTokens": {Type: "number"}, "p95RunTokens": {Type: "number"},
		"measuredRuns": contracts.Int(0, 1<<53), "lastAt": contracts.Text(), "bucketEnd": contracts.Text(), "bucketStart": contracts.Text(),
		"firstAt": contracts.Text(), "finishedAt": contracts.Text(), "runAgent": contracts.Text(), "runVersion": contracts.Text(),
		"agentName": contracts.Text(), "agentNameStatus": nameStatus,
		"agentCount": contracts.Int(0, 1<<53), "versionCount": contracts.Int(0, 1<<53),
		"directRequests": contracts.Int(0, 1<<53), "unattributedRequests": contracts.Int(0, 1<<53),
		"previousTotal": contracts.Int(0, 1<<53), "runOrigin": contracts.Text(), "runScene": contracts.Text(), "runModel": contracts.Text(), "outcomes": contracts.Text(),
	}, "bucket", "dimension", "version", "runs", "requests", "measured", "inputMeasured", "outputMeasured", "reported", "failures", "inputTokens", "outputTokens", "totalTokens", "failedTokens", "averageRunTokens", "p95RunTokens", "measuredRuns")
	item := contracts.Object(map[string]*contracts.Schema{
		"id": contracts.Text(), "agent": contracts.Text(), "version": contracts.Text(), "origin": contracts.Text(),
		"agentName": contracts.Text(), "agentNameStatus": nameStatus,
		"agentSource": contracts.Enum("manual", "default", "binding", "pinned", "builtin", "workflow", "direct"),
		"purpose":     contracts.Enum("generation", "correction", "continuation", "retry"),
		"scene":       contracts.Text(), "runRef": contracts.Text(), "invocationId": contracts.Text(), "provider": contracts.Text(),
		"model": contracts.Text(), "modelConfiguration": contracts.Text(), "startedAt": contracts.Text(),
		"finishedAt": contracts.Text(), "sessionRef": contracts.Text(), "status": contracts.Text(), "usageStatus": contracts.Enum("reported", "partial", "unknown"),
		"inputTokens": contracts.Int(0, 1<<53), "outputTokens": contracts.Int(0, 1<<53), "totalTokens": contracts.Int(0, 1<<53),
		"cachedTokens": contracts.Int(0, 1<<53), "reasoningTokens": contracts.Int(0, 1<<53),
		"httpStatus": contracts.Int(100, 599), "durationMs": contracts.Int(0, 1<<53),
	}, "id", "agent", "version", "origin", "scene", "runRef", "invocationId", "provider", "model", "modelConfiguration", "startedAt", "status", "usageStatus")
	series := contracts.Object(map[string]*contracts.Schema{"items": contracts.Array(bucket, 0, 500), "hasMore": contracts.Bool()}, "items")
	legacy := contracts.Object(map[string]*contracts.Schema{"runs": contracts.Int(0, 1<<53), "inputTokens": contracts.Int(0, 1<<53), "outputTokens": contracts.Int(0, 1<<53)}, "runs", "inputTokens", "outputTokens")
	entrySpecs := []struct {
		action, title string
		output        *contracts.Schema
	}{
		{"summary", "Read AI usage totals", contracts.Object(map[string]*contracts.Schema{"current": bucket, "previous": bucket, "legacy": legacy, "workspaceAvailable": contracts.Bool()}, "current", "previous", "workspaceAvailable")},
		{"series", "Read AI usage over time", series}, {"breakdown", "Compare AI usage by dimension", series},
		{"list", "List AI model requests", contracts.Object(map[string]*contracts.Schema{"items": contracts.Array(item, 0, 100), "nextCursor": contracts.Text()}, "items")},
		{"get", "Read one AI model request", requestDetailSchema(item)},
		{"options", "Search AI usage filter options", contracts.Object(map[string]*contracts.Schema{"items": contracts.Array(contracts.Object(map[string]*contracts.Schema{"value": contracts.Text(), "label": contracts.Text(), "agentNameStatus": nameStatus}, "value", "label"), 0, 40)}, "items")},
		{"export", "Export AI model usage", contracts.Object(map[string]*contracts.Schema{"csv": contracts.Text(), "rows": contracts.Int(0, maxExport)}, "csv", "rows")},
	}
	entries := make([]registry.Entry, 0, len(entrySpecs))
	for _, spec := range entrySpecs {
		name := "ai.usage." + spec.action
		permission := "aiUsage:read"
		if spec.action == "export" {
			permission = "aiUsage:export"
		}
		d := contracts.Definition{Name: name, Version: "1.0.0", Title: spec.title,
			Description: "Read model request usage within the authorized tenant and identity scope.",
			Domain:      "aiUsage", Entity: "ai_model_usage", Permission: permission, ReadOnly: true, TransientResult: true,
			Layer: contracts.LayerAtomic, Kind: contracts.KindSQL, Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto,
			Executor: "go:" + name, Input: usageInput(spec.action), Output: spec.output}
		if spec.action == "series" {
			d.Discovery.Keywords = []string{"用量变化", "用量趋势", "按日统计", "消耗走势"}
		}
		entries = append(entries, registry.Entry{Definition: d, Handler: contracts.Handler{Execute: func(ctx context.Context, in contracts.Input) (contracts.Output, error) {
			data, err := query(ctx, core, name, spec.action, in)
			return contracts.Output{Data: data}, err
		}}})
	}
	return entries
}

// The encrypted exchange is an optional detail projection. Lists, exports and
// automated callers only receive usage metadata.
func requestDetailSchema(item *contracts.Schema) *contracts.Schema {
	call := contracts.Object(map[string]*contracts.Schema{
		"id": contracts.Text(), "name": contracts.Text(), "arguments": contracts.Text(),
	}, "name")
	message := contracts.Object(map[string]*contracts.Schema{
		"role": contracts.Text(), "content": contracts.Text(), "redacted": contracts.Bool(),
		"toolCallId": contracts.Text(), "toolCalls": {Type: "array", Items: call},
	}, "role")
	receipt := contracts.Object(map[string]*contracts.Schema{
		"capability": contracts.Text(), "version": contracts.Text(), "status": contracts.Text(),
		"durationMs": contracts.Int(0, 1<<53), "input": contracts.Text(), "output": contracts.Text(),
		"invocationId": contracts.Text(), "errorCode": contracts.Text(),
		"approvalId": contracts.Int(1, 1<<53), "toolCallId": contracts.Text(),
	}, "capability", "version", "status", "durationMs", "input", "output")
	detail := *item
	detail.Properties = maps.Clone(item.Properties)
	detail.Properties["traceStatus"] = contracts.Enum("available", "disabled", "missing", "expired", "error")
	detail.Properties["trace"] = contracts.Object(map[string]*contracts.Schema{
		"request": {Type: "array", Items: message}, "response": {Type: "array", Items: message},
		"partial": contracts.Bool(), "capabilityCalls": {Type: "array", Items: receipt},
	}, "request", "response", "partial")
	return &detail
}

func usageInput(action string) *contracts.Schema {
	props := map[string]*contracts.Schema{
		"from": contracts.Str(10, 40), "to": contracts.Str(10, 40), "zone": contracts.Str(1, 80),
		"scope": contracts.Enum("own", "workspace"), "agentOnly": contracts.Bool(),
		"agent": contracts.Str(0, 160), "agentVersion": contracts.Str(0, 80),
		"origin": contracts.Str(0, 100), "model": contracts.Str(0, 300), "provider": contracts.Str(0, 80),
		"scene": contracts.Str(0, 500), "status": contracts.Enum("running", "succeeded", "failed", "cancelled", "incomplete"),
		"usageStatus": contracts.Enum("reported", "partial", "unknown"), "runRef": contracts.Str(0, 160),
		"organizationId": contracts.Int(1, 1<<53), "departmentId": contracts.Int(1, 1<<53), "accountId": contracts.Int(1, 1<<53),
	}
	required := []string{"from", "to", "zone"}
	switch action {
	case "series":
		props["grain"] = contracts.Enum("hour", "day", "week", "month")
	case "breakdown":
		props["group"] = contracts.Enum("agent", "version", "origin", "model", "run")
		props["limit"] = contracts.Int(1, 100)
		props["offset"] = contracts.Int(0, 100000)
	case "list":
		props["unverifiedOnly"] = contracts.Bool()
		props["limit"] = contracts.Int(1, 100)
		props["cursor"] = contracts.Str(1, 500)
		props["sort"] = contracts.Enum("time", "tokens", "sequence")
	case "get":
		required = append(required, "id")
		props["id"] = contracts.Str(36, 36)
	case "options":
		required = append(required, "field")
		props["field"] = contracts.Enum("agent", "version", "model", "provider", "scene", "origin", "account", "department", "organization")
		props["keyword"] = contracts.Str(0, 120)
		props["selected"] = contracts.Str(0, 500)
	}
	return contracts.Object(props, required...)
}

func str(in contracts.Input, key string) string {
	v, _ := in[key].(string)
	return v
}

func timestamp(value time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: value, Valid: !value.IsZero()}
}

func query(ctx context.Context, core *governance.Core, permission, action string, in contracts.Input) (any, error) {
	p, err := identity.Current(ctx)
	if err != nil || p.Account.ID <= 0 || p.MachineCredentialID() != "" || !p.CanPermanent(permission) {
		return nil, contracts.Problem("forbidden")
	}
	wide := str(in, "scope") == "workspace"
	if wide && !p.HasTenantWideGrant(permission) {
		return nil, contracts.Problem("forbidden")
	}
	if core.Q == nil {
		return nil, contracts.Problem("unavailable")
	}
	zone, err := time.LoadLocation(str(in, "zone"))
	if err != nil || zone.String() == "Local" {
		return nil, contracts.Invalid("usage_timezone", "zone", "")
	}
	from, err := parseTime(str(in, "from"), zone)
	if err != nil {
		return nil, contracts.Invalid("format", "from", "YYYY-MM-DD / RFC 3339")
	}
	to, err := parseTime(str(in, "to"), zone)
	if err != nil {
		return nil, contracts.Invalid("format", "to", "YYYY-MM-DD / RFC 3339")
	}
	if !to.After(from) {
		return nil, contracts.Invalid("time_range_order", "to", "")
	}
	if to.Sub(from) > 732*24*time.Hour {
		return nil, contracts.Invalid("time_range_days", "to", "732")
	}
	var numeric struct {
		AccountID      int64 `json:"accountId"`
		OrganizationID int64 `json:"organizationId"`
		DepartmentID   int64 `json:"departmentId"`
		Offset         int32 `json:"offset"`
		Limit          int32 `json:"limit"`
		AgentOnly      bool  `json:"agentOnly"`
	}
	if err = contracts.Bind(in, &numeric); err != nil {
		return nil, err
	}
	q := dbgen.AIModelUsageBucketsParams{
		Tenant: p.TenantID, Account: p.Account.ID, Binding: p.IdentityBindingID, Organization: p.ActingOrganization.OrganizationID, Portal: p.ActingOrganization.Portal, TenantWide: wide,
		FromAt: timestamp(from), ToAt: timestamp(to), Zone: zone.String(), Grain: "day", GroupMode: "total", MaxRows: 1,
		AgentFilter: str(in, "agent"), VersionFilter: str(in, "agentVersion"), OriginFilter: str(in, "origin"),
		SceneFilter: str(in, "scene"), ModelFilter: str(in, "model"), ProviderFilter: str(in, "provider"),
		StatusFilter: str(in, "status"), UsageFilter: str(in, "usageStatus"), RunFilter: str(in, "runRef"),
		AccountFilter: numeric.AccountID, DepartmentFilter: numeric.DepartmentID, OrganizationFilter: numeric.OrganizationID, AgentOnly: numeric.AgentOnly,
	}
	switch action {
	case "summary":
		current, err := total(ctx, core.Q, q)
		if err != nil {
			return nil, err
		}
		prior := q
		prior.ToAt, prior.FromAt = q.FromAt, timestamp(from.Add(-to.Sub(from)))
		previous, err := total(ctx, core.Q, prior)
		if err != nil {
			return nil, err
		}
		result := map[string]any{"current": current, "previous": previous, "workspaceAvailable": p.HasTenantWideGrant(permission)}
		if q.OrganizationFilter == 0 && q.ProviderFilter == "" && q.SceneFilter == "" && q.StatusFilter == "" && q.RunFilter == "" && q.UsageFilter == "" {
			legacy, err := core.Q.AIModelUsageLegacy(ctx, dbgen.AIModelUsageLegacyParams{
				Tenant: q.Tenant, TenantWide: q.TenantWide, Account: q.Account, Binding: q.Binding, Organization: q.Organization, Portal: q.Portal, FromAt: q.FromAt, ToAt: q.ToAt,
				AgentFilter: q.AgentFilter, AgentOnly: q.AgentOnly, VersionFilter: q.VersionFilter, OriginFilter: q.OriginFilter, ModelFilter: q.ModelFilter, AccountFilter: q.AccountFilter, DepartmentFilter: q.DepartmentFilter,
			})
			if err != nil {
				return nil, err
			}
			result["legacy"] = map[string]any{"runs": legacy.Runs, "inputTokens": legacy.InputTokens, "outputTokens": legacy.OutputTokens}
		}
		return result, nil
	case "series":
		if grain := str(in, "grain"); grain != "" {
			q.Grain = grain
		}
		buckets, err := timeBuckets(from, to, zone, q.Grain)
		if err != nil {
			return nil, err
		}
		q.GroupMode, q.MaxRows = "time", 500
		rows, err := core.Q.AIModelUsageBuckets(ctx, q)
		if err != nil {
			return nil, err
		}
		byStart := make(map[int64]dbgen.AIModelUsageBucketsRow, len(rows))
		for _, row := range rows {
			byStart[row.Bucket.Time.Unix()] = row
		}
		items := make([]map[string]any, 0, len(buckets))
		for i, start := range buckets {
			row := byStart[start.Unix()]
			row.Bucket = timestamp(start)
			entry := bucketOutput(row)
			bucketEnd := to
			if i+1 < len(buckets) {
				bucketEnd = buckets[i+1]
			}
			bucketStart := start
			if from.After(start) {
				bucketStart = from
			}
			entry["bucketStart"], entry["bucketEnd"] = bucketStart.UTC().Format(time.RFC3339Nano), bucketEnd.UTC().Format(time.RFC3339Nano)
			items = append(items, entry)
		}
		return map[string]any{"items": items}, nil
	case "breakdown":
		q.GroupMode = str(in, "group")
		if q.GroupMode == "" {
			q.GroupMode = "agent"
		}
		q.MaxRows, q.OffsetRows = numeric.Limit, numeric.Offset
		if q.MaxRows == 0 {
			q.MaxRows = 50
		}
		if q.GroupMode == "agent" || q.GroupMode == "version" {
			q.AgentOnly = true
		}
		limit := q.MaxRows
		q.MaxRows++
		rows, err := core.Q.AIModelUsageBuckets(ctx, q)
		if err != nil {
			return nil, err
		}
		more := len(rows) > int(limit)
		if more {
			rows = rows[:limit]
		}
		priorTotals := map[[2]string]int64{}
		if q.GroupMode == "agent" || q.GroupMode == "version" {
			prior := q
			prior.ToAt, prior.FromAt = q.FromAt, timestamp(from.Add(-to.Sub(from)))
			prior.MaxRows, prior.OffsetRows = 1000, 0
			previous, err := core.Q.AIModelUsageBuckets(ctx, prior)
			if err != nil {
				return nil, err
			}
			for _, item := range previous {
				priorTotals[[2]string{item.Dimension, item.Version}] = item.TotalTokens
			}
		}
		var names usageNames
		attribute := q.GroupMode == "run" || q.GroupMode == "agent" || q.GroupMode == "version"
		if attribute && len(rows) > 0 {
			names = loadNames(ctx, core, p)
		}
		items := make([]map[string]any, 0, len(rows))
		for _, row := range rows {
			item := bucketOutput(row)
			if attribute {
				names.bucket(item, row, q.GroupMode)
			}
			if previous, ok := priorTotals[[2]string{row.Dimension, row.Version}]; ok {
				item["previousTotal"] = previous
			}
			items = append(items, item)
		}
		return map[string]any{"items": items, "hasMore": more}, nil
	case "options":
		field := str(in, "field")
		if field == "agent" {
			return agentOptions(ctx, core, p, q, in)
		}
		items, err := core.Q.AIModelUsageOptions(ctx, dbgen.AIModelUsageOptionsParams{
			FieldName: field, Keyword: str(in, "keyword"), SelectedValue: str(in, "selected"), Tenant: q.Tenant, TenantWide: q.TenantWide, Account: q.Account,
			Binding: q.Binding, Organization: q.Organization, Portal: q.Portal, FromAt: q.FromAt, ToAt: q.ToAt, AgentFilter: q.AgentFilter,
		})
		if err != nil {
			return nil, err
		}
		data := make([]map[string]any, 0, len(items))
		for _, item := range items {
			data = append(data, map[string]any{"value": item.Value, "label": item.Label})
		}
		return map[string]any{"items": data}, nil
	default:
		return rowsQuery(ctx, core, p, q, action, in, numeric.Limit)
	}
}

func parseTime(value string, zone *time.Location) (time.Time, error) {
	if len(value) == 10 {
		return time.ParseInLocation(time.DateOnly, value, zone)
	}
	return time.Parse(time.RFC3339Nano, value)
}

func timeBuckets(from, to time.Time, zone *time.Location, grain string) ([]time.Time, error) {
	x := from.In(zone)
	start := time.Date(x.Year(), x.Month(), x.Day(), 0, 0, 0, 0, zone)
	step := func(t time.Time) time.Time { return t.AddDate(0, 0, 1) }
	switch grain {
	case "hour":
		start = x.Add(-time.Duration(x.Minute())*time.Minute - time.Duration(x.Second())*time.Second - time.Duration(x.Nanosecond()))
		step = func(t time.Time) time.Time { return t.Add(time.Hour) }
	case "week":
		start = start.AddDate(0, 0, -((int(start.Weekday()) + 6) % 7))
		step = func(t time.Time) time.Time { return t.AddDate(0, 0, 7) }
	case "month":
		start = start.AddDate(0, 0, 1-start.Day())
		step = func(t time.Time) time.Time { return t.AddDate(0, 1, 0) }
	}
	result := []time.Time{}
	for x := start; x.Before(to); x = step(x) {
		result = append(result, x)
		if len(result) > 500 {
			return nil, contracts.Invalid("usage_bucket_limit", "grain", "500")
		}
	}
	return result, nil
}

func total(ctx context.Context, q *dbgen.Queries, arg dbgen.AIModelUsageBucketsParams) (map[string]any, error) {
	rows, err := q.AIModelUsageBuckets(ctx, arg)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return bucketOutput(dbgen.AIModelUsageBucketsRow{Bucket: arg.FromAt}), nil
	}
	return bucketOutput(rows[0]), nil
}

func bucketOutput(row dbgen.AIModelUsageBucketsRow) map[string]any {
	out := map[string]any{"bucket": row.Bucket.Time.UTC().Format(time.RFC3339Nano), "dimension": row.Dimension, "version": row.Version,
		"runs": row.Runs, "requests": row.Requests, "measured": row.Measured, "inputMeasured": row.InputMeasured, "outputMeasured": row.OutputMeasured, "reported": row.Reported, "failures": row.Failures,
		"inputTokens": row.InputTokens, "outputTokens": row.OutputTokens, "totalTokens": row.TotalTokens, "failedTokens": row.FailedTokens,
		"averageRunTokens": row.AverageRunTokens, "p95RunTokens": row.P95RunTokens, "measuredRuns": row.MeasuredRuns}
	out["cacheMeasuredRequests"] = row.CacheMeasuredRequests
	if row.CacheMeasuredRequests > 0 {
		out["cachedTokens"] = row.CachedTokens
		out["uncachedTokens"] = row.CacheInputTokens - row.CachedTokens
		if row.CacheInputTokens > 0 {
			out["cacheRate"] = float64(row.CachedTokens) / float64(row.CacheInputTokens)
		}
	}
	if row.Dimension != "" && row.FirstAt.Valid {
		out["firstAt"] = row.FirstAt.Time.UTC().Format(time.RFC3339Nano)
		out["runAgent"], out["runVersion"], out["runOrigin"], out["runScene"], out["runModel"], out["outcomes"] = row.RunAgent, row.RunVersion, row.RunOrigin, row.RunScene, row.RunModel, row.Outcomes
		if row.FinishedAt.Valid {
			out["finishedAt"] = row.FinishedAt.Time.UTC().Format(time.RFC3339Nano)
		}
	}
	if row.LastAt.Valid {
		out["lastAt"] = row.LastAt.Time.UTC().Format(time.RFC3339Nano)
	}
	return out
}

type rowCursor struct {
	At     time.Time
	ID     string
	Tokens int64
}

func rowsQuery(ctx context.Context, core *governance.Core, principal *identity.Principal, filter dbgen.AIModelUsageBucketsParams, action string, in contracts.Input, limit int32) (any, error) {
	p := dbgen.AIModelUsageRowsParams{
		Tenant: filter.Tenant, TenantWide: filter.TenantWide, Account: filter.Account, Binding: filter.Binding, Organization: filter.Organization, Portal: filter.Portal, FromAt: filter.FromAt, ToAt: filter.ToAt,
		AgentFilter: filter.AgentFilter, AgentOnly: filter.AgentOnly, VersionFilter: filter.VersionFilter, OriginFilter: filter.OriginFilter,
		ModelFilter: filter.ModelFilter, ProviderFilter: filter.ProviderFilter, StatusFilter: filter.StatusFilter, SceneFilter: filter.SceneFilter,
		DepartmentFilter: filter.DepartmentFilter, OrganizationFilter: filter.OrganizationFilter, AccountFilter: filter.AccountFilter, UsageFilter: filter.UsageFilter, RunFilter: filter.RunFilter,
		SortOrder: str(in, "sort"),
	}
	if limit == 0 {
		limit = 30
	}
	switch action {
	case "get":
		if err := p.RequestFilter.Scan(str(in, "id")); err != nil || !p.RequestFilter.Valid {
			return nil, contracts.Invalid("format", "id", "UUID")
		}
		p.MaxRows = 1
	case "export":
		p.MaxRows = maxExport + 1
	default:
		p.MaxRows = limit + 1
		if encoded := str(in, "cursor"); encoded != "" {
			raw, err := base64.RawURLEncoding.DecodeString(encoded)
			var cursor rowCursor
			if err != nil || json.Unmarshal(raw, &cursor) != nil || p.CursorID.Scan(cursor.ID) != nil || !p.CursorID.Valid || cursor.At.IsZero() {
				return nil, contracts.Invalid("invalid_format", "cursor", "")
			}
			p.CursorAt, p.CursorTokens = timestamp(cursor.At), cursor.Tokens
		}
	}
	var names usageNames
	if unverified, _ := in["unverifiedOnly"].(bool); unverified {
		names = loadNames(ctx, core, principal)
		if names.err != nil {
			return nil, governance.PublicError(names.err)
		}
		if names.status == "restricted" {
			return nil, contracts.Problem("forbidden")
		}
		p.UnverifiedOnly = true
		p.ExcludedAgentRefs = names.excludedRefs()
	}
	rows, err := core.Q.AIModelUsageRows(ctx, p)
	if err != nil {
		return nil, err
	}
	if len(rows) > 0 && !p.UnverifiedOnly {
		names = loadNames(ctx, core, principal)
	}
	if action == "get" {
		if len(rows) == 0 {
			return nil, contracts.Problem("not_found")
		}
		row := rows[0]
		out := names.rowOutput(row)
		if row.AccountID == filter.Account && row.IdentityBindingID == filter.Binding && row.OrganizationID == filter.Organization && row.Portal == filter.Portal {
			if row.SessionRef != "" {
				out["sessionRef"] = row.SessionRef
			}
			meta, _ := gateway.CurrentInvocation(ctx)
			if meta.Origin == contracts.OriginHumanUI && row.DepartmentID == principal.Account.DepartmentID && principal.Can("assistant:use") {
				if err := addExchange(ctx, core, principal, row, out); err != nil {
					return nil, err
				}
			}
		}
		return out, nil
	}
	if action == "export" {
		if len(rows) > maxExport {
			return nil, contracts.Problem("ai_usage_export_too_large")
		}
		zone, _ := time.LoadLocation(filter.Zone)
		return names.exportRows(rows, zone)
	}
	out := map[string]any{}
	if len(rows) > int(limit) {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		cursor := rowCursor{At: last.StartedAt.Time, ID: last.ID.String()}
		if p.SortOrder == "tokens" {
			cursor.Tokens = -1
			if last.TotalTokens.Valid {
				cursor.Tokens = last.TotalTokens.Int64
			}
		}
		raw, err := json.Marshal(cursor)
		if err != nil {
			return nil, err
		}
		out["nextCursor"] = base64.RawURLEncoding.EncodeToString(raw)
	}
	items := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		items = append(items, names.rowOutput(row))
	}
	out["items"] = items
	return out, nil
}

func addExchange(ctx context.Context, core *governance.Core, p *identity.Principal, row dbgen.AiModelUsage, out map[string]any) error {
	if row.SessionRef != "" {
		// Deleting a conversation keeps accounting data, but must revoke access
		// to its messages even before the encrypted files expire.
		rows, err := core.Q.AIListConversations(ctx, dbgen.AIListConversationsParams{
			TenantID: p.TenantID, AccountID: p.Account.ID, SessionID: row.SessionRef, MaxRows: 1,
			DepartmentID: p.Account.DepartmentID, BindingID: p.IdentityBindingID, SubjectID: p.SubjectID,
			OrganizationID: p.ActingOrganization.OrganizationID, Portal: p.ActingOrganization.Portal,
		})
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			delete(out, "sessionRef")
			out["traceStatus"] = "missing"
			return nil
		}
	}
	value, status, err := loadExchange(core, row)
	if err != nil {
		slog.Error("AI exchange read failed", "request_id", row.ID.String())
		out["traceStatus"] = "error"
		return nil
	}
	out["traceStatus"] = status
	if value != nil {
		out["trace"] = value
	}
	return nil
}

func (n usageNames) rowOutput(row dbgen.AiModelUsage) map[string]any {
	status := "unknown"
	known := 0
	counts := map[string]pgtype.Int8{"inputTokens": row.InputTokens, "outputTokens": row.OutputTokens, "totalTokens": row.TotalTokens}
	for _, count := range counts {
		if count.Valid {
			known++
		}
	}
	if known == 3 {
		status = "reported"
	} else if known > 0 {
		status = "partial"
	}
	counts["cachedTokens"], counts["reasoningTokens"] = row.CachedTokens, row.ReasoningTokens
	out := map[string]any{"id": row.ID.String(), "agent": row.Agent, "version": row.AgentVersion, "origin": row.Origin, "scene": row.Scene,
		"runRef": row.RunRef, "invocationId": row.InvocationID, "provider": row.Provider, "model": row.Model, "modelConfiguration": row.ModelConfiguration,
		"startedAt": row.StartedAt.Time.UTC().Format(time.RFC3339Nano), "status": row.Status, "usageStatus": status}
	n.project(out, row.Agent, row.AgentVersion, row.Origin, row.AgentSource)
	if row.AgentSource != "" {
		out["agentSource"] = row.AgentSource
	}
	if row.Purpose != "" {
		out["purpose"] = row.Purpose
	}
	for key, count := range counts {
		if count.Valid {
			out[key] = count.Int64
		}
	}
	if row.FinishedAt.Valid {
		out["finishedAt"] = row.FinishedAt.Time.UTC().Format(time.RFC3339Nano)
		out["durationMs"] = max(int64(0), row.FinishedAt.Time.Sub(row.StartedAt.Time).Milliseconds())
	}
	if row.HttpStatus.Valid {
		out["httpStatus"] = row.HttpStatus.Int32
	}
	return out
}

func (n usageNames) exportRows(rows []dbgen.AiModelUsage, zone *time.Location) (map[string]any, error) {
	keys := []string{"id", "startedAt", "finishedAt", "agent", "version", "origin", "scene", "runRef", "invocationId", "provider", "model", "status", "usageStatus", "inputTokens", "outputTokens", "totalTokens", "cachedTokens", "reasoningTokens", "durationMs", "httpStatus"}
	var buffer bytes.Buffer
	writer := csv.NewWriter(&buffer)
	if err := writer.Write(keys); err != nil {
		return nil, err
	}
	for _, row := range rows {
		item := n.rowOutput(row)
		item["startedAt"] = row.StartedAt.Time.In(zone).Format(time.RFC3339Nano)
		if row.FinishedAt.Valid {
			item["finishedAt"] = row.FinishedAt.Time.In(zone).Format(time.RFC3339Nano)
		}
		line := make([]string, len(keys))
		for i, key := range keys {
			switch value := item[key].(type) {
			case string:
				line[i] = value
				trimmed := strings.TrimLeft(value, " \t\r\n")
				if len(trimmed) > 0 && slices.Contains([]byte{'=', '+', '-', '@'}, trimmed[0]) {
					line[i] = "'" + value
				}
			case int64:
				line[i] = strconv.FormatInt(value, 10)
			case int32:
				line[i] = strconv.Itoa(int(value))
			}
		}
		if err := writer.Write(line); err != nil {
			return nil, err
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, err
	}
	return map[string]any{"csv": buffer.String(), "rows": len(rows)}, nil
}
