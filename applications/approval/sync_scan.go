package approval

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	db "horizon/internal/repository/dbgen/approvaldb"
)

type scanPosition struct {
	Start  int64  `json:"start"`
	End    int64  `json:"end"`
	Cursor string `json:"cursor"`
}
type scanKey struct{}
type scanPage struct {
	position db.ApprovalSaveScanParams
	numbers  []string
}

// Read one page per connection per tick. The cursor and matched local
// notifications commit together, so interruption repeats only uncommitted work.
func (p Plugin) scanApprovals(ctx context.Context, gw *gateway.Gateway, tenant string, now time.Time) error {
	rows, err := db.New(p.Core.Pool).ApprovalScanConnections(ctx, tenant)
	if err != nil {
		return err
	}
	var failures []error
	for _, row := range rows {
		if err := p.scanConnection(ctx, gw, tenant, now, row); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
func (p Plugin) scanConnection(ctx context.Context, gw *gateway.Gateway, tenant string, now time.Time, row db.ApprovalScanConnectionsRow) error {
	conn, err := p.Config.ForKey(ctx, p.Core.Pool, tenant, row.ConnectionKey)
	if err != nil {
		return err
	}
	position := scanPosition{Start: row.Oldest.Time.Unix()}
	if len(row.Payload) > 0 {
		if err = json.Unmarshal(row.Payload, &position); err != nil {
			return err
		}
	}
	if position.End == 0 {
		position.End = min(position.Start+86400, now.Unix())
	}
	if position.End <= position.Start {
		return nil
	}
	numbers, next, err := conn.ApprovalNumbers(ctx, time.Unix(position.Start, 0), time.Unix(position.End, 0), position.Cursor)
	if err != nil {
		return err
	}
	position.Cursor = next
	if next == "" {
		position = scanPosition{Start: position.End}
	}
	payload, err := json.Marshal(position)
	if err != nil {
		return err
	}
	page := scanPage{db.ApprovalSaveScanParams{TenantID: tenant, ConnectionKey: row.ConnectionKey, Previous: row.Payload, Payload: payload}, numbers}
	token := fmt.Sprintf("batch:%x", sha256.Sum256([]byte(fmt.Sprintf("%s:%s:%s", row.ConnectionKey, row.Payload, payload))))
	return invokeSync(context.WithValue(ctx, scanKey{}, page), gw, tenant, "approval.sync.reconcile", token, c.Input{"cursor": token})
}

func (page scanPage) save(ctx context.Context, q *db.Queries, tenant, batch string) (c.Output, error) {
	if page.position.TenantID != tenant {
		return c.Output{}, c.Problem("forbidden")
	}
	changed, err := q.ApprovalSaveScan(ctx, page.position)
	if err != nil {
		return c.Output{}, err
	}
	if changed != 1 {
		return c.Output{}, c.Problem("conflict")
	}
	if err = q.ApprovalScanQueue(ctx, db.ApprovalScanQueueParams{TenantID: tenant, ConnectionKey: page.position.ConnectionKey, Batch: batch, Numbers: page.numbers}); err != nil {
		return c.Output{}, err
	}
	result := syncResult("", "pending", "approval.sync.scheduled", batch)
	result.Events[0].AggregateType = "approval_inbox"
	return result, nil
}
