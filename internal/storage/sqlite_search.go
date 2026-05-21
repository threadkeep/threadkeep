package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode"
)

const (
	searchHighlightStart = "__THREADKEEP_SEARCH_HIGHLIGHT_START__"
	searchHighlightEnd   = "__THREADKEEP_SEARCH_HIGHLIGHT_END__"
	defaultSearchLimit   = 50
	maxSearchLimit       = 100
)

func (s *SQLite) SearchEntities(ctx context.Context, input SearchInput) ([]SearchResult, error) {
	return searchEntitiesTx(ctx, s.db, input)
}

func (s *SQLite) RebuildSearchIndex(ctx context.Context) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin rebuild search index: %w", err)
	}
	defer tx.Rollback()

	count, err := rebuildSearchIndexTx(ctx, tx)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit rebuild search index: %w", err)
	}
	return count, nil
}

func searchEntitiesTx(ctx context.Context, q queryer, input SearchInput) ([]SearchResult, error) {
	campaignID, err := campaignIDForContext(ctx, q)
	if err != nil {
		return nil, err
	}
	match := ftsMatchQuery(input.Query)
	if match == "" {
		return nil, nil
	}
	limit := input.Limit
	if limit <= 0 {
		limit = defaultSearchLimit
	}
	if limit > maxSearchLimit {
		limit = maxSearchLimit
	}

	clauses := []string{`entity_search MATCH ?`, `e.campaign_id = ?`}
	whereArgs := []any{match, campaignID}
	if input.Type != "" {
		clauses = append(clauses, `e.type = ?`)
		whereArgs = append(whereArgs, string(input.Type))
	}
	if !input.IncludeArchived {
		clauses = append(clauses, `e.archived_at IS NULL`)
	}
	args := []any{searchHighlightStart, searchHighlightEnd}
	args = append(args, whereArgs...)
	args = append(args, limit)

	rows, err := q.QueryContext(ctx, `
		SELECT
			e.id,
			e.type,
			e.name,
			e.name_known,
			e.status,
			e.current_location_id,
			e.parent_id,
			e.content,
			e.created_at,
			e.updated_at,
			e.archived_at,
			e.archived_in_session_id,
			e.created_in_session_id,
			e.last_modified_in_session_id,
			snippet(entity_search, -1, ?, ?, '...', 28),
			bm25(entity_search)
		FROM entity_search
		JOIN entities e
			ON e.id = entity_search.entity_id
			AND e.campaign_id = entity_search.campaign_id
		WHERE `+strings.Join(clauses, ` AND `)+`
		ORDER BY bm25(entity_search), e.type, e.name, e.id
		LIMIT ?;
	`, args...)
	if err != nil {
		return nil, fmt.Errorf("search entities: %w", err)
	}
	defer rows.Close()

	var results []SearchResult
	for rows.Next() {
		entity, snippet, rank, err := scanSearchResult(rows)
		if err != nil {
			return nil, fmt.Errorf("scan search result: %w", err)
		}
		results = append(results, SearchResult{Entity: entity, Snippet: snippet, Rank: rank})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate search results: %w", err)
	}
	return results, nil
}

func scanSearchResult(row scanner) (Entity, string, float64, error) {
	var entity Entity
	var typeValue string
	var nameKnown int
	var status sql.NullString
	var currentLocationID sql.NullInt64
	var parentID sql.NullInt64
	var content string
	var createdAt string
	var updatedAt string
	var archivedAt sql.NullString
	var archivedInSessionID sql.NullInt64
	var snippet sql.NullString
	var rank float64
	if err := row.Scan(
		&entity.ID,
		&typeValue,
		&entity.Name,
		&nameKnown,
		&status,
		&currentLocationID,
		&parentID,
		&content,
		&createdAt,
		&updatedAt,
		&archivedAt,
		&archivedInSessionID,
		&entity.CreatedInSessionID,
		&entity.LastModifiedInSessionID,
		&snippet,
		&rank,
	); err != nil {
		return Entity{}, "", 0, err
	}
	parsedCreatedAt, err := parseTime(createdAt)
	if err != nil {
		return Entity{}, "", 0, fmt.Errorf("parse entity created_at: %w", err)
	}
	parsedUpdatedAt, err := parseTime(updatedAt)
	if err != nil {
		return Entity{}, "", 0, fmt.Errorf("parse entity updated_at: %w", err)
	}
	parsedArchivedAt, err := parseNullableTime(archivedAt)
	if err != nil {
		return Entity{}, "", 0, fmt.Errorf("parse entity archived_at: %w", err)
	}
	entity.Type = EntityType(typeValue)
	entity.NameKnown = nameKnown == 1
	if status.Valid {
		entity.Status = &status.String
	}
	if currentLocationID.Valid {
		entity.CurrentLocationID = &currentLocationID.Int64
	}
	if parentID.Valid {
		entity.ParentID = &parentID.Int64
	}
	entity.Content = json.RawMessage(content)
	entity.CreatedAt = parsedCreatedAt
	entity.UpdatedAt = parsedUpdatedAt
	entity.ArchivedAt = parsedArchivedAt
	if archivedInSessionID.Valid {
		entity.ArchivedInSessionID = &archivedInSessionID.Int64
	}
	if snippet.Valid {
		return entity, snippet.String, rank, nil
	}
	return entity, "", rank, nil
}

func rebuildSearchIndexTx(ctx context.Context, tx *sql.Tx) (int, error) {
	campaignID, err := campaignIDForContext(ctx, tx)
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM entity_search WHERE campaign_id = ?;`, campaignID); err != nil {
		return 0, fmt.Errorf("clear search index: %w", err)
	}
	entities, err := listEntitiesTx(ctx, tx, EntityFilter{IncludeArchived: true})
	if err != nil {
		return 0, fmt.Errorf("load entities for search index: %w", err)
	}
	indexed := 0
	for _, entity := range entities {
		if !isSearchIndexableEntity(entity) {
			continue
		}
		if err := indexEntitySearchTx(ctx, tx, entity); err != nil {
			return 0, err
		}
		indexed++
	}
	return indexed, nil
}

func indexEntitySearchTx(ctx context.Context, tx *sql.Tx, entity Entity) error {
	campaignID, err := campaignIDForContext(ctx, tx)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM entity_search WHERE entity_id = ? AND campaign_id = ?;`, entity.ID, campaignID); err != nil {
		return fmt.Errorf("clear entity search row %d: %w", entity.ID, err)
	}
	if !isSearchIndexableEntity(entity) {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO entity_search (
			rowid, campaign_id, entity_id, name, type, status, body
		)
		VALUES (?, ?, ?, ?, ?, ?, ?);
	`, entity.ID, campaignID, entity.ID, entity.Name, string(entity.Type), statusText(entity.Status), entitySearchBody(entity)); err != nil {
		return fmt.Errorf("index entity search row %d: %w", entity.ID, err)
	}
	return nil
}

func isSearchIndexableEntity(entity Entity) bool {
	if entity.Type != EntityTypeSession {
		return true
	}
	return hasSearchSessionNumber(entity.Content)
}

func hasSearchSessionNumber(content json.RawMessage) bool {
	if len(content) == 0 {
		return false
	}
	var parsed struct {
		StructuredFields map[string]any `json:"structured_fields"`
		Number           any            `json:"number"`
	}
	if err := json.Unmarshal(content, &parsed); err != nil {
		return false
	}
	if searchValueText(parsed.StructuredFields["number"]) != "" {
		return true
	}
	return searchValueText(parsed.Number) != ""
}

func searchValueText(value any) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(value))
}

func entitySearchBody(entity Entity) string {
	values := []string{entity.Name, string(entity.Type), statusText(entity.Status)}
	values = append(values, contentSearchText(entity.Content)...)
	return strings.Join(values, "\n")
}

func contentSearchText(content json.RawMessage) []string {
	if len(content) == 0 {
		return nil
	}
	var value any
	if err := json.Unmarshal(content, &value); err != nil {
		return nil
	}
	var out []string
	walkJSONSearchText(value, func(text string) {
		text = strings.TrimSpace(text)
		if text != "" {
			out = append(out, text)
		}
	})
	return out
}

func walkJSONSearchText(value any, visit func(string)) {
	switch typed := value.(type) {
	case string:
		visit(typed)
	case float64:
		visit(fmt.Sprint(typed))
	case bool:
		visit(fmt.Sprint(typed))
	case []any:
		for _, item := range typed {
			walkJSONSearchText(item, visit)
		}
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			walkJSONSearchText(typed[key], visit)
		}
	}
}

func ftsMatchQuery(query string) string {
	tokens := searchTokens(query)
	if len(tokens) == 0 {
		return ""
	}
	parts := make([]string, 0, len(tokens))
	for _, token := range tokens {
		parts = append(parts, token+"*")
	}
	return strings.Join(parts, " AND ")
}

func searchTokens(query string) []string {
	query = strings.ToLower(query)
	var tokens []string
	var current strings.Builder
	flush := func() {
		if current.Len() == 0 {
			return
		}
		tokens = append(tokens, current.String())
		current.Reset()
	}
	for _, r := range query {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			current.WriteRune(r)
			continue
		}
		flush()
	}
	flush()
	return tokens
}

func statusText(status *string) string {
	if status == nil {
		return ""
	}
	return *status
}
