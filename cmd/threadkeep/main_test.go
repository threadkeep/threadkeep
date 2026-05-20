package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/threadkeep/threadkeep/internal/config"
	"github.com/threadkeep/threadkeep/internal/storage"
)

func TestResolveSmokeLLMConfigUsesConfiguredCampaignSettings(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "threadkeep.db")
	seedSmokeCampaign(t, ctx, dbPath, &storage.LLMSettingsInput{
		Provider: storage.LLMProviderOpenAICompatible,
		BaseURL:  "http://127.0.0.1:1234/",
		APIKey:   "db-key",
		Model:    "db-model",
	})

	cfg := config.Defaults()
	cfg.DBPath = dbPath
	cfg.LLM = config.LLMConfig{
		Provider: storage.LLMProviderOpenAICompatible,
		BaseURL:  "http://config.example",
		APIKey:   "config-key",
		Model:    "config-model",
	}
	got, source, err := resolveSmokeLLMConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("resolve smoke llm config: %v", err)
	}
	if source != llmSmokeSourceCampaignSettings {
		t.Fatalf("source = %q, want %q", source, llmSmokeSourceCampaignSettings)
	}
	if got.Provider != storage.LLMProviderOpenAICompatible ||
		got.BaseURL != "http://127.0.0.1:1234" ||
		got.APIKey != "db-key" ||
		got.Model != "db-model" ||
		got.ChatModel != "db-model" ||
		got.StructuredModel != "db-model" ||
		got.EmbeddingModel != "" {
		t.Fatalf("resolved config = %#v, want campaign settings", got)
	}
}

func TestResolveSmokeLLMConfigFallsBackToConfigWhenCampaignUnconfigured(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "threadkeep.db")
	seedSmokeCampaign(t, ctx, dbPath, nil)

	cfg := config.Defaults()
	cfg.DBPath = dbPath
	cfg.LLM = config.LLMConfig{
		BaseURL:        " http://config.example/ ",
		ChatModel:      "chat-from-config",
		EmbeddingModel: "embed-from-config",
	}
	got, source, err := resolveSmokeLLMConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("resolve smoke llm config: %v", err)
	}
	if source != llmSmokeSourceConfig {
		t.Fatalf("source = %q, want %q", source, llmSmokeSourceConfig)
	}
	if got.Provider != storage.LLMProviderOpenAICompatible ||
		got.BaseURL != "http://config.example" ||
		got.Model != "chat-from-config" ||
		got.ChatModel != "chat-from-config" ||
		got.StructuredModel != "chat-from-config" ||
		got.EmbeddingModel != "embed-from-config" {
		t.Fatalf("resolved config = %#v, want normalized config fallback", got)
	}
}

func TestResolveSmokeLLMConfigFallsBackWithoutCreatingMissingDB(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "missing.db")

	cfg := config.Defaults()
	cfg.DBPath = dbPath
	cfg.LLM = config.LLMConfig{
		BaseURL: "http://config.example",
		Model:   "config-model",
	}
	got, source, err := resolveSmokeLLMConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("resolve smoke llm config: %v", err)
	}
	if source != llmSmokeSourceConfig {
		t.Fatalf("source = %q, want %q", source, llmSmokeSourceConfig)
	}
	if got.BaseURL != "http://config.example" || got.Model != "config-model" {
		t.Fatalf("resolved config = %#v, want config fallback", got)
	}
	if _, err := os.Stat(dbPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stat missing db err = %v, want ErrNotExist", err)
	}
}

func TestValidateSmokeLLMConfig(t *testing.T) {
	if err := validateSmokeLLMConfig(config.LLMConfig{
		Provider: storage.LLMProviderOpenAICompatible,
		BaseURL:  "http://127.0.0.1:1234",
	}, llmSmokeSourceConfig); err != nil {
		t.Fatalf("valid smoke llm config: %v", err)
	}
	if err := validateSmokeLLMConfig(config.LLMConfig{
		Provider: storage.LLMProviderOpenAICompatible,
	}, llmSmokeSourceConfig); err == nil || !strings.Contains(err.Error(), "base url") {
		t.Fatalf("missing base url err = %v, want base url error", err)
	}
	if err := validateSmokeLLMConfig(config.LLMConfig{
		Provider: "anthropic",
		BaseURL:  "http://127.0.0.1:1234",
	}, llmSmokeSourceCampaignSettings); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("unsupported provider err = %v, want not supported error", err)
	}
}

func seedSmokeCampaign(t *testing.T, ctx context.Context, dbPath string, llmSettings *storage.LLMSettingsInput) {
	t.Helper()

	store, err := storage.OpenSQLite(ctx, dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := store.Migrate(ctx); err != nil {
		store.Close()
		t.Fatalf("migrate: %v", err)
	}
	if _, err := store.CreateCampaign(ctx, storage.CampaignInput{Name: "Smoke Test Campaign"}); err != nil {
		store.Close()
		t.Fatalf("create campaign: %v", err)
	}
	if llmSettings != nil {
		if _, err := store.UpdateCampaignLLMSettings(ctx, *llmSettings); err != nil {
			store.Close()
			t.Fatalf("update llm settings: %v", err)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close sqlite: %v", err)
	}
}

func TestListenerPort(t *testing.T) {
	cases := map[string]string{
		"8080":           "8080",
		":8080":          "8080",
		"127.0.0.1:8081": "8081",
		"localhost:8082": "8082",
		"[::1]:8083":     "8083",
		"0.0.0.0:9090":   "9090",
	}
	for input, want := range cases {
		got, err := listenerPort(input)
		if err != nil {
			t.Fatalf("listenerPort(%q): %v", input, err)
		}
		if got != want {
			t.Fatalf("listenerPort(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestListenerPortRejectsInvalidAddr(t *testing.T) {
	for _, input := range []string{"", "localhost", ":not-a-port", "127.0.0.1:not-a-port"} {
		if got, err := listenerPort(input); err == nil {
			t.Fatalf("listenerPort(%q) = %q, want error", input, got)
		}
	}
}
