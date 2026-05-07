package storage

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	schemapkg "github.com/threadkeep/threadkeep/internal/schema"

	_ "modernc.org/sqlite"
)

type SQLite struct {
	db     *sql.DB
	path   string
	schema schemapkg.Schema
}

var _ Backend = (*SQLite)(nil)

func OpenSQLite(ctx context.Context, path string) (*SQLite, error) {
	effective, err := schemapkg.LoadDefault()
	if err != nil {
		return nil, fmt.Errorf("load default schema: %w", err)
	}
	return OpenSQLiteWithSchema(ctx, path, effective)
}

func OpenSQLiteWithSchema(ctx context.Context, path string, effective schemapkg.Schema) (*SQLite, error) {
	if path == "" {
		return nil, fmt.Errorf("sqlite path is required")
	}
	if err := effective.Validate(); err != nil {
		return nil, fmt.Errorf("validate storage schema: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create sqlite directory: %w", err)
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	store := &SQLite{db: db, path: path, schema: effective}
	if err := store.configure(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func (s *SQLite) Close() error {
	return s.db.Close()
}

func (s *SQLite) Path() string {
	return s.path
}

func (s *SQLite) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

func (s *SQLite) Migrate(ctx context.Context) error {
	return s.migrate(ctx)
}

func (s *SQLite) configure(ctx context.Context) error {
	if err := s.Ping(ctx); err != nil {
		return fmt.Errorf("ping sqlite: %w", err)
	}

	if _, err := s.db.ExecContext(ctx, `PRAGMA foreign_keys = ON;`); err != nil {
		return fmt.Errorf("enable sqlite foreign keys: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `PRAGMA journal_mode = WAL;`); err != nil {
		return fmt.Errorf("enable sqlite wal: %w", err)
	}
	return nil
}
