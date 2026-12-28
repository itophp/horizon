package triggers

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"horizon/foundation/ai/configuration"
	"horizon/foundation/ai/harness"
	"horizon/foundation/ai/knowledge"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/eventhub"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

const (
	cleanupKey     = "knowledge.previous-version"
	cleanupVersion = 1
)

// DeliverySettings has no production defaults. Only a trusted composition
// root can select protocol 2, after all instances understand the marker.
type DeliverySettings struct {
	Poll, Lease, InitialBackoff, MaxBackoff, Timeout, ReviewAfter time.Duration
	MaxAttempts, PerTenant, Workers                               int32
}

func (s DeliverySettings) Validate() error {
	if s.Poll <= 0 || s.Lease < time.Millisecond || s.InitialBackoff < time.Millisecond || s.MaxBackoff < s.InitialBackoff ||
		s.Timeout <= 0 || s.ReviewAfter < s.Timeout || s.ReviewAfter < time.Millisecond || s.MaxAttempts < 1 || s.PerTenant < 1 || s.Workers < 1 {
		return errors.New("invalid event delivery settings")
	}
	return nil
}

// Full jitter in the upper half of the bounded exponential delay. Persist
// database time, never a deadline computed from the application host's clock.
func (s DeliverySettings) delay(attempt int32) int64 {
	ms, maxMS := s.InitialBackoff.Milliseconds(), s.MaxBackoff.Milliseconds()
	for i := int32(1); i < attempt && ms < maxMS; i++ {
		ms = min(ms*2, maxMS)
	}
	return ms - rand.Int64N(ms/2+1)
}

// Registrar only registers repeat-safe cleanup and the policy rows themselves.
// It does not require a pool or contact an external service.
type Registrar struct{}

func (Registrar) EnqueueTx(ctx context.Context, tx pgx.Tx, event eventhub.Event) error {
	if event.DeliveryProtocol != eventhub.DurableProtocol {
		return contracts.Problem("conflict")
	}
	q := dbgen.New(tx)
	if knowledge.IsDocumentUpdate(event) {
		if err := q.CapQueueDelivery(ctx, dbgen.CapQueueDeliveryParams{TenantID: event.TenantID, EventID: event.EventID, ConsumerKey: cleanupKey, ConsumerVersion: cleanupVersion}); err != nil {
			return err
		}
	}
	if event.AccountID <= 0 {
		return nil
	}
	policies, err := policiesForEvent(ctx, q, event.TenantID, event.Type)
	if err != nil {
		return err
	}
	for _, p := range policies {
		status, code := Queued, ""
		if event.Depth >= p.MaxDepth {
			status, code = Skipped, "depth_exceeded"
		}
		if err = q.AITriggerEnqueue(ctx, dbgen.AITriggerEnqueueParams{
			TenantID: event.TenantID, EventID: event.EventID, PolicyTenant: p.TenantID, PolicyID: p.ID, PolicyVersion: int32(p.Version), PolicyDigest: p.Digest(), Status: status, ErrorCode: code,
		}); err != nil {
			return err
		}
	}
	return nil
}

// Cleaner handles the one operation that may be repeated after an expired
// lease. Adding another consumer requires a separate idempotence review.
type Cleaner interface {
	CleanupPreviousVersion(context.Context, eventhub.Event) error
}

type Queue struct {
	settings DeliverySettings
	pool     *pgxpool.Pool
	identity *identity.Service
	launcher Launcher
	cleaner  Cleaner
	wake     chan struct{}
}

func NewQueue(settings DeliverySettings, pool *pgxpool.Pool, iam *identity.Service, launcher Launcher, cleaner Cleaner) (*Queue, error) {
	if err := settings.Validate(); err != nil {
		return nil, err
	}
	if pool == nil || iam == nil || launcher == nil || cleaner == nil {
		return nil, errors.New("incomplete event delivery dependencies")
	}
	return &Queue{settings: settings, pool: pool, identity: iam, launcher: launcher, cleaner: cleaner, wake: make(chan struct{}, 1)}, nil
}

func (w *Queue) Wake(_ context.Context, event eventhub.Event) {
	if event.DeliveryProtocol == eventhub.DurableProtocol {
		select {
		case w.wake <- struct{}{}:
		default:
		}
	}
}

func (w *Queue) Run(ctx context.Context) {
	for i := int32(0); i < w.settings.Workers; i++ {
		go func() {
			ticker := time.NewTicker(w.settings.Poll)
			defer ticker.Stop()
			for ctx.Err() == nil {
				n, err := w.Once(ctx)
				if err != nil && ctx.Err() == nil {
					slog.Error("event delivery failed", "code", governance.Code(err))
				}
				if n > 0 && err == nil {
					continue
				}
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				case <-w.wake:
				}
			}
		}()
	}
}

// Reconcile restores only confirmed outcomes. Uncertain runs remain attached,
// excluded from all future claims, even after their original worker is gone.
func (w *Queue) Reconcile(ctx context.Context) error {
	q := dbgen.New(w.pool)
	if _, err := q.AITriggerReconcileLeased(ctx, dbgen.AITriggerReconcileLeasedParams{}); err != nil {
		return err
	}
	_, err := q.AITriggerFlagInterrupted(ctx, w.settings.ReviewAfter.Milliseconds())
	return err
}

// Once takes at most one delivery of each kind per tenant. The next poll does
// not depend on any notification or on the order transactions committed.
func (w *Queue) Once(ctx context.Context) (int, error) {
	if err := w.Reconcile(ctx); err != nil {
		return 0, err
	}
	tenants, err := dbgen.New(w.pool).CapDeliveryTenants(ctx, dbgen.CapDeliveryTenantsParams{ConsumerKey: cleanupKey, ConsumerVersion: cleanupVersion})
	if err != nil {
		return 0, err
	}
	var failures error
	n := 0
	for _, tenant := range tenants {
		for _, ai := range []bool{false, true} {
			if ctx.Err() != nil {
				return n, errors.Join(failures, ctx.Err())
			}
			job, err := w.claim(ctx, tenant, ai)
			if err != nil {
				failures = errors.Join(failures, err)
				continue
			}
			if job == nil {
				continue
			}
			n++
			if job.rejected {
				continue
			}
			if err = w.execute(ctx, job); err != nil {
				failures = errors.Join(failures, err)
			}
		}
	}
	return n, failures
}

type delivery struct {
	event                      eventhub.Event
	epoch, revision, execution int64
	attempt                    int32
	lease                      harness.TriggerLease
	rejected                   bool
}

func (w *Queue) claim(ctx context.Context, tenant string, ai bool) (*delivery, error) {
	var job *delivery
	err := pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		admitted, err := q.CapDeliveryAdmission(ctx, tenant)
		if err != nil || !admitted {
			return err
		}
		active, err := q.CapDeliveryInFlight(ctx, tenant)
		if err != nil || active >= w.settings.PerTenant {
			return err
		}
		candidate := &delivery{}
		var row dbgen.AITriggerPickRow
		var eventID string
		if ai {
			row, err = q.AITriggerPick(ctx, tenant)
			eventID = row.EventID
			candidate.execution = row.ID
			candidate.attempt = row.Attempts + 1
			candidate.epoch = row.LeaseEpoch + 1
			candidate.revision = row.DispositionRevision
		} else {
			var result dbgen.CapDeliveryClaimRow
			result, err = q.CapDeliveryClaim(ctx, dbgen.CapDeliveryClaimParams{TenantID: tenant, ConsumerKey: cleanupKey, ConsumerVersion: cleanupVersion, LeaseMs: w.settings.Lease.Milliseconds()})
			eventID, candidate.epoch, candidate.attempt = result.EventID, result.LeaseEpoch, result.Attempts
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var reason string
		candidate.event, reason, err = loadEvent(ctx, q, tenant, eventID)
		if err != nil {
			return err
		}
		job = candidate
		if job.attempt > w.settings.MaxAttempts {
			reason = "lease_exhausted"
		}
		if ai {
			reason, err = w.pin(ctx, q, job, row, reason)
			if err != nil {
				return err
			}
		}
		if reason != "" {
			job.rejected = true
			return w.settle(ctx, q, job, reason, false)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return job, nil
}

// Permanent source errors must commit a fenced disposition, otherwise the
// first malformed row is rolled back and selected again on every poll.
func loadEvent(ctx context.Context, q *dbgen.Queries, tenant, eventID string) (eventhub.Event, string, error) {
	row, err := q.CapDeliveryEvent(ctx, dbgen.CapDeliveryEventParams{TenantID: tenant, EventID: eventID})
	if errors.Is(err, pgx.ErrNoRows) {
		return eventhub.Event{TenantID: tenant, EventID: eventID}, "source_changed", nil
	}
	if err != nil {
		return eventhub.Event{}, "", err
	}
	event := eventhub.Event{TenantID: tenant, EventID: eventID, DeliveryProtocol: eventhub.DurableProtocol,
		Type: row.EventType, AggregateID: row.AggregateID, AggregateType: row.AggregateType,
		AccountID: row.AccountID, IdentityBindingID: row.Binding, CorrelationID: row.CorrelationID, CausationID: row.CausationID,
		Depth: int(row.TriggerDepth), InvocationID: row.InvocationID, CreatedAt: row.CreatedAt.Time}
	if err = json.Unmarshal(row.Payload, &event.Payload); err != nil {
		return event, "invalid", nil
	}
	return event, "", nil
}

func (w *Queue) pin(ctx context.Context, q *dbgen.Queries, job *delivery, row dbgen.AITriggerPickRow, reason string) (string, error) {
	tenant := job.event.TenantID
	var policy configuration.TriggerPolicy
	var err error
	if reason == "" {
		policy, err = configuration.PublishedPolicy(ctx, q, tenant, row.PolicyTenant, row.PolicyID, row.PolicyVersion, job.event.Type, row.PolicyDigest)
	}
	if err != nil {
		switch contracts.Code(err) {
		case "not_found":
			reason = "policy_disabled"
		case "conflict", "forbidden":
			reason = "policy_changed"
		default:
			return "", err
		}
	}
	pin := configuration.EventAgentPin{Mode: row.AgentMode, Ref: row.AgentRef, Digest: row.AgentDigest}
	if reason == "" {
		current, err := configuration.CurrentEventAgent(ctx, q, tenant, row.PolicyID)
		switch {
		case err != nil && contracts.Code(err) == "not_found":
			reason = "agent_unavailable"
		case err != nil:
			return "", err
		case pin.Mode == "unclaimed":
			pin = current
		case current != pin:
			reason = "agent_changed"
		}
	}
	job.lease = harness.TriggerLease{Epoch: job.epoch, Revision: job.revision, Agent: pin, Policy: policy}
	return reason, one(q.AITriggerPin(ctx, dbgen.AITriggerPinParams{TenantID: tenant, ID: row.ID, LeaseEpoch: row.LeaseEpoch,
		DispositionRevision: row.DispositionRevision, LeaseMs: w.settings.Lease.Milliseconds(), AgentMode: pin.Mode, AgentRef: pin.Ref, AgentDigest: pin.Digest}))
}

func one(n int64, err error) error {
	if err == nil && n != 1 {
		return contracts.Problem("conflict")
	}
	return err
}
