package digitalemployees

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/identity"
)

func runTarget(tenant string) (string, contracts.Input) {
	return tenant, contracts.Input{"id": int64(7), "action": "claim"}
}

func TestRunDispatchIsTenantScopedAndIndependent(t *testing.T) {
	tenants := []string{"tenant-a", "tenant-b", "tenant-a"}
	keys := make(map[string]bool)
	failed := errors.New("dispatch failed")
	calls := 0
	err := dispatchPage(t.Context(), tenants, func(ctx context.Context, req gateway.Request) (*contracts.Result, error) {
		tenant := tenants[calls]
		calls++
		p, err := identity.Current(ctx)
		if err != nil || p.Account.ID != 0 || p.TenantID != tenant || len(p.Grants) != 0 {
			t.Fatal("unexpected system principal or tenant")
		}
		if req.Origin != contracts.OriginEvent || req.Name != "digitalEmployee.run.advance" || req.Version != "1.0.0" ||
			len(req.Input) != 2 || req.Input["id"] != int64(7) || req.Input["action"] != "claim" {
			t.Fatalf("unexpected invocation: %+v", req)
		}
		if req.IdempotencyKey == "" || keys[req.IdempotencyKey] {
			t.Fatal("worker attempts must use distinct keys")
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
	}, advance, "digital-employee-run:", runTarget)
	if calls != len(tenants) || !errors.Is(err, failed) || contracts.Code(err) != "conflict" {
		t.Fatalf("one failed claim must not mask failures or block later attempts: %d calls, %v", calls, err)
	}
}

func TestRunDispatchStopsOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	err := dispatchPage(ctx, []string{"tenant-a", "tenant-b"}, func(context.Context, gateway.Request) (*contracts.Result, error) {
		calls++
		cancel()
		return &contracts.Result{Status: contracts.StatusSucceeded}, nil
	}, advance, "digital-employee-run:", runTarget)
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("worker continued after cancellation: %d calls, %v", calls, err)
	}
}

func TestRunQueueRetriesAndStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		scans := 0
		stopped := make(chan struct{})
		go func() {
			defer close(stopped)
			pollQueue(ctx, advance, func() error {
				scans++
				if scans == 1 {
					return contracts.Problem("unavailable")
				}
				return nil
			})
		}()
		synctest.Wait()
		if scans != 1 {
			t.Fatal("worker did not scan immediately")
		}
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if scans != 2 {
			t.Fatal("failed scan was not retried")
		}
		cancel()
		synctest.Wait()
		select {
		case <-stopped:
		default:
			t.Fatal("worker did not stop on cancellation")
		}
	})
}
