package digitalemployees

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen/digitalemployeedb"
)

func TestReviewDispatchIsTenantScopedAndIndependent(t *testing.T) {
	rows := []digitalemployeedb.ListDueRow{
		{TenantID: "tenant-a", ID: 7, EventKey: "snapshot-a"},
		{TenantID: "tenant-b", ID: 7, EventKey: "snapshot-b"},
		{TenantID: "tenant-a", ID: 7, EventKey: "snapshot-a"},
	}
	keys := make(map[string]bool)
	failed := errors.New("dispatch failed")
	calls := 0
	err := dispatchReviews(t.Context(), &digitalemployeedb.ListDueParams{}, rows, func(ctx context.Context, req gateway.Request) (*contracts.Result, error) {
		row := rows[calls]
		calls++
		p, err := identity.Current(ctx)
		if err != nil || p.Account.ID != 0 || p.TenantID != row.TenantID || len(p.Grants) != 0 {
			t.Fatal("unexpected system principal or tenant")
		}
		if req.Origin != contracts.OriginEvent || req.Name != "digitalEmployee.item.reviewDue" || req.Version != "1.0.0" ||
			len(req.Input) != 2 || req.Input["id"] != row.ID || req.Input["eventKey"] != row.EventKey {
			t.Fatalf("unexpected review invocation: %+v", req)
		}
		if req.IdempotencyKey == "" || keys[req.IdempotencyKey] {
			t.Fatal("review attempts must use distinct keys")
		}
		keys[req.IdempotencyKey] = true
		switch calls {
		case 1:
			return &contracts.Result{Status: contracts.StatusFailed, ErrorCode: "conflict"}, nil
		case 2:
			return nil, failed
		default:
			return &contracts.Result{Status: contracts.StatusSucceeded}, nil
		}
	})
	if calls != len(rows) || !errors.Is(err, failed) || contracts.Code(err) != "conflict" {
		t.Fatalf("one failed review must not mask failures or block later attempts: %d calls, %v", calls, err)
	}
}

func TestReviewDispatchStopsOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	rows := []digitalemployeedb.ListDueRow{{TenantID: "tenant-a"}, {TenantID: "tenant-b"}}
	calls := 0
	err := dispatchReviews(ctx, &digitalemployeedb.ListDueParams{}, rows, func(context.Context, gateway.Request) (*contracts.Result, error) {
		calls++
		cancel()
		return &contracts.Result{Status: contracts.StatusSucceeded}, nil
	})
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("worker continued after cancellation: %d calls, %v", calls, err)
	}
}

func TestReviewPageAdvancesPastFailuresAndWraps(t *testing.T) {
	at := pgtype.Timestamptz{Time: time.Unix(100, 0), Valid: true}
	rows := make([]digitalemployeedb.ListDueRow, workerPageSize)
	for i := range rows {
		rows[i] = digitalemployeedb.ListDueRow{TenantID: "a", ID: int64(i + 1), ReviewAt: at, ThroughID: 101}
	}
	cursor := digitalemployeedb.ListDueParams{PageSize: workerPageSize}
	calls := 0
	fail := func(context.Context, gateway.Request) (*contracts.Result, error) {
		calls++
		return nil, contracts.Problem("unavailable")
	}
	err := dispatchReviews(t.Context(), &cursor, rows, fail)
	if contracts.Code(err) != "unavailable" || calls != 100 || cursor.AfterReviewAt != at || cursor.AfterID != 100 || cursor.ThroughID != 101 {
		t.Fatalf("full failed page left cursor %+v after %d calls: %v", cursor, calls, err)
	}
	next := []digitalemployeedb.ListDueRow{{TenantID: "b", ID: 101, ReviewAt: at}}
	err = dispatchReviews(t.Context(), &cursor, next, fail)
	if contracts.Code(err) != "unavailable" || calls != 101 || cursor.AfterReviewAt.Valid || cursor.AfterID != 0 || cursor.PageSize != 100 || cursor.ThroughID != 0 {
		t.Fatalf("short failed page did not wrap: %+v, %v", cursor, err)
	}
}

func TestWorkerQueuesPollIndependently(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var reviews, automatic int
		stopped := make(chan struct{})
		go func() {
			defer close(stopped)
			runQueues(ctx, func() error {
				reviews++
				if reviews == 1 {
					return contracts.Problem("unavailable")
				}
				<-ctx.Done()
				return ctx.Err()
			}, func() error {
				automatic++
				return nil
			})
		}()
		check := func(wantReviews, wantAutomatic int) {
			t.Helper()
			synctest.Wait()
			if reviews != wantReviews || automatic != wantAutomatic {
				t.Fatalf("got %d reviews, %d automatic scans, want %d and %d", reviews, automatic, wantReviews, wantAutomatic)
			}
		}
		check(1, 1)
		time.Sleep(4 * time.Second)
		check(1, 1)
		time.Sleep(time.Second)
		check(2, 2)
		time.Sleep(5 * time.Second)
		check(2, 3)
		cancel()
		check(2, 3)
		select {
		case <-stopped:
		default:
			t.Fatal("queue workers did not stop on cancellation")
		}
	})
}

func TestAutomaticDispatchIsTenantScopedAndIndependent(t *testing.T) {
	rows := []digitalemployeedb.ListAutomaticRow{
		{TenantID: "tenant-a", ID: 10, Revision: 2},
		{TenantID: "tenant-b", ID: 11, Revision: 1},
		{TenantID: "tenant-c", ID: 12, Revision: 5},
	}
	keys := make(map[string]bool)
	failed := errors.New("dispatch failed")
	calls := 0
	err := dispatchAutomatic(t.Context(), &digitalemployeedb.ListAutomaticParams{}, rows, func(ctx context.Context, req gateway.Request) (*contracts.Result, error) {
		row := rows[calls]
		calls++
		p, err := identity.Current(ctx)
		if err != nil || p.Account.ID != 0 || p.TenantID != row.TenantID || len(p.Grants) != 0 {
			t.Fatal("unexpected system principal or tenant")
		}
		if req.Origin != contracts.OriginEvent || req.Name != "digitalEmployee.automation.file" || req.Version != "1.0.0" ||
			len(req.Input) != 2 || req.Input["id"] != row.ID || req.Input["revision"] != row.Revision {
			t.Fatalf("unexpected automatic invocation: %+v", req)
		}
		if req.IdempotencyKey == "" || keys[req.IdempotencyKey] {
			t.Fatal("automatic attempts must use distinct keys")
		}
		keys[req.IdempotencyKey] = true
		switch calls {
		case 1:
			return &contracts.Result{Status: contracts.StatusFailed, ErrorCode: "conflict"}, nil
		case 2:
			return nil, failed
		default:
			return &contracts.Result{Status: contracts.StatusSucceeded}, nil
		}
	})
	if calls != len(rows) || !errors.Is(err, failed) || contracts.Code(err) != "conflict" {
		t.Fatalf("failed filings masked errors or blocked later tenants: %d calls, %v", calls, err)
	}
}

func TestAutomaticPageAdvancesPastFailuresAndWraps(t *testing.T) {
	rows := make([]digitalemployeedb.ListAutomaticRow, workerPageSize)
	for i := range rows {
		rows[i] = digitalemployeedb.ListAutomaticRow{TenantID: "a", ID: int64(i+1) * 2, Revision: 1, ThroughID: 215}
	}
	cursor := digitalemployeedb.ListAutomaticParams{PageSize: workerPageSize}
	calls := 0
	fail := func(context.Context, gateway.Request) (*contracts.Result, error) {
		calls++
		return nil, contracts.Problem("unavailable")
	}
	err := dispatchAutomatic(t.Context(), &cursor, rows, fail)
	if contracts.Code(err) != "unavailable" || calls != 100 || cursor.AfterID != 200 || cursor.PageSize != 100 || cursor.ThroughID != 215 {
		t.Fatalf("full failed page left cursor %+v after %d calls: %v", cursor, calls, err)
	}
	next := []digitalemployeedb.ListAutomaticRow{{TenantID: "b", ID: 215, Revision: 3}}
	err = dispatchAutomatic(t.Context(), &cursor, next, fail)
	if contracts.Code(err) != "unavailable" || calls != 101 || cursor.AfterID != 0 || cursor.PageSize != 100 || cursor.ThroughID != 0 {
		t.Fatalf("short failed page did not wrap: %+v, %v", cursor, err)
	}
	cursor.AfterID = 215
	if err := dispatchAutomatic(t.Context(), &cursor, nil, fail); err != nil || cursor.AfterID != 0 || calls != 101 {
		t.Fatalf("empty page did not wrap: %+v, %v", cursor, err)
	}
}
