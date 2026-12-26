package approval

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	db "horizon/internal/repository/dbgen/approvaldb"
)

func instanceListFields(base map[string]*c.Schema) map[string]*c.Schema {
	fields := maps.Clone(base)
	fields["groupName"] = c.Text()
	fields["summary"] = c.ConfidentialField(arrayOf(syncObject(map[string]*c.Schema{"label": c.Text(), "value": c.Text()})))
	return fields
}

func instanceSummary(design, snapshot []byte) ([]any, error) {
	var s instanceSnapshot
	if err := json.Unmarshal(snapshot, &s); err != nil {
		return nil, err
	}
	fields, err := approvalSummary(design, s)
	if err != nil {
		return nil, err
	}
	items := make([]any, len(fields))
	for i, field := range fields {
		items[i] = field
	}
	return items, nil
}

func (p Plugin) inboxEntries(base map[string]*c.Schema) []registry.Entry {
	box := c.Enum("pending", "processed", "cc")
	listInput := c.Object(map[string]*c.Schema{
		"box": box, "applicantSearch": c.Text(), "applicantId": c.Int(1, 1<<53-1),
	}, "box")
	getInput := syncObject(map[string]*c.Schema{"box": box, "instanceId": c.Text()})
	fields := instanceListFields(base)
	fields["applicantId"] = c.Int(1, 1<<53-1)
	fields["applicantName"] = c.ConfidentialField(c.Text())
	fields["applicantCode"] = c.ConfidentialField(c.Text())
	fields["firstSeenAt"] = c.Text()
	fields["processedAt"] = c.Text()
	fields["myStatus"] = c.Enum("pending", "approved", "rejected", "transferred", "cc")
	list := syncDefinition("inbox.list", "List approvals received by me", listInput, syncObject(map[string]*c.Schema{"items": arrayOf(syncObject(fields))}))
	detail := maps.Clone(fields)
	detail["syncedAt"] = c.Text()
	detail["actualActions"] = c.ConfidentialField(arrayOf(syncObject(map[string]*c.Schema{"status": c.Text(), "time": c.Text(), "opinion": c.Text()})))
	get := syncDefinition("inbox.get", "Read an approval received by me", getInput, syncObject(detail))
	list.Entities = []string{"approval_instance", "approval_template", "approval_template_version", "account"}
	get.Entities = list.Entities
	return []registry.Entry{
		{Definition: list, Handler: c.Handler{Execute: p.inboxReader("inbox.list")}},
		{Definition: get, Handler: c.Handler{Execute: p.inboxReader("inbox.get")}},
	}
}

func (p Plugin) inboxReader(action string) c.Executor {
	return func(ctx context.Context, in c.Input) (c.Output, error) {
		actor, err := syncActor(ctx, action, false)
		if err != nil {
			return c.Output{}, err
		}
		var req struct {
			Box, InstanceID, ApplicantSearch string
			ApplicantID                      int64
		}
		if err := c.Bind(in, &req); err != nil {
			return c.Output{}, err
		}
		detail := action == "inbox.get"
		rows, err := db.New(p.Core.Pool).ApprovalReceivedInstances(ctx, db.ApprovalReceivedInstancesParams{
			TenantID: actor.TenantID, ActorID: actor.Account.ID, Box: req.Box,
			InstanceID:      pgtype.Text{String: req.InstanceID, Valid: detail},
			ApplicantSearch: strings.TrimSpace(req.ApplicantSearch), ApplicantID: req.ApplicantID,
		})
		if err != nil {
			return c.Output{}, err
		}
		items := make([]any, 0, len(rows))
		for _, row := range rows {
			item, err := inboxItem(row, actor.Account.ID, req.Box, detail)
			if err != nil {
				return c.Output{}, err
			}
			if detail {
				return c.Output{Data: item}, nil
			}
			items = append(items, item)
		}
		if detail {
			return c.Output{}, c.Problem("not_found")
		}
		return c.Output{Data: map[string]any{"items": items}}, nil
	}
}

type inboxParticipant struct {
	AccountID             int64
	Status, Time, Opinion string
}

type inboxNode struct {
	ID, Mode     string
	Participants []inboxParticipant
}

func (n inboxNode) anyApproved() bool {
	return n.Mode == "any" && slices.ContainsFunc(n.Participants, func(a inboxParticipant) bool {
		return a.Status == "approved"
	})
}

// Record the first synchronization that observed this actual step, never the
// submission date. Older snapshots with an existing step and no observation
// timestamp keep an unknown date. Different steps may have the same approver.
func observeInbox(prev instanceSnapshot, next syncDetail) (map[string]string, error) {
	seen := prev.InboxSeen
	if seen == nil {
		seen = map[string]string{}
		if err := recordInboxSteps(seen, prev.Detail, ""); err != nil {
			return nil, err
		}
	}
	return seen, recordInboxSteps(seen, next, next.SyncedAt)
}

func recordInboxSteps(seen map[string]string, d syncDetail, at string) error {
	record := func(step string, account int64) {
		key := fmt.Sprintf("%s/%d", step, account)
		if _, recorded := seen[key]; !recorded && account > 0 {
			seen[key] = at
		}
	}
	switch d.BusinessStatus {
	case "approved", "paid":
		for _, id := range d.Copies {
			record("cc", id)
		}
	case "pending":
		// Normalize the channel's integer IDs and JSON-decoded snapshots alike.
		raw, err := json.Marshal(d.Nodes)
		if err != nil {
			return err
		}
		var nodes []inboxNode
		if err := json.Unmarshal(raw, &nodes); err != nil {
			return err
		}
		for _, node := range nodes {
			if node.anyApproved() {
				continue
			}
			for _, a := range node.Participants {
				if a.Status == "pending" {
					record(node.ID, a.AccountID)
				}
			}
		}
	}
	return nil
}

func inboxItem(row db.ApprovalReceivedInstancesRow, actor int64, box string, detail bool) (map[string]any, error) {
	summary, err := instanceSummary(row.SummaryDesign, row.SummarySnapshot)
	if err != nil {
		return nil, err
	}
	var nodes []inboxNode
	if len(row.Nodes) > 0 {
		if err := json.Unmarshal(row.Nodes, &nodes); err != nil {
			return nil, err
		}
	}
	var seen map[string]string
	if len(row.InboxSeen) > 0 {
		if err := json.Unmarshal(row.InboxSeen, &seen); err != nil {
			return nil, err
		}
	}
	actions := []any{}
	status, processedAt, firstSeen := box, "", ""
	if box == "cc" {
		firstSeen = seen[fmt.Sprintf("cc/%d", actor)]
	}
	for _, node := range nodes {
		observed := seen[fmt.Sprintf("%s/%d", node.ID, actor)]
		for _, a := range node.Participants {
			if a.AccountID != actor {
				continue
			}
			switch a.Status {
			case "pending":
				if row.BusinessStatus != "pending" || node.anyApproved() {
					continue
				}
				if box == "pending" {
					firstSeen = observed
				}
			case "approved", "rejected", "transferred":
				if box == "processed" && (status == box || a.Time >= processedAt) {
					processedAt, status, firstSeen = a.Time, a.Status, observed
				}
			default:
				continue
			}
			if detail {
				actions = append(actions, map[string]any{"status": a.Status, "time": a.Time, "opinion": a.Opinion})
			}
		}
	}
	item := map[string]any{
		"id": row.ID, "instanceId": row.ID, "title": row.Title, "groupName": row.GroupName, "templateCode": row.TemplateCode,
		"version": row.Version, "externalNo": row.ExternalNo.String, "submittedAt": row.CreatedAt.Time.UTC().Format(time.RFC3339),
		"submissionStatus": "accepted", "businessStatus": row.BusinessStatus, "syncStatus": row.SyncStatus, "summary": summary,
		"applicantId": row.ApplicantID, "applicantName": row.ApplicantName, "applicantCode": row.ApplicantCode,
		"myStatus": status, "firstSeenAt": firstSeen, "processedAt": processedAt,
	}
	if detail {
		item["syncedAt"] = row.SyncedAt
		item["actualActions"] = actions
	}
	return item, nil
}
