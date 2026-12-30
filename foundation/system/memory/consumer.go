package memory

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"time"

	canonical "horizon/foundation/kernel/memory"
	"horizon/internal/repository/dbgen"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Consumer reads the durable event log. The inbox is independent of the
// in-process Event Hub subscribers and makes discovery and processing restartable.
type Consumer struct{ pool *pgxpool.Pool }

const ingestionBatch = 100

func NewConsumer(pool *pgxpool.Pool) *Consumer { return &Consumer{pool: pool} }

// Run processes bounded batches until cancellation. Failures are reported by
// code only; database errors and original event payloads are never logged.
func (c *Consumer) Run(ctx context.Context) {
	ticker := time.NewTimer(0)
	defer ticker.Stop()
	metrics := time.NewTicker(time.Minute)
	defer metrics.Stop()
	repair := time.NewTicker(15 * time.Minute)
	defer repair.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			full, err := c.batch(ctx)
			if err != nil && ctx.Err() == nil {
				slog.Error("memory event ingestion failed", "code", "ingestion_unavailable")
			}
			// Drain a backlog without sleeping between full batches. An
			// unsuccessful batch still observes the normal retry interval.
			if full && err == nil {
				ticker.Reset(0)
			} else {
				ticker.Reset(time.Second)
			}
		case <-repair.C:
			if c.pool != nil {
				q := dbgen.New(c.pool)
				_, err := q.MemoryDiscoverEvents(ctx, ingestionBatch)
				if err == nil {
					err = q.MemoryReconcileProjections(ctx, ingestionBatch)
				}
				if err != nil && ctx.Err() == nil {
					slog.Error("memory reconciliation failed", "code", "storage_error")
				}
			}
		case <-metrics.C:
			if c.pool != nil {
				stats, err := dbgen.New(c.pool).MemoryIngestionStats(ctx)
				if err != nil {
					slog.Error("memory ingestion metrics unavailable", "code", "storage_error")
				} else {
					slog.Info("memory ingestion metrics", "pending", stats.Pending, "dead", stats.Dead, "completed", stats.Completed)
				}
			}
		}
	}
}

// Once processes one bounded batch, including after restart or replay.
func (c *Consumer) Once(ctx context.Context) error {
	_, err := c.batch(ctx)
	return err
}

func (c *Consumer) batch(ctx context.Context) (bool, error) {
	if c == nil || c.pool == nil {
		return false, errors.New("memory ingestion unavailable")
	}
	work, err := dbgen.New(c.pool).MemoryPendingWork(ctx)
	if err != nil {
		return false, err
	}
	var full bool
	var projectionErr error
	if work.Projections {
		projectionErr = pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
			q := dbgen.New(tx)
			rows, err := q.MemoryClaimProjections(ctx, ingestionBatch)
			if err != nil || len(rows) == 0 {
				return err
			}
			full = len(rows) == ingestionBatch
			return projectChanges(ctx, q, rows)
		})
	}
	// A failed projection must not prevent the independent event inbox
	// from making progress. Report both failures to the caller.
	if !work.Events {
		return full, projectionErr
	}
	for range ingestionBatch {
		processed, err := c.consume(ctx)
		if err != nil {
			return false, errors.Join(projectionErr, err)
		}
		if !processed {
			return full, projectionErr
		}
	}
	return true, projectionErr
}

// Lock, project and acknowledge in one transaction. A concurrent update to
// the same source requeues it after this commit, including late completion.
func projectChanges(ctx context.Context, q *dbgen.Queries, rows []dbgen.MemoryClaimProjectionsRow) error {
	var invocations, runs []int64
	for _, row := range rows {
		switch row.SourceKind {
		case "invocation":
			invocations = append(invocations, row.ID)
		case "run":
			runs = append(runs, row.ID)
		default:
			return errors.New("unknown memory projection source")
		}
	}
	if len(invocations) != 0 {
		for _, project := range []func(context.Context, []int64) (int64, error){
			q.MemoryProjectInvocationStarts, q.MemoryProjectInvocationResults,
			q.MemoryProjectAgentToolStarts, q.MemoryProjectAgentToolResults,
		} {
			if _, err := project(ctx, invocations); err != nil {
				return err
			}
		}
	}
	if len(runs) != 0 {
		if _, err := q.MemoryProjectRunStarts(ctx, runs); err != nil {
			return err
		}
		if _, err := q.MemoryProjectRunResults(ctx, runs); err != nil {
			return err
		}
	}
	return q.MemoryFinishProjections(ctx, append(invocations, runs...))
}

func (c *Consumer) consume(ctx context.Context) (bool, error) {
	tx, err := c.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := dbgen.New(tx)
	row, err := q.MemoryClaimEvent(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// cap_events.created_at is when the durable source recorded the event;
	// it is the only timestamp currently available from this source.
	actor := canonical.Actor{ID: "unknown", Type: "unknown"}
	if row.AccountID > 0 {
		actor = canonical.Actor{ID: strconv.FormatInt(row.AccountID, 10), Type: "user"}
	}
	e := canonical.Envelope{EventID: row.EventID, EventType: row.EventType, OccurredAt: row.CreatedAt.Time,
		TenantID: row.TenantID, Actor: actor, Source: canonical.Source{Type: "domain_event"},
		Resource:     canonical.Resource{Type: row.AggregateType, ID: row.AggregateID},
		InvocationID: row.InvocationID, CorrelationID: row.CorrelationID, CausationID: row.CausationID, Depth: int(row.TriggerDepth), Sensitivity: "internal"}
	// The durable event log is trusted as a source of event metadata only.
	// No business payload is copied without an explicit per-type policy.
	e, err = (canonical.Policy{row.EventType: {}}).Normalize(e, time.Now())
	if err != nil {
		return failEvent(ctx, tx, q, row, "invalid_event")
	}
	payload, err := json.Marshal(e.Payload)
	if err != nil {
		return failEvent(ctx, tx, q, row, "invalid_event")
	}
	// Roll back a failed insert without releasing the inbox claim.
	insertTx, err := tx.Begin(ctx)
	if err != nil {
		return false, err
	}
	_, err = dbgen.New(insertTx).MemoryInsertEvent(ctx, dbgen.MemoryInsertEventParams{
		TenantID: e.TenantID, OrganizationID: e.OrganizationID, EventID: e.EventID, EventType: e.EventType, EventVersion: e.EventVersion,
		OccurredAt: pgtype.Timestamptz{Time: e.OccurredAt, Valid: true}, ActorID: e.Actor.ID, ActorType: e.Actor.Type,
		DepartmentID: e.DepartmentID, InvocationID: e.InvocationID,
		SessionID: e.SessionID, TaskID: e.TaskID, WorkflowInstanceID: e.WorkflowInstanceID,
		SourceType: e.Source.Type, SourceID: e.Source.ID, SourceModule: e.Source.Module,
		ResourceType: e.Resource.Type, ResourceID: e.Resource.ID, ActionName: e.ActionName, Result: e.Result, TraceID: e.TraceID,
		CorrelationID: e.CorrelationID, CausationID: e.CausationID, TriggerDepth: int32(e.Depth),
		Sensitivity: e.Sensitivity, Payload: payload,
		CandidatePartitions: e.CandidatePartitions,
	})
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		if rollbackErr := insertTx.Rollback(ctx); rollbackErr != nil {
			return false, rollbackErr
		}
		return failEvent(ctx, tx, q, row, "storage_error")
	}
	if err = insertTx.Commit(ctx); err != nil {
		return false, err
	}
	if err = q.MemoryCompleteEvent(ctx, dbgen.MemoryCompleteEventParams{SourceEventID: row.SourceEventID, TenantID: row.TenantID}); err != nil {
		return false, err
	}
	if err = tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

func failEvent(ctx context.Context, tx pgx.Tx, q *dbgen.Queries, row dbgen.MemoryClaimEventRow, code string) (bool, error) {
	delay := (row.Attempts + 1) * 5
	if delay > 60 {
		delay = 60
	}
	if err := q.MemoryFailEvent(ctx, dbgen.MemoryFailEventParams{SourceEventID: row.SourceEventID, TenantID: row.TenantID, MaxAttempts: 5, DelaySeconds: delay, ErrorCode: code}); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}
