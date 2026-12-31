package digitalemployees

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	db "horizon/internal/repository/dbgen/digitalemployeedb"
)

// Only the in-process worker may carry a model result across the Gateway.
// Public invocation inputs and outbox payloads never contain the generated text.
type stepKey struct{}
type stepResult struct {
	step                    AgentStep
	answer, failure, digest string
	incoming                db.ListIncomingRow
	revision                int64
}

func dispatchRun(ctx context.Context, gw *gateway.Gateway, tenant string, id int64, action string, patch stepResult) error {
	ctx = context.WithValue(ctx, stepKey{}, patch)
	return dispatchPage(ctx, []int64{id}, gw.Invoke, advance, "digital-employee-run:", func(id int64) (string, contracts.Input) {
		return tenant, contracts.Input{"id": id, "action": action}
	})
}

func (m *Module) runPosts(ctx context.Context, gw *gateway.Gateway) {
	q := db.New(m.Pool)
	var wg sync.WaitGroup
	wg.Go(func() {
		routes, routeErr := json.Marshal(gw.ObjectEventBindings())
		pollQueue(ctx, advance, func() error {
			if routeErr != nil {
				return routeErr
			}
			if err := dispatchSources(ctx, q, gw, routes); err != nil {
				return err
			}
			due, err := q.ListRunSchedules(ctx)
			if err != nil {
				return err
			}
			var failures []error
			for _, r := range due {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if err := dispatchRun(ctx, gw, r.TenantID, r.ID, "schedule", stepResult{}); err != nil {
					failures = append(failures, err)
				}
			}
			return errors.Join(failures...)
		})
	})
	pollQueue(ctx, advance, func() error {
		tasks, err := q.ListRunWork(ctx)
		if err != nil {
			return err
		}
		var failures []error
		for _, t := range tasks {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if t.State == "running" {
				err = dispatchRun(ctx, gw, t.TenantID, t.ID, "expire", stepResult{})
			} else {
				err = m.executeRun(ctx, gw, q, t.TenantID, t.ID)
			}
			if err != nil {
				failures = append(failures, err)
			}
		}
		return errors.Join(failures...)
	})
	wg.Wait()
}

func (m *Module) delegated(ctx context.Context, q *db.Queries, core *dbgen.Queries, row db.DigitalEmployeeRun) (context.Context, error) {
	active, err := q.ActiveRun(ctx, db.ActiveRunParams{TenantID: row.TenantID, ID: row.ID})
	if err != nil {
		return nil, err
	}
	if !active {
		return nil, contracts.Problem("conflict")
	}
	ai := m.ai.Load()
	if ai == nil || ai.Core == nil {
		return nil, contracts.Problem("unavailable")
	}
	principal, err := ai.Core.Identity.WithReadQueries(core).PrincipalForBoundTask(ctx, row.TenantID, row.ActorID, row.BindingID)
	if err != nil {
		return nil, err
	}
	if !principal.Can("assistant:use") || !principal.Can(prefix+"run.start") || row.TriggerKind != "test" && !principal.Can(prefix+"post.enable") {
		return nil, contracts.Problem("forbidden")
	}
	return identity.WithPrincipal(ctx, principal), nil
}

func (m *Module) executeRun(ctx context.Context, gw *gateway.Gateway, q *db.Queries, tenant string, id int64) error {
	send := func(action string, patch stepResult) error { return dispatchRun(ctx, gw, tenant, id, action, patch) }
	if err := send("claim", stepResult{}); err != nil {
		return err
	}
	row, err := q.RunByID(ctx, db.RunByIDParams{TenantID: tenant, ID: id})
	if err != nil {
		return err
	}
	answer, digest, unchanged, err := m.perform(ctx, gw, q, row, send)
	if err != nil {
		return send("finish", stepResult{failure: governance.Code(err)})
	}
	if unchanged {
		return send("unchanged", stepResult{digest: digest})
	}
	return send("finish", stepResult{answer: answer, digest: digest})
}

func emptyObservation(data any, source contracts.Definition) bool {
	switch value := data.(type) {
	case nil:
		return true
	case []any:
		return len(value) == 0
	case map[string]any:
		if len(value) == 0 {
			return true
		}
		items, present := value["items"]
		if !present {
			return false
		}
		rows, array := items.([]any)
		if items != nil && (!array || len(rows) != 0) {
			return false
		}
		// Counts, filter options and other list metadata are not evidence
		// of visible rows. Only an explicitly keyed record with a declared
		// and returned ID can remain visible without its detail items.
		return source.ObjectKey == "" || source.Output == nil ||
			source.Output.Properties["id"] == nil || value["id"] == nil
	default:
		return false
	}
}

func (m *Module) perform(ctx context.Context, gw *gateway.Gateway, q *db.Queries, row db.DigitalEmployeeRun, send func(string, stepResult) error) (string, string, bool, error) {
	var snapshot runSnapshot
	var agents []AgentRef
	if err := json.Unmarshal(row.Config, &snapshot); err != nil {
		return "", "", false, err
	}
	c := snapshot.PostConfig
	if err := json.Unmarshal(row.Agents, &agents); err != nil {
		return "", "", false, err
	}
	authorize := func(ctx context.Context) (context.Context, error) { return m.delegated(ctx, q, dbgen.New(m.Pool), row) }
	delegated, err := authorize(ctx)
	if err != nil {
		return "", "", false, err
	}
	d, err := m.checkRunSource(delegated, row, c)
	if err != nil {
		return "", "", false, err
	}
	ref := "digitalEmployee:" + strconv.FormatInt(row.ID, 10)
	data, in, err := lookup(delegated, gw, d, c, row.ObjectRef, ref, int(row.TriggerDepth))
	if err != nil {
		return "", "", false, err
	}
	// Hash the same JSON sent to the Agent. Object results retain their
	// existing digest without forcing arrays or scalars into a wrapper.
	facts, err := json.Marshal(data)
	if err != nil {
		return "", "", false, err
	}
	sum := sha256.Sum256(facts)
	digest := hex.EncodeToString(sum[:])
	if emptyObservation(data, d) {
		return "", digest, true, nil
	}
	if row.TriggerKind == "interval" {
		previous, err := q.PreviousObservation(ctx, db.PreviousObservationParams{TenantID: row.TenantID, PostID: row.PostID, Revision: row.Revision, ObjectRef: row.ObjectRef})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return "", "", false, err
		}
		if previous == digest {
			return "", digest, true, nil
		}
	}
	c.Parameters = in
	path := append(snapshot.Callers, row.PostID)
	answer, err := executeAgents(ctx, m.ai.Load(), gw, ref, int(row.TriggerDepth), path, c, agents, string(facts), authorize, func(step AgentStep) error {
		// The source response is transient. The step log only contains the
		// purpose and the source reference, never the original query result.
		step.Input = c.Goal + " · " + c.Source
		return send("step", stepResult{step: step})
	})
	return answer, digest, false, err
}

// Lifecycle writes and schedule changes use the same post lock as a human
// edit, pause or incoming observation. Never hold a transaction during inference.
func (m *Module) advanceRun(ctx context.Context, tx pgx.Tx, tenant string, c postCommand) error {
	patch, ok := ctx.Value(stepKey{}).(stepResult)
	if !ok {
		return contracts.Problem("forbidden")
	}
	q := db.New(tx)
	if c.Action == "event" || c.Action == "interval" {
		return enqueueSource(ctx, q, tenant, c, patch)
	}
	key := db.RunByIDParams{TenantID: tenant, ID: c.ID}
	first, err := q.RunByID(ctx, key)
	if err != nil {
		return err
	}
	post, err := q.LockPost(ctx, db.LockPostParams{TenantID: tenant, ID: first.PostID})
	if err != nil {
		return err
	}
	row, err := q.RunByID(ctx, key)
	if err != nil {
		return err
	}
	conflict := contracts.Problem("conflict")
	if c.Action == "schedule" {
		if !post.Enabled || post.Revision != row.Revision || (row.TriggerKind != "event" && row.TriggerKind != "interval") {
			return conflict
		}
		return schedule(ctx, q, row)
	}
	if c.Action == "claim" {
		if row.State != "queued" {
			return conflict
		}
		return q.ClaimRun(ctx, db.ClaimRunParams{TenantID: tenant, ID: c.ID})
	}
	if row.State != "running" {
		return conflict
	}
	finish := func(state, failure string) error {
		return q.EndRun(ctx, db.EndRunParams{TenantID: tenant, ID: c.ID, State: state, Failure: failure})
	}
	switch c.Action {
	case "expire":
		if time.Since(row.UpdatedAt.Time) < 5*time.Minute {
			return conflict
		}
		return finish("failed", "timeout")
	case "step":
		data, err := json.Marshal(patch.step)
		if err != nil {
			return err
		}
		return q.RecordStep(ctx, db.RecordStepParams{TenantID: tenant, ID: c.ID, Step: data})
	case "finish", "unchanged":
		if _, err = m.delegated(ctx, q, dbgen.New(tx), row); err != nil {
			return finish("cancelled", governance.Code(err))
		}
		if patch.failure != "" {
			return finish("failed", patch.failure)
		}
		if err = q.SaveDigest(ctx, db.SaveDigestParams{TenantID: tenant, ID: row.ID, ObservationDigest: patch.digest}); err != nil {
			return err
		}
		if c.Action == "unchanged" {
			return finish("unchanged", "")
		}
		if !validAgentText(patch.answer) {
			return finish("failed", "unavailable")
		}
		if row.TriggerKind == "interval" {
			var config PostConfig
			if err = json.Unmarshal(row.Config, &config); err != nil {
				return err
			}
			if slices.Contains(config.Triggers, "review") {
				if err = q.SetSchedule(ctx, db.SetScheduleParams{TenantID: tenant, ID: row.ID, ReviewAt: dueAfter(time.Now(), config.ReviewMinutes)}); err != nil {
					return err
				}
			}
		}
		if err = q.CreateDraft(ctx, db.CreateDraftParams{TenantID: tenant, RunID: c.ID, Content: patch.answer}); err != nil {
			return err
		}
		return finish("succeeded", "")
	}
	return conflict
}

func schedule(ctx context.Context, q *db.Queries, row db.DigitalEmployeeRun) error {
	if !row.ReviewAt.Valid || row.ReviewAt.Time.After(time.Now()) {
		return contracts.Problem("conflict")
	}
	job := db.CreateRunParams{TenantID: row.TenantID, PostID: row.PostID, Revision: row.Revision, Config: row.Config, Agents: row.Agents, ActorID: row.ActorID, BindingID: row.BindingID, EventKey: row.EventKey, ObjectRef: row.ObjectRef, ObservedAt: row.ObservedAt, TriggerDepth: row.TriggerDepth, State: "queued", TriggerKind: "review", Reason: "到期重新查询 · " + row.Reason}
	if _, err := q.CreateRun(ctx, job); err != nil {
		return err
	}
	return q.SetSchedule(ctx, db.SetScheduleParams{TenantID: row.TenantID, ID: row.ID})
}

func dispatchSources(ctx context.Context, q *db.Queries, gw *gateway.Gateway, routes []byte) error {
	var failures []error
	due, err := q.DuePosts(ctx)
	if err != nil {
		return err
	}
	for _, p := range due {
		if err = dispatchRun(ctx, gw, p.TenantID, p.ID, "interval", stepResult{revision: p.Revision}); err != nil {
			failures = append(failures, err)
		}
	}
	events, err := q.ListIncoming(ctx, routes)
	if err != nil {
		return err
	}
	for _, e := range events {
		if err = dispatchRun(ctx, gw, e.TenantID, e.ID, "event", stepResult{revision: e.Revision, incoming: e}); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

// Only the in-process subscriber can supply an event. Re-read the current
// binding under the same lock used for editing, pausing and removal.
func enqueueSource(ctx context.Context, q *db.Queries, tenant string, cmd postCommand, patch stepResult) error {
	post, err := q.LockPost(ctx, db.LockPostParams{TenantID: tenant, ID: cmd.ID})
	if err != nil {
		return err
	}
	if !post.Enabled || post.Revision != patch.revision {
		return contracts.Problem("conflict")
	}
	var c PostConfig
	if err = json.Unmarshal(post.Config, &c); err != nil {
		return err
	}
	if !slices.Contains(c.Triggers, cmd.Action) {
		return contracts.Problem("conflict")
	}
	now := time.Now()
	job := newRun(post, cmd.Action)
	job.ObservedAt = pgtype.Timestamptz{Time: now, Valid: true}
	switch cmd.Action {
	case "interval":
		if !post.NextPollAt.Valid || post.NextPollAt.Time.After(now) {
			return contracts.Problem("conflict")
		}
		if err = q.SetPoll(ctx, db.SetPollParams{TenantID: tenant, ID: post.ID, NextPollAt: dueAfter(now, c.IntervalMinutes)}); err != nil {
			return err
		}
		job.Reason = "定时巡检 · " + c.Source
	case "event":
		e := patch.incoming
		if e.ID != post.ID || e.TenantID != tenant || e.EventID == "" || e.AggregateID == "" || e.AggregateType != c.SourceEntity || !slices.Contains(c.Events, e.EventType) || !post.EnabledAt.Valid || e.CreatedAt.Time.Before(post.EnabledAt.Time) {
			return contracts.Problem("conflict")
		}
		if _, err = q.RunForEvent(ctx, db.RunForEventParams{TenantID: tenant, PostID: post.ID, EventKey: e.EventID}); err == nil {
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		job.EventKey, job.ObjectRef, job.ObservedAt, job.TriggerDepth = e.EventID, e.AggregateID, e.CreatedAt, e.TriggerDepth+1
		job.Reason = "业务事件 · " + e.EventType
		prev, err := q.LatestEvent(ctx, db.LatestEventParams{TenantID: tenant, PostID: post.ID, Revision: post.Revision, ObjectRef: job.ObjectRef})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil && prev.ObservedAt.Time.After(e.CreatedAt.Time) {
			job.State = "unchanged"
		} else if err = q.SupersedeEvent(ctx, db.SupersedeEventParams{TenantID: tenant, PostID: post.ID, Revision: post.Revision, ObjectRef: job.ObjectRef}); err != nil {
			return err
		}
	}
	if cmd.Action == "event" && job.State == "queued" && slices.Contains(c.Triggers, "review") {
		job.ReviewAt = dueAfter(now, c.ReviewMinutes)
	}
	_, err = q.CreateRun(ctx, job)
	return err
}
