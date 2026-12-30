package channel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	ErrRejected    = errors.New("approval: WeCom rejected request")
	ErrRateLimited = errors.New("approval: WeCom rate limited")
	ErrCredentials = errors.New("approval: WeCom credential invalid")
	ErrUnknown     = errors.New("approval: WeCom write outcome unknown")
	ErrUnavailable = errors.New("approval: WeCom request or response unavailable")
	ErrSize        = errors.New("approval: media exceeds caller limit")
)

// APIError deliberately excludes raw upstream error text and token-bearing URLs.
type APIError struct {
	Kind         error
	Code         int
	TokenRequest bool // A token failure can surface from any authenticated operation.
}

func (e *APIError) Error() string { return fmt.Sprintf("%v (errcode=%d)", e.Kind, e.Code) }
func (e *APIError) Unwrap() error { return e.Kind }

func apiError(code int, tokenRequest bool) error {
	var kind error
	switch code {
	case 0:
		return nil
	case 45009, 45011:
		kind = ErrRateLimited
	case 40001, 40013, 40014, 41001, 42001:
		kind = ErrCredentials
	default:
		kind = ErrRejected
	}
	return &APIError{Kind: kind, Code: code, TokenRequest: tokenRequest}
}

func (c *Config) ExpireTokens(now time.Time) {
	v := c.workspace
	v.tokenMu.Lock()
	defer v.tokenMu.Unlock()
	if !now.Before(v.expires) {
		v.token = ""
	}
}

func (c *Connection) accessToken(ctx context.Context) (string, error) {
	c.tokenMu.Lock()
	defer c.tokenMu.Unlock()
	now := time.Now()
	if c.token != "" && now.Before(c.expires) {
		return c.token, nil
	}
	var result struct {
		Token   string `json:"access_token"`
		Expires int64  `json:"expires_in"`
	}
	q := url.Values{"corpid": {c.settings.Corp}, "corpsecret": {c.secret}}
	err := c.request(ctx, "/gettoken", q, "", nil, false, &result)
	if err != nil {
		return "", err
	}
	if result.Token == "" || result.Expires <= 0 {
		return "", ErrUnavailable
	}
	c.token = result.Token
	c.expires = now.Add(time.Duration(result.Expires) * time.Second)
	return c.token, nil
}

func (c *Connection) post(ctx context.Context, route string, in, out any, write bool) error {
	body, err := json.Marshal(in)
	if err != nil {
		return fmt.Errorf("approval: encode request: %w", err)
	}
	return c.request(ctx, route, url.Values{}, "application/json", bytes.NewReader(body), write, out)
}

// Writes never retry after an ambiguous transport failure. A future call can
// request a fresh token after an explicit token error.
func (c *Connection) request(ctx context.Context, route string, q url.Values, contentType string, body io.Reader, write bool, out any) error {
	if route != "/gettoken" {
		token, err := c.accessToken(ctx)
		if err != nil {
			return err
		}
		q.Set("access_token", token)
	}
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, c.endpoint+route+"?"+q.Encode(), body)
	if err != nil {
		return ErrUnavailable
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	failed := ErrUnavailable
	if write {
		failed = ErrUnknown
	}
	client := c.client
	// net/http treats GET as replayable on stale pooled connections. A
	// directory delete uses GET but may only be sent once per claim.
	if write && method == http.MethodGet && client.Transport == nil {
		isolated := *client
		isolated.Transport = &http.Transport{Proxy: http.ProxyFromEnvironment, DisableKeepAlives: true}
		client = &isolated
	}
	resp, err := client.Do(req)
	if err != nil {
		return failed
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusTooManyRequests:
		return ErrRateLimited
	case http.StatusOK:
	default:
		return failed
	}
	// A file can itself contain JSON or text. WeCom sets Content-Disposition
	// for successful material downloads and sends errors as JSON or text.
	content := strings.ToLower(resp.Header.Get("Content-Type"))
	if m, ok := out.(*media); ok && (resp.Header.Get("Content-Disposition") != "" ||
		!strings.HasPrefix(content, "application/json") && !strings.HasPrefix(content, "text/")) {
		m.data, err = io.ReadAll(io.LimitReader(resp.Body, m.limit+1))
		if err != nil || len(m.data) == 0 {
			return failed
		}
		if int64(len(m.data)) > m.limit {
			return ErrSize
		}
		return nil
	}
	// Bound external JSON parsing independently of private file download limits.
	const maxResponse = 16 << 20
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	var envelope struct {
		Code *int `json:"errcode"`
	}
	if err != nil || len(b) > maxResponse || json.Unmarshal(b, &envelope) != nil || envelope.Code == nil {
		return failed
	}
	if err = apiError(*envelope.Code, route == "/gettoken"); err != nil {
		if route != "/gettoken" && errors.Is(err, ErrCredentials) {
			c.tokenMu.Lock()
			if c.token == q.Get("access_token") {
				c.token = ""
			}
			c.tokenMu.Unlock()
		}
		return err
	}
	if json.Unmarshal(b, out) != nil {
		return failed
	}
	return nil
}

type media struct {
	limit int64
	data  []byte
}

// Download requires the caller to enforce parent-instance permissions and supply
// its authorized file-size limit. The endpoint cannot be supplied by the caller.
func (c *Connection) Download(ctx context.Context, mediaID string, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 || mediaID == "" {
		return nil, errors.New("approval: media identifier and size limit required")
	}
	result := media{limit: maxBytes}
	err := c.request(ctx, "/media/get", url.Values{"media_id": {mediaID}}, "", nil, false, &result)
	if err != nil {
		return nil, err
	}
	if len(result.data) == 0 {
		return nil, ErrUnavailable
	}
	return result.data, nil
}

// Upload converts one already authorized file to a temporary material ID.
func (c *Connection) Upload(ctx context.Context, name string, data []byte) (string, error) {
	if name == "" || strings.ContainsAny(name, "\r\n") {
		return "", errors.New("approval: invalid file name")
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	file, err := form.CreateFormFile("media", name)
	if err != nil {
		return "", err
	}
	if _, err = file.Write(data); err != nil {
		return "", err
	}
	if err = form.Close(); err != nil {
		return "", err
	}
	var result struct {
		ID string `json:"media_id"`
	}
	if err = c.request(ctx, "/media/upload", url.Values{"type": {"file"}}, form.FormDataContentType(), &body, true, &result); err != nil {
		return "", err
	}
	if result.ID == "" {
		return "", ErrUnknown
	}
	return result.ID, nil
}
