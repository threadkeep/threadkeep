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
	"strings"
	"time"

	"github.com/threadkeep/threadkeep/internal/config"
	"github.com/threadkeep/threadkeep/internal/llm"
	schemapkg "github.com/threadkeep/threadkeep/internal/schema"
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
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", cmd)
		fmt.Fprintln(os.Stderr, "usage: threadkeep [serve|migrate|llm-smoke|schema dump [campaign-root]]")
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
	return nil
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

func loadCampaignSchema(cfg config.Config) (schemapkg.LoadResult, error) {
	return schemapkg.LoadCampaign(campaignRoot(cfg))
}

func campaignRoot(cfg config.Config) string {
	return filepath.Dir(cfg.DBPath)
}
