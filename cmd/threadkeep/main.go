// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Adam Whitehouse

package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/threadkeep/threadkeep/internal/config"
	"github.com/threadkeep/threadkeep/internal/llm"
	schemapkg "github.com/threadkeep/threadkeep/internal/schema"
	"github.com/threadkeep/threadkeep/internal/seed"
	"github.com/threadkeep/threadkeep/internal/storage"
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
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", cmd)
		fmt.Fprintln(os.Stderr, "usage: threadkeep [serve|migrate|llm-smoke|schema dump [campaign-root]|dev seed <path> [--campaign 1]]")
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

	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintln(w, "Threadkeep")
		fmt.Fprintf(w, "db: %s\n", store.Path())
		fmt.Fprintf(w, "llm: %s\n", cfg.LLM.BaseURL)
		fmt.Fprintf(w, "schema: v%d (%d entity types)\n", loadedSchema.Schema.Version, len(loadedSchema.Schema.EntityTypes))
	})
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
	client, err := llm.NewOpenAICompatible(cfg.LLM)
	if err != nil {
		return err
	}
	models, err := client.ListModels(ctx)
	if err != nil {
		return err
	}
	if len(models.Models) == 0 {
		fmt.Printf("connected to %s; no models returned\n", cfg.LLM.BaseURL)
		return nil
	}
	fmt.Printf("connected to %s\n", cfg.LLM.BaseURL)
	fmt.Printf("models: %s\n", strings.Join(models.Models, ", "))
	model := cfg.LLM.StructuredModel
	if model == "" || strings.HasPrefix(model, "local-") {
		model = firstChatModel(models.Models)
	}
	if model == "" {
		fmt.Println("structured echo: skipped; no chat model found")
		return nil
	}
	echo, resp, err := llm.EchoStructured(ctx, client, model, "threadkeep")
	if err != nil {
		return fmt.Errorf("structured echo using %s: %w", model, err)
	}
	fmt.Printf("structured echo model: %s\n", model)
	fmt.Printf("structured echo: %s\n", echo.Echo)
	fmt.Printf("usage: prompt=%d completion=%d total=%d requests=%d\n", resp.Usage.PromptTokens, resp.Usage.CompletionTokens, resp.Usage.TotalTokens, resp.Usage.Requests)
	embedModel := cfg.LLM.EmbeddingModel
	if embedModel == "" || strings.HasPrefix(embedModel, "local-") {
		embedModel = firstEmbeddingModel(models.Models)
	}
	if embedModel == "" {
		fmt.Println("embedding smoke: skipped; no embedding model found")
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
	if len(args) == 0 || args[0] != "seed" {
		return fmt.Errorf("usage: threadkeep dev seed <path> [--campaign 1]")
	}
	path, campaignID, err := parseDevSeedArgs(args[1:])
	if err != nil {
		return err
	}
	schemaRoot := path
	if campaignID != 0 {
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
	result, err := seed.Seed(ctx, store, loadedSchema.Schema, path, seed.Options{CampaignID: campaignID})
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
	fmt.Printf("db: %s\n", sqliteStore.Path())
	return nil
}

func parseDevSeedArgs(args []string) (string, int64, error) {
	var path string
	var campaignID int64
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--campaign":
			i++
			if i >= len(args) {
				return "", 0, fmt.Errorf("--campaign requires an id")
			}
			parsed, err := strconv.ParseInt(args[i], 10, 64)
			if err != nil {
				return "", 0, fmt.Errorf("parse --campaign: %w", err)
			}
			campaignID = parsed
		case strings.HasPrefix(arg, "--campaign="):
			parsed, err := strconv.ParseInt(strings.TrimPrefix(arg, "--campaign="), 10, 64)
			if err != nil {
				return "", 0, fmt.Errorf("parse --campaign: %w", err)
			}
			campaignID = parsed
		case strings.HasPrefix(arg, "-"):
			return "", 0, fmt.Errorf("unknown flag %q", arg)
		default:
			if path != "" {
				return "", 0, fmt.Errorf("usage: threadkeep dev seed <path> [--campaign 1]")
			}
			path = arg
		}
	}
	if path == "" {
		return "", 0, fmt.Errorf("usage: threadkeep dev seed <path> [--campaign 1]")
	}
	return path, campaignID, nil
}

func loadCampaignSchema(cfg config.Config) (schemapkg.LoadResult, error) {
	return schemapkg.LoadCampaign(campaignRoot(cfg))
}

func campaignRoot(cfg config.Config) string {
	return filepath.Dir(cfg.DBPath)
}
