package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnvironmentUsesProcessSettingsWithoutConfig(t *testing.T) {
	const databaseURL = "postgres://user:process@localhost/db"
	t.Setenv("DATABASE_URL", databaseURL)
	env, err := loadEnvironment(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if env.get("DATABASE_URL") != databaseURL {
		t.Fatal("expected to use the process database URL without config.yaml")
	}
}

func TestEnvironmentKeepsOtherSettingsAndPrefersYAML(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "config.yaml")
	if err := os.WriteFile(path, []byte("database:\n  url: postgres://user:old@localhost/db\napi:\n  secure_cookies: false\nenvironment:\n  WEBMCP_PORT: '19001'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	env, err := loadEnvironment(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DATABASE_URL", "postgres://user:override@localhost/db")
	if got := env.get("DATABASE_URL"); !strings.Contains(got, ":old@") {
		t.Fatal("expected YAML override")
	}
	const saved = "postgres://user:p%23ss@localhost/db"
	if err = env.save(map[string]string{"DATABASE_URL": saved, "REDIS_URL": "redis://localhost:63790"}); err != nil {
		t.Fatal(err)
	}
	updated, err := loadEnvironment(root)
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{"DATABASE_URL": saved, "COOKIE_SECURE": "false", "REDIS_URL": "redis://localhost:63790", "WEBMCP_PORT": "19001"} {
		if updated.get(key) != value {
			t.Errorf("missing expected configuration for %s", key)
		}
	}
}

func TestEnvironmentChecksRedactInvalidCredentials(t *testing.T) {
	const secret = "not-a-valid-connection-secret"
	for _, check := range []envCheck{probeDatabase(secret), probeRedis(secret)} {
		if check.Status != "unavailable" || strings.Contains(check.Hint, secret) {
			t.Errorf("expected redacted error for %s", check.Name)
		}
	}
	if check := probeDatabase(""); check.Status != "unconfigured" || !check.Required {
		t.Error("database should be required")
	}
	if check := probeRedis(""); check.Status != "unconfigured" || check.Required {
		t.Error("redis should be optional")
	}
}
