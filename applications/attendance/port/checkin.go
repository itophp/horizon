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
	Rules      CheckinRules
}

// Rules expose local account IDs only. The enterprise, credentials and
// enterprise member identifiers stay inside the WeCom integration.
type CheckinRules interface {
	Groups(context.Context) ([]CheckinGroup, error)
	ForDay(context.Context, time.Time) (map[int64]CheckinRule, error)
	Update(context.Context, CheckinGroup, []int64, []CheckinTime) error
}

type CheckinGroup struct {
	ID       int64
	Name     string
	Accounts []int64
}

type CheckinTime struct {
	Start, End int // seconds since local midnight
}

type CheckinRule struct {
	GroupID     int64
	Type        int
	Unsupported bool
	Times       []CheckinTime
}

type Checkin struct {
	AccountID                                     int64
	At                                            time.Time
	Kind, Direction, Exception                    string
	StandardTime, GroupID, ScheduleID, TimelineID int64
}
