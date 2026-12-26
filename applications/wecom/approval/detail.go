package approval

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"horizon/applications/approval/port"
	"horizon/applications/wecom/channel"
)

type remotePerson struct {
	UserID string `json:"userid"`
}
type remoteAction struct {
	remotePerson
	Approver remotePerson `json:"approver"`
	Status   int          `json:"sp_status"`
	Opinion  *int         `json:"sp_yj"`
	Speech   string       `json:"speech"`
	Time     int64        `json:"sptime"`
	Media    []string     `json:"media_id"`
	MediaIDs []string     `json:"media_ids"`
}
type remoteStep struct {
	Kind     int            `json:"node_type"`
	Relation int            `json:"apv_rel"`
	Type     int            `json:"approverattr"`
	Details  []remoteAction `json:"details"`
	Sub      []remoteAction `json:"sub_node_list"`
}
type remoteComment struct {
	ID    string       `json:"commentid"`
	User  remotePerson `json:"commentUserInfo"`
	Time  int64        `json:"commenttime"`
	Text  string       `json:"commentcontent"`
	Media []string     `json:"media_id"`
}

type syncAttachment = port.Attachment
type syncDetail = port.Detail
type instanceSnapshot = port.Expected

func syncTime(n int64) string {
	if n == 0 {
		return ""
	}
	return time.Unix(n, 0).UTC().Format(time.RFC3339)
}
func businessStatus(code int) string {
	switch code {
	case 1:
		return "pending"
	case 2:
		return "approved"
	case 3:
		return "rejected"
	case 4:
		return "canceled"
	case 6:
		return "revoked"
	case 7:
		return "deleted"
	case 10:
		return "paid"
	}
	return "other"
}
func participantStatus(code int) string {
	switch code {
	case 0:
		return "not_acted"
	case 1:
		return "pending"
	case 2:
		return "approved"
	case 3:
		return "rejected"
	case 4:
		return "transferred"
	}
	return "other"
}

func addMedia(d *syncDetail, origin, source string, ids []string) {
	for i, media := range ids {
		if media == "" {
			continue
		}
		id := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s/%s/%d/%s", origin, source, i, media))))
		d.Media[id] = media
		// Comment and opinion attachments often carry a media ID only.
		d.Files = append(d.Files, syncAttachment{ID: id, SourceRef: source, Origin: origin, Available: true})
	}
}

func syncProjection(accountID func(string) int64, raw channel.Detail, snapshot instanceSnapshot, applicant int64) (syncDetail, string, error) {
	var d syncDetail
	var owner remotePerson
	if raw.Template == "" || raw.Template != snapshot.ExternalTemplateID || json.Unmarshal(raw.Applicant, &owner) != nil || accountID(owner.UserID) != applicant || raw.Status <= 0 {
		return d, "denied", channel.ErrRejected
	}
	var process struct {
		Nodes []remoteStep `json:"node_list"`
	}
	var comments []remoteComment
	var copies []remotePerson
	var steps []remoteStep
	for _, item := range []struct {
		raw json.RawMessage
		out any
	}{{raw.Process, &process}, {raw.Comments, &comments}, {raw.Copies, &copies}} {
		if len(item.raw) > 0 && json.Unmarshal(item.raw, item.out) != nil {
			return d, "failed", channel.ErrUnavailable
		}
	}
	steps = process.Nodes
	if len(steps) == 0 && len(raw.Records) > 0 && json.Unmarshal(raw.Records, &steps) != nil {
		return d, "failed", channel.ErrUnavailable
	}
	d = syncDetail{BusinessStatus: businessStatus(raw.Status), ChannelStatus: raw.Status, SyncedAt: time.Now().UTC().Format(time.RFC3339), Media: map[string]string{}, Nodes: []map[string]any{}, Copies: []int64{}, Comments: []map[string]any{}, Files: []syncAttachment{}}
	if len(raw.Form) > 0 {
		var form struct{ Contents []remoteControl }
		if json.Unmarshal(raw.Form, &form) != nil {
			return syncDetail{}, "failed", channel.ErrUnavailable
		}
		d.Form = controlState(form.Contents)
	}
	state := "synced"
	account := func(uid string) int64 {
		id := accountID(uid)
		if id == 0 {
			state = "partial"
		}
		return id
	}
	// Match the top-level list and process copies one occurrence at a time.
	// Distinct unmapped WeCom users share the local placeholder ID 0.
	unmatchedCopies := make(map[string]int, len(copies))
	for _, cc := range copies {
		d.Copies = append(d.Copies, account(cc.UserID))
		unmatchedCopies[cc.UserID]++
	}
	for _, step := range steps {
		actions := step.Sub
		if len(actions) == 0 {
			actions = step.Details
		}
		if len(actions) == 0 {
			state = "partial"
			continue
		}
		stepID := "n" + strconv.Itoa(len(d.Nodes)+1)
		participants := make([]any, 0, len(actions))
		for _, action := range actions {
			uid := action.UserID
			if uid == "" {
				uid = action.Approver.UserID
			}
			if step.Kind == 2 {
				if unmatchedCopies[uid] > 0 {
					unmatchedCopies[uid]--
				} else {
					d.Copies = append(d.Copies, account(uid))
				}
				continue
			}
			id := account(uid)
			if action.Opinion != nil {
				action.Status = *action.Opinion
			}
			participants = append(participants, map[string]any{"accountId": id, "status": participantStatus(action.Status), "time": syncTime(action.Time), "opinion": action.Speech})
			addMedia(&d, "opinion", fmt.Sprintf("%s/%d", stepID, id), append(action.Media, action.MediaIDs...))
		}
		if step.Kind == 2 {
			continue
		}
		mode := "single"
		if len(participants) > 1 {
			switch {
			case len(d.Nodes) < len(snapshot.Nodes):
				mode = snapshot.Nodes[len(d.Nodes)].Mode
			case step.Type == 1 || step.Relation == 1:
				mode = "any"
			case step.Type == 2 || step.Relation == 2:
				mode = "all"
			default:
				mode = "other"
				state = "partial"
			}
		}
		d.Nodes = append(d.Nodes, map[string]any{"id": stepID, "mode": mode, "participants": participants})
	}
	if len(d.Nodes) == 0 {
		state = "partial"
	}
	for _, message := range comments {
		d.Comments = append(d.Comments, map[string]any{"id": message.ID, "authorId": account(message.User.UserID), "time": syncTime(message.Time), "text": message.Text})
		addMedia(&d, "comment", message.ID, message.Media)
	}
	return d, state, nil
}
