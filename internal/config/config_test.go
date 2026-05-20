package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaults(t *testing.T) {
	cfg := Defaults()
	if cfg.Addr == "" {
		t.Fatal("default addr is empty")
	}
	if cfg.DBPath == "" {
		t.Fatal("default db path is empty")
	}
	if cfg.LLM.Provider != "openai_compatible" {
		t.Fatalf("default provider = %q, want openai_compatible", cfg.LLM.Provider)
	}
	if cfg.Auth.Username == "" {
		t.Fatal("default auth username is empty")
	}
	if cfg.Auth.Password == "" {
		t.Fatal("default auth password is empty")
	}
	if cfg.Auth.CookieSecret == "" {
		t.Fatal("default auth cookie secret is empty")
	}
	if cfg.LLM.BaseURL != "" || cfg.LLM.Model != "" || cfg.LLM.ChatModel != "" || cfg.LLM.StructuredModel != "" || cfg.LLM.EmbeddingModel != "" {
		t.Fatalf("default llm settings = %#v, want blank endpoint/model values", cfg.LLM)
	}
}

func TestLoadUsesJSONAndOnlyConfigPathEnv(t *testing.T) {
	t.Setenv("THREADKEEP_ADDR", ":9999")
	t.Setenv("THREADKEEP_DB_PATH", "/tmp/ignored.db")
	t.Setenv("THREADKEEP_LLM_BASE_URL", "http://ignored")
	t.Setenv("THREADKEEP_LLM_MODEL", "ignored")

	configPath := filepath.Join(t.TempDir(), "custom-threadkeep.json")
	if err := os.WriteFile(configPath, []byte(`{
		"addr": ":9090",
		"db_path": "/tmp/threadkeep-config-test.db",
		"auth": {
			"username": "keeper",
			"password": "secret",
			"cookie_secret": "test-cookie-secret",
			"cookie_name": "tk_test",
			"session_ttl_hours": 24
		},
		"llm": {
			"provider": "openai_compatible",
			"base_url": "http://127.0.0.1:1234",
			"api_key": "local-key",
			"model": "model-a"
		}
	}`), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	t.Setenv("THREADKEEP_CONFIG", configPath)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.Addr != ":9090" {
		t.Fatalf("addr = %q, want json value", cfg.Addr)
	}
	if cfg.DBPath != "/tmp/threadkeep-config-test.db" {
		t.Fatalf("db path = %q, want json value", cfg.DBPath)
	}
	if cfg.LLM.BaseURL != "http://127.0.0.1:1234" {
		t.Fatalf("llm base url = %q, want json value", cfg.LLM.BaseURL)
	}
	if cfg.LLM.Provider != "openai_compatible" || cfg.LLM.APIKey != "local-key" || cfg.LLM.Model != "model-a" || cfg.LLM.ChatModel != "model-a" || cfg.LLM.StructuredModel != "model-a" {
		t.Fatalf("llm config = %#v, want json model values", cfg.LLM)
	}
	if cfg.Auth.Username != "keeper" || cfg.Auth.Password != "secret" || cfg.Auth.CookieSecret != "test-cookie-secret" || cfg.Auth.CookieName != "tk_test" || cfg.Auth.SessionTTLHours != 24 {
		t.Fatalf("auth config = %#v, want json auth values", cfg.Auth)
	}
}
