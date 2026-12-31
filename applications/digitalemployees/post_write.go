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
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	db "horizon/internal/repository/dbgen/digitalemployeedb"
)

type postCommand struct {
	PostConfig
	ID, Revision                  int64
	Trigger, Action, Review, Note string
	Enable                        bool
}

func (m *Module) writePost(ctx context.Context, tx pgx.Tx, d contracts.Definition, in contracts.Input) (contracts.Output, error) {
	p, err := postPrincipal(ctx, d.Name)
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

	switch d.Name {
	case advance:
		err = m.advanceRun(ctx, tx, p.TenantID, cmd)
	case prefix + "task.complete":
		id, err = q.ReviewDraft(ctx, db.ReviewDraftParams{TenantID: p.TenantID, RunID: cmd.ID, Review: cmd.Review, Note: cmd.Note, Actor: p.Account.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			err = contracts.Problem("conflict")
		}
	case prefix + "run.start":
		if !canDelegate(p) {
			return contracts.Output{}, contracts.Problem("forbidden")
		}
		id, err = submitRun(ctx, q, p, cmd)
	default:
		id, err = m.configurePost(ctx, tx, p, d.Name, cmd)
	}
	if err != nil {
		return contracts.Output{}, publicError(err)
	}

	ev := func(typ string) contracts.Event {
		return contracts.Event{Type: typ, AggregateType: d.Entity, AggregateID: strconv.FormatInt(id, 10), Payload: map[string]any{"id": id}}
	}
	out := contracts.Output{Data: map[string]any{"id": id}, Events: []contracts.Event{ev(d.SuccessEvents[0])}}
	if d.Name == prefix+"post.create" {
		rev := int64(1)
		if cmd.Enable {
			rev++
			out.Events = append(out.Events, ev(d.SuccessEvents[1]))
		}
		out.Data = map[string]any{"id": id, "revision": rev, "name": cmd.Name, "source": cmd.Source, "enabled": cmd.Enable, "events": cmd.Events, "allow": cmd.Allow, "deny": cmd.Deny}
	}
	return out, nil
}

// Keep both existing approval grants. Check the source before entering the
// write transaction, then reauthorize the exact parent on the atomic action.
func (m *Module) review(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, err := postPrincipal(ctx, prefix+"draft.review")
	if err != nil {
		return contracts.Output{}, err
	}
	if !p.Can(prefix + "task.complete") {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	var cmd postCommand
	if err = contracts.Bind(in, &cmd); err != nil {
		return contracts.Output{}, err
	}
	row, err := db.New(m.Pool).RunByID(ctx, db.RunByIDParams{TenantID: p.TenantID, ID: cmd.ID})
	if err != nil {
		return contracts.Output{}, publicError(err)
	}
	if err = m.checkRunAccess(ctx, p, row); err != nil {
		return contracts.Output{}, err
	}
	result, err := m.gw.Load().Invoke(ctx, gateway.Request{Name: prefix + "task.complete", Version: version, Input: in, IdempotencyKey: gateway.ChildKey(ctx, "complete")})
	if err != nil {
		return contracts.Output{}, err
	}
	if result.Status != contracts.StatusSucceeded {
		return contracts.Output{}, result.Problem()
	}
	return contracts.Output{Data: result.Data, Events: []contracts.Event{{Type: prefix + "draft.reviewed", AggregateType: draftEntity, AggregateID: strconv.FormatInt(cmd.ID, 10), Payload: map[string]any{"id": cmd.ID}}}}, nil
}

func validatePost(c PostConfig) error {
	if slices.Contains(c.Triggers, "event") != (len(c.Events) > 0) {
		return contracts.Invalid("enum", "events", "")
	}
	if slices.Contains(c.Triggers, "review") && len(c.Events) == 0 && !slices.Contains(c.Triggers, "interval") {
		return contracts.Invalid("enum", "triggers", "")
	}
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

func (m *Module) configurePost(ctx context.Context, tx pgx.Tx, p *identity.Principal, name string, c postCommand) (int64, error) {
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
	case prefix + "post.remove":
		if err = q.RemoveDrafts(ctx, db.RemoveDraftsParams{TenantID: tenant, PostID: c.ID}); err != nil {
			return 0, err
		}
		if err = q.RemoveRuns(ctx, db.RemoveRunsParams{TenantID: tenant, PostID: c.ID}); err != nil {
			return 0, err
		}
		return c.ID, q.RemovePost(ctx, db.RemovePostParams{TenantID: tenant, ID: c.ID})
	case prefix + "post.create", prefix + "post.save":
		if err = validatePost(c.PostConfig); err != nil {
			return 0, err
		}
		src, err := m.checkSources(ctx, dbgen.New(tx), tenant, c.PostConfig, true)
		if err != nil {
			return 0, err
		}
		c.SourceEntity = src.Entity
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
			if c.Enable {
				if err = checkDelegation(ctx, 0, c.PostConfig); err != nil {
					return 0, err
				}
			}
			id, err := q.CreatePost(ctx, db.CreatePostParams{TenantID: tenant, Config: update.Config, Agents: update.Agents})
			if err != nil || !c.Enable {
				return id, err
			}
			if !p.CanPermanent(prefix+"post.enable") || !canDelegate(p) {
				return 0, contracts.Problem("forbidden")
			}
			c.ID, update.ID = id, id
			delegate(&update, p, c.PostConfig)
		}
	case prefix + "post.enable":
		if post.Enabled {
			return 0, contracts.Problem("conflict")
		}
		if !p.CanPermanent(prefix+"post.enable") || !canDelegate(p) {
			return 0, contracts.Problem("forbidden")
		}
		var config PostConfig
		if err = json.Unmarshal(post.Config, &config); err != nil {
			return 0, err
		}
		if _, err = resolvePostAgents(ctx, dbgen.New(tx), tenant, config); err != nil {
			return 0, err
		}
		if _, err = m.checkSources(ctx, dbgen.New(tx), tenant, config, true); err != nil {
			return 0, err
		}
		if err = checkDelegation(ctx, c.ID, config); err != nil {
			return 0, err
		}
		delegate(&update, p, config)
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

// Background work is bound to an account and work identity. A scoped machine
// credential cannot be replayed as an unrestricted account delegation.
func canDelegate(p *identity.Principal) bool {
	return p.MachineCredentialID() == "" && p.AgentDelegationID() == "" && p.CanPermanent("assistant:use") && p.CanPermanent(prefix+"run.start")
}

// A running post can delegate to another post, but cannot use it to acquire
// a tool, version or parameter range outside the invoking member's grant.
// Compare the locked target configuration, never a model-supplied summary.
func checkDelegation(ctx context.Context, id int64, target PostConfig) error {
	scope, delegated := ctx.Value(postScopeKey{}).(postScope)
	if !delegated {
		return nil
	}
	if slices.Contains(scope.path, id) {
		return contracts.Problem("conflict")
	}
	for _, ref := range target.Allow {
		if !target.permits(ref) {
			continue
		}
		fixed := target.Constraints[ref]
		if ref == target.Source {
			fixed = target.Parameters
		}
		if d, ok := scope.tools[ref]; !ok || !scope.config.permitsInput(d, fixed) {
			return contracts.Problem("forbidden")
		}
	}
	return nil
}

func delegate(update *db.ChangePostParams, p *identity.Principal, c PostConfig) {
	update.Enabled, update.ActorID, update.BindingID = true, p.Account.ID, p.IdentityBindingID
	if slices.Contains(c.Triggers, "interval") {
		update.NextPollAt = dueAfter(time.Now(), c.IntervalMinutes)
	}
}

func submitRun(ctx context.Context, q *db.Queries, p *identity.Principal, c postCommand) (int64, error) {
	post, err := q.LockPost(ctx, db.LockPostParams{TenantID: p.TenantID, ID: c.ID})
	if err != nil {
		return 0, err
	}
	if post.Revision != c.Revision || !post.Enabled && c.Trigger != "test" {
		return 0, contracts.Problem("conflict")
	}
	var cfg PostConfig
	if err = json.Unmarshal(post.Config, &cfg); err != nil {
		return 0, err
	}
	job := newRun(post, c.Trigger)
	if scope, delegated := ctx.Value(postScopeKey{}).(postScope); delegated {
		if err = checkDelegation(ctx, post.ID, cfg); err != nil {
			return 0, err
		}
		meta, ok := gateway.CurrentInvocation(ctx)
		if !ok || meta.Depth >= gateway.MaxDepth {
			return 0, contracts.Problem("conflict")
		}
		job.TriggerDepth = int32(meta.Depth + 1)
		job.Config, err = json.Marshal(runSnapshot{PostConfig: cfg, Callers: scope.path})
		if err != nil {
			return 0, err
		}
	}
	if c.Trigger == "test" {
		job.ActorID, job.BindingID = p.Account.ID, p.IdentityBindingID
		job.Reason = "试运行 · " + cfg.Source
	} else {
		if !slices.Contains(cfg.Triggers, "manual") {
			return 0, contracts.Problem("conflict")
		}
		job.Reason = "按需执行 · " + cfg.Source
	}
	return q.CreateRun(ctx, job)
}

func newRun(post db.DigitalEmployeePost, trigger string) db.CreateRunParams {
	return db.CreateRunParams{TenantID: post.TenantID, PostID: post.ID, Revision: post.Revision, Config: post.Config, Agents: post.Agents, ActorID: post.ActorID, BindingID: post.BindingID, TriggerKind: trigger, State: "queued"}
}
