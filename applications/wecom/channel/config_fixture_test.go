package channel

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

func (c *fixtureConfig) CallbackAddr() string     { return c.callbackAddr }
func (c *fixtureConfig) Timezone() *time.Location { return c.timezone }

// Legacy YAML is test data for the protocol and isolation tests only.
type fixtureConnection struct {
	*Connection
	fixtureSettings fixtureSettings
}
type fixtureConfig struct {
	callbackAddr  string
	timezone      *time.Location
	organizations map[organization]*fixtureConnection
	keys          map[connectionKey]*fixtureConnection
	callbacks     map[string]*fixtureConnection
}

type organization struct {
	tenant string
	id     int64
}
type connectionKey struct{ tenant, key string }

type fixtureSettings struct {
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

func (c *fixtureConfig) ForOrganization(tenant string, id int64) (*fixtureConnection, error) {
	if c != nil {
		if v := c.organizations[organization{tenant, id}]; v != nil {
			return v, nil
		}
	}
	return nil, ErrConnection
}
func (c *fixtureConfig) ForKey(tenant, key string) (*fixtureConnection, error) {
	if c != nil {
		if v := c.keys[connectionKey{tenant, key}]; v != nil {
			return v, nil
		}
	}
	return nil, ErrConnection
}

// ForCallback selects verification material only. Authenticate before using Tenant.
func (c *fixtureConfig) ForCallback(route string) (*fixtureConnection, error) {
	if c != nil {
		if v := c.callbacks[route]; v != nil {
			return v, nil
		}
	}
	return nil, ErrConnection
}

func (c *fixtureConnection) UserID(accountID int64) (string, error) {
	id, ok := c.fixtureSettings.Users[strconv.FormatInt(accountID, 10)]
	if !ok {
		return "", fmt.Errorf("%w: account", ErrMapping)
	}
	return id, nil
}
func (c *fixtureConnection) DepartmentID(departmentID int64) (int64, error) {
	id, ok := c.fixtureSettings.Departments[strconv.FormatInt(departmentID, 10)]
	if !ok {
		return 0, fmt.Errorf("%w: department", ErrMapping)
	}
	return strconv.ParseInt(id, 10, 64)
}

// No YAML excerpts in errors: the file may contain sensitive mappings.
func Load(filename string) (*fixtureConfig, error) {
	f, err := os.Open(filename)
	if err != nil {
		return nil, fmt.Errorf("approval: open configuration: %w", err)
	}
	defer f.Close()
	var file struct {
		Approval struct {
			CallbackAddr string            `yaml:"callback_addr"`
			Timezone     string            `yaml:"timezone"`
			Connections  []fixtureSettings `yaml:"connections"`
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
	c := newFixtureConfig()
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

func newFixtureConfig() *fixtureConfig {
	return &fixtureConfig{organizations: map[organization]*fixtureConnection{}, keys: map[connectionKey]*fixtureConnection{}, callbacks: map[string]*fixtureConnection{}}
}

func (cfg *fixtureConfig) add(s fixtureSettings) error {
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
	return cfg.connect(s, secret, token, keyText)
}

func (cfg *fixtureConfig) connect(s fixtureSettings, secret, token, keyText string) error {
	if s.Provider != "wecom" {
		return errors.New("provider: expected wecom")
	}
	if s.Tenant == "" {
		return errors.New("missing tenant")
	}
	if strings.TrimSpace(s.Key) == "" {
		return Issue("key")
	}
	if strings.TrimSpace(s.Corp) == "" {
		return Issue("corpId")
	}
	if strings.TrimSpace(s.Agent) == "" {
		return Issue("agentId")
	}
	if s.Revision <= 0 {
		return Issue("revision")
	}
	if s.Organizations == nil {
		return Issue("organizationIds")
	}
	p := s.Callback.Path
	if !path.IsAbs(p) || path.Clean(p) != p || p == "/" || strings.ContainsAny(p, "?#%\\") {
		return Issue("callbackPath")
	}
	if cfg.callbacks[p] != nil {
		return Issue("callbackPath")
	}
	key := connectionKey{s.Tenant, s.Key}
	if cfg.keys[key] != nil {
		return Issue("key")
	}
	for _, v := range cfg.keys {
		if v.fixtureSettings.Corp == s.Corp && v.fixtureSettings.Agent == s.Agent && v.fixtureSettings.Tenant == s.Tenant {
			return Issue("corpId")
		}
	}
	if err := checkMapping(s.Users, false); err != nil {
		return Issue("accountUserids")
	}
	if err := checkMapping(s.Departments, true); err != nil {
		return Issue("departmentIds")
	}
	if strings.TrimSpace(secret) == "" {
		return Issue("secret")
	}
	if strings.TrimSpace(token) == "" {
		return Issue("callbackToken")
	}
	raw, err := base64.RawStdEncoding.DecodeString(keyText)
	if err != nil || len(raw) != 32 {
		return Issue("encodingAESKey")
	}
	conn := &fixtureConnection{Connection: newConnection(settings{Tenant: s.Tenant, Key: s.Key, Revision: s.Revision, Corp: s.Corp, Agent: s.Agent}, secret), fixtureSettings: s}
	conn.callbackToken, conn.aesKey = token, raw
	cfg.callbacks[p] = conn
	cfg.keys[key] = conn
	// [] keeps old connections readable by pinned key after organization changes.
	for _, id := range s.Organizations {
		org := organization{s.Tenant, id}
		if id <= 0 || cfg.organizations[org] != nil {
			return Issue("organizationIds")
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
