package digitalemployees

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	db "horizon/internal/repository/dbgen/digitalemployeedb"
)

type postQuery struct {
	ID, PostID, RunID                           int64
	State, Keyword, Question, Context, AgentRef string
	Page, PageSize                              int32
}

func (m *Module) readPost(ctx context.Context, name string, in contracts.Input) (contracts.Output, error) {
	p, err := trialPrincipal(ctx, name)
	if err != nil {
		return contracts.Output{}, err
	}
	f := postQuery{Page: 1, PageSize: 20}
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
	case prefix + "agent.list":
		agents, aiva, err := agentCatalog(ctx, dbgen.New(m.Pool), tenant)
		if err != nil {
			return nil, err
		}
		items := []AgentRef{}
		for _, a := range agents {
			if strings.Contains(strings.ToLower(a.Name+" "+a.Ref), strings.ToLower(f.Keyword)) {
				items = append(items, a)
			}
		}
		result := map[string]any{"items": items}
		if aiva != nil {
			result["aiva"] = aiva
		}
		return result, nil
	case prefix + "post.get":
		post, err := q.Post(ctx, db.PostParams{TenantID: tenant, ID: f.ID})
		if err != nil {
			return nil, err
		}
		var data map[string]any
		if err = json.Unmarshal(post.Config, &data); err != nil {
			return nil, err
		}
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
		draft, err := q.Draft(ctx, db.DraftParams{TenantID: tenant, RunID: f.ID})
		if err != nil {
			return nil, err
		}
		return map[string]any{"id": draft.RunID, "content": draft.Content, "review": draft.Review, "note": draft.Note, "createdAt": timestamp(draft.CreatedAt)}, nil
	case prefix + "aiva.ask":
		if !p.Can("assistant:use") || !p.Can(prefix+"agent.list") {
			return nil, contracts.Problem("forbidden")
		}
		if strings.TrimSpace(f.Question) == "" {
			return nil, contracts.Invalid("required", "question", "")
		}
		data := map[string]any{"form": f.Context}
		if f.PostID != 0 {
			if !p.Can(prefix + "post.get") {
				return nil, contracts.Problem("forbidden")
			}
			post, err := q.Post(ctx, db.PostParams{TenantID: tenant, ID: f.PostID})
			if err != nil {
				return nil, err
			}
			data["post"] = json.RawMessage(post.Config)
		}
		if f.RunID != 0 {
			if !p.Can(prefix + "run.get") {
				return nil, contracts.Problem("forbidden")
			}
			row, err := q.RunByID(ctx, db.RunByIDParams{TenantID: tenant, ID: f.RunID})
			if err != nil {
				return nil, err
			}
			if f.PostID != 0 && row.PostID != f.PostID {
				return nil, contracts.Problem("conflict")
			}
			// A previous run must be interpreted against its frozen role and
			// team even if a newer version of the post has since been saved.
			data["post"] = json.RawMessage(row.Config)
			data["run"], err = runData(row, true)
			if err != nil {
				return nil, err
			}
			data["focus"] = f.AgentRef
		}
		raw, err := json.Marshal(data)
		if err != nil {
			return nil, err
		}
		return askAiva(ctx, m.ai.Load(), f.Question, string(raw))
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
