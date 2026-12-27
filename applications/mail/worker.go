package mail

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	"horizon/internal/repository/dbgen/maildb"
)

// The receiving schedule uses the same trusted declarations as the handlers.
// Filter before the per-tenant limit so inactive channels cannot starve other inboxes.
type receiver struct {
	Installation string `json:"installation"`
	Purpose      string `json:"purpose"`
	Platform     bool   `json:"platform"`
}

func Run(ctx context.Context, pool *pgxpool.Pool, gw *gateway.Gateway, apps ...Application) {
	if pool == nil || gw == nil {
		return
	}
	enabled := make([]receiver, 0, len(apps))
	for _, app := range apps {
		if app.Mode == "both" || app.Mode == "receive" {
			enabled = append(enabled, receiver{Installation: app.Installation, Purpose: app.Purpose, Platform: app.Platform})
		}
	}
	receivers, err := json.Marshal(enabled)
	if err != nil {
		slog.Error("mail receiver registration failed", "code", "internal")
		return
	}
	cursors := make(map[string]maildb.ReceiveDueIDsRow)
	// Keep independent capacity for inbound and outbound work. A slow
	// remote mailbox cannot occupy all connections used by this worker.
	concurrency := min(2, max(1, int(pool.Config().MaxConns)/4))
	inbox, outbox := newMailQueue(concurrency), newMailQueue(concurrency)
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	runOnce(ctx, pool, gw, receivers, cursors, inbox, outbox)
	for {
		inbox.start(ctx)
		outbox.start(ctx)
		select {
		case <-ctx.Done():
			inbox.wait()
			outbox.wait()
			return
		case key := <-inbox.done:
			delete(inbox.active, key)
		case key := <-outbox.done:
			delete(outbox.active, key)
		case <-ticker.C:
			runOnce(ctx, pool, gw, receivers, cursors, inbox, outbox)
		}
	}
}

type mailKey struct {
	tenant  string
	channel int64
}

type mailJob struct {
	key mailKey
	run func(context.Context)
}

// Only the scheduling goroutine owns pending and active. Each queue holds at
// most one discovery batch. Handlers recheck eligibility and claim in SQL.
type mailQueue struct {
	pending []mailJob
	active  map[mailKey]bool
	done    chan mailKey
}

func newMailQueue(concurrency int) *mailQueue {
	return &mailQueue{active: make(map[mailKey]bool), done: make(chan mailKey, concurrency)}
}

func (q *mailQueue) start(ctx context.Context) {
	for len(q.pending) > 0 && len(q.active) < cap(q.done) && ctx.Err() == nil {
		job := q.pending[0]
		q.pending[0] = mailJob{}
		q.pending = q.pending[1:]
		q.active[job.key] = true
		go func() {
			job.run(ctx)
			q.done <- job.key
		}()
	}
}

func (q *mailQueue) wait() {
	for len(q.active) > 0 {
		delete(q.active, <-q.done)
	}
}

func runOnce(ctx context.Context, pool *pgxpool.Pool, gw *gateway.Gateway, receivers []byte, cursors map[string]maildb.ReceiveDueIDsRow, inbox, outbox *mailQueue) {
	read, send := len(inbox.pending) == 0, len(outbox.pending) == 0
	if !read && !send {
		return
	}
	q := dbgen.New(pool)
	receive := maildb.New(pool)
	tenants, err := q.MailTenants(ctx)
	if err != nil {
		slog.Error("mail worker tenant discovery failed", "code", "unavailable")
		return
	}
	for _, tenant := range tenants {
		if ctx.Err() != nil {
			return
		}
		// Preserve the due order of each tenant's outbound deliveries.
		key := mailKey{tenant: tenant}
		if send && !outbox.active[key] {
			deliveries, err := q.MailOutboundDueIDs(ctx, dbgen.MailOutboundDueIDsParams{TenantID: tenant, Limit: 20})
			if err != nil {
				slog.Error("mail delivery discovery failed", "code", "unavailable")
			} else if len(deliveries) > 0 {
				outbox.pending = append(outbox.pending, mailJob{key, func(ctx context.Context) {
					for _, deliveryID := range deliveries {
						if ctx.Err() != nil {
							return
						}
						invokeMail(ctx, gw, tenant, "mail.outbound.process", "mail-outbound:", contracts.Input{"id": deliveryID})
					}
				}})
			}
		}
		if !read {
			continue
		}
		cursor := cursors[tenant]
		channels, err := receive.ReceiveDueIDs(ctx, maildb.ReceiveDueIDsParams{
			TenantID: tenant, Receivers: receivers, AfterSyncAt: cursor.NextSyncAt, AfterChannelID: cursor.ID,
		})
		if err != nil {
			slog.Error("mail receive discovery failed", "code", "unavailable")
			continue
		}
		if len(channels) > 0 {
			cursors[tenant] = channels[len(channels)-1]
		} else {
			delete(cursors, tenant)
		}
		for _, channel := range channels {
			key := mailKey{tenant: tenant, channel: channel.ID}
			if inbox.active[key] {
				continue
			}
			capability := "mail.inbox.sync"
			if channel.Protocol == "imap" {
				capability = "mail.inbox.imap.sync"
			}
			inbox.pending = append(inbox.pending, mailJob{key, func(ctx context.Context) {
				invokeMail(ctx, gw, tenant, capability, "mail-sync:", contracts.Input{"channelId": channel.ID})
			}})
		}
	}
}

func invokeMail(ctx context.Context, gw *gateway.Gateway, tenant, name, prefix string, input contracts.Input) {
	principal, err := identity.NewPrincipal(&genidentity.AccountRecord{
		ID: 0, DepartmentID: 0, Status: "active",
	}, tenant, []*genidentity.PermissionGrant{
		{Permission: "mail.inbox.sync", Effect: "allow", Scope: "ALL"},
		{Permission: "mail.inbox.imap.sync", Effect: "allow", Scope: "ALL"},
		{Permission: "mail.outbound.process", Effect: "allow", Scope: "ALL"},
	})
	if err != nil {
		slog.Error("mail worker identity failed", "code", "internal")
		return
	}
	ctx = identity.WithPrincipal(ctx, principal)
	key, err := governance.Token()
	if err != nil {
		slog.Error("mail invocation key failed", "code", "internal")
		return
	}
	result, err := gw.Invoke(ctx, gateway.Request{
		Name: name, Version: version, Input: input, IdempotencyKey: prefix + tenant + ":" + key,
		Origin: contracts.OriginEvent,
	})
	if err != nil {
		slog.Error("mail invocation failed", "capability", name, "code", contracts.Code(err))
		return
	}
	if result.Status != contracts.StatusSucceeded {
		slog.Error("mail execution failed", "capability", name, "status", result.Status, "code", result.ErrorCode)
	}
}
