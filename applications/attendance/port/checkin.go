package port

import (
	"context"
	"time"

	"horizon/internal/repository/dbgen"
)

// Checkins resolves the published installation and verified account links.
// Resolution is local and can also be used to recheck a snapshot in a tx.
type Checkins interface {
	CheckinFeed(context.Context, dbgen.DBTX, string, int64, []int64) (CheckinFeed, error)
}

type CheckinFeed struct {
	Connection string
	Members    map[int64]string // account ID to an opaque, enterprise-scoped source identity
	Read       func(context.Context, time.Time, time.Time) ([]Checkin, error)
}

type Checkin struct {
	AccountID                                     int64
	At                                            time.Time
	Kind, Direction, Exception                    string
	StandardTime, GroupID, ScheduleID, TimelineID int64
}
