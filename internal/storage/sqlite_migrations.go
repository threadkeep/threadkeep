package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

type sqliteMigration struct {
	version string
	sql     string
}

var sqliteMigrations = []sqliteMigration{
	{
		version: "001_phase1_storage",
		sql: `
CREATE TABLE IF NOT EXISTS campaign (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	name TEXT NOT NULL,
	system TEXT NOT NULL DEFAULT '',
	schema_version INTEGER NOT NULL,
	active_session_id INTEGER REFERENCES entities(id),
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS entities (
	id INTEGER PRIMARY KEY,
	type TEXT NOT NULL,
	name TEXT NOT NULL,
	name_known INTEGER NOT NULL DEFAULT 1 CHECK (name_known IN (0, 1)),
	status TEXT,
	current_location_id INTEGER REFERENCES entities(id) ON DELETE SET NULL,
	parent_id INTEGER REFERENCES entities(id) ON DELETE SET NULL,
	content TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(content)),
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	created_in_session_id INTEGER NOT NULL REFERENCES entities(id),
	last_modified_in_session_id INTEGER NOT NULL REFERENCES entities(id)
);

CREATE INDEX IF NOT EXISTS idx_entities_type_name ON entities(type, name);
CREATE INDEX IF NOT EXISTS idx_entities_current_location_id ON entities(current_location_id);
CREATE INDEX IF NOT EXISTS idx_entities_parent_id ON entities(parent_id);
CREATE INDEX IF NOT EXISTS idx_entities_created_in_session_id ON entities(created_in_session_id);
CREATE INDEX IF NOT EXISTS idx_entities_last_modified_in_session_id ON entities(last_modified_in_session_id);

CREATE TABLE IF NOT EXISTS relationships (
	id INTEGER PRIMARY KEY,
	from_id INTEGER NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
	to_id INTEGER NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
	type TEXT NOT NULL,
	qualifier TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(qualifier)),
	confidence TEXT NOT NULL DEFAULT 'established' CHECK (confidence IN ('established', 'hypothesized', 'suspected', 'speculative')),
	visibility TEXT NOT NULL DEFAULT 'dm_only' CHECK (visibility IN ('dm_only', 'public')),
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	created_in_session_id INTEGER NOT NULL REFERENCES entities(id),
	last_modified_in_session_id INTEGER NOT NULL REFERENCES entities(id)
);

CREATE INDEX IF NOT EXISTS idx_relationships_from_id ON relationships(from_id);
CREATE INDEX IF NOT EXISTS idx_relationships_to_id ON relationships(to_id);
CREATE INDEX IF NOT EXISTS idx_relationships_type ON relationships(type);
CREATE INDEX IF NOT EXISTS idx_relationships_created_in_session_id ON relationships(created_in_session_id);
CREATE INDEX IF NOT EXISTS idx_relationships_last_modified_in_session_id ON relationships(last_modified_in_session_id);

CREATE TABLE IF NOT EXISTS relationship_provenance (
	id INTEGER PRIMARY KEY,
	relationship_id INTEGER NOT NULL REFERENCES relationships(id) ON DELETE CASCADE,
	session_id INTEGER NOT NULL REFERENCES entities(id),
	event_type TEXT NOT NULL CHECK (event_type IN ('established', 'modified', 'deprecated')),
	occurred_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_relationship_provenance_relationship_id ON relationship_provenance(relationship_id);
CREATE INDEX IF NOT EXISTS idx_relationship_provenance_session_id ON relationship_provenance(session_id);
CREATE INDEX IF NOT EXISTS idx_relationship_provenance_relationship_session ON relationship_provenance(relationship_id, session_id);

CREATE TABLE IF NOT EXISTS claim_provenance (
	id INTEGER PRIMARY KEY,
	entity_id INTEGER NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
	section_id TEXT NOT NULL,
	claim_path TEXT NOT NULL,
	claim_hash TEXT NOT NULL,
	session_id INTEGER NOT NULL REFERENCES entities(id),
	event_type TEXT NOT NULL CHECK (event_type IN ('established', 'modified', 'deprecated')),
	occurred_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_claim_provenance_entity_section_path ON claim_provenance(entity_id, section_id, claim_path);
CREATE INDEX IF NOT EXISTS idx_claim_provenance_session_id ON claim_provenance(session_id);
CREATE INDEX IF NOT EXISTS idx_claim_provenance_claim_hash ON claim_provenance(claim_hash);

CREATE TABLE IF NOT EXISTS knowledge_facts (
	id INTEGER PRIMARY KEY,
	holder_id INTEGER NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
	related_entity_id INTEGER REFERENCES entities(id) ON DELETE SET NULL,
	fact TEXT NOT NULL,
	evidence_strength TEXT NOT NULL DEFAULT '',
	shared_with_party INTEGER NOT NULL DEFAULT 0 CHECK (shared_with_party IN (0, 1)),
	confidence TEXT NOT NULL DEFAULT 'established' CHECK (confidence IN ('established', 'hypothesized', 'suspected', 'speculative')),
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	created_in_session_id INTEGER NOT NULL REFERENCES entities(id),
	last_modified_in_session_id INTEGER NOT NULL REFERENCES entities(id)
);

CREATE INDEX IF NOT EXISTS idx_knowledge_facts_holder_id ON knowledge_facts(holder_id);
CREATE INDEX IF NOT EXISTS idx_knowledge_facts_related_entity_id ON knowledge_facts(related_entity_id);
CREATE INDEX IF NOT EXISTS idx_knowledge_facts_created_in_session_id ON knowledge_facts(created_in_session_id);
CREATE INDEX IF NOT EXISTS idx_knowledge_facts_last_modified_in_session_id ON knowledge_facts(last_modified_in_session_id);
`,
	},
	{
		version: "002_phase1_deprecated_state",
		sql: `
ALTER TABLE relationships ADD COLUMN deprecated_at TEXT;
ALTER TABLE knowledge_facts ADD COLUMN deprecated_at TEXT;

CREATE INDEX IF NOT EXISTS idx_relationships_deprecated_at ON relationships(deprecated_at);
CREATE INDEX IF NOT EXISTS idx_knowledge_facts_deprecated_at ON knowledge_facts(deprecated_at);
`,
	},
	{
		version: "003_phase1_entity_lifecycle",
		sql: `
ALTER TABLE entities ADD COLUMN archived_at TEXT;
ALTER TABLE entities ADD COLUMN archived_in_session_id INTEGER REFERENCES entities(id);

CREATE INDEX IF NOT EXISTS idx_entities_archived_at ON entities(archived_at);
CREATE INDEX IF NOT EXISTS idx_entities_archived_in_session_id ON entities(archived_in_session_id);

CREATE TABLE IF NOT EXISTS entity_lifecycle (
	id INTEGER PRIMARY KEY,
	entity_id INTEGER NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
	session_id INTEGER NOT NULL REFERENCES entities(id),
	event_type TEXT NOT NULL CHECK (event_type IN ('created', 'archived', 'restored')),
	occurred_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_entity_lifecycle_entity_id ON entity_lifecycle(entity_id);
CREATE INDEX IF NOT EXISTS idx_entity_lifecycle_session_id ON entity_lifecycle(session_id);
CREATE INDEX IF NOT EXISTS idx_entity_lifecycle_entity_session ON entity_lifecycle(entity_id, session_id);
`,
	},
	{
		version: "004_single_campaign_scope",
		sql: `
ALTER TABLE entities ADD COLUMN campaign_id INTEGER NOT NULL DEFAULT 1;
ALTER TABLE relationships ADD COLUMN campaign_id INTEGER NOT NULL DEFAULT 1;
ALTER TABLE knowledge_facts ADD COLUMN campaign_id INTEGER NOT NULL DEFAULT 1;

CREATE INDEX IF NOT EXISTS idx_entities_campaign_id ON entities(campaign_id);
CREATE INDEX IF NOT EXISTS idx_relationships_campaign_id ON relationships(campaign_id);
CREATE INDEX IF NOT EXISTS idx_knowledge_facts_campaign_id ON knowledge_facts(campaign_id);
`,
	},
	{
		version: "005_campaign_premise",
		sql: `
ALTER TABLE campaign ADD COLUMN premise TEXT;
`,
	},
	{
		version: "006_attachments",
		sql: `
ALTER TABLE campaign ADD COLUMN image_hash TEXT;

CREATE TABLE IF NOT EXISTS attachments (
	id INTEGER PRIMARY KEY,
	campaign_id INTEGER NOT NULL DEFAULT 1,
	entity_id INTEGER NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
	kind TEXT NOT NULL,
	hash TEXT NOT NULL,
	content_type TEXT NOT NULL,
	size_bytes INTEGER NOT NULL,
	created_at TEXT NOT NULL,
	UNIQUE(entity_id, kind)
);

CREATE INDEX IF NOT EXISTS idx_attachments_entity_id ON attachments(entity_id);
CREATE INDEX IF NOT EXISTS idx_attachments_campaign_id ON attachments(campaign_id);
CREATE INDEX IF NOT EXISTS idx_attachments_hash ON attachments(hash);
`,
	},
	{
		version: "007_backlinks",
		sql: `
CREATE TABLE IF NOT EXISTS entity_links (
	id INTEGER PRIMARY KEY,
	campaign_id INTEGER NOT NULL DEFAULT 1,
	source_entity_id INTEGER NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
	target_entity_id INTEGER NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
	target_text TEXT NOT NULL,
	created_at TEXT NOT NULL,
	UNIQUE(source_entity_id, target_entity_id)
);

CREATE INDEX IF NOT EXISTS idx_entity_links_campaign_id ON entity_links(campaign_id);
CREATE INDEX IF NOT EXISTS idx_entity_links_source_entity_id ON entity_links(source_entity_id);
CREATE INDEX IF NOT EXISTS idx_entity_links_target_entity_id ON entity_links(target_entity_id);
`,
	},
	{
		version: "008_search_fts",
		sql: `
CREATE VIRTUAL TABLE IF NOT EXISTS entity_search USING fts5(
	campaign_id UNINDEXED,
	entity_id UNINDEXED,
	name,
	type,
	status,
	body
);
`,
	},
	{
		version: "009_campaign_share_token",
		sql: `
ALTER TABLE campaign ADD COLUMN share_token TEXT NOT NULL DEFAULT '';
`,
	},
	{
		version: "010_campaign_llm_settings",
		sql: `
ALTER TABLE campaign ADD COLUMN llm_configured INTEGER NOT NULL DEFAULT 0 CHECK (llm_configured IN (0, 1));
ALTER TABLE campaign ADD COLUMN llm_base_url TEXT NOT NULL DEFAULT '';
ALTER TABLE campaign ADD COLUMN llm_api_key TEXT NOT NULL DEFAULT '';
ALTER TABLE campaign ADD COLUMN llm_chat_model TEXT NOT NULL DEFAULT '';
ALTER TABLE campaign ADD COLUMN llm_structured_model TEXT NOT NULL DEFAULT '';
ALTER TABLE campaign ADD COLUMN llm_embedding_model TEXT NOT NULL DEFAULT '';
`,
	},
	{
		version: "011_campaign_llm_provider",
		sql: `
ALTER TABLE campaign ADD COLUMN llm_provider TEXT NOT NULL DEFAULT 'openai_compatible';
`,
	},
	{
		version: "012_multi_campaign_guid_ids",
		sql: `
CREATE TEMP TABLE campaign_id_map (
	old_id TEXT PRIMARY KEY,
	new_id TEXT NOT NULL
);

INSERT INTO campaign_id_map (old_id, new_id)
SELECT
	CAST(id AS TEXT),
	CASE
		WHEN CAST(id AS TEXT) = '1' THEN
			lower(hex(randomblob(4))) || '-' ||
			lower(hex(randomblob(2))) || '-' ||
			'4' || substr(lower(hex(randomblob(2))), 2) || '-' ||
			substr('89ab', abs(random()) % 4 + 1, 1) || substr(lower(hex(randomblob(2))), 2) || '-' ||
			lower(hex(randomblob(6)))
		ELSE CAST(id AS TEXT)
	END
FROM campaign;

ALTER TABLE campaign RENAME TO campaign_legacy;

CREATE TABLE campaign (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	system TEXT NOT NULL DEFAULT '',
	schema_version INTEGER NOT NULL,
	active_session_id INTEGER REFERENCES entities(id),
	created_at TEXT NOT NULL,
	premise TEXT,
	image_hash TEXT,
	share_token TEXT NOT NULL DEFAULT '',
	llm_configured INTEGER NOT NULL DEFAULT 0 CHECK (llm_configured IN (0, 1)),
	llm_base_url TEXT NOT NULL DEFAULT '',
	llm_api_key TEXT NOT NULL DEFAULT '',
	llm_chat_model TEXT NOT NULL DEFAULT '',
	llm_structured_model TEXT NOT NULL DEFAULT '',
	llm_embedding_model TEXT NOT NULL DEFAULT '',
	llm_provider TEXT NOT NULL DEFAULT 'openai_compatible'
);

INSERT INTO campaign (
	id, name, system, schema_version, active_session_id, created_at, premise,
	image_hash, share_token, llm_configured, llm_base_url, llm_api_key,
	llm_chat_model, llm_structured_model, llm_embedding_model, llm_provider
)
SELECT
	m.new_id, c.name, c.system, c.schema_version, c.active_session_id, c.created_at,
	c.premise, c.image_hash, c.share_token, c.llm_configured, c.llm_base_url,
	c.llm_api_key, c.llm_chat_model, c.llm_structured_model, c.llm_embedding_model,
	c.llm_provider
FROM campaign_legacy c
JOIN campaign_id_map m ON m.old_id = CAST(c.id AS TEXT);

UPDATE entities
SET campaign_id = (
	SELECT new_id FROM campaign_id_map WHERE old_id = CAST(entities.campaign_id AS TEXT)
)
WHERE EXISTS (
	SELECT 1 FROM campaign_id_map WHERE old_id = CAST(entities.campaign_id AS TEXT)
);

UPDATE relationships
SET campaign_id = (
	SELECT new_id FROM campaign_id_map WHERE old_id = CAST(relationships.campaign_id AS TEXT)
)
WHERE EXISTS (
	SELECT 1 FROM campaign_id_map WHERE old_id = CAST(relationships.campaign_id AS TEXT)
);

UPDATE knowledge_facts
SET campaign_id = (
	SELECT new_id FROM campaign_id_map WHERE old_id = CAST(knowledge_facts.campaign_id AS TEXT)
)
WHERE EXISTS (
	SELECT 1 FROM campaign_id_map WHERE old_id = CAST(knowledge_facts.campaign_id AS TEXT)
);

UPDATE attachments
SET campaign_id = (
	SELECT new_id FROM campaign_id_map WHERE old_id = CAST(attachments.campaign_id AS TEXT)
)
WHERE EXISTS (
	SELECT 1 FROM campaign_id_map WHERE old_id = CAST(attachments.campaign_id AS TEXT)
);

UPDATE entity_links
SET campaign_id = (
	SELECT new_id FROM campaign_id_map WHERE old_id = CAST(entity_links.campaign_id AS TEXT)
)
WHERE EXISTS (
	SELECT 1 FROM campaign_id_map WHERE old_id = CAST(entity_links.campaign_id AS TEXT)
);

UPDATE entity_search
SET campaign_id = (
	SELECT new_id FROM campaign_id_map WHERE old_id = CAST(entity_search.campaign_id AS TEXT)
)
WHERE EXISTS (
	SELECT 1 FROM campaign_id_map WHERE old_id = CAST(entity_search.campaign_id AS TEXT)
);

CREATE TABLE IF NOT EXISTS app_state (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	active_campaign_id TEXT REFERENCES campaign(id)
);

INSERT OR IGNORE INTO app_state (id, active_campaign_id)
VALUES (1, (SELECT id FROM campaign ORDER BY created_at, id LIMIT 1));

CREATE UNIQUE INDEX IF NOT EXISTS idx_campaign_share_token_nonempty
ON campaign(share_token)
WHERE share_token <> '';

DROP TABLE campaign_legacy;
DROP TABLE campaign_id_map;
`,
	},
	{
		version: "013_ingest_runs",
		sql: `
CREATE TABLE IF NOT EXISTS ingest_runs (
	id INTEGER PRIMARY KEY,
	campaign_id TEXT NOT NULL,
	session_id INTEGER NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
	status TEXT NOT NULL CHECK (status IN ('in_progress', 'completed', 'canceled', 'failed')),
	current_stage TEXT NOT NULL,
	raw_input TEXT NOT NULL DEFAULT '',
	mention_output TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(mention_output)),
	llm_model TEXT NOT NULL DEFAULT '',
	usage_prompt_tokens INTEGER NOT NULL DEFAULT 0,
	usage_completion_tokens INTEGER NOT NULL DEFAULT 0,
	usage_total_tokens INTEGER NOT NULL DEFAULT 0,
	usage_requests INTEGER NOT NULL DEFAULT 0,
	error_message TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_ingest_runs_campaign_id ON ingest_runs(campaign_id);
CREATE INDEX IF NOT EXISTS idx_ingest_runs_session_id ON ingest_runs(session_id);
CREATE INDEX IF NOT EXISTS idx_ingest_runs_session_created ON ingest_runs(session_id, created_at DESC, id DESC);
`,
	},
	{
		version: "014_ingest_resolution",
		sql: `
ALTER TABLE ingest_runs
ADD COLUMN resolution_output TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(resolution_output));
`,
	},
	{
		version: "015_ingest_context",
		sql: `
ALTER TABLE ingest_runs
ADD COLUMN context_output TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(context_output));
`,
	},
	{
		version: "016_ingest_proposals",
		sql: `
ALTER TABLE ingest_runs
ADD COLUMN proposal_output TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(proposal_output));
`,
	},
	{
		version: "017_ingest_continuity",
		sql: `
ALTER TABLE ingest_runs
ADD COLUMN continuity_output TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(continuity_output));
`,
	},
	{
		version: "018_ingest_recaps",
		sql: `
ALTER TABLE ingest_runs
ADD COLUMN recap_output TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(recap_output));
`,
	},
	{
		version: "019_ingest_review_state",
		sql: `
ALTER TABLE ingest_runs
ADD COLUMN review_state TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(review_state));
`,
	},
}

func (s *SQLite) migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version TEXT PRIMARY KEY,
			applied_at TEXT NOT NULL
		);
	`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	if _, err := s.db.ExecContext(ctx, `
		INSERT OR IGNORE INTO schema_migrations (version, applied_at)
		VALUES ('phase0', ?);
	`, nowString()); err != nil {
		return fmt.Errorf("record phase0 migration: %w", err)
	}

	applied, err := s.appliedMigrations(ctx)
	if err != nil {
		return err
	}
	for _, migration := range sqliteMigrations {
		if applied[migration.version] {
			continue
		}
		if err := s.applyMigration(ctx, migration); err != nil {
			return err
		}
	}
	return nil
}

func (s *SQLite) appliedMigrations(ctx context.Context) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return nil, fmt.Errorf("load applied migrations: %w", err)
	}
	defer rows.Close()

	applied := make(map[string]bool)
	for rows.Next() {
		var version string
		if err := rows.Scan(&version); err != nil {
			return nil, fmt.Errorf("scan migration version: %w", err)
		}
		applied[version] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate migration versions: %w", err)
	}
	return applied, nil
}

func (s *SQLite) applyMigration(ctx context.Context, migration sqliteMigration) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration %s: %w", migration.version, err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, migration.sql); err != nil {
		return fmt.Errorf("apply migration %s: %w", migration.version, err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO schema_migrations (version, applied_at)
		VALUES (?, ?);
	`, migration.version, nowString()); err != nil {
		return fmt.Errorf("record migration %s: %w", migration.version, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migration %s: %w", migration.version, err)
	}
	return nil
}

func nowString() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

func parseTime(value string) (time.Time, error) {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}, err
	}
	return parsed, nil
}

func parseNullableTime(value sql.NullString) (*time.Time, error) {
	if !value.Valid {
		return nil, nil
	}
	parsed, err := parseTime(value.String)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}

func rowNotFound(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
