// Package port defines the server-side delivery contract owned by approval.
package port

import (
	"context"
	"horizon/applications/approval/routing"
	"time"
)

type Option struct{ Key, Label string }
type Field struct {
	Options                          []Option
	Key, Label, Type, Hint, CalcRole string
	Required                         bool
	Print                            *bool
	Children                         []Field
}

type Binding struct {
	Status             string            `json:"status"`
	Reason             string            `json:"reason,omitempty"`
	OrganizationIDs    []int64           `json:"organizationIds"`
	ExternalTemplateID string            `json:"externalTemplateId,omitempty"`
	FieldIDs           map[string]string `json:"fieldIds,omitempty"`
}

type Attachment struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Origin    string `json:"origin"`
	SourceRef string `json:"sourceRef"`
	Available bool   `json:"available"`
}

type Detail struct {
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
	Files                         []File
	Rows                          [][]Content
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
	ExternalTemplateID string
	Nodes              []routing.ResolvedNode
}
type Notice struct{ Connection, Number, EventKey string }
type Directory interface {
	ForOrganization(string, int64) (Connection, error)
	ForKey(string, string) (Connection, error)
	Timezone() *time.Location
	SyncTenants() []string
	ApplicationID() string
	Installation() string
}
type Connection interface {
	Key() string
	Revision() int64
	// Prepare and Compile are local operations, safe inside a claim transaction.
	Prepare(Submission) (Plan, error)
	Compile(string, []Field) (Publication, error)
	ReadDetail(context.Context, string, Expected, int64) (Detail, string, error)
	ApprovalNumbers(context.Context, time.Time, time.Time, string) ([]string, string, error)
	Download(context.Context, string, int64) ([]byte, error)
}
type Publication interface {
	Publish(context.Context, []int64, string) Binding
}
type Plan interface {
	// DigestInput preserves the exact destination and encoded values for preview confirmation.
	DigestInput() (map[int64]string, int64, any)
	NotifyType() int
	Upload(context.Context, string, []byte) (string, error)
	Submit(context.Context) (number, status, reason string)
}
