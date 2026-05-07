package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

const defaultConfigPath = "threadkeep.json"

type Config struct {
	Addr   string    `json:"addr"`
	DBPath string    `json:"db_path"`
	LLM    LLMConfig `json:"llm"`
}

type LLMConfig struct {
	BaseURL string `json:"base_url"`
	APIKey  string `json:"api_key"`
	Model   string `json:"model"`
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

	applyEnv(&cfg)
	return cfg, nil
}

func Defaults() Config {
	return Config{
		Addr:   ":8080",
		DBPath: "data/threadkeep.db",
		LLM: LLMConfig{
			BaseURL: "http://127.0.0.1:1234",
			Model:   "local-model",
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

func applyEnv(cfg *Config) {
	if value := os.Getenv("THREADKEEP_ADDR"); value != "" {
		cfg.Addr = value
	}
	if value := os.Getenv("THREADKEEP_DB_PATH"); value != "" {
		cfg.DBPath = value
	}
	if value := os.Getenv("THREADKEEP_LLM_BASE_URL"); value != "" {
		cfg.LLM.BaseURL = value
	}
	if value := os.Getenv("THREADKEEP_LLM_API_KEY"); value != "" {
		cfg.LLM.APIKey = value
	}
	if value := os.Getenv("THREADKEEP_LLM_MODEL"); value != "" {
		cfg.LLM.Model = value
	}
}
