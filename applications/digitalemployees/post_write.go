package digitalemployees

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	db "horizon/internal/repository/dbgen/digitalemployeedb"
)

type postCommand struct {
	PostConfig
	ID, Revision                                                           int64
	Trigger, Sample, EventKey, ObjectRef, ObservedAt, Action, Review, Note string
}

func (m *Module) writePost(ctx context.Context, tx pgx.Tx, d contracts.Definition, in contracts.Input) (contracts.Output, error) {
	p, err := trialPrincipal(ctx, d.Name)
	if err != nil {
		return contracts.Output{}, err
	}
	var cmd postCommand
	if err = contracts.Bind(in, &cmd); err != nil {
		return contracts.Output{}, err
	}
	for _, key := range d.Input.Required {
		if s, ok := in[key].(string); ok && strings.TrimSpace(s) == "" {
			return contracts.Output{}, contracts.Invalid("required", key, "")
		}
	}
	q := db.New(tx)
	id := cmd.ID
	duplicate := false
	switch d.Name {
	case advance:
		err = m.advanceRun(ctx, tx, p.TenantID, cmd)
	case prefix + "draft.review":
		if !p.Can(prefix + "task.complete") {
			return contracts.Output{}, contracts.Problem("forbidden")
		}
		id, err = q.ReviewDraft(ctx, db.ReviewDraftParams{TenantID: p.TenantID, RunID: cmd.ID, Review: cmd.Review, Note: cmd.Note, Actor: p.Account.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			err = contracts.Problem("conflict")
		}
	case prefix + "run.start":
		if !p.Can("assistant:use") {
			return contracts.Output{}, contracts.Problem("forbidden")
		}
		id, duplicate, err = submitRun(ctx, q, p, cmd)
	default:
		id, err = configurePost(ctx, tx, p, d.Name, cmd)
	}
	if err != nil {
		return contracts.Output{}, publicError(err)
	}
	event := d.SuccessEvents[0]
	if duplicate {
		event = d.SuccessEvents[1]
	}
	return contracts.Output{Data: map[string]any{"id": id}, Events: []contracts.Event{{Type: event, AggregateType: d.Entity, AggregateID: strconv.FormatInt(id, 10), Payload: map[string]any{"id": id}}}}, nil
}

func validatePost(c PostConfig) error {
	if len(c.Agents) == 0 || c.Mode == "multi" && len(c.Agents) < 2 {
		return contracts.Invalid("minItems", "agents", "")
	}
	for i, ref := range c.Agents {
		if slices.Contains(c.Agents[:i], ref) {
			return contracts.Invalid("duplicate", "agents", "")
		}
	}
	if slices.Contains(c.Triggers, "interval") && c.IntervalMinutes == 0 {
		return contracts.Invalid("required", "intervalMinutes", "")
	}
	if slices.Contains(c.Triggers, "review") && c.ReviewMinutes == 0 {
		return contracts.Invalid("required", "reviewMinutes", "")
	}
	return nil
}

func configurePost(ctx context.Context, tx pgx.Tx, p *identity.Principal, name string, c postCommand) (int64, error) {
	q := db.New(tx)
	tenant := p.TenantID
	var post db.DigitalEmployeePost
	var err error
	if c.ID != 0 {
		post, err = q.LockPost(ctx, db.LockPostParams{TenantID: tenant, ID: c.ID})
		if err != nil {
			return 0, err
		}
	}
	if c.Revision != post.Revision {
		return 0, contracts.Problem("conflict")
	}
	update := db.ChangePostParams{TenantID: tenant, ID: c.ID, Config: post.Config, Agents: post.Agents}
	switch name {
	case prefix + "post.save":
		if err = validatePost(c.PostConfig); err != nil {
			return 0, err
		}
		refs, err := resolvePostAgents(ctx, dbgen.New(tx), tenant, c.PostConfig)
		if err != nil {
			return 0, err
		}
		if update.Config, err = json.Marshal(c.PostConfig); err != nil {
			return 0, err
		}
		if update.Agents, err = json.Marshal(refs); err != nil {
			return 0, err
		}
		if c.ID == 0 {
			return q.CreatePost(ctx, db.CreatePostParams{TenantID: tenant, Config: update.Config, Agents: update.Agents})
		}
	case prefix + "post.enable":
		if post.Enabled {
			return 0, contracts.Problem("conflict")
		}
		if !p.Can("assistant:use") || !p.Can(prefix+"run.start") {
			return 0, contracts.Problem("forbidden")
		}
		var config PostConfig
		if err = json.Unmarshal(post.Config, &config); err != nil {
			return 0, err
		}
		if _, err = resolvePostAgents(ctx, dbgen.New(tx), tenant, config); err != nil {
			return 0, err
		}
		update.Enabled, update.ActorID, update.BindingID = true, p.Account.ID, p.IdentityBindingID
	case prefix + "post.pause":
		if !post.Enabled {
			return 0, contracts.Problem("conflict")
		}
	default:
		return 0, contracts.Problem("not_found")
	}
	if !update.Enabled {
		if err = q.EndSchedules(ctx, db.EndSchedulesParams{TenantID: tenant, PostID: c.ID}); err != nil {
			return 0, err
		}
	}
	return c.ID, q.ChangePost(ctx, update)
}

func dueAfter(at time.Time, minutes int64) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: at.Add(time.Duration(minutes) * time.Minute), Valid: true}
}

func submitRun(ctx context.Context, q *db.Queries, p *identity.Principal, c postCommand) (int64, bool, error) {
	post, err := q.LockPost(ctx, db.LockPostParams{TenantID: p.TenantID, ID: c.ID})
	if err != nil {
		return 0, false, err
	}
	if post.Revision != c.Revision || !post.Enabled && c.Trigger != "test" {
		return 0, false, contracts.Problem("conflict")
	}
	var cfg PostConfig
	if err = json.Unmarshal(post.Config, &cfg); err != nil {
		return 0, false, err
	}
	if _, err = assess(cfg.Source, c.Sample); err != nil {
		return 0, false, contracts.Invalid("enum", "sample", "")
	}
	job := db.CreateRunParams{TenantID: p.TenantID, PostID: post.ID, Revision: post.Revision, Config: post.Config, Agents: post.Agents, ActorID: post.ActorID, BindingID: post.BindingID, TriggerKind: c.Trigger, Sample: c.Sample, State: "queued"}
	switch c.Trigger {
	case "test":
		job.ActorID, job.BindingID = p.Account.ID, p.IdentityBindingID
		job.Reason = "人工发起合成样本试跑 · " + c.Sample
	case "manual":
		if !slices.Contains(cfg.Triggers, "manual") {
			return 0, false, contracts.Problem("conflict")
		}
		job.Reason = "按需执行岗位职责 · " + c.Sample
	case "event":
		if !slices.Contains(cfg.Triggers, "event") && !slices.Contains(cfg.Triggers, "interval") && !slices.Contains(cfg.Triggers, "review") {
			return 0, false, contracts.Problem("conflict")
		}
		if strings.TrimSpace(c.EventKey) == "" {
			return 0, false, contracts.Invalid("required", "eventKey", "")
		}
		if strings.TrimSpace(c.ObjectRef) == "" {
			return 0, false, contracts.Invalid("required", "objectRef", "")
		}
		at, err := time.Parse(time.RFC3339Nano, c.ObservedAt)
		if err != nil {
			return 0, false, contracts.Invalid("format", "observedAt", "")
		}
		at = at.Truncate(time.Microsecond)
		job.ObservedAt, job.EventKey, job.ObjectRef = pgtype.Timestamptz{Time: at, Valid: true}, c.EventKey, c.ObjectRef
		existing, err := q.RunForEvent(ctx, db.RunForEventParams{TenantID: p.TenantID, PostID: c.ID, EventKey: c.EventKey})
		if err == nil {
			if existing.Sample != c.Sample || existing.ObjectRef != c.ObjectRef || !existing.ObservedAt.Time.Equal(at) || existing.Revision != c.Revision {
				return 0, false, contracts.Problem("conflict")
			}
			return existing.ID, true, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return 0, false, err
		}
		prev, err := q.LatestEvent(ctx, db.LatestEventParams{TenantID: p.TenantID, PostID: c.ID, Revision: c.Revision, ObjectRef: c.ObjectRef})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return 0, false, err
		}
		job.Reason = "收到合成事件 · " + c.ObjectRef + " · " + c.Sample + " · " + timestamp(job.ObservedAt)
		if err == nil && !at.After(prev.ObservedAt.Time) {
			job.State, job.Reason = "unchanged", "已存在相同或更新的观察 · "+c.Sample
		} else {
			if err = q.SupersedeEvent(ctx, db.SupersedeEventParams{TenantID: p.TenantID, PostID: c.ID, Revision: c.Revision, ObjectRef: c.ObjectRef}); err != nil {
				return 0, false, err
			}
			if slices.Contains(cfg.Triggers, "interval") {
				job.NextScanAt = dueAfter(time.Now(), cfg.IntervalMinutes)
			}
			if slices.Contains(cfg.Triggers, "review") && c.Sample != "F03" {
				job.ReviewAt = dueAfter(at, cfg.ReviewMinutes)
			}
			if !slices.Contains(cfg.Triggers, "event") {
				job.State = "unchanged"
				job.Reason += " · 仅登记快照"
			}
		}
	}
	id, err := q.CreateRun(ctx, job)
	return id, false, err
}
