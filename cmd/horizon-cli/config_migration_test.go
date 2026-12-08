package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestMigrateConfigurationFiles(t *testing.T) {
	for _, production := range []bool{false, true} {
		name, source := "development", ".env"
		if production {
			name, source = "production", "backend/.env"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			oldPath := filepath.Join(root, source)
			if err := os.MkdirAll(filepath.Dir(oldPath), 0700); err != nil {
				t.Fatal(err)
			}
			const url = "postgres://user:p%23ss@localhost/db"
			const key = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQ="
			legacy := "DATABASE_URL='" + url + "'\nSETTINGS_ENCRYPTION_KEY='" + key + "'\nWEB_PORT=3001\n"
			if production {
				if err := os.WriteFile(filepath.Join(root, releaseMarker), []byte(releaseMarkerValue+"\n"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := writeReleaseConfig(filepath.Join(root, "config.yaml")); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(oldPath, []byte(legacy), 0600); err != nil {
				t.Fatal(err)
			}
			if err := migrateLocalConfig(root); err != nil {
				t.Fatal(err)
			}
			env, err := loadEnvironment(root)
			if err != nil {
				t.Fatal(err)
			}
			if env.get("DATABASE_URL") != url || env.get("SETTINGS_ENCRYPTION_KEY") != key || env.get("WEB_PORT") != "3001" {
				t.Fatal("legacy configuration not preserved")
			}
			if _, err := os.Stat(oldPath); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("legacy file remains active: %v", err)
			}
			backups, err := filepath.Glob(filepath.Join(root, ".local", "config-migration-*", "legacy-1.bak"))
			if err != nil || len(backups) != 1 {
				t.Fatal("expected a legacy backup")
			}
			saved, err := os.ReadFile(backups[0])
			if err != nil || string(saved) != legacy {
				t.Fatal("legacy backup was not preserved")
			}
		})
	}
}
