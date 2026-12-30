package engine

import "time"

// Span is a half-open interval of actual instants. Window is a recurring
// interval of local clock minutes. End before Start denotes a night interval.
type Span struct{ Start, End time.Time }

type Window struct{ Start, End int }

type Leave struct {
	Kind string // personal, annual, comp, sick or another approved category
	Span
}

// WorkRule is the effective rule for this employee and date. In particular,
// paid overtime is resolved per day type and never inferred from a job title.
type WorkRule struct {
	StandardMinutes int
	Windows, Breaks []Window
	Alternating     bool // Saturdays contribute to the monthly half quota
	FlexibleUntil   int  // latest allowed first arrival, local minutes
	FreePunches     int  // required count when using free punches
	MinGapMinutes   int
	RequiredMinutes int  // free punch duration requirement
	OvertimeStart   int  // local minute, 0 disables this clock threshold
	OvertimeAfter   int  // actual minutes, 0 disables this duration threshold
	PaidOvertime    bool // monthly, eligible after offset
	MandatoryPay    bool // monthly, eligible before offset
}

// WorkInput carries verified facts only. An approval window is not proof of
// work. Adjacent punches allow night work to be paired across a date boundary.
type WorkInput struct {
	Day
	Rule            WorkRule
	Adjacent        []Card
	Leave           []Leave
	ExemptWork      []Span
	Overtime        []Span
	Makeup          bool // calendar-mandated working day
	RestDay         bool
	ReservedMinutes int // original extra minutes already used or held for comp leave
}

// DayMetrics contains no approval metadata. Segments show complete intervals
// on their starting day. Durations count only the part on this civil date.
type DayMetrics struct {
	Date                                             time.Time
	PayType                                          string
	StandardMinutes                                  int
	Pending                                          bool
	Issue                                            string
	Remind                                           bool
	Segments                                         []Span
	ActualMinutes, NormalMinutes, ExtraMinutes       int
	ReviewMinutes                                    int // outside approved overtime, not yet allocatable
	HolidayMinutes, RequiredMinutes                  int
	LateSeconds, EarlySeconds, LateCount, EarlyCount int
	LeaveMinutes                                     map[string]int
	Alternating, Makeup, PaidOvertime, MandatoryPay  bool
	SaturdayMinutes, ReservedMinutes                 int
	SaturdayAdjustment                               float64
	// Populated by Settle after all dates have been reconciled.
	OffsetMinutes, UsedExtraMinutes, PayableMinutes int
}

type LeaveTotal struct {
	Minutes, RemainderMinutes int
	Days                      float64
	MixedStandard             bool // HR must determine the basis before folding into half days
}

// PayMetrics separates how much leave was offset (by leave date) from how
// much additional work was used (by work date), even across a pay change.
type PayMetrics struct {
	ActualMinutes, NormalMinutes, ExtraMinutes                          int
	RequiredMinutes, HolidayMinutes                                     int
	EffectiveDays                                                       float64
	PersonalMinutes, OffsetMinutes, NetPersonalMinutes                  int
	ReservedMinutes, UsedExtraMinutes, RemainingMinutes, PayableMinutes int
	PendingDays                                                         int
}

type MonthMetrics struct {
	PayMetrics
	Days                                                                  []DayMetrics // chronological copies, with Saturday and allocation adjustments
	SaturdayTargetMinutes, SaturdayMinutes                                int
	LateSeconds, EarlySeconds, LateCount, EarlyCount, LateDays, EarlyDays int
	FullAttendance                                                        bool
	FullAttendanceReview                                                  bool
	Leave                                                                 map[string]LeaveTotal
	ByPayType                                                             map[string]PayMetrics
}
