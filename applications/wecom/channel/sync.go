package channel

import (
	"context"
	"time"
)

// ApprovalNumbers follows WeCom's opaque continuation token, even on a
// short page. Its caller persists the token only after committing the page.
func (c *Connection) ApprovalNumbers(ctx context.Context, start, end time.Time, cursor string) ([]string, string, error) {
	var page struct {
		Numbers []string `json:"sp_no_list"`
		Next    string   `json:"new_next_cursor"`
	}
	err := c.post(ctx, "/oa/getapprovalinfo", map[string]any{
		"starttime": start.Unix(), "endtime": end.Unix(), "new_cursor": cursor, "size": 100,
	}, &page, false)
	if err != nil {
		return nil, "", err
	}
	if page.Next != "" && page.Next == cursor {
		return nil, "", ErrUnavailable
	}
	for _, number := range page.Numbers {
		if number == "" {
			return nil, "", ErrUnavailable
		}
	}
	return page.Numbers, page.Next, nil
}
