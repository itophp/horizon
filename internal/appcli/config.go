package appcli

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

type config struct {
	Version  int                `yaml:"version"`
	Default  string             `yaml:"default"`
	Profiles map[string]profile `yaml:"profiles"`
}
type profile struct {
	Endpoint string   `yaml:"endpoint"`
	Identity identity `yaml:",inline"`
	TokenEnv string   `yaml:"tokenEnv,omitempty"`
	Store    string   `yaml:"store,omitempty"`
}

var envName = regexp.MustCompile("^[a-zA-Z_][a-zA-Z0-9_]*$")

func (p profile) validate() error {
	u, err := url.Parse(p.Endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Path != "/mcp" || u.RawPath != "" {
		return errors.New("endpoint must be a full URL ending in /mcp without credentials, query or fragment")
	}
	ip, _ := netip.ParseAddr(u.Hostname())
	if u.Scheme != "https" && !(u.Scheme == "http" && ip.IsLoopback()) {
		return errors.New("HTTPS required except for numeric loopback addresses")
	}
	if p.TokenEnv != "" {
		if p.Store != "" || !envName.MatchString(p.TokenEnv) {
			return errors.New("use tokenEnv or store, not both; check environment variable name")
		}
	} else if p.Store != "system" && p.Store != "file" {
		return errors.New("specify tokenEnv or store: system/file")
	}
	return nil
}

func readConfig(path string) (config, error) {
	var c config
	b, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(b))
	decoder.KnownFields(true)
	if decoder.Decode(&c) != nil || decoder.Decode(new(any)) != io.EOF || c.Version != 1 || c.Default == "" || c.Profiles[c.Default].Endpoint == "" {
		return c, errors.New("invalid horizon-app.yaml (version 1); do not put raw tokens in the project file")
	}
	for name, p := range c.Profiles {
		if strings.TrimSpace(name) == "" || p.Identity.AccountID <= 0 || p.Identity.TenantID == "" {
			return c, errors.New("profile needs a name, tenantId and accountId")
		}
		if err := p.validate(); err != nil {
			return c, fmt.Errorf("profile %s: %w", name, err)
		}
	}
	return c, nil
}

func (c config) save(path string) error {
	b, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	return writePrivate(path, b)
}

func writePrivate(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".horizon-app-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

// Endpoint and expected identity are part of the local lookup key. Projects
// cannot redirect a saved token simply by editing their YAML or a symlink.
func (p profile) credentialPath(name string) (string, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%s\x00%d\x00%s", name, p.Endpoint, p.Identity.TenantID, p.Identity.AccountID, p.Identity.Binding)))
	return filepath.Join(root, "horizon-app", fmt.Sprintf("%x.%s", sum, p.Store)), nil
}

func (p profile) token(name string) (string, error) {
	if p.TokenEnv != "" {
		// The trusted environment, independent of the project, pins the destination.
		if os.Getenv(p.TokenEnv+"_ENDPOINT") != p.Endpoint {
			return "", fmt.Errorf("set %s_ENDPOINT independently to the trusted endpoint", p.TokenEnv)
		}
		token := os.Getenv(p.TokenEnv)
		if token == "" {
			return "", fmt.Errorf("missing %s", p.TokenEnv)
		}
		return token, nil
	}
	path, err := p.credentialPath(name)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", errors.New("credential unavailable; run auth login for this profile")
	}
	if p.Store == "system" {
		b, err = unseal(b)
	}
	return string(b), err
}

func (p profile) remember(name, token string) error {
	path, err := p.credentialPath(name)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	b := []byte(token)
	if p.Store == "system" {
		b, err = seal(b)
		if err != nil {
			return err
		}
	}
	return writePrivate(path, b)
}

func (p profile) forget(name string) error {
	if p.TokenEnv != "" {
		return fmt.Errorf("environment credential: unset %s in its parent environment", p.TokenEnv)
	}
	path, err := p.credentialPath(name)
	if err != nil {
		return err
	}
	return os.Remove(path)
}
