package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestReleaseConfigGenerationAndRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := writeReleaseConfig(path); err != nil {
		t.Fatal(err)
	}
	if err := writeReleaseConfig(path); !errors.Is(err, os.ErrExist) {
		t.Fatalf("existing config must be preserved, got %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		t.Fatalf("configuration has permissions %o", info.Mode().Perm())
	}
	if _, err = readReleaseConfig(path); err == nil || !strings.Contains(err.Error(), "database.url") {
		t.Fatalf("expected database placeholder error, got %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(raw), "REPLACE_URL_ENCODED_PASSWORD", "test%24password", 1)
	edited += "    API_ADDR: 127.0.0.1:9999\n    IAM_AUDIT_ONLINE_DAYS: \"30\"\n"
	if err = os.WriteFile(path, []byte(edited), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := readReleaseConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"API_ADDR=127.0.0.1:18080",
		"COOKIE_SECURE=true",
		"DATABASE_URL=postgresql://horizon:test%24password@127.0.0.1:5432/horizon?sslmode=disable",
		"FILE_STORAGE_ROOT=" + filepath.Join(filepath.Dir(path), "backend", "storage"),
		"IAM_AUDIT_ONLINE_DAYS=30",
		"PUBLIC_APP_URL=https://horizon.example.com",
		"PUBLIC_TENANT_ID=workspace-default",
		"REDIS_URL=redis://127.0.0.1:6379/0",
	}
	for _, assignment := range want {
		if !slices.Contains(got, assignment) {
			t.Errorf("expected assignment %q", assignment)
		}
	}
}

func TestReleaseConfigRejectsInvalidYAMLWithoutExposingValues(t *testing.T) {
	cases := map[string]string{
		"unknown field": "unknown: secret-token\n",
		"syntax":        "database: [secret-token\n",
		"duplicate":     "database: {url: secret-token, url: other}\n",
		"extra doc":     "database: {url: secret-token}\n---\nredis: {}\n",
		"env not string": "environment:\n" +
			"  IAM_AUDIT_ONLINE_DAYS: 30\n  SECRET: secret-token\n",
	}
	for name, yaml := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(path, []byte(yaml), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := readReleaseConfig(path); err == nil || !strings.Contains(err.Error(), "YAML") || strings.Contains(err.Error(), "secret-token") {
				t.Fatal("expected a redacted YAML error")
			}
		})
	}
}

func TestSharedConfigRoundTripWithoutProductionSecrets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	var defaults releaseConfig
	defaults.API.Address = "127.0.0.1:8080"
	config := defaults
	config.Frontend.Port = 5174
	config.Environment = releaseEnvironment{
		"WEB_PORT":         "9999",
		"API_PROXY_TARGET": "http://127.0.0.1:9000",
	}
	if err := writeConfig(path, config, false); err != nil {
		t.Fatal(err)
	}
	config, err := decodeConfig(path, defaults)
	if err != nil {
		t.Fatal(err)
	}
	env, err := config.childValues(path)
	if err != nil {
		t.Fatal(err)
	}
	if env["WEB_PORT"] != "5174" || env["API_PROXY_TARGET"] != "http://127.0.0.1:9000" {
		t.Fatal("expected explicitly typed frontend values to take precedence")
	}
	if env["DATABASE_URL"] != "" || env["SETTINGS_ENCRYPTION_KEY"] != "" {
		t.Fatal("development config should allow unset database and encryption settings")
	}
	if config.Environment["WEB_PORT"] != "9999" {
		t.Fatal("resolving child values must preserve the original configuration")
	}

	config.Frontend.APIProxyURL = "http://127.0.0.1:8080"
	if err = writeConfig(path, config, true); err != nil {
		t.Fatal(err)
	}
	config, err = decodeConfig(path, defaults)
	if err != nil {
		t.Fatal(err)
	}
	env, err = config.childValues(path)
	if err != nil || env["API_PROXY_TARGET"] != "http://127.0.0.1:8080" {
		t.Fatal("expected the saved typed proxy URL to take precedence")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		t.Fatalf("saved configuration has permissions %o", info.Mode().Perm())
	}
}
