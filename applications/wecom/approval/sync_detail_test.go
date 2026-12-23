package approval

import (
	"errors"
	"testing"

	"horizon/applications/wecom/channel"
)

func TestSyncProjection(t *testing.T) {
	lookup := func(uid string) int64 { return map[string]int64{"owner": 1, "manager": 2, "copy": 3}[uid] }
	s := instanceSnapshot{ExternalTemplateID: "tpl"}
	raw := channel.Detail{Status: 2, Template: "tpl", Applicant: []byte(`{"userid":"owner"}`),
		Records:  []byte(`[{"details":[{"approver":{"userid":"manager"},"sp_status":1}]}]`),
		Process:  []byte(`{"node_list":[{"node_type":1,"sub_node_list":[{"userid":"manager","sp_yj":2,"media_ids":["same"]}]},{"node_type":2,"sub_node_list":[{"userid":"copy"}]}]}`),
		Copies:   []byte(`[{"userid":"copy"}]`),
		Comments: []byte(`[{"commentid":"c1","commentUserInfo":{"userid":"manager"},"media_id":["same"]},{"commentid":"c2","commentUserInfo":{"userid":"manager"},"media_id":["same"]}]`)}
	get := func(want string) syncDetail {
		t.Helper()
		d, status, err := syncProjection(lookup, raw, s, 1)
		if status != want || err != nil {
			t.Fatal(status, err)
		}
		return d
	}
	d := get("synced")
	if len(d.Copies) != 1 || d.Copies[0] != 3 || len(d.Nodes) != 1 || len(d.Comments) != 2 || len(d.Media) != 3 || len(d.Files) != 3 {
		t.Fatal("sources lost or duplicated")
	}
	if d.Nodes[0]["participants"].([]any)[0].(map[string]any)["status"] != "approved" {
		t.Fatal("modern opinion ignored")
	}
	raw.Process = nil
	raw.Status = 111
	d = get("synced")
	if d.ChannelStatus != 111 || d.BusinessStatus != "other" || d.Nodes[0]["participants"].([]any)[0].(map[string]any)["status"] != "pending" {
		t.Fatal("legacy record lost")
	}
	raw.Copies = []byte(`[{"userid":"unknown"}]`)
	get("partial")
	raw.Applicant = []byte(`{"userid":"manager"}`)
	if _, state, err := syncProjection(lookup, raw, s, 1); state != "denied" || !errors.Is(err, channel.ErrRejected) {
		t.Fatal("incorrect applicant accepted")
	}
	raw.Applicant = []byte(`{"userid":"owner"}`)
	raw.Template = "other"
	if _, state, err := syncProjection(lookup, raw, s, 1); state != "denied" || !errors.Is(err, channel.ErrRejected) {
		t.Fatal("incorrect template accepted")
	}
}
