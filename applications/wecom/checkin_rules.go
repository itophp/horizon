package wecom

import (
	"context"
	"errors"
	"time"

	"horizon/applications/attendance/port"
	"horizon/applications/wecom/channel"
	c "horizon/foundation/kernel/capability/contracts"
)

type checkinRules struct {
	conn  *channel.Connection
	users map[string]int64
}

func (r checkinRules) Groups(ctx context.Context) ([]port.CheckinGroup, error) {
	groups, err := r.conn.CheckinGroups(ctx, r.users)
	if err != nil {
		return nil, c.Invalid("attendanceWecomRead", "", "")
	}
	return groups, nil
}
func (r checkinRules) ForDay(ctx context.Context, day time.Time) (map[int64]port.CheckinRule, error) {
	rules, err := r.conn.CheckinOptions(ctx, r.users, day)
	if err != nil {
		return nil, c.Invalid("attendanceWecomRead", "", "")
	}
	return rules, nil
}
func (r checkinRules) Update(ctx context.Context, group port.CheckinGroup, accounts []int64, times []port.CheckinTime) error {
	err := r.conn.UpdateCheckinGroup(ctx, r.users, group, accounts, times)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, channel.ErrUnknown):
		return c.Invalid("attendanceWecomUnknown", "", "")
	case errors.Is(err, channel.ErrRejected):
		return c.Invalid("attendanceWecomRule", "groupId", "")
	default:
		return c.Invalid("attendanceWecomRead", "", "")
	}
}
