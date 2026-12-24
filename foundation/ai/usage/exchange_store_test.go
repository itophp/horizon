package usage

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"horizon/foundation/runtime/config"
	"horizon/foundation/system/governance"
	"horizon/internal/repository/dbgen"
)

func TestDefaultExchangeSurvivesRestart(t *testing.T) {
	base := t.TempDir()
	t.Chdir(base)
	t.Setenv("API_ADDR", "127.0.0.1:8080")
	t.Setenv("COOKIE_SECURE", "false")
	t.Setenv("HORIZON_AI_TRACE_DIR", "")
	t.Setenv("SETTINGS_ENCRYPTION_KEY", "")
	load := func() *governance.Core {
		c, err := config.Load()
		if err != nil {
			t.Fatal(err)
		}
		return &governance.Core{Options: c.Governance}
	}
	start := dbgen.AIModelUsageStartParams{
		ID: pgtype.UUID{Bytes: uuid.New(), Valid: true}, TenantID: "workspace", AccountID: 8,
		StartedAt: timestamp(time.Now().UTC().Truncate(time.Microsecond)),
	}
	value := exchange{
		Request:  []exchangeMessage{{Role: "user", Content: "private request"}},
		Response: []exchangeMessage{{Role: "assistant", Content: "private response"}},
	}
	if err := saveExchange(load(), start, value); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(base, ".local", "ai-traces", exchangeName(start.StartedAt.Time, start.ID.String()))
	raw, err := os.ReadFile(path)
	if err != nil || !bytes.HasPrefix(raw, []byte("enc:v1:")) || bytes.Contains(raw, []byte("private")) {
		t.Fatalf("default file was not encrypted: %v", err)
	}
	foundation := filepath.Join(base, "foundation")
	if err := os.Mkdir(foundation, 0700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(foundation)
	row := dbgen.AiModelUsage{ID: start.ID, TenantID: start.TenantID, AccountID: start.AccountID, StartedAt: start.StartedAt}
	if got, status, err := loadExchange(load(), row); err != nil || status != "available" || !reflect.DeepEqual(got, &value) {
		t.Fatalf("cannot read default exchange from CLI working directory: %q %v", status, err)
	}
	key := filepath.Join(base, ".local", "keys", "ai-traces.key")
	if err := os.WriteFile(key, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := config.Load(); err == nil {
		t.Fatal("invalid trace key was silently replaced")
	}
	if err := os.Remove(key); err != nil {
		t.Fatal(err)
	}
	if _, err := config.Load(); err == nil {
		t.Fatal("missing key was silently replaced while encrypted files exist")
	}
}

func TestExchangeStore(t *testing.T) {
	dir := t.TempDir()
	core := &governance.Core{Options: governance.Options{AITraceDir: dir, EncryptionKey: make([]byte, 32)}}
	start := dbgen.AIModelUsageStartParams{
		ID: pgtype.UUID{Bytes: uuid.New(), Valid: true}, TenantID: "workspace",
		AccountID: 12, DepartmentID: 13, IdentityBindingID: "binding", OrganizationID: 14, Portal: "portal",
		StartedAt: timestamp(time.Now().In(time.FixedZone("UTC+8", 8*60*60))),
	}
	row := dbgen.AiModelUsage{
		ID: start.ID, TenantID: start.TenantID, AccountID: start.AccountID, DepartmentID: start.DepartmentID,
		IdentityBindingID: start.IdentityBindingID, OrganizationID: start.OrganizationID, Portal: start.Portal,
		StartedAt: timestamp(start.StartedAt.Time.UTC().Truncate(time.Microsecond)),
	}
	value := exchange{
		Request:  []exchangeMessage{{Role: "user", Content: "input-only-secret"}},
		Response: []exchangeMessage{{Role: "assistant", Content: "output-only-secret"}}, Partial: true,
	}
	disabled := &governance.Core{}
	if err := saveExchange(disabled, start, value); err != nil {
		t.Fatal(err)
	}
	if data, status, err := loadExchange(disabled, row); data != nil || status != "disabled" || err != nil {
		t.Fatalf("disabled trace: %q %v", status, err)
	}
	if data, status, err := loadExchange(core, row); data != nil || status != "missing" || err != nil {
		t.Fatalf("historical trace: %q %v", status, err)
	}
	if err := saveExchange(core, start, value); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || filepath.Ext(files[0].Name()) != ".enc" {
		t.Fatalf("expected one encrypted file: %v", err)
	}
	path := filepath.Join(dir, files[0].Name())
	raw, err := os.ReadFile(path)
	if err != nil || !bytes.HasPrefix(raw, []byte("enc:v1:")) || bytes.Contains(raw, []byte("only-secret")) {
		t.Fatalf("expected sealed messages: %v", err)
	}
	if data, status, err := loadExchange(core, row); err != nil || status != "available" || !reflect.DeepEqual(data, &value) {
		t.Fatalf("exchange round trip: %q %v", status, err)
	}
	for name, mutate := range map[string]func(*dbgen.AiModelUsage){
		"tenant":       func(r *dbgen.AiModelUsage) { r.TenantID += "2" },
		"account":      func(r *dbgen.AiModelUsage) { r.AccountID++ },
		"department":   func(r *dbgen.AiModelUsage) { r.DepartmentID++ },
		"binding":      func(r *dbgen.AiModelUsage) { r.IdentityBindingID += "2" },
		"organization": func(r *dbgen.AiModelUsage) { r.OrganizationID++ },
		"portal":       func(r *dbgen.AiModelUsage) { r.Portal += "2" },
	} {
		t.Run(name, func(t *testing.T) {
			other := row
			mutate(&other)
			if data, _, err := loadExchange(core, other); data != nil || err == nil {
				t.Fatal("unsealed another identity's exchange")
			}
		})
	}
	other := row
	other.ID.Bytes = uuid.New()
	if err := os.WriteFile(filepath.Join(dir, exchangeName(other.StartedAt.Time, other.ID.String())), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if data, _, err := loadExchange(core, other); data != nil || err == nil {
		t.Fatal("unsealed another request's exchange")
	}
	raw[len(raw)/2] ^= 1
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if data, _, err := loadExchange(core, row); data != nil || err == nil {
		t.Fatal("accepted corrupted ciphertext")
	}
	row.StartedAt = timestamp(time.Now().Add(-30 * 24 * time.Hour))
	if data, status, err := loadExchange(core, row); data != nil || status != "expired" || err != nil {
		t.Fatalf("expired trace: %q %v", status, err)
	}
}

func TestPurgeExchanges(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 24, 13, 7, 19, 123456000, time.FixedZone("UTC+8", 8*60*60))
	cutoff := now.Add(-30 * 24 * time.Hour)
	id := uuid.NewString()
	expired := exchangeName(cutoff, id)
	pending := exchangeName(cutoff.Add(-time.Hour), id) + ".tmp"
	keep := []string{
		exchangeName(cutoff.Add(time.Microsecond), id),
		exchangeName(cutoff, "unrelated"), expired + ".bak", "other-" + expired, "readme",
	}
	for _, name := range append(keep, expired, pending) {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	subdir := filepath.Join(dir, exchangeName(cutoff, uuid.NewString()))
	if err := os.Mkdir(subdir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := PurgeExchanges(t.Context(), dir, now); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{expired, pending} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("expired exchange not purged: %v", err)
		}
	}
	for _, name := range append(keep, filepath.Base(subdir)) {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("removed unrelated or current entry: %v", err)
		}
	}
}
