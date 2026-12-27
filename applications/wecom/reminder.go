package wecom

import (
	"context"
	"errors"

	hrport "horizon/applications/hr/port"
	"horizon/applications/wecom/channel"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen/identitydb"
)

func (p Plugin) SendReminder(ctx context.Context, tenant string, recipient int64, day string) error {
	db := p.Store.Core.Pool
	if err := directoryEnabled(ctx, db, tenant); err != nil {
		return err
	}
	cfg, err := p.Store.Resolve(ctx, db, tenant)
	if err != nil {
		return c.Problem("unavailable")
	}
	conn := cfg.Directory()
	members, err := identitydb.New(db).WecomApprovalMembers(ctx, identitydb.WecomApprovalMembersParams{
		TenantID: tenant, CorpKey: conn.CorpKey(), AccountIds: []int64{recipient},
	})
	if err != nil {
		return err
	}
	if len(members) != 1 {
		return c.Problem("unavailable")
	}
	err = conn.SendMemberText(ctx, members[0].WecomUserid, day+" 人事提醒：你有待跟进的人事事项，请登录工作台查看提醒中心。")
	if errors.Is(err, channel.ErrUnknown) {
		return hrport.ErrReminderUncertain
	}
	if err != nil {
		return c.Problem("unavailable")
	}
	return nil
}
