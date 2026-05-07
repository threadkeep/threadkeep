package config

import "testing"

func TestDefaults(t *testing.T) {
	cfg := Defaults()
	if cfg.Addr == "" {
		t.Fatal("default addr is empty")
	}
	if cfg.DBPath == "" {
		t.Fatal("default db path is empty")
	}
	if cfg.LLM.BaseURL == "" {
		t.Fatal("default llm base url is empty")
	}
}
