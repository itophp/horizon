package channel

import (
	"context"
	"strconv"
	"strings"
)

// SendMemberText targets one mapped member. WeCom also accepts lists and a
// broadcast token in this field, neither of which is a single recipient.
func (c *Connection) SendMemberText(ctx context.Context, userID, content string) error {
	agentID, err := strconv.ParseInt(c.settings.Agent, 10, 64)
	if err != nil || agentID <= 0 {
		return ErrConnection
	}
	if userID == "" || strings.TrimSpace(userID) != userID || strings.Contains(userID, "|") || strings.EqualFold(userID, "@all") {
		return ErrMapping
	}
	var result struct {
		MessageID  string `json:"msgid"`
		Invalid    string `json:"invaliduser"`
		Unlicensed string `json:"unlicenseduser"`
	}
	err = c.post(ctx, "/message/send", map[string]any{
		"touser": userID, "agentid": agentID, "msgtype": "text", "text": map[string]string{"content": content},
	}, &result, true)
	if err != nil {
		return err
	}
	if result.Invalid != "" || result.Unlicensed != "" {
		return ErrRejected
	}
	if strings.TrimSpace(result.MessageID) == "" {
		return ErrUnknown
	}
	return nil
}
