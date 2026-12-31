package digitalemployees

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/identity"
)

func TestObservationShapes(t *testing.T) {
	type row struct {
		ID int64 `json:"id"`
	}
	for _, test := range []struct {
		name  string
		data  any
		facts string
		empty bool
	}{
		{"null", nil, "null", true},
		{"empty object", map[string]any{}, "{}", true},
		{"empty collection", map[string]any{"items": []row{}}, `{"items":[]}`, true},
		{"empty page", map[string]any{"items": []row{}, "total": 0}, `{"items":[],"total":0}`, true},
		{"empty numbered page", map[string]any{"items": []row{}, "page": 2, "pageSize": 20, "total": 5}, `{"items":[],"page":2,"pageSize":20,"total":5}`, true},
		{"empty cursor page", map[string]any{"items": []row{}, "nextCursor": "", "hasMore": false}, `{"hasMore":false,"items":[],"nextCursor":""}`, true},
		{"no authorized rows with counters", map[string]any{"items": []row{}, "all": 0, "registration": true}, `{"all":0,"items":[],"registration":true}`, true},
		{"null collection", map[string]any{"items": []row(nil), "total": 0}, `{"items":null,"total":0}`, true},
		{"scalar items", map[string]any{"items": 0}, `{"items":0}`, false},
		{"object", row{42}, `{"id":42}`, false},
		{"page", map[string]any{"items": []row{{42}}}, `{"items":[{"id":42}]}`, false},
		{"empty array", []*row{}, "[]", true},
		{"typed array", []*row{{9007199254740993}}, `[{"id":9007199254740993}]`, false},
		{"ordered nested array", json.RawMessage(`[2,[1],false]`), `[2,[1],false]`, false},
		{"false", false, "false", false},
		{"zero", 0, "0", false},
		{"string", "", `""`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			data, err := normalizeObservation(test.data)
			if err != nil {
				t.Fatal(err)
			}
			facts, err := json.Marshal(data)
			if err != nil || string(facts) != test.facts || emptyObservation(data, contracts.Definition{}) != test.empty {
				t.Fatalf("facts=%s empty=%v err=%v", facts, emptyObservation(data, contracts.Definition{}), err)
			}
		})
	}
	detail := contracts.Definition{ObjectKey: "batch", Output: contracts.Object(map[string]*contracts.Schema{"id": contracts.Int(1, 100)}, "id")}
	record := map[string]any{"items": []any{}, "id": json.Number("42"), "status": "committed", "total": 0}
	if emptyObservation(record, detail) || !emptyObservation(record, contracts.Definition{}) {
		t.Fatal("only an identified detail can have empty child rows")
	}
	delete(record, "id")
	if !emptyObservation(record, detail) {
		t.Fatal("an invisible object cannot be recovered from metadata")
	}
	if _, err := normalizeObservation(json.RawMessage("[")); err == nil {
		t.Fatal("invalid observation was accepted")
	}
}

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
