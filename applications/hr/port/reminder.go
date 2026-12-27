// Package port describes the transport used for an HR reminder, independent of the channel.
package port

import (
	"context"
	"errors"
)

var ErrReminderUncertain = errors.New("reminder outcome unknown")

// ReminderMessenger accepts a trusted account, never a free-form external
// recipient. A delivery with an uncertain outcome must not be retried.
type ReminderMessenger interface {
	SendReminder(ctx context.Context, tenant string, recipient int64, day string) error
}
