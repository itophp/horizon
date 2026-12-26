package approval

import (
	"horizon/applications/approval/port"
	"horizon/applications/approval/routing"
)

type syncDetail = port.Detail
type syncAttachment = port.Attachment
type instanceSnapshot struct {
	ExternalParticipants map[int64]string `json:"externalParticipants"`
	FieldIDs             map[string]string
	Vacations            []option
	RequiredKeys         []string               `json:"requiredKeys,omitempty"`
	BranchName           string                 `json:"branchName,omitempty"`
	DepartmentID         int64                  `json:"departmentId"`
	SubmissionStatus     string                 `json:"submissionStatus"`
	ExternalTemplateID   string                 `json:"externalTemplateId"`
	ConfigRevision       int64                  `json:"configRevision"`
	Values               map[string]any         `json:"values"`
	Nodes                []routing.ResolvedNode `json:"nodes"`
	Copies               []int64                `json:"ccAccountIds"`
	Total                string                 `json:"total"`
	SyncStatus           string                 `json:"syncStatus"`
	Detail               syncDetail             `json:"detail"`
	InboxSeen            map[string]string      `json:"inboxSeen"`
	Attempts             int                    `json:"syncAttempts"`
	SyncRevision         int64                  `json:"syncRevision"`
}
