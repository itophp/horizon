package config

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"horizon/foundation/system/identity"
)

func TestTaskResumptionRequiresExplicitTenants(t *testing.T) {
	t.Setenv("API_ADDR", "127.0.0.1:8080")
	t.Setenv("COOKIE_SECURE", "false")
	for raw, want := range map[string][]string{"": nil, " , ": nil, "tenant-a, tenant-b, ": {"tenant-a", "tenant-b"}, "*": {"*"}} {
		t.Setenv("AI_TASK_RESUME_TENANTS", raw)
		c, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(c.Governance.TaskResumeTenants, want) {
			t.Fatalf("tenants %q, want %q", c.Governance.TaskResumeTenants, want)
		}
	}
}

func TestLocalStorageUsesExistingLegacyDirectory(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("API_ADDR", "127.0.0.1:8080")
	t.Setenv("FILE_STORAGE_ROOT", "")
	t.Setenv("COOKIE_SECURE", "false")
	legacy := filepath.Join(dir, "api", ".local", "storage")
	if err := os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Governance.StorageRoot != legacy {
		t.Fatalf("storage root = %q, want %q", c.Governance.StorageRoot, legacy)
	}
}

func TestAITraceDirectory(t *testing.T) {
	base := t.TempDir()
	t.Chdir(base)
	t.Setenv("API_ADDR", "127.0.0.1:8080")
	t.Setenv("COOKIE_SECURE", "false")
	t.Setenv("HORIZON_AI_TRACE_DIR", "")
	t.Setenv("SETTINGS_ENCRYPTION_KEY", "")
	if c, err := Load(); err != nil || c.Governance.AITraceDir != filepath.Join(base, ".local", "ai-traces") || len(c.Governance.LocalAITraceKey) != 32 || len(c.Governance.EncryptionKey) != 0 {
		t.Fatalf("expected encrypted local tracing without changing the settings key: %v", err)
	}
	dir := filepath.Join(t.TempDir(), "traces")
	t.Setenv("HORIZON_AI_TRACE_DIR", dir)
	for _, key := range []string{"", "invalid", base64.StdEncoding.EncodeToString(make([]byte, 16))} {
		t.Setenv("SETTINGS_ENCRYPTION_KEY", key)
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "SETTINGS_ENCRYPTION_KEY") {
			t.Fatal("trace directory accepted without a valid encryption key")
		}
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("created trace directory before validating key")
	}
	t.Setenv("SETTINGS_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	c, err := Load()
	if err != nil || c.Governance.AITraceDir != dir {
		t.Fatalf("expected configured trace directory: %v", err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatalf("trace directory initialization failed: %v", err)
	}
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{"relative/path", file} {
		t.Setenv("HORIZON_AI_TRACE_DIR", invalid)
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "HORIZON_AI_TRACE_DIR") {
			t.Fatal("invalid trace directory accepted")
		}
	}
}

func TestOIDCConfigurationRejectsUnsafeProviders(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("API_ADDR", "127.0.0.1:8080")
	t.Setenv("COOKIE_SECURE", "false")
	t.Setenv("PUBLIC_APP_URL", "http://127.0.0.1:3000")
	t.Setenv("SETTINGS_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	valid := identity.OIDCProviderConfig{ID: "fixture", Name: "Test", Issuer: "https://idp.example.test", ClientID: "test-client", RedirectURL: "http://127.0.0.1:3000/login/oidc"}
	encode := func(providers ...identity.OIDCProviderConfig) string {
		encoded, err := json.Marshal(providers)
		if err != nil {
			t.Fatal(err)
		}
		return string(encoded)
	}
	t.Setenv("IAM_OIDC_PROVIDERS_JSON", encode(valid))
	if _, err := Load(); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*identity.OIDCProviderConfig){
		"plain HTTP remote":       func(p *identity.OIDCProviderConfig) { p.Issuer = "http://idp.example.test" },
		"localhost alias":         func(p *identity.OIDCProviderConfig) { p.Issuer = "http://localhost:8081" },
		"issuer userinfo":         func(p *identity.OIDCProviderConfig) { p.Issuer = "https://secret@idp.example.test" },
		"redirect foreign origin": func(p *identity.OIDCProviderConfig) { p.RedirectURL = "https://other.test/login/oidc" },
		"redirect wrong path":     func(p *identity.OIDCProviderConfig) { p.RedirectURL = "http://127.0.0.1:3000/login" },
		"redirect query":          func(p *identity.OIDCProviderConfig) { p.RedirectURL += "?token=secret" },
		"provider ID":             func(p *identity.OIDCProviderConfig) { p.ID = "../fixture" },
	} {
		t.Run(name, func(t *testing.T) {
			provider := valid
			mutate(&provider)
			t.Setenv("IAM_OIDC_PROVIDERS_JSON", encode(provider))
			if _, err := Load(); err == nil {
				t.Fatal("unsafe provider accepted")
			}
		})
	}
	for _, raw := range []string{"null", encode(valid, valid), `{"id":"fixture"}`, `[{"id":"fixture","unknown":true}]`, encode(valid) + " {}"} {
		t.Setenv("IAM_OIDC_PROVIDERS_JSON", raw)
		if _, err := Load(); err == nil {
			t.Fatal("invalid provider configuration accepted")
		}
	}
	t.Setenv("IAM_OIDC_PROVIDERS_JSON", encode(valid))
	t.Setenv("SETTINGS_ENCRYPTION_KEY", "")
	if _, err := Load(); err == nil {
		t.Fatal("OIDC accepted without a verifier encryption key")
	}
}

func TestSAMLConfigurationRejectsMalformedDeploymentInput(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("API_ADDR", "127.0.0.1:8080")
	t.Setenv("COOKIE_SECURE", "true")
	t.Setenv("PUBLIC_APP_URL", "https://console.test")
	t.Setenv("SETTINGS_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("IAM_OIDC_PROVIDERS_JSON", "[]")
	t.Setenv("IAM_SAML_PROVIDERS_JSON", "[]")
	if _, err := Load(); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"null", "{}", "[] {}", `[{"unknown":true}]`, strings.Repeat(" ", 262145), `[{"id":"saml","name":"SAML","metadataXml":"bad"}]`} {
		t.Setenv("IAM_SAML_PROVIDERS_JSON", raw)
		if _, err := Load(); err == nil {
			t.Fatal("invalid SAML deployment configuration accepted")
		}
	}
}

func TestLocalStorageUsesPreviousServiceDirectory(t *testing.T) {
	repo := t.TempDir()
	foundation := filepath.Join(repo, "foundation")
	legacy := filepath.Join(repo, "services", ".local", "storage")
	for _, dir := range []string{foundation, legacy} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(foundation)
	t.Setenv("API_ADDR", "127.0.0.1:8080")
	t.Setenv("FILE_STORAGE_ROOT", "")
	t.Setenv("COOKIE_SECURE", "false")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Governance.StorageRoot != legacy {
		t.Fatalf("storage root = %q, want %q", c.Governance.StorageRoot, legacy)
	}
}

func TestRuntimeDevelopmentIsExplicitAndLocal(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("API_ADDR", "127.0.0.1:8080")
	t.Setenv("COOKIE_SECURE", "false")
	t.Setenv("HORIZON_RUNTIME_DEV", "")
	if c, err := Load(); err != nil || c.Governance.RuntimeDevelopment {
		t.Fatalf("unexpected default development mode: %v", err)
	}
	t.Setenv("HORIZON_RUNTIME_DEV", "latest")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "HORIZON_RUNTIME_DEV") {
		t.Fatal("accepted a malformed development flag")
	}
	t.Setenv("HORIZON_RUNTIME_DEV", "true")
	if c, err := Load(); err != nil || !c.Governance.RuntimeDevelopment {
		t.Fatalf("development API did not start locally: %v", err)
	}
	t.Setenv("API_ADDR", "0.0.0.0:8080")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "loopback API_ADDR") {
		t.Fatal("allowed public development definitions")
	}
}

func TestDevelopmentTokenRequiresLoopback(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("DEMO_AUTH_TOKEN", "test-only")
	t.Setenv("API_ADDR", "0.0.0.0:8080")
	if _, err := Load(); err == nil {
		t.Fatal("development identity exposed publicly")
	}
	t.Setenv("API_ADDR", "127.0.0.1:8080")
	if _, err := Load(); err != nil {
		t.Fatal(err)
	}
}

func TestSecureDeploymentRequiresPublicHTTPSOrigin(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("COOKIE_SECURE", "true")
	t.Setenv("API_ADDR", "127.0.0.1:8080")
	t.Setenv("DEMO_AUTH_TOKEN", "")
	for _, raw := range []string{"", "http://public.test", "https://user:secret@public.test", "https://public.test/path", "https://public.test?token=value"} {
		t.Setenv("PUBLIC_APP_URL", raw)
		if _, err := Load(); err == nil {
			t.Fatalf("invalid public origin accepted: %s", raw)
		}
	}
	t.Setenv("PUBLIC_APP_URL", "https://public.test")
	if _, err := Load(); err != nil {
		t.Fatal(err)
	}
}

func TestAITraceDefaultUsesExistingDeploymentKey(t *testing.T) {
	base := t.TempDir()
	t.Chdir(base)
	t.Setenv("API_ADDR", "127.0.0.1:8080")
	t.Setenv("COOKIE_SECURE", "false")
	t.Setenv("HORIZON_AI_TRACE_DIR", "")
	t.Setenv("SETTINGS_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	c, err := Load()
	if err != nil || c.Governance.AITraceDir != filepath.Join(base, ".local", "ai-traces") || c.Governance.LocalAITraceKey != nil {
		t.Fatalf("expected deployment encryption key: %v", err)
	}
	t.Setenv("API_ADDR", "0.0.0.0:8080")
	t.Setenv("FILE_STORAGE_ROOT", filepath.Join(base, "private"))
	t.Setenv("PUBLIC_APP_URL", "https://public.test")
	t.Setenv("COOKIE_SECURE", "true")
	t.Setenv("DEMO_AUTH_TOKEN", "")
	c, err = Load()
	if err != nil || c.Governance.AITraceDir != filepath.Join(base, "private", "ai-traces") || c.Governance.LocalAITraceKey != nil {
		t.Fatalf("expected private server directory: %v", err)
	}
	t.Setenv("SETTINGS_ENCRYPTION_KEY", "")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "SETTINGS_ENCRYPTION_KEY") {
		t.Fatal("non-loopback deployment accepted without settings key")
	}
}

// Mail endpoint and limit validation moved to the mail plugin's
// OptionsFromEnv; see applications/mail/options_test.go.
