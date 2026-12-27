package channel

import (
	"context"
	"slices"
	"strings"
	"time"

	"horizon/applications/attendance/port"
)

// ReadCheckins requests both workplace and field check-ins. No location,
// device identifier, free text, Wi-Fi data or media leaves this adapter.
// The public API uses inclusive epoch seconds, our caller a half-open range.
func (c *Connection) ReadCheckins(ctx context.Context, members map[string]int64, from, end time.Time) ([]port.Checkin, error) {
	const maxSeconds = 30 * 24 * 60 * 60
	ids := make([]string, 0, len(members))
	for user := range members {
		ids = append(ids, user)
	}
	slices.Sort(ids)
	var result []port.Checkin
	for group := range slices.Chunk(ids, 100) {
		for start := from.Unix(); start < end.Unix(); start += maxSeconds {
			last := min(start+maxSeconds, end.Unix()) - 1
			body := map[string]any{"opencheckindatatype": 3, "starttime": start, "endtime": last, "useridlist": group}
			var reply struct {
				Items []struct {
					User      string `json:"userid"`
					Kind      string `json:"checkin_type"`
					Exception string `json:"exception_type"`
					At        int64  `json:"checkin_time"`
					Standard  int64  `json:"sch_checkin_time"`
					Group     int64  `json:"groupid"`
					Schedule  int64  `json:"schedule_id"`
					Timeline  int64  `json:"timeline_id"`
				} `json:"checkindata"`
			}
			if err := c.post(ctx, "/checkin/getcheckindata", body, &reply, false); err != nil {
				return nil, err
			}
			if reply.Items == nil {
				return nil, ErrUnavailable
			}
			for _, item := range reply.Items {
				if _, ok := slices.BinarySearch(group, item.User); !ok {
					return nil, ErrUnavailable
				}
				if strings.Contains(item.Exception, "未打卡") || item.Kind == "未打卡" {
					continue
				}
				if item.At <= 0 || item.At < start || item.At > last || item.Kind == "" {
					return nil, ErrUnavailable
				}
				direction := "unknown"
				switch item.Kind {
				case "上班打卡":
					direction = "in"
				case "下班打卡":
					direction = "out"
				}
				result = append(result, port.Checkin{AccountID: members[item.User], At: time.Unix(item.At, 0).UTC(), Kind: item.Kind, Direction: direction,
					Exception: item.Exception, StandardTime: item.Standard, GroupID: item.Group, ScheduleID: item.Schedule, TimelineID: item.Timeline})
			}
		}
	}
	return result, nil
}
