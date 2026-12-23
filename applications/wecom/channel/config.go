// Package channel resolves file-backed approval connections. The caller supplies
// the authenticated tenant, never a tenant selected by an approval request.
package channel

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

func (c *Config) CallbackAddr() string     { return c.callbackAddr }
func (c *Config) Timezone() *time.Location { return c.timezone }

type Config struct {
	callbackAddr  string
	timezone      *time.Location
	organizations map[organization]*Connection
	keys          map[connectionKey]*Connection
	callbacks     map[string]*Connection
}

type organization struct {
	tenant string
	id     int64
}
type connectionKey struct{ tenant, key string }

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

type settings struct {
	Key           string            `yaml:"key"`
	Revision      int64             `yaml:"revision"`
	Provider      string            `yaml:"provider"`
	Tenant        string            `yaml:"tenant"`
	Organizations []int64           `yaml:"organization_ids"`
	Corp          string            `yaml:"corp_id"`
	Agent         string            `yaml:"agent_id"`
	SecretFile    string            `yaml:"secret_file"`
	Users         map[string]string `yaml:"account_userids"`
	Departments   map[string]string `yaml:"department_ids"`
	Callback      struct {
		Path  string `yaml:"path"`
		Token string `yaml:"token_file"`
		AES   string `yaml:"encoding_aes_key_file"`
	} `yaml:"callback"`
}

var ErrConnection = errors.New("approval: no matching connection")
var ErrMapping = errors.New("approval: identity mapping not found")

func (c *Config) ForOrganization(tenant string, id int64) (*Connection, error) {
	if c != nil {
		if v := c.organizations[organization{tenant, id}]; v != nil {
			return v, nil
		}
	}
	return nil, ErrConnection
}
func (c *Config) ForKey(tenant, key string) (*Connection, error) {
	if c != nil {
		if v := c.keys[connectionKey{tenant, key}]; v != nil {
			return v, nil
		}
	}
	return nil, ErrConnection
}

// ForCallback selects verification material only. Authenticate before using Tenant.
func (c *Config) ForCallback(route string) (*Connection, error) {
	if c != nil {
		if v := c.callbacks[route]; v != nil {
			return v, nil
		}
	}
	return nil, ErrConnection
}

func (c *Connection) Tenant() string  { return c.settings.Tenant }
func (c *Connection) Key() string     { return c.settings.Key }
func (c *Connection) Revision() int64 { return c.settings.Revision }
func (c *Connection) UserID(accountID int64) (string, error) {
	id, ok := c.settings.Users[strconv.FormatInt(accountID, 10)]
	if !ok {
		return "", fmt.Errorf("%w: account", ErrMapping)
	}
	return id, nil
}
func (c *Connection) DepartmentID(departmentID int64) (int64, error) {
	id, ok := c.settings.Departments[strconv.FormatInt(departmentID, 10)]
	if !ok {
		return 0, fmt.Errorf("%w: department", ErrMapping)
	}
	return strconv.ParseInt(id, 10, 64)
}

// No YAML excerpts in errors: the file may contain sensitive mappings.
func Load(filename string) (*Config, error) {
	f, err := os.Open(filename)
	if err != nil {
		return nil, fmt.Errorf("approval: open configuration: %w", err)
	}
	defer f.Close()
	var file struct {
		Approval struct {
			CallbackAddr string     `yaml:"callback_addr"`
			Timezone     string     `yaml:"timezone"`
			Connections  []settings `yaml:"connections"`
		} `yaml:"approval"`
	}
	d := yaml.NewDecoder(f)
	d.KnownFields(true)
	if err := d.Decode(&file); err != nil || d.Decode(new(any)) != io.EOF {
		return nil, errors.New("approval: invalid configuration YAML or unknown field")
	}
	if len(file.Approval.Connections) == 0 {
		return nil, errors.New("approval.connections: no connections")
	}
	c := &Config{organizations: map[organization]*Connection{}, keys: map[connectionKey]*Connection{}, callbacks: map[string]*Connection{}}
	c.callbackAddr = file.Approval.CallbackAddr
	if file.Approval.Timezone != "" {
		c.timezone, err = time.LoadLocation(file.Approval.Timezone)
		if err != nil {
			return nil, errors.New("approval.timezone: invalid time zone")
		}
	}
	for i, s := range file.Approval.Connections {
		if err := c.add(s); err != nil {
			return nil, fmt.Errorf("approval.connections[%d]: %w", i, err)
		}
	}
	return c, nil
}

func (cfg *Config) add(s settings) error {
	if s.Provider != "wecom" {
		return errors.New("provider: expected wecom")
	}
	if s.Tenant == "" || s.Key == "" || s.Corp == "" || s.Agent == "" || s.Revision <= 0 || s.Organizations == nil {
		return errors.New("tenant, key, corp_id, agent_id, revision and organization_ids are required")
	}
	p := s.Callback.Path
	if !path.IsAbs(p) || path.Clean(p) != p || p == "/" || strings.ContainsAny(p, "?#%\\") {
		return errors.New("callback.path: invalid route")
	}
	if cfg.callbacks[p] != nil {
		return errors.New("callback.path: duplicate route")
	}
	key := connectionKey{s.Tenant, s.Key}
	if cfg.keys[key] != nil {
		return errors.New("key: duplicate tenant connection")
	}
	for _, v := range cfg.keys {
		if v.settings.Corp == s.Corp && v.settings.Agent == s.Agent && v.settings.Tenant == s.Tenant {
			return errors.New("corp_id and agent_id: duplicate enterprise application")
		}
	}
	if err := checkMapping(s.Users, false); err != nil {
		return fmt.Errorf("account_userids: %w", err)
	}
	if err := checkMapping(s.Departments, true); err != nil {
		return fmt.Errorf("department_ids: %w", err)
	}
	secret, err := readSecret(s.SecretFile)
	if err != nil {
		return fmt.Errorf("secret_file: %w", err)
	}
	token, err := readSecret(s.Callback.Token)
	if err != nil {
		return fmt.Errorf("callback.token_file: %w", err)
	}
	keyText, err := readSecret(s.Callback.AES)
	if err != nil {
		return fmt.Errorf("callback.encoding_aes_key_file: %w", err)
	}
	raw, err := base64.RawStdEncoding.DecodeString(keyText)
	if err != nil || len(raw) != 32 {
		return errors.New("callback.encoding_aes_key_file: invalid EncodingAESKey")
	}
	conn := &Connection{settings: s, secret: secret, callbackToken: token, aesKey: raw,
		endpoint: "https://qyapi.weixin.qq.com/cgi-bin",
		client:   &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	cfg.callbacks[p] = conn
	cfg.keys[key] = conn
	// [] keeps old connections readable by pinned key after organization changes.
	for _, id := range s.Organizations {
		org := organization{s.Tenant, id}
		if id <= 0 || cfg.organizations[org] != nil {
			return errors.New("organization_ids: invalid or ambiguous organization")
		}
		cfg.organizations[org] = conn
	}
	return nil
}

func readSecret(name string) (string, error) {
	data, err := os.ReadFile(name)
	if err != nil {
		return "", errors.New("cannot read credential file")
	}
	v := strings.TrimSpace(string(data))
	if v == "" {
		return "", errors.New("empty credential file")
	}
	return v, nil
}

func validID(v string) bool {
	id, err := strconv.ParseInt(v, 10, 64)
	return err == nil && id > 0 && strconv.FormatInt(id, 10) == v
}
func checkMapping(values map[string]string, numeric bool) error {
	if values == nil {
		return errors.New("missing mapping")
	}
	seen := make(map[string]bool, len(values))
	for source, target := range values {
		if !validID(source) || target == "" || target != strings.TrimSpace(target) || (numeric && !validID(target)) {
			return errors.New("invalid ID")
		}
		if seen[target] {
			return errors.New("duplicate target")
		}
		seen[target] = true
	}
	return nil
}
