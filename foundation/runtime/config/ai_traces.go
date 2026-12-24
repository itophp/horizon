package config

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"horizon/foundation/system/governance"
)

func configureAITraces(options *governance.Options, loopback bool) error {
	dir := os.Getenv("HORIZON_AI_TRACE_DIR")
	localDefault := loopback && dir == ""
	switch {
	case localDefault:
		// horizon-cli starts the backend in foundation/, while go run ./cmd/api
		// starts it at the repository root. Both must find the same records.
		base, err := os.Getwd()
		if err != nil {
			return err
		}
		if filepath.Base(base) == "foundation" {
			base = filepath.Dir(base)
		}
		dir = filepath.Join(base, ".local", "ai-traces")
	case dir == "":
		dir = filepath.Join(options.StorageRoot, "ai-traces")
	case !filepath.IsAbs(dir):
		return errors.New("HORIZON_AI_TRACE_DIR must be absolute")
	case len(options.EncryptionKey) != 32:
		return errors.New("HORIZON_AI_TRACE_DIR requires SETTINGS_ENCRYPTION_KEY")
	}
	dir = filepath.Clean(dir)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return errors.New("cannot create HORIZON_AI_TRACE_DIR")
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return errors.New("HORIZON_AI_TRACE_DIR must point directly to a directory")
	}
	probe, err := os.CreateTemp(dir, ".horizon-ai-probe-*")
	if err != nil || errors.Join(probe.Close(), os.Remove(probe.Name())) != nil {
		return errors.New("HORIZON_AI_TRACE_DIR must allow file creation and deletion")
	}
	if localDefault {
		key, err := localTraceKey(dir, len(options.EncryptionKey) != 0)
		if err != nil {
			return err
		}
		options.LocalAITraceKey = key
	}
	options.AITraceDir = dir
	return nil
}

// A fresh loopback installation may have no settings key. Keep its trace
// key separate and stable even if a settings key is configured later.
func localTraceKey(dir string, hasSettingsKey bool) ([]byte, error) {
	keyDir := filepath.Join(filepath.Dir(dir), "keys")
	path := filepath.Join(keyDir, "ai-traces.key")
	info, err := os.Lstat(path)
	if err == nil {
		if !info.Mode().IsRegular() || info.Size() != 32 {
			return nil, errors.New("invalid local AI trace key")
		}
		key, err := os.ReadFile(path)
		if err != nil || len(key) != 32 {
			return nil, errors.New("cannot read local AI trace key")
		}
		return key, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if hasSettingsKey {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, file := range entries {
		if strings.HasPrefix(file.Name(), "horizon-ai-v1-") && strings.HasSuffix(file.Name(), ".enc") {
			return nil, errors.New("restore the original AI trace key or SETTINGS_ENCRYPTION_KEY before opening existing records")
		}
	}
	if err := os.MkdirAll(keyDir, 0700); err != nil {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	_, err = file.Write(key)
	if err = errors.Join(err, file.Sync(), file.Close()); err != nil {
		return nil, errors.Join(err, os.Remove(path))
	}
	return key, nil
}
