package channel

import (
	"context"
	"net/url"
	"strings"
)

// AuthorizationURL is built from the deployment's public origin, never Host,
// a return URL, or any other caller-provided address.
func (c *Connection) AuthorizationURL(origin, state string) (string, error) {
	base, err := url.Parse(origin)
	if err != nil || base.Scheme != "https" || base.Hostname() == "" || base.User != nil || base.RawQuery != "" || base.ForceQuery || base.Fragment != "" || (base.Path != "" && base.Path != "/") {
		return "", ErrConnection
	}
	base.Path = "/login/wecom/callback"
	q := url.Values{"appid": {c.settings.Corp}, "agentid": {c.settings.Agent}, "redirect_uri": {base.String()}, "response_type": {"code"}, "scope": {"snsapi_base"}, "state": {state}}
	return "https://open.weixin.qq.com/connect/oauth2/authorize?" + q.Encode() + "#wechat_redirect", nil
}

func (c *Connection) LoginSubject(ctx context.Context, code string) (string, error) {
	if code == "" || len(code) > 512 {
		return "", ErrRejected
	}
	var user struct {
		UserID string `json:"userid"`
	}
	// This GET consumes a single-use code. Use the non-replayable transport.
	if err := c.request(ctx, "/auth/getuserinfo", url.Values{"code": {code}}, "", nil, true, &user); err != nil {
		return "", err
	}
	if user.UserID == "" || strings.Contains(user.UserID, "/") || strings.TrimSpace(user.UserID) != user.UserID {
		return "", ErrRejected
	}
	return strings.ToLower(user.UserID), nil
}
