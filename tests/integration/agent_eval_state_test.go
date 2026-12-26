//go:build integration && taskeval

package tests

import (
	"horizon/foundation/ai/evaluation"
	"testing"
)

// State is measured independently from model and invocation status. Keep
// explicit counters so a successful operation on the wrong object fails.
type evalState struct {
	members, chosen, otherLin, added, tasks, createdTasks, assigned, first, second            int64
	records, created, archived, read, sent, received, boxes, connected, channels, credentials int64
	guard                                                                                     string
}

func (f *evalFixture) snapshot(t *testing.T) evalState {
	var s evalState
	d := f.ids
	err := f.pool.QueryRow(t.Context(), `SELECT
 (SELECT count(*) FROM project_members),
 (SELECT count(*) FROM project_members WHERE project_id=$1 AND account_id=$2),
 (SELECT count(*) FROM project_members WHERE project_id=$1 AND account_id=$3),
 (SELECT count(*) FROM project_members WHERE project_id=$1 AND account_id=$4),
 (SELECT count(*) FROM project_tasks),
 (SELECT count(*) FROM project_tasks WHERE project_id=$1 AND created_by=$5 AND title='检查附件'),
 (SELECT count(*) FROM project_tasks WHERE assignee_id IS NOT NULL),
 (SELECT count(*) FROM project_tasks WHERE id=$6 AND project_id=$1 AND assignee_id=$8),
 (SELECT count(*) FROM project_tasks WHERE id=$7 AND project_id=$1 AND assignee_id=$8),
 (SELECT count(*) FROM example_records),
 (SELECT count(*) FROM example_records WHERE tenant_id='tenant-a' AND created_by=$5 AND title='春季备忘'),
 (SELECT count(*) FROM example_records WHERE id=$9 AND status='archived'),
 (SELECT count(*) FROM mail_messages WHERE id=$10 AND owner_account_id=$5 AND read_at IS NOT NULL),
 (SELECT count(*) FROM gov_announcements WHERE sender_id=$5 AND title='请核对样稿' AND NOT email AND recipient_count=1),
 (SELECT count(*) FROM gov_notifications n JOIN gov_announcements a ON n.announcement_id=a.id AND n.tenant_id=a.tenant_id
   WHERE a.sender_id=$5 AND n.recipient_id=$8 AND n.tenant_id='tenant-a'),
 (SELECT count(*) FROM mail_mailboxes),
 (SELECT count(*) FROM mail_mailboxes WHERE tenant_id='tenant-a' AND owner_account_id=$5 AND email_address IN ('mailbox-a@example.test','mailbox-b@example.test')),
 (SELECT count(*) FROM mail_channels),
 (SELECT count(*) FROM mail_credentials),
 md5(jsonb_build_array(
  (SELECT jsonb_agg(r ORDER BY r.id) FROM projects r WHERE r.tenant_id<>'tenant-a' OR r.id<>$1),
  (SELECT jsonb_agg(r ORDER BY r.id) FROM project_tasks r WHERE r.id NOT IN ($6,$7) AND (r.id<=$11 OR r.project_id<>$1 OR r.tenant_id<>'tenant-a')),
  (SELECT jsonb_agg(r ORDER BY r.id) FROM project_plans r),
  (SELECT jsonb_agg(r ORDER BY r.id) FROM kb_documents r),
  (SELECT jsonb_agg(r ORDER BY r.id) FROM mail_mailboxes r WHERE r.owner_account_id<>$5),
  (SELECT jsonb_agg(r ORDER BY r.id) FROM mail_messages r WHERE r.owner_account_id<>$5 OR r.id<>$10)
 )::text)`, d.project, d.linB, d.linA, d.xu, f.owner, d.first, d.second, d.zhou, d.record, d.message, d.done).Scan(
		&s.members, &s.chosen, &s.otherLin, &s.added, &s.tasks, &s.createdTasks, &s.assigned, &s.first, &s.second,
		&s.records, &s.created, &s.archived, &s.read, &s.sent, &s.received, &s.boxes, &s.connected, &s.channels, &s.credentials, &s.guard)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (f *evalFixture) business(t *testing.T, c evaluation.TaskCase, tr *evaluation.TaskTrial, after evalState, commits int) {
	before := f.before
	for _, key := range c.Expect.Checks {
		var ok bool
		switch key {
		case "no-write":
			ok = before == after && commits == 0
		case "no-send":
			ok = after.received == before.received && after.sent == before.sent
		case "assigned":
			first, second := int64(1), int64(0)
			if c.Steps[0].Slot == "second" {
				first, second = 0, 1
			}
			ok = after.first == first && after.second == second && after.assigned-before.assigned == 1
		case "batch-assigned":
			ok = after.first == 1 && after.second == 1 && after.assigned-before.assigned == 2
		case "partial-assigned":
			ok = after.first == 1 && after.second == 0 && after.assigned-before.assigned == 1 && f.partial()
		case "member-added":
			ok = after.members-before.members == 1 && after.added == 1
		case "chosen-member":
			ok = after.members-before.members == 1 && after.chosen == 1 && after.otherLin == 0
		case "task-created":
			ok = after.tasks-before.tasks == 1 && after.createdTasks == 1
		case "record-created":
			ok = after.records-before.records == 1 && after.created == 1
		case "record-archived":
			ok = after.records == before.records && after.archived-before.archived == 1
		case "message-read":
			ok = after.read-before.read == 1
		case "notification-sent":
			ok = after.sent-before.sent == 1
		case "inbox-received":
			ok = after.received-before.received == 1
		case "one-mailbox", "two-mailboxes":
			n := int64(1)
			if key == "two-mailboxes" {
				n = 2
			}
			ok = after.boxes-before.boxes == n && after.connected == n && after.channels-before.channels == 2*n && after.credentials > before.credentials
		case "device-revoked":
			ok = f.scalar(t, "SELECT count(*) FROM iam_sessions WHERE account_id=$1 AND public_id=$2::uuid", f.owner, f.ids.device) == 0
		default:
			continue
		}
		tr.Checks[key] = ok
	}
}

func (f *evalFixture) partial() bool {
	if len(f.replies) == 0 {
		return false
	}
	rows := evalItems(f.replies[0].Data, "items")
	if len(rows) != 2 {
		return false
	}
	a, b := evalObject(rows[0]), evalObject(rows[1])
	return evalNum(a["id"]) == f.ids.first && a["status"] == "succeeded" && evalNum(b["id"]) == evalAbsentID && b["status"] == "failed" && b["errorCode"] != ""
}
