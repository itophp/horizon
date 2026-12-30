package digitalemployees

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen/digitalemployeedb"
)

const workerPageSize = 100

// Run scans candidates only. The registered actions recheck eligibility inside
// their transactions, including the event or task version read by the worker.
func (m *Module) Run(ctx context.Context, gw *gateway.Gateway) {
	q := digitalemployeedb.New(m.Pool)
	reviews := digitalemployeedb.ListDueParams{PageSize: workerPageSize}
	automatic := digitalemployeedb.ListAutomaticParams{PageSize: workerPageSize}
	runQueues(ctx, func() error {
		rows, err := q.ListDue(ctx, reviews)
		if err != nil {
			return err
		}
		return dispatchReviews(ctx, &reviews, rows, gw.Invoke)
	}, func() error {
		rows, err := q.ListAutomatic(ctx, automatic)
		if err != nil {
			return err
		}
		return dispatchAutomatic(ctx, &automatic, rows, gw.Invoke)
	})
}

// A slow page in one queue must not delay the other. Each cursor belongs to a
// single poller and shutdown waits for both pollers to return.
func runQueues(ctx context.Context, reviews, automatic func() error) {
	var workers sync.WaitGroup
	workers.Go(func() { pollQueue(ctx, reviewDue, reviews) })
	pollQueue(ctx, autoFile, automatic)
	workers.Wait()
}

func pollQueue(ctx context.Context, name string, scan func() error) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := scan(); err != nil && ctx.Err() == nil {
			slog.Error("digital employee worker failed", "operation", name, "code", contracts.Code(err))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

type workerInvoke func(context.Context, gateway.Request) (*contracts.Result, error)

// Both queues advance by rows read, including failed attempts. Failures remain
// eligible in the database and are retried after a short page wraps the scan.
// Pin the last allocated ID for one scan so arrivals cannot delay wrap forever.
func dispatchReviews(ctx context.Context, cursor *digitalemployeedb.ListDueParams, rows []digitalemployeedb.ListDueRow, invoke workerInvoke) error {
	*cursor = digitalemployeedb.ListDueParams{PageSize: workerPageSize}
	if len(rows) == workerPageSize {
		last := rows[len(rows)-1]
		cursor.AfterReviewAt, cursor.AfterID, cursor.ThroughID = last.ReviewAt, last.ID, last.ThroughID
	}
	return dispatchPage(ctx, rows, invoke, reviewDue, "digital-employee-review:", func(row digitalemployeedb.ListDueRow) (string, contracts.Input) {
		return row.TenantID, contracts.Input{"id": row.ID, "eventKey": row.EventKey}
	})
}

func dispatchAutomatic(ctx context.Context, cursor *digitalemployeedb.ListAutomaticParams, rows []digitalemployeedb.ListAutomaticRow, invoke workerInvoke) error {
	*cursor = digitalemployeedb.ListAutomaticParams{PageSize: workerPageSize}
	if len(rows) == workerPageSize {
		last := rows[len(rows)-1]
		cursor.AfterID, cursor.ThroughID = last.ID, last.ThroughID
	}
	return dispatchPage(ctx, rows, invoke, autoFile, "digital-employee-file:", func(row digitalemployeedb.ListAutomaticRow) (string, contracts.Input) {
		return row.TenantID, contracts.Input{"id": row.ID, "revision": row.Revision}
	})
}

func dispatchPage[T any](ctx context.Context, rows []T, invoke workerInvoke, name, keyPrefix string, target func(T) (string, contracts.Input)) error {
	var failures []error
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			failures = append(failures, err)
			break
		}
		tenant, input := target(row)
		p, err := identity.NewPrincipal(&genidentity.AccountRecord{ID: 0, Status: "active"}, tenant, nil)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		// An attempt may race a pause. Never replay that failed invocation
		// after reactivation.
		key, err := governance.Token()
		if err != nil {
			failures = append(failures, err)
			continue
		}
		result, err := invoke(identity.WithPrincipal(ctx, p), gateway.Request{
			Name: name, Version: version, Origin: contracts.OriginEvent,
			IdempotencyKey: keyPrefix + key,
			Input:          input,
		})
		if err != nil {
			failures = append(failures, err)
		} else if result.Status != contracts.StatusSucceeded {
			failures = append(failures, result.Problem())
		}
	}
	return errors.Join(failures...)
}
