package wecom

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"

	"horizon/applications/attendance/port"
	"horizon/applications/wecom/channel"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
	"horizon/internal/repository/dbgen/identitydb"
)

func (p Plugin) CheckinFeed(ctx context.Context, db dbgen.DBTX, tenant string, org int64, accounts []int64) (port.CheckinFeed, error) {
	if err := directoryEnabled(ctx, db, tenant); err != nil {
		return port.CheckinFeed{}, err
	}
	cfg, err := p.Store.Resolve(ctx, db, tenant)
	if err != nil {
		var field channel.Issue
		if errors.As(err, &field) {
			return port.CheckinFeed{}, c.Invalid("attendanceWecomRead", "", "")
		}
		return port.CheckinFeed{}, c.Problem("unavailable")
	}
	conn, err := cfg.ForOrganization(tenant, org)
	if err != nil {
		return port.CheckinFeed{}, c.Problem("unavailable")
	}
	members, err := identitydb.New(db).WecomApprovalMembers(ctx, identitydb.WecomApprovalMembersParams{
		TenantID: tenant, CorpKey: conn.CorpKey(), AccountIds: accounts,
	})
	if err != nil {
		return port.CheckinFeed{}, err
	}
	byUser := make(map[string]int64, len(members))
	ids := make(map[int64]string, len(members))
	for _, m := range members {
		byUser[m.WecomUserid] = m.AccountID
		ids[m.AccountID] = fmt.Sprintf("%x", sha256.Sum256([]byte(conn.CorpKey()+"\x00"+strings.ToLower(m.WecomUserid))))
	}
	return port.CheckinFeed{Connection: conn.Key(), Members: ids, Rules: checkinRules{conn, byUser}, Read: func(ctx context.Context, from, end time.Time) ([]port.Checkin, error) {
		rows, err := conn.ReadCheckins(ctx, byUser, from, end)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if errors.Is(err, channel.ErrCredentials) || errors.Is(err, channel.ErrRejected) {
				return nil, c.Invalid("attendanceWecomRead", "", "")
			}
			return nil, c.Problem("unavailable")
		}
		return rows, nil
	}}, nil
}
