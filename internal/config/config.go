package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

const defaultConfigPath = "threadkeep.json"

type Config struct {
	Addr   string     `json:"addr"`
	DBPath string     `json:"db_path"`
	Auth   AuthConfig `json:"auth"`
	LLM    LLMConfig  `json:"llm"`
}

type AuthConfig struct {
	Username        string `json:"username"`
	Password        string `json:"password"`
	CookieSecret    string `json:"cookie_secret"`
	CookieName      string `json:"cookie_name"`
	SessionTTLHours int    `json:"session_ttl_hours"`
	CookieSecure    bool   `json:"cookie_secure"`
}

type LLMConfig struct {
	BaseURL         string `json:"base_url"`
	APIKey          string `json:"api_key"`
	ChatModel       string `json:"chat_model"`
	StructuredModel string `json:"structured_model"`
	EmbeddingModel  string `json:"embedding_model"`
}

func Load() (Config, error) {
	cfg := Defaults()

	path := os.Getenv("THREADKEEP_CONFIG")
	if path == "" {
		if _, err := os.Stat(defaultConfigPath); err == nil {
			path = defaultConfigPath
		} else if !errors.Is(err, os.ErrNotExist) {
			return Config{}, fmt.Errorf("stat config: %w", err)
		}
	}

	if path != "" {
		if err := loadFile(path, &cfg); err != nil {
			return Config{}, err
		}
	}
	return cfg, nil
}

func Defaults() Config {
	return Config{
		Addr:   ":8080",
		DBPath: "data/threadkeep.db",
		Auth: AuthConfig{
			Username:        "admin",
			Password:        "threadkeep",
			CookieSecret:    "threadkeep-dev-cookie-secret-change-me",
			CookieName:      "threadkeep_session",
			SessionTTLHours: 168,
		},
		LLM: LLMConfig{
			BaseURL:         "http://127.0.0.1:1234",
			ChatModel:       "local-chat-model",
			StructuredModel: "local-structured-model",
			EmbeddingModel:  "local-embedding-model",
		},
	}
}

func loadFile(path string, cfg *Config) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read config %q: %w", path, err)
	}
	if err := json.Unmarshal(data, cfg); err != nil {
		return fmt.Errorf("parse config %q: %w", path, err)
	}
	return nil
}
