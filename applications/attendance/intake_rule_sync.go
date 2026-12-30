package attendance

import (
	"context"
	"slices"

	"horizon/applications/attendance/port"
	c "horizon/foundation/kernel/capability/contracts"
)

func (p Plugin) sendRules(ctx context.Context, in c.Input) (c.Output, error) {
	scope, err := p.ruleScope(ctx, ruleSyncName, "")
	if err != nil {
		return c.Output{}, err
	}
	groups, err := scope.api.Groups(ctx)
	if err != nil {
		return c.Output{}, err
	}
	id := integer(in, "groupId")
	for _, group := range groups {
		if group.ID == id {
			return scope.applyGroup(ctx, group)
		}
	}
	return c.Output{}, c.Invalid("attendanceWecomRule", "groupId", "")
}

// An external group is a whole-set update. Reject partial rosters and mixed
// plans. A member may leave only if their current policy points elsewhere.
func (s ruleScope) applyGroup(ctx context.Context, group port.CheckinGroup) (c.Output, error) {
	invalid := c.Invalid("attendanceWecomRule", "groupId", "")
	managed := map[int64]bool{}
	affected := map[int64]bool{}
	var policyID int64
	var slots []port.CheckinTime
	var accounts []int64
	for _, m := range s.members {
		account := m.person.AccountID
		if account != 0 {
			if _, ok := managed[account]; ok {
				return c.Output{}, invalid
			}
			managed[account] = m.linked && m.rule.ID > 0 && m.rule.WecomGroupID > 0
		}
		if m.rule.WecomGroupID != group.ID {
			continue
		}
		next, ok := m.slots()
		if !managed[account] || !ok || slots != nil && !slices.Equal(slots, next) {
			return c.Output{}, invalid
		}
		if slots == nil {
			policyID, slots = m.rule.ID, next
		}
		affected[account] = true
		accounts = append(accounts, account)
	}
	if len(accounts) == 0 {
		return c.Output{}, invalid
	}
	for _, account := range group.Accounts {
		if !managed[account] {
			return c.Output{}, invalid
		}
		affected[account] = true
	}
	slices.Sort(accounts)
	if err := s.api.Update(ctx, group, accounts, slots); err != nil {
		return c.Output{}, err
	}
	// The event only records dispatch. The individual results below describe
	// observed effective rules, including mismatches and missing members.
	result, err := s.readback(ctx, affected)
	if err != nil {
		return c.Output{}, err
	}
	result.Events = receipt(policyID, policyEntity, ruleSentEvent).Events
	return result, nil
}
