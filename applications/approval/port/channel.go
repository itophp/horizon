// Package port defines the server-side delivery contract owned by approval.
package port

import (
	"context"
	"horizon/applications/approval/routing"
	"horizon/internal/repository/dbgen"
	"time"
)

type Option struct{ Key, Label string }
type Field struct {
	Options                          []Option
	Key, Label, Type, Hint, CalcRole string
	Required, Multiple, Workdays     bool
	Unit, LinkTitle, LinkURL         string
	PerDaySeconds, Distance          int
	Print                            *bool
	Children                         []Field
}

// ChannelError carries only the public operation and numeric provider code.
type ChannelError struct {
	Stage string `json:"stage"`
	Code  int    `json:"code"`
}

type Binding struct {
	Status             string            `json:"status"`
	Reason             string            `json:"reason,omitempty"`
	ChannelError       *ChannelError     `json:"channelError,omitempty"`
	OrganizationIDs    []int64           `json:"organizationIds"`
	ExternalTemplateID string            `json:"externalTemplateId,omitempty"`
	FieldIDs           map[string]string `json:"fieldIds,omitempty"`
	Vacations          []Option          `json:"vacations,omitempty"`
}

type Attachment struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Origin    string `json:"origin"`
	SourceRef string `json:"sourceRef"`
	Available bool   `json:"available"`
}

// FormState contains only server-calculated and visibility data from a
// verified response. Display input values from the original submission.
type FormState struct {
	Hidden  bool
	Seconds *int64
	Rows    []map[string]FormState
}
type Detail struct {
	Form           map[string]FormState
	BusinessStatus string           `json:"businessStatus"`
	ChannelStatus  int              `json:"channelStatus"`
	SyncedAt       string           `json:"syncedAt"`
	Sequence       int64            `json:"sequence"`
	Nodes          []map[string]any `json:"nodes"`
	Copies         []int64          `json:"ccAccountIds"`
	Comments       []map[string]any `json:"comments"`
	Files          []Attachment     `json:"attachments"`
	// Private channel references, never returned by the read capability.
	Media map[string]string `json:"media"`
}

// Values are validated by approval. File references are filled only after claim.
type Content struct {
	ID, Kind, Text, Number, Money string
	Date                          time.Time
	Choices                       []string
	Contacts                      []Contact
	Related                       []string
	Range                         *TimeRange
	Location                      *Location
	Bank                          *BankAccount
	Punch                         *Punch
	Shift                         *Shift
	Files                         []File
	Rows                          [][]Content
}
type Punch struct {
	Time, Direction, Reason string
}
type Shift struct {
	Date, From, To, Reason string
}
type Contact struct {
	ID   int64
	Name string
}
type TimeRange struct {
	Begin, End                 time.Time
	Seconds                    int64
	Unit, LeaveKey, LeaveLabel string
	Days                       []Day
}
type Day struct {
	Date    time.Time
	Seconds int64
}
type Location struct {
	Latitude, Longitude, Title, Address string
	Time                                int64
}
type BankAccount struct {
	AccountType                        int
	AccountName, AccountNumber, Remark string
	Bank                               struct {
		BankAlias, BankAliasCode, Province, City, BankBranchName, BankBranchID string
		ProvinceCode, CityCode                                                 int
	}
}
type File struct{ ID string }
type Submission struct {
	CreatorID, DepartmentID int64
	TemplateID, Title       string
	Nodes                   []routing.ResolvedNode
	Copies                  []int64
	Contents                []Content
}
type Expected struct {
	Participants       map[int64]string
	ExternalTemplateID string
	Nodes              []routing.ResolvedNode
}
type Notice struct{ Connection, Number, EventKey string }
type Directory interface {
	// Resolve all organizations against one published tenant configuration.
	// The reason is safe to show for IDs absent from the returned map.
	ForOrganizations(ctx context.Context, db dbgen.DBTX, tenant string, ids []int64) (connections map[int64]Connection, missingReason string, err error)
	ForKey(context.Context, dbgen.DBTX, string, string) (Connection, error)
	SyncTenants(context.Context) ([]string, error)
	ApplicationID() string
	Installation() string
}
type Connection interface {
	Timezone() *time.Location
	Key() string
	Revision() int64
	ApplicantLinked(context.Context, dbgen.DBTX, int64) (bool, error)
	// Prepare and Compile are local operations, safe inside a claim transaction.
	Prepare(context.Context, dbgen.DBTX, Submission) (Plan, error)
	Compile(string, []Field, *ExistingForm) (Publication, error)
	ReadDetail(context.Context, string, Expected, int64) (Detail, string, error)
	ApprovalNumbers(context.Context, time.Time, time.Time, string) ([]string, string, error)
	Download(context.Context, string, int64) ([]byte, error)
}

// ExistingForm comes from a verified publication on the same connection.
// A nil form means create. Unchanged forms only need a readback.
type ExistingForm struct {
	ExternalTemplateID string
	FieldIDs           map[string]string
	Update             bool
}
type Publication interface {
	Publish(context.Context, []int64) Binding
}
type Plan interface {
	// DigestInput preserves the exact destination and encoded values for preview confirmation.
	DigestInput() (map[int64]string, int64, any)
	NotifyType() int
	Upload(context.Context, string, []byte) (string, error)
	Submit(context.Context) (number, status, reason string)
}
