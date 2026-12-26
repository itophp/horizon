package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"

	"horizon/internal/taskeval"
)

func TestTaskCommandOfflineAndStrictFlags(t *testing.T) {
	path := filepath.Join("../..", taskeval.SuitePath)
	var stdout, stderr bytes.Buffer
	code := run([]string{"validate", "-suite", path}, &stdout, &stderr)
	var summary struct {
		Cases  int
		Groups map[string]int
	}
	if code != 0 || json.Unmarshal(stdout.Bytes(), &summary) != nil || summary.Cases != 120 || summary.Groups["denied"] != 20 {
		t.Fatal(code, stderr.String())
	}
	t.Setenv("TEST_DATABASE_URL", "postgres://remote.invalid/test")
	for _, args := range [][]string{nil, {""}, {"validate run"}, {"validate", "-suite", path, "extra"}, {"run", "-suite", path, "-strategy", "live"}, {"run", "-suite", path, "-out", "anywhere"}, {"compare", "-suite", path}} {
		stdout.Reset()
		stderr.Reset()
		if run(args, &stdout, &stderr) != 2 || stdout.Len() > 0 || stderr.Len() == 0 {
			t.Fatal("invalid command was accepted")
		}
	}
}
