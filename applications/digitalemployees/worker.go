package digitalemployees

import (
	"context"
	"errors"
	"log/slog"
	"time"

	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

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
