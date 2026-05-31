// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Adam Whitehouse

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	authpkg "github.com/threadkeep/threadkeep/internal/auth"
	"github.com/threadkeep/threadkeep/internal/config"
	"github.com/threadkeep/threadkeep/internal/llm"
	schemapkg "github.com/threadkeep/threadkeep/internal/schema"
	"github.com/threadkeep/threadkeep/internal/seed"
	"github.com/threadkeep/threadkeep/internal/storage"
	"github.com/threadkeep/threadkeep/internal/uploadstore"
	"github.com/threadkeep/threadkeep/internal/web"
)

const (
	llmSmokeSourceCampaignSettings = "campaign settings"
	llmSmokeSourceConfig           = "config"
)

func main() {
	ctx := context.Background()
	cfg, err := config.Load()
	if err != nil {
		slog.Error("load config", "err", err)
		os.Exit(1)
	}

	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}

	switch cmd {
	case "serve":
		if err := serve(ctx, cfg); err != nil {
			slog.Error("server failed", "err", err)
			os.Exit(1)
		}
	case "migrate":
		if err := migrate(ctx, cfg); err != nil {
			slog.Error("migration failed", "err", err)
			os.Exit(1)
		}
	case "llm-smoke":
		if err := smokeLLM(ctx, cfg); err != nil {
			slog.Error("llm smoke failed", "err", err)
			os.Exit(1)
		}
	case "schema":
		if err := schemaCommand(cfg, os.Args[2:]); err != nil {
			slog.Error("schema command failed", "err", err)
			os.Exit(1)
		}
	case "dev":
		if err := devCommand(ctx, cfg, os.Args[2:]); err != nil {
			slog.Error("dev command failed", "err", err)
			os.Exit(1)
		}
	case "eval":
		if err := evalCommand(ctx, cfg, os.Args[2:]); err != nil {
			slog.Error("eval command failed", "err", err)
			os.Exit(1)
		}
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", cmd)
		fmt.Fprintln(os.Stderr, "usage: threadkeep [serve|migrate|llm-smoke|schema dump [campaign-root]|dev seed <path> [--campaign <id>]|dev backlinks|dev search-index|dev stop [addr-or-port]|eval ingest [--keep-db] [case-dir-or-case-yaml ...]]")
		os.Exit(2)
	}
}

func serve(ctx context.Context, cfg config.Config) error {
	loadedSchema, err := loadCampaignSchema(cfg)
	if err != nil {
		return err
	}
	store, err := storage.OpenSQLiteWithSchema(ctx, cfg.DBPath, loadedSchema.Schema)
	if err != nil {
		return err
	}
	var backend storage.Backend = store
	defer backend.Close()
	if err := backend.Migrate(ctx); err != nil {
		return err
	}
	authManager, err := authpkg.NewManager(cfg.Auth)
	if err != nil {
		return err
	}

	uploads := uploadstore.New(filepath.Join(campaignRoot(cfg), "uploads"))

	mux := http.NewServeMux()
	web.New(backend, loadedSchema.Schema, authManager, uploads, llmSettingsFromConfig(cfg.LLM)).RegisterRoutes(mux)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	slog.Info("starting threadkeep", "addr", cfg.Addr, "db", store.Path(), "llm_base_url", cfg.LLM.BaseURL, "schema_version", loadedSchema.Schema.Version)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

func llmSettingsFromConfig(cfg config.LLMConfig) storage.LLMSettings {
	return storage.LLMSettings{
		Provider: cfg.Provider,
		BaseURL:  cfg.BaseURL,
		APIKey:   cfg.APIKey,
		Model:    firstNonEmpty(cfg.Model, cfg.ChatModel, cfg.StructuredModel, cfg.EmbeddingModel),
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func migrate(ctx context.Context, cfg config.Config) error {
	loadedSchema, err := loadCampaignSchema(cfg)
	if err != nil {
		return err
	}
	sqliteStore, err := storage.OpenSQLiteWithSchema(ctx, cfg.DBPath, loadedSchema.Schema)
	if err != nil {
		return err
	}
	var store storage.Backend = sqliteStore
	defer store.Close()
	if err := store.Migrate(ctx); err != nil {
		return err
	}
	fmt.Printf("migrated %s\n", sqliteStore.Path())
	return nil
}

func smokeLLM(ctx context.Context, cfg config.Config) error {
	llmCfg, source, err := resolveSmokeLLMConfig(ctx, cfg)
	if err != nil {
		return err
	}
	if err := validateSmokeLLMConfig(llmCfg, source); err != nil {
		return err
	}
	client, err := llm.NewOpenAICompatible(llmCfg)
	if err != nil {
		return err
	}
	fmt.Printf("using LLM settings from %s\n", source)
	fmt.Printf("provider: %s\n", llmCfg.Provider)
	models, err := client.ListModels(ctx)
	if err != nil {
		return err
	}
	if len(models.Models) == 0 {
		fmt.Printf("connected to %s; no models returned\n", llmCfg.BaseURL)
		return nil
	}
	fmt.Printf("connected to %s\n", llmCfg.BaseURL)
	fmt.Printf("models: %s\n", strings.Join(models.Models, ", "))
	model := firstNonEmpty(llmCfg.StructuredModel, llmCfg.ChatModel, llmCfg.Model)
	if model == "" || strings.HasPrefix(model, "local-") {
		model = firstChatModel(models.Models)
	}
	if model == "" {
		fmt.Println("structured echo: skipped; no model configured and no chat model found")
		return nil
	}
	echo, resp, err := llm.EchoStructured(ctx, client, model, "threadkeep")
	if err != nil {
		return fmt.Errorf("structured echo using %s: %w", model, err)
	}
	fmt.Printf("structured echo model: %s\n", model)
	fmt.Printf("structured echo: %s\n", echo.Echo)
	fmt.Printf("usage: prompt=%d completion=%d total=%d requests=%d\n", resp.Usage.PromptTokens, resp.Usage.CompletionTokens, resp.Usage.TotalTokens, resp.Usage.Requests)
	embedModel := llmCfg.EmbeddingModel
	if strings.HasPrefix(embedModel, "local-") {
		embedModel = firstEmbeddingModel(models.Models)
	}
	if embedModel == "" {
		fmt.Println("embedding smoke: skipped; no embedding model configured")
		return nil
	}
	embedding, err := client.Embed(ctx, llm.EmbedRequest{
		Model: embedModel,
		Text:  "Threadkeep keeps campaign continuity.",
	})
	if err != nil {
		return fmt.Errorf("embedding smoke using %s: %w", embedModel, err)
	}
	fmt.Printf("embedding model: %s\n", embedModel)
	fmt.Printf("embedding dimensions: %d\n", len(embedding.Vector))
	return nil
}

func resolveSmokeLLMConfig(ctx context.Context, cfg config.Config) (config.LLMConfig, string, error) {
	settings, ok, err := loadCampaignLLMSettings(ctx, cfg.DBPath)
	if err != nil {
		return config.LLMConfig{}, "", err
	}
	if ok {
		return llmConfigFromSettings(settings), llmSmokeSourceCampaignSettings, nil
	}
	return normalizeSmokeLLMConfig(cfg.LLM), llmSmokeSourceConfig, nil
}

func loadCampaignLLMSettings(ctx context.Context, dbPath string) (storage.LLMSettings, bool, error) {
	if strings.TrimSpace(dbPath) == "" {
		return storage.LLMSettings{}, false, nil
	}
	info, err := os.Stat(dbPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return storage.LLMSettings{}, false, nil
		}
		return storage.LLMSettings{}, false, fmt.Errorf("stat sqlite database: %w", err)
	}
	if info.IsDir() {
		return storage.LLMSettings{}, false, fmt.Errorf("sqlite database path %q is a directory", dbPath)
	}

	store, err := storage.OpenSQLite(ctx, dbPath)
	if err != nil {
		return storage.LLMSettings{}, false, err
	}
	defer store.Close()
	if err := store.Migrate(ctx); err != nil {
		return storage.LLMSettings{}, false, err
	}
	campaign, err := store.GetCampaign(ctx)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return storage.LLMSettings{}, false, nil
		}
		return storage.LLMSettings{}, false, err
	}
	if !campaign.LLM.Configured {
		return storage.LLMSettings{}, false, nil
	}
	return campaign.LLM, true, nil
}

func llmConfigFromSettings(settings storage.LLMSettings) config.LLMConfig {
	model := strings.TrimSpace(settings.Model)
	return normalizeSmokeLLMConfig(config.LLMConfig{
		Provider:        settings.Provider,
		BaseURL:         settings.BaseURL,
		APIKey:          settings.APIKey,
		Model:           model,
		ChatModel:       model,
		StructuredModel: model,
	})
}

func normalizeSmokeLLMConfig(cfg config.LLMConfig) config.LLMConfig {
	cfg.Provider = strings.TrimSpace(cfg.Provider)
	if cfg.Provider == "" {
		cfg.Provider = storage.LLMProviderOpenAICompatible
	}
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	cfg.Model = strings.TrimSpace(cfg.Model)
	cfg.ChatModel = strings.TrimSpace(cfg.ChatModel)
	cfg.StructuredModel = strings.TrimSpace(cfg.StructuredModel)
	cfg.EmbeddingModel = strings.TrimSpace(cfg.EmbeddingModel)
	if cfg.Model == "" {
		cfg.Model = firstNonEmpty(cfg.ChatModel, cfg.StructuredModel, cfg.EmbeddingModel)
	}
	if cfg.ChatModel == "" {
		cfg.ChatModel = cfg.Model
	}
	if cfg.StructuredModel == "" {
		cfg.StructuredModel = cfg.Model
	}
	return cfg
}

func validateSmokeLLMConfig(cfg config.LLMConfig, source string) error {
	if cfg.Provider != storage.LLMProviderOpenAICompatible {
		return fmt.Errorf("llm provider %q from %s is not supported by llm-smoke yet", cfg.Provider, source)
	}
	if cfg.BaseURL == "" {
		return fmt.Errorf("llm base url is not configured; save provider settings in Threadkeep or set llm.base_url in threadkeep.json")
	}
	return nil
}

func firstChatModel(models []string) string {
	for _, model := range models {
		lower := strings.ToLower(model)
		if strings.Contains(lower, "embed") {
			continue
		}
		return model
	}
	return ""
}

func firstEmbeddingModel(models []string) string {
	for _, model := range models {
		if strings.Contains(strings.ToLower(model), "embed") {
			return model
		}
	}
	return ""
}

func schemaCommand(cfg config.Config, args []string) error {
	if len(args) == 0 || args[0] != "dump" {
		return fmt.Errorf("usage: threadkeep schema dump [campaign-root]")
	}
	if len(args) > 2 {
		return fmt.Errorf("usage: threadkeep schema dump [campaign-root]")
	}
	root := campaignRoot(cfg)
	if len(args) == 2 {
		root = args[1]
	}
	loaded, err := schemapkg.LoadCampaign(root)
	if err != nil {
		return err
	}
	path, err := schemapkg.WriteEffective(root, loaded.Schema)
	if err != nil {
		return err
	}
	for _, warning := range loaded.Warnings {
		fmt.Fprintf(os.Stderr, "warning: %s\n", warning.Error())
	}
	fmt.Printf("wrote %s\n", path)
	return nil
}

func devCommand(ctx context.Context, cfg config.Config, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: threadkeep dev [seed <path> [--campaign <id>]|backlinks|search-index|stop [addr-or-port]]")
	}
	if args[0] == "stop" {
		return stopDevServer(cfg, args[1:])
	}
	if args[0] == "backlinks" {
		if len(args) != 1 {
			return fmt.Errorf("usage: threadkeep dev backlinks")
		}
		return rebuildBacklinksCommand(ctx, cfg)
	}
	if args[0] == "search-index" {
		if len(args) != 1 {
			return fmt.Errorf("usage: threadkeep dev search-index")
		}
		return rebuildSearchIndexCommand(ctx, cfg)
	}
	if args[0] != "seed" {
		return fmt.Errorf("usage: threadkeep dev [seed <path> [--campaign <id>]|backlinks|search-index|stop [addr-or-port]]")
	}
	path, campaignID, err := parseDevSeedArgs(args[1:])
	if err != nil {
		return err
	}
	schemaRoot := path
	if campaignID != "" {
		schemaRoot = campaignRoot(cfg)
	}
	loadedSchema, err := schemapkg.LoadCampaign(schemaRoot)
	if err != nil {
		return err
	}
	sqliteStore, err := storage.OpenSQLiteWithSchema(ctx, cfg.DBPath, loadedSchema.Schema)
	if err != nil {
		return err
	}
	var store storage.Backend = sqliteStore
	defer store.Close()
	if err := store.Migrate(ctx); err != nil {
		return err
	}
	uploads := uploadstore.New(filepath.Join(campaignRoot(cfg), "uploads"))
	result, err := seed.Seed(ctx, store, loadedSchema.Schema, path, seed.Options{CampaignID: campaignID, Uploads: uploads})
	if err != nil {
		return err
	}
	for _, warning := range result.Warnings {
		fmt.Fprintf(os.Stderr, "warning: %s\n", warning)
	}
	if result.CampaignCreated {
		fmt.Printf("created campaign from %s\n", path)
	} else {
		fmt.Printf("seeded existing campaign from %s\n", path)
	}
	fmt.Printf("entities: %d\n", result.EntitiesCreated)
	fmt.Printf("relationships: %d\n", result.RelationshipsCreated)
	if result.ImagesAttached > 0 {
		fmt.Printf("images: %d\n", result.ImagesAttached)
	}
	fmt.Printf("db: %s\n", sqliteStore.Path())
	return nil
}

func rebuildBacklinksCommand(ctx context.Context, cfg config.Config) error {
	loadedSchema, err := loadCampaignSchema(cfg)
	if err != nil {
		return err
	}
	sqliteStore, err := storage.OpenSQLiteWithSchema(ctx, cfg.DBPath, loadedSchema.Schema)
	if err != nil {
		return err
	}
	var store storage.Backend = sqliteStore
	defer store.Close()
	if err := store.Migrate(ctx); err != nil {
		return err
	}
	count, err := store.RebuildBacklinks(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("rebuilt backlinks: %d\n", count)
	fmt.Printf("db: %s\n", sqliteStore.Path())
	return nil
}

func rebuildSearchIndexCommand(ctx context.Context, cfg config.Config) error {
	loadedSchema, err := loadCampaignSchema(cfg)
	if err != nil {
		return err
	}
	sqliteStore, err := storage.OpenSQLiteWithSchema(ctx, cfg.DBPath, loadedSchema.Schema)
	if err != nil {
		return err
	}
	var store storage.Backend = sqliteStore
	defer store.Close()
	if err := store.Migrate(ctx); err != nil {
		return err
	}
	count, err := store.RebuildSearchIndex(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("rebuilt search index: %d\n", count)
	fmt.Printf("db: %s\n", sqliteStore.Path())
	return nil
}

func stopDevServer(cfg config.Config, args []string) error {
	addr := cfg.Addr
	if len(args) > 1 {
		return fmt.Errorf("usage: threadkeep dev stop [addr-or-port]")
	}
	if len(args) == 1 {
		addr = args[0]
	}
	port, err := listenerPort(addr)
	if err != nil {
		return err
	}
	pids, err := listenerPIDs(port)
	if err != nil {
		return err
	}
	if len(pids) == 0 {
		fmt.Printf("no listener on port %s\n", port)
		return nil
	}
	for _, pid := range pids {
		process, err := os.FindProcess(pid)
		if err != nil {
			return fmt.Errorf("find process %d: %w", pid, err)
		}
		if err := process.Signal(syscall.SIGTERM); err != nil {
			return fmt.Errorf("stop process %d: %w", pid, err)
		}
	}
	fmt.Printf("stopped listener(s) on port %s: %s\n", port, joinInts(pids))
	return nil
}

func listenerPort(addr string) (string, error) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return "", fmt.Errorf("server addr is required")
	}
	if _, err := strconv.Atoi(addr); err == nil {
		return addr, nil
	}
	if strings.HasPrefix(addr, ":") {
		port := strings.TrimPrefix(addr, ":")
		if _, err := strconv.Atoi(port); err != nil {
			return "", fmt.Errorf("parse port from %q: %w", addr, err)
		}
		return port, nil
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", fmt.Errorf("parse server addr %q: %w", addr, err)
	}
	if _, err := strconv.Atoi(port); err != nil {
		return "", fmt.Errorf("parse port from %q: %w", addr, err)
	}
	return port, nil
}

func listenerPIDs(port string) ([]int, error) {
	path, err := exec.LookPath("lsof")
	if err != nil {
		return nil, fmt.Errorf("lsof is required for dev stop: %w", err)
	}
	cmd := exec.Command(path, "-tiTCP:"+port, "-sTCP:LISTEN")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
			return nil, nil
		}
		message := strings.TrimSpace(stderr.String())
		if message != "" {
			return nil, fmt.Errorf("lsof port %s: %s", port, message)
		}
		return nil, fmt.Errorf("lsof port %s: %w", port, err)
	}
	fields := strings.Fields(string(out))
	pids := make([]int, 0, len(fields))
	for _, field := range fields {
		pid, err := strconv.Atoi(field)
		if err != nil {
			return nil, fmt.Errorf("parse lsof pid %q: %w", field, err)
		}
		pids = append(pids, pid)
	}
	return pids, nil
}

func joinInts(values []int) string {
	parts := make([]string, 0, len(values))
	for _, value := range values {
		parts = append(parts, strconv.Itoa(value))
	}
	return strings.Join(parts, ", ")
}

func parseDevSeedArgs(args []string) (string, string, error) {
	var path string
	var campaignID string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--campaign":
			i++
			if i >= len(args) {
				return "", "", fmt.Errorf("--campaign requires an id")
			}
			campaignID = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--campaign="):
			campaignID = strings.TrimSpace(strings.TrimPrefix(arg, "--campaign="))
		case strings.HasPrefix(arg, "-"):
			return "", "", fmt.Errorf("unknown flag %q", arg)
		default:
			if path != "" {
				return "", "", fmt.Errorf("usage: threadkeep dev seed <path> [--campaign <id>]")
			}
			path = arg
		}
	}
	if path == "" {
		return "", "", fmt.Errorf("usage: threadkeep dev seed <path> [--campaign <id>]")
	}
	if campaignID == "" && strings.Contains(strings.Join(args, " "), "--campaign") {
		return "", "", fmt.Errorf("--campaign requires an id")
	}
	return path, campaignID, nil
}

func loadCampaignSchema(cfg config.Config) (schemapkg.LoadResult, error) {
	return schemapkg.LoadCampaign(campaignRoot(cfg))
}

func campaignRoot(cfg config.Config) string {
	return filepath.Dir(cfg.DBPath)
}
