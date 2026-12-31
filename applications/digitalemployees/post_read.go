package digitalemployees

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	db "horizon/internal/repository/dbgen/digitalemployeedb"
)

type postQuery struct {
	Agents         []string
	ID             int64
	State, Keyword string
	Page, PageSize int32
}

func (m *Module) readPost(ctx context.Context, name string, in contracts.Input) (contracts.Output, error) {
	p, err := postPrincipal(ctx, name)
	if err != nil {
		return contracts.Output{}, err
	}
	f := postQuery{Page: 1, PageSize: 20}
	if name == prefix+"source.list" && in["page"] == nil && in["pageSize"] == nil {
		f.PageSize = 0
	}
	if err = contracts.Bind(in, &f); err != nil {
		return contracts.Output{}, err
	}
	result, err := m.queryPosts(ctx, p, name, f)
	if err != nil {
		return contracts.Output{}, publicError(err)
	}
	// Normalize nested structs for the Gateway's strict JSON schema validation.
	encoded, err := json.Marshal(result)
	if err != nil {
		return contracts.Output{}, err
	}
	var out contracts.Output
	err = json.Unmarshal(encoded, &out.Data)
	return out, err
}

func (m *Module) queryPosts(ctx context.Context, p *identity.Principal, name string, f postQuery) (map[string]any, error) {
	q := db.New(m.Pool)
	tenant := p.TenantID
	offset := (f.Page - 1) * f.PageSize
	switch name {
	case prefix + "source.list":
		if !p.Can(prefix + "agent.list") {
			return nil, contracts.Problem("forbidden")
		}
		return m.sourceList(ctx, tenant, f)
	case prefix + "agent.list":
		agents, err := agentCatalog(ctx, dbgen.New(m.Pool), tenant)
		if err != nil {
			return nil, err
		}
		items := []AgentRef{}
		for _, a := range agents {
			if strings.Contains(strings.ToLower(a.Name+" "+a.Ref), strings.ToLower(f.Keyword)) {
				items = append(items, a)
			}
		}
		return map[string]any{"items": items}, nil
	case prefix + "post.get":
		post, err := q.Post(ctx, db.PostParams{TenantID: tenant, ID: f.ID})
		if err != nil {
			return nil, err
		}
		var data map[string]any
		if err = json.Unmarshal(post.Config, &data); err != nil {
			return nil, err
		}
		delete(data, "sourceEntity")
		data["id"], data["revision"], data["enabled"] = post.ID, post.Revision, post.Enabled
		data["resolved"] = json.RawMessage(post.Agents)
		return data, nil
	case prefix + "post.list":
		total, err := q.PostCount(ctx, db.PostCountParams{TenantID: tenant, FilterState: f.State, Keyword: f.Keyword})
		if err != nil {
			return nil, err
		}
		rows, err := q.Posts(ctx, db.PostsParams{TenantID: tenant, FilterState: f.State, Keyword: f.Keyword, PageOffset: offset, PageSize: f.PageSize})
		if err != nil {
			return nil, err
		}
		items := []map[string]any{}
		for _, r := range rows {
			var c PostConfig
			if err = json.Unmarshal(r.Config, &c); err != nil {
				return nil, err
			}
			items = append(items, map[string]any{"id": r.ID, "revision": r.Revision, "enabled": r.Enabled, "name": c.Name, "role": c.Role, "source": c.Source, "mode": c.Mode, "triggers": c.Triggers, "agents": json.RawMessage(r.Agents)})
		}
		return map[string]any{"items": items, "total": total}, nil
	case prefix + "run.list":
		total, err := q.RunCount(ctx, db.RunCountParams{TenantID: tenant, FilterState: f.State, Keyword: f.Keyword})
		if err != nil {
			return nil, err
		}
		rows, err := q.Runs(ctx, db.RunsParams{TenantID: tenant, FilterState: f.State, Keyword: f.Keyword, PageSize: f.PageSize, PageOffset: offset})
		if err != nil {
			return nil, err
		}
		items := []map[string]any{}
		for _, r := range rows {
			item, err := runData(r.DigitalEmployeeRun, false)
			if err != nil {
				return nil, err
			}
			item["hasDraft"] = r.HasDraft
			items = append(items, item)
		}
		return map[string]any{"items": items, "total": total}, nil
	case prefix + "run.get":
		row, err := q.RunByID(ctx, db.RunByIDParams{TenantID: tenant, ID: f.ID})
		if err != nil {
			return nil, err
		}
		if err := m.checkRunAccess(ctx, p, row); err != nil {
			return nil, err
		}
		result, err := runData(row, true)
		if err != nil {
			return nil, err
		}
		draft, err := q.Draft(ctx, db.DraftParams{TenantID: tenant, RunID: f.ID})
		if err == nil {
			result["review"] = draft.Review
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		result["hasDraft"] = err == nil
		return result, nil
	case prefix + "draft.get":
		row, err := q.RunByID(ctx, db.RunByIDParams{TenantID: tenant, ID: f.ID})
		if err != nil {
			return nil, err
		}
		if err = m.checkRunAccess(ctx, p, row); err != nil {
			return nil, err
		}
		draft, err := q.Draft(ctx, db.DraftParams{TenantID: tenant, RunID: f.ID})
		if err != nil {
			return nil, err
		}
		return map[string]any{"id": draft.RunID, "content": draft.Content, "review": draft.Review, "note": draft.Note, "createdAt": timestamp(draft.CreatedAt)}, nil
	}
	return nil, contracts.Problem("not_found")
}

func runData(row db.DigitalEmployeeRun, detail bool) (map[string]any, error) {
	var c PostConfig
	var steps []AgentStep
	if err := json.Unmarshal(row.Config, &c); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(row.Steps, &steps); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	participants := []AgentRef{}
	for _, step := range steps {
		if !seen[step.Ref] {
			participants = append(participants, AgentRef{Ref: step.Ref, Name: step.Name})
			seen[step.Ref] = true
		}
	}
	var elapsed int64
	if row.StartedAt.Valid {
		end := row.UpdatedAt.Time
		if row.State == "running" {
			end = time.Now()
		}
		elapsed = max(0, end.Sub(row.StartedAt.Time).Milliseconds())
	}
	data := map[string]any{"id": row.ID, "postId": row.PostID, "revision": row.Revision, "name": c.Name, "role": c.Role, "trigger": row.TriggerKind, "state": row.State, "createdAt": timestamp(row.CreatedAt), "elapsedMs": elapsed, "agents": participants}
	if detail {
		data["mode"], data["planned"], data["goal"] = c.Mode, json.RawMessage(row.Agents), c.Goal
		data["reason"], data["steps"] = row.Reason, steps
		if row.Failure != "" {
			data["error"] = row.Failure
		}
	}
	return data, nil
}

func (m *Module) checkRunAccess(ctx context.Context, p *identity.Principal, row db.DigitalEmployeeRun) error {
	var c PostConfig
	if err := json.Unmarshal(row.Config, &c); err != nil {
		return err
	}
	if p.Account.ID != row.ActorID || p.IdentityBindingID != row.BindingID {
		return contracts.Problem("forbidden")
	}
	d, err := m.checkRunSource(ctx, row, c)
	if err != nil {
		return err
	}
	if row.ObservationDigest == "" && string(row.Steps) == "[]" {
		return nil
	}
	data, _, err := lookup(ctx, m.gw.Load(), d, c, row.ObjectRef, "", 0)
	if err != nil {
		return err
	}
	if emptyObservation(data, d) && row.State != "unchanged" {
		return contracts.Problem("forbidden")
	}
	return nil
}

// Work can outlive the deployment that queued it. Validate its actual
// producer before a new lookup, including delayed reviews and draft access.
// An obsolete subscription on a post must not disable unrelated valid events.
func (m *Module) checkRunSource(ctx context.Context, row db.DigitalEmployeeRun, c PostConfig) (contracts.Definition, error) {
	d, err := m.checkSources(ctx, dbgen.New(m.Pool), row.TenantID, c, false)
	if err != nil {
		return d, err
	}
	if d.Entity != c.SourceEntity {
		return d, contracts.Problem("conflict")
	}
	if row.EventKey == "" {
		return d, nil
	}
	v, err := db.New(m.Pool).SourceProducer(ctx, db.SourceProducerParams{
		TenantID: row.TenantID, EventID: row.EventKey, AggregateType: c.SourceEntity, AggregateID: row.ObjectRef,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return d, contracts.Problem("conflict")
	}
	if err != nil {
		return d, err
	}
	if !slices.Contains(c.Events, v.EventType) || !m.gw.Load().MatchesObjectEvent(d, v.EventType, v.Capability+"@"+v.CapabilityVersion) {
		return d, contracts.Problem("conflict")
	}
	return d, nil
}
