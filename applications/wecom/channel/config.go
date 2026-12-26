// Package channel resolves tenant-scoped approval connections. The caller supplies
// the authenticated tenant, never a tenant selected by an approval request.
package channel

import (
	"errors"
	"net/http"
	"sync"
	"time"
)

type Config struct {
	workspace *Connection
	timezone  *time.Location
}

func (c *Config) Directory() *Connection { return c.workspace }

func (c *Config) Timezone() *time.Location { return c.timezone }

type settings struct {
	Tenant, Key, Corp, Agent string
	Revision                 int64
}

// Connection owns a single enterprise application's credentials and token.
// A configuration reload constructs new connections rather than mutating old ones.
type Connection struct {
	settings              settings
	secret, callbackToken string
	aesKey                []byte
	client                *http.Client
	endpoint              string
	tokenMu               sync.Mutex
	token                 string
	expires               time.Time
}

func (c *Connection) String() string   { return "approval connection (redacted)" }
func (c *Connection) GoString() string { return c.String() }

var ErrConnection = errors.New("approval: no matching connection")
var ErrMapping = errors.New("approval: identity mapping not found")

func (c *Config) ForOrganization(tenant string, id int64) (*Connection, error) {
	if c != nil && c.workspace != nil && c.workspace.Tenant() == tenant && id > 0 {
		return c.workspace, nil
	}
	return nil, ErrConnection
}
func (c *Config) ForKey(tenant, key string) (*Connection, error) {
	if c != nil && c.workspace != nil && c.workspace.Tenant() == tenant && c.workspace.Key() == key {
		return c.workspace, nil
	}
	return nil, ErrConnection
}

func (c *Connection) Tenant() string  { return c.settings.Tenant }
func (c *Connection) Key() string     { return c.settings.Key }
func (c *Connection) Revision() int64 { return c.settings.Revision }
func newConnection(s settings, secret string) *Connection {
	return &Connection{settings: s, secret: secret,
		endpoint: "https://qyapi.weixin.qq.com/cgi-bin",
		client:   &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
