// Package outbox implements the transactional outbox: business code appends the
// event in the same transaction as its data, and a relay publishes it afterwards.
// Publishing is at-least-once, so downstream consumers must deduplicate.
package outbox

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"horizon/foundation/kernel/eventhub"
	"horizon/internal/repository/dbgen"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Meta carries the causal chain of the invocation that produced an event.
type Meta struct {
	InvocationID string
	AccountID    int64

	IdentityBindingID string
	CorrelationID     string
	CausationID       string
	Depth             int
}

// Event is a pending business fact.
type Event struct {
	TenantID      string
	EventID       string
	Type          string
	AggregateType string
	AggregateID   string
	Payload       map[string]any
	Meta          Meta
}

// NewEvent builds an event with a fresh public id.
func NewEvent(tenant, eventType, aggregateType, aggregateID string, payload map[string]any, meta Meta) Event {
	var raw [16]byte
	eventID := ""
	if _, err := rand.Read(raw[:]); err == nil {
		eventID = "evt_" + hex.EncodeToString(raw[:])
	}
	return Event{
		TenantID: tenant, EventID: eventID, Type: eventType,
		AggregateType: aggregateType, AggregateID: aggregateID, Payload: payload, Meta: meta,
	}
}

// Valid reports whether the event can be persisted.
func (e Event) Valid() bool {
	return e.TenantID != "" && e.EventID != "" && e.Type != "" && e.AggregateType != "" && e.AggregateID != ""
}

// AppendTx writes the outbox row inside the caller's transaction.
func AppendTx(ctx context.Context, q *dbgen.Queries, event Event) error {
	if !event.Valid() {
		return errors.New("invalid outbox event")
	}
	raw, err := json.Marshal(event.Payload)
	if err != nil {
		return err
	}
	return q.CapAppendOutbox(ctx, dbgen.CapAppendOutboxParams{
		TenantID: event.TenantID, EventID: event.EventID, EventType: event.Type,
		AggregateType: event.AggregateType, AggregateID: event.AggregateID, Payload: raw,
		InvocationID: event.Meta.InvocationID, AccountID: event.Meta.AccountID,
		CorrelationID:     event.Meta.CorrelationID,
		IdentityBindingID: event.Meta.IdentityBindingID,
		CausationID:       event.Meta.CausationID, TriggerDepth: int32(event.Meta.Depth),
	})
}

// Registrar is a deployment-owned, same-database writer. EnqueueTx must
// perform only short SQL operations on tx. It must never start the work.
type Registrar interface {
	EnqueueTx(context.Context, pgx.Tx, eventhub.Event) error
}

// Relay publishes pending outbox rows into the durable event log.
type Relay struct {
	pool        *pgxpool.Pool
	hub         *eventhub.Hub
	batch       int
	interval    time.Duration
	maxAttempts int
	registrar   Registrar
}

// NewRelay builds a relay.
func NewRelay(pool *pgxpool.Pool, hub *eventhub.Hub) *Relay {
	return &Relay{pool: pool, hub: hub, batch: 20, interval: 500 * time.Millisecond, maxAttempts: 5}
}

// NewDurableRelay explicitly selects the publication protocol. Existing
// deployments stay on legacy delivery until all readers have been upgraded.
func NewDurableRelay(pool *pgxpool.Pool, hub *eventhub.Hub, registrar Registrar) *Relay {
	if registrar == nil {
		panic("missing durable outbox registrar")
	}
	relay := NewRelay(pool, hub)
	relay.registrar = registrar
	return relay
}

// Run drains the outbox until the context is cancelled.
func (r *Relay) Run(ctx context.Context) {
	timer := time.NewTicker(r.interval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if _, err := r.Once(ctx); err != nil && ctx.Err() == nil {
				slog.Error("outbox relay failed", "error", err)
			}
		}
	}
}

// Once publishes at most one batch and returns how many rows were handled.
func (r *Relay) Once(ctx context.Context) (int, error) {
	if r == nil || r.pool == nil {
		return 0, nil
	}
	// The row locks acquired with SKIP LOCKED must survive until the event
	// log and the outbox status have both committed. Isolate a rejected event
	// with a savepoint so other rows and its retry schedule can still commit.
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	q := dbgen.New(tx)
	rows, err := q.CapClaimOutbox(ctx, int32(r.batch))
	if err != nil {
		return 0, err
	}
	var notifications []eventhub.Event
	handled := 0
	var failures error
	for _, row := range rows {
		var event eventhub.Event
		var inserted bool
		err := pgx.BeginFunc(ctx, tx, func(work pgx.Tx) error {
			var err error
			event, inserted, err = r.publish(ctx, work, row)
			return err
		})
		if err != nil {
			if retryErr := r.retry(ctx, q, row); retryErr != nil {
				return 0, errors.Join(err, retryErr)
			}
			failures = errors.Join(failures, err)
			continue
		}
		handled++
		if inserted && r.hub != nil {
			notifications = append(notifications, event)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return 0, err
	}
	for _, event := range notifications {
		r.hub.Dispatch(ctx, event)
	}
	return handled, failures
}

func (r *Relay) publish(ctx context.Context, tx pgx.Tx, row dbgen.CapClaimOutboxRow) (eventhub.Event, bool, error) {
	q := dbgen.New(tx)
	protocol := eventhub.LegacyProtocol
	if r.registrar != nil {
		protocol = eventhub.DurableProtocol
	}
	var payload map[string]any
	if err := json.Unmarshal(row.Payload, &payload); err != nil {
		return eventhub.Event{}, false, err
	}
	inserted, err := q.CapAppendEvent(ctx, dbgen.CapAppendEventParams{
		DeliveryProtocol: int32(protocol),
		TenantID:         row.TenantID, EventID: row.EventID, EventType: row.EventType,
		AggregateType: row.AggregateType, AggregateID: row.AggregateID, Payload: row.Payload,
		InvocationID: row.InvocationID, AccountID: row.AccountID, IdentityBindingID: row.IdentityBindingID,
		CorrelationID: row.CorrelationID, CausationID: row.CausationID, TriggerDepth: row.TriggerDepth,
	})
	if err != nil {
		return eventhub.Event{}, false, err
	}
	event := eventhub.Event{
		DeliveryProtocol: protocol,
		TenantID:         row.TenantID, EventID: row.EventID, Type: row.EventType,
		AggregateType: row.AggregateType, AggregateID: row.AggregateID, Payload: payload,
		InvocationID: row.InvocationID, AccountID: row.AccountID, IdentityBindingID: row.IdentityBindingID,
		CorrelationID: row.CorrelationID, CausationID: row.CausationID, Depth: int(row.TriggerDepth), CreatedAt: time.Now().UTC(),
	}
	if inserted == 1 && r.registrar != nil {
		if err = r.registrar.EnqueueTx(ctx, tx, event); err != nil {
			return eventhub.Event{}, false, err
		}
	}
	if err = checkClaim(q.CapMarkOutboxPublished(ctx, dbgen.CapMarkOutboxPublishedParams{ID: row.ID, Attempts: row.Attempts})); err != nil {
		return eventhub.Event{}, false, err
	}
	return event, inserted == 1, nil
}

func checkClaim(n int64, err error) error {
	if err == nil && n != 1 {
		return errors.New("outbox claim changed before publication")
	}
	return err
}

func (r *Relay) retry(ctx context.Context, q *dbgen.Queries, row dbgen.CapClaimOutboxRow) error {
	if int(row.Attempts) >= r.maxAttempts {
		return checkClaim(q.CapMarkOutboxFailed(ctx, dbgen.CapMarkOutboxFailedParams{ID: row.ID, Attempts: row.Attempts}))
	}
	return checkClaim(q.CapRescheduleOutbox(ctx, dbgen.CapRescheduleOutboxParams{
		ID: row.ID, Attempts: row.Attempts, DelaySeconds: min(5*row.Attempts, 60),
	}))
}
