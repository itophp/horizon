package main

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const releaseDatabaseTemplate = "postgresql://horizon:REPLACE_URL_ENCODED_PASSWORD@127.0.0.1:5432/horizon?sslmode=disable"

type releaseConfig struct {
	API struct {
		Address       string `yaml:"address"`
		PublicURL     string `yaml:"public_url"`
		SecureCookies bool   `yaml:"secure_cookies"`
	} `yaml:"api"`
	Frontend struct {
		Port        int    `yaml:"port,omitempty"`
		APIProxyURL string `yaml:"api_proxy_url,omitempty"`
	} `yaml:"frontend,omitempty"`
	Database struct {
		URL string `yaml:"url"`
	} `yaml:"database"`
	Redis struct {
		URL string `yaml:"url"`
	} `yaml:"redis"`
	Storage struct {
		Root string `yaml:"root"`
	} `yaml:"storage"`
	Security struct {
		SettingsEncryptionKey string `yaml:"settings_encryption_key"`
	} `yaml:"security"`
	Environment releaseEnvironment `yaml:"environment,omitempty"`
}

type releaseEnvironment map[string]string

var releaseEnvName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func (e *releaseEnvironment) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return errors.New("environment must be a map of strings")
	}
	values := make(releaseEnvironment, len(node.Content)/2)
	for i := 0; i < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		if key.ShortTag() != "!!str" || !releaseEnvName.MatchString(key.Value) ||
			value.ShortTag() != "!!str" || strings.ContainsRune(value.Value, 0) {
			return errors.New("environment must contain valid variable names and string values")
		}
		if _, exists := values[key.Value]; exists {
			return errors.New("environment contains a duplicate variable name")
		}
		values[key.Value] = value.Value
	}
	*e = values
	return nil
}

func defaultReleaseConfig() releaseConfig {
	var config releaseConfig
	config.API.Address = "127.0.0.1:18080"
	config.API.SecureCookies = true
	config.Storage.Root = "backend/storage"
	return config
}

func writeReleaseConfig(path string) error {
	config := defaultReleaseConfig()
	config.API.PublicURL = "https://horizon.example.com"
	config.Database.URL = releaseDatabaseTemplate
	config.Redis.URL = "redis://127.0.0.1:6379/0"
	config.Environment = releaseEnvironment{"PUBLIC_TENANT_ID": "workspace-default"}
	var key [32]byte
	rand.Read(key[:])
	config.Security.SettingsEncryptionKey = base64.StdEncoding.EncodeToString(key[:])
	return writeConfig(path, config, false)
}

func writeConfig(path string, config releaseConfig, overwrite bool) error {
	raw, err := yaml.Marshal(config)
	if err != nil {
		return errors.New("could not generate the configuration")
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".horizon-config-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(raw)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	if overwrite {
		return replaceFile(file.Name(), path)
	}
	// Install only a complete file and preserve any configuration created concurrently.
	return os.Link(file.Name(), path)
}

func decodeConfig(path string, defaults releaseConfig) (releaseConfig, error) {
	file, err := os.Open(path)
	if err != nil {
		return releaseConfig{}, err
	}
	defer file.Close()

	decoder := yaml.NewDecoder(file)
	decoder.KnownFields(true)
	if err := decoder.Decode(&defaults); err != nil {
		return releaseConfig{}, fmt.Errorf("%s must be valid YAML with the documented keys and value types", path)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return releaseConfig{}, fmt.Errorf("%s must contain a single YAML document", path)
	}
	return defaults, nil
}

func readReleaseConfig(path string) ([]string, error) {
	config, err := decodeConfig(path, defaultReleaseConfig())
	if err != nil {
		return nil, err
	}
	databaseURL := strings.TrimSpace(config.Database.URL)
	if databaseURL == "" || strings.Contains(databaseURL, "REPLACE_URL_ENCODED_PASSWORD") {
		return nil, fmt.Errorf("set database.url in %s to the PostgreSQL connection URL", path)
	}
	key, err := base64.StdEncoding.DecodeString(config.Security.SettingsEncryptionKey)
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("security.settings_encryption_key in %s must be base64 encoded 32 bytes", path)
	}
	if strings.TrimSpace(config.Storage.Root) == "" {
		return nil, fmt.Errorf("set storage.root in %s to the API storage directory", path)
	}
	env, err := config.childValues(path)
	if err != nil {
		return nil, err
	}
	assignments := make([]string, 0, len(env))
	for name, value := range env {
		assignments = append(assignments, name+"="+value)
	}
	slices.Sort(assignments)
	return assignments, nil
}

func (config releaseConfig) childValues(path string) (map[string]string, error) {
	storageRoot := config.Storage.Root
	if storageRoot != "" && !filepath.IsAbs(storageRoot) {
		var err error
		storageRoot, err = filepath.Abs(filepath.Join(filepath.Dir(path), storageRoot))
		if err != nil {
			return nil, fmt.Errorf("could not resolve storage.root in %s", path)
		}
	}

	env := make(map[string]string, len(config.Environment)+9)
	maps.Copy(env, config.Environment)
	env["API_ADDR"] = config.API.Address
	env["PUBLIC_APP_URL"] = config.API.PublicURL
	env["COOKIE_SECURE"] = strconv.FormatBool(config.API.SecureCookies)
	env["DATABASE_URL"] = strings.TrimSpace(config.Database.URL)
	env["REDIS_URL"] = config.Redis.URL
	env["FILE_STORAGE_ROOT"] = storageRoot
	env["SETTINGS_ENCRYPTION_KEY"] = config.Security.SettingsEncryptionKey
	if config.Frontend.Port != 0 {
		env["WEB_PORT"] = strconv.Itoa(config.Frontend.Port)
	}
	if config.Frontend.APIProxyURL != "" {
		env["API_PROXY_TARGET"] = config.Frontend.APIProxyURL
	}
	for _, value := range env {
		if strings.ContainsRune(value, 0) {
			return nil, fmt.Errorf("%s contains a NUL byte in a configuration value", path)
		}
	}
	return env, nil
}
