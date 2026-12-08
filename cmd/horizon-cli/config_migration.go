package main

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func migrateLocalConfig(root string) error {
	production := isRelease(root)
	config := developmentConfig()
	sources := []string{".env"}
	if production {
		config = defaultReleaseConfig()
		sources = []string{"backend/.env"}
	}
	local := filepath.Join(root, ".local")
	if err := os.MkdirAll(local, 0700); err != nil {
		return err
	}
	unlock, err := lockFile(filepath.Join(local, "config-migration.lock"))
	if err != nil {
		return err
	}
	defer unlock()

	values := map[string]string{}
	var files []string
	for _, source := range sources {
		path := filepath.Join(root, source)
		legacy, err := readLegacyConfig(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		files = append(files, path)
		for key, value := range legacy {
			if previous, exists := values[key]; exists && previous != value {
				return fmt.Errorf("conflicting legacy values for %s", key)
			}
			values[key] = value
		}
	}
	if len(files) == 0 {
		fmt.Println("No legacy configuration to migrate.")
		return nil
	}
	path := filepath.Join(root, "config.yaml")
	existing, err := decodeConfig(path, config)
	overwrite := production && err == nil && existing.Database.URL == releaseDatabaseTemplate
	if err == nil && !overwrite {
		return fmt.Errorf("%s already exists; retain it and resolve legacy values before archiving the old files", path)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if overwrite {
		config = existing
	}
	if err := applyLegacyConfig(&config, values); err != nil {
		return err
	}
	expected, err := config.childValues(path)
	if err != nil {
		return err
	}
	if err := writeConfig(path, config, overwrite); err != nil {
		return err
	}
	saved, err := decodeConfig(path, releaseConfig{})
	if err != nil {
		return err
	}
	actual, err := saved.childValues(path)
	if err != nil {
		return err
	}
	if !maps.Equal(expected, actual) {
		return fmt.Errorf("migrated config verification failed; legacy files were retained")
	}
	backup, err := os.MkdirTemp(local, "config-migration-")
	if err != nil {
		return err
	}
	for i, file := range files {
		name := fmt.Sprintf("legacy-%d.bak", i+1)
		if err := os.Rename(file, filepath.Join(backup, name)); err != nil {
			return fmt.Errorf("configuration migrated; could not archive %s: %w", file, err)
		}
	}
	fmt.Printf("Migrated configuration to %s. Old files are archived in %s.\n", path, backup)
	return nil
}

func applyLegacyConfig(config *releaseConfig, values map[string]string) error {
	fields := map[string]*string{
		"API_ADDR": &config.API.Address, "PUBLIC_APP_URL": &config.API.PublicURL,
		"DATABASE_URL": &config.Database.URL, "REDIS_URL": &config.Redis.URL,
		"FILE_STORAGE_ROOT": &config.Storage.Root, "SETTINGS_ENCRYPTION_KEY": &config.Security.SettingsEncryptionKey,
		"API_PROXY_TARGET": &config.Frontend.APIProxyURL,
	}
	if config.Environment == nil {
		config.Environment = releaseEnvironment{}
	}
	for key, value := range values {
		if field, ok := fields[key]; ok {
			*field = value
			continue
		}
		switch key {
		case "COOKIE_SECURE":
			if value == "" {
				continue
			}
			parsed, err := strconv.ParseBool(value)
			if err != nil {
				return fmt.Errorf("legacy COOKIE_SECURE must be a boolean")
			}
			config.API.SecureCookies = parsed
		case "WEB_PORT":
			if value == "" {
				continue
			}
			port, err := strconv.Atoi(value)
			if err != nil {
				return fmt.Errorf("legacy WEB_PORT must be an integer")
			}
			config.Frontend.Port = port
		default:
			config.Environment[key] = value
		}
	}
	return nil
}

func readLegacyConfig(path string) (map[string]string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("legacy config is not a regular file: %s", path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	values := map[string]string{}
	for i, line := range strings.Split(strings.TrimPrefix(string(raw), "\uFEFF"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := envAssignment(line)
		if !ok || !releaseEnvName.MatchString(key) {
			return nil, fmt.Errorf("%s line %d: expected a legacy KEY=value assignment", path, i+1)
		}
		if strings.HasPrefix(value, "\"") {
			value, err = strconv.Unquote(value)
			if err != nil {
				return nil, fmt.Errorf("%s line %d: invalid quoted value", path, i+1)
			}
		} else if strings.HasPrefix(value, "'") {
			if len(value) < 2 || !strings.HasSuffix(value, "'") {
				return nil, fmt.Errorf("%s line %d: invalid quoted value", path, i+1)
			}
			value = value[1 : len(value)-1]
		} else if cut := strings.IndexAny(value, " \t"); cut >= 0 && strings.HasPrefix(strings.TrimSpace(value[cut:]), "#") {
			value = value[:cut]
		}
		values[key] = value
	}
	return values, nil
}
