package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var explicitWikilinkPattern = regexp.MustCompile(`\[\[([^\]]+)\]\]`)

func (s *SQLite) ListBacklinks(ctx context.Context, filter BacklinkFilter) ([]EntityBacklink, error) {
	return listBacklinksTx(ctx, s.db, filter)
}

func (s *SQLite) RebuildBacklinks(ctx context.Context) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin rebuild backlinks: %w", err)
	}
	defer tx.Rollback()

	count, err := rebuildBacklinksTx(ctx, tx)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit rebuild backlinks: %w", err)
	}
	return count, nil
}

func listBacklinksTx(ctx context.Context, q queryer, filter BacklinkFilter) ([]EntityBacklink, error) {
	campaignID, err := campaignIDForContext(ctx, q)
	if err != nil {
		return nil, err
	}
	clauses := []string{`l.campaign_id = ?`}
	args := []any{campaignID}
	if filter.SourceEntityID != 0 {
		clauses = append(clauses, `l.source_entity_id = ?`)
		args = append(args, filter.SourceEntityID)
	}
	if filter.TargetEntityID != 0 {
		clauses = append(clauses, `l.target_entity_id = ?`)
		args = append(args, filter.TargetEntityID)
	}
	if !filter.IncludeArchived {
		clauses = append(clauses, `e.archived_at IS NULL`)
	}

	rows, err := q.QueryContext(ctx, `
		SELECT
			l.id,
			l.source_entity_id,
			l.target_entity_id,
			l.target_text,
			l.created_at,
			e.type,
			e.name,
			e.archived_at
		FROM entity_links l
		JOIN entities e
			ON e.id = l.source_entity_id
			AND e.campaign_id = l.campaign_id
		WHERE `+strings.Join(clauses, ` AND `)+`
		ORDER BY e.type, e.name, e.id;
	`, args...)
	if err != nil {
		return nil, fmt.Errorf("list backlinks: %w", err)
	}
	defer rows.Close()

	var backlinks []EntityBacklink
	for rows.Next() {
		backlink, err := scanBacklink(rows)
		if err != nil {
			return nil, fmt.Errorf("scan backlink: %w", err)
		}
		backlinks = append(backlinks, backlink)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate backlinks: %w", err)
	}
	return backlinks, nil
}

func scanBacklink(row scanner) (EntityBacklink, error) {
	var backlink EntityBacklink
	var createdAt string
	var sourceType string
	var archivedAt sql.NullString
	if err := row.Scan(
		&backlink.ID,
		&backlink.SourceEntityID,
		&backlink.TargetEntityID,
		&backlink.TargetText,
		&createdAt,
		&sourceType,
		&backlink.SourceEntityName,
		&archivedAt,
	); err != nil {
		return EntityBacklink{}, err
	}
	parsedCreatedAt, err := parseTime(createdAt)
	if err != nil {
		return EntityBacklink{}, fmt.Errorf("parse backlink created_at: %w", err)
	}
	parsedArchivedAt, err := parseNullableTime(archivedAt)
	if err != nil {
		return EntityBacklink{}, fmt.Errorf("parse backlink source archived_at: %w", err)
	}
	backlink.CreatedAt = parsedCreatedAt
	backlink.SourceEntityType = EntityType(sourceType)
	backlink.SourceArchivedAt = parsedArchivedAt
	return backlink, nil
}

func rebuildBacklinksTx(ctx context.Context, tx *sql.Tx) (int, error) {
	campaignID, err := campaignIDForContext(ctx, tx)
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM entity_links WHERE campaign_id = ?;`, campaignID); err != nil {
		return 0, fmt.Errorf("clear backlinks: %w", err)
	}

	entities, err := listEntitiesTx(ctx, tx, EntityFilter{IncludeArchived: true})
	if err != nil {
		return 0, fmt.Errorf("load entities for backlinks: %w", err)
	}
	byComparableName := make(map[string]Entity, len(entities))
	for _, entity := range entities {
		key := comparableEntityName(entity.Name)
		if key != "" {
			byComparableName[key] = entity
		}
	}

	count := 0
	now := nowString()
	for _, source := range entities {
		targets := resolvedExplicitTargets(source.Content, byComparableName)
		targetIDs := make([]int64, 0, len(targets))
		for targetID := range targets {
			if targetID != source.ID {
				targetIDs = append(targetIDs, targetID)
			}
		}
		sort.Slice(targetIDs, func(i int, j int) bool { return targetIDs[i] < targetIDs[j] })
		for _, targetID := range targetIDs {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO entity_links (
					campaign_id, source_entity_id, target_entity_id, target_text, created_at
				)
				VALUES (?, ?, ?, ?, ?);
			`, campaignID, source.ID, targetID, targets[targetID], now); err != nil {
				return 0, fmt.Errorf("insert backlink %d -> %d: %w", source.ID, targetID, err)
			}
			count++
		}
	}
	return count, nil
}

func resolvedExplicitTargets(content json.RawMessage, entities map[string]Entity) map[int64]string {
	targets := extractExplicitLinkTargets(content)
	out := make(map[int64]string)
	for _, target := range targets {
		key := comparableEntityName(target)
		entity, ok := entities[key]
		if !ok {
			continue
		}
		if _, exists := out[entity.ID]; !exists {
			out[entity.ID] = target
		}
	}
	return out
}

func extractExplicitLinkTargets(content json.RawMessage) []string {
	if len(content) == 0 {
		return nil
	}
	var value any
	if err := json.Unmarshal(content, &value); err != nil {
		return nil
	}
	var targets []string
	walkJSONStrings(value, func(text string) {
		matches := explicitWikilinkPattern.FindAllStringSubmatch(text, -1)
		for _, match := range matches {
			if len(match) < 2 {
				continue
			}
			target, _ := splitExplicitWikilinkTarget(match[1])
			if target != "" {
				targets = append(targets, target)
			}
		}
	})
	return targets
}

func walkJSONStrings(value any, visit func(string)) {
	switch typed := value.(type) {
	case string:
		visit(typed)
	case []any:
		for _, item := range typed {
			walkJSONStrings(item, visit)
		}
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			walkJSONStrings(typed[key], visit)
		}
	}
}

func splitExplicitWikilinkTarget(target string) (string, string) {
	parts := strings.SplitN(target, "|", 2)
	name := strings.TrimSpace(parts[0])
	label := name
	if len(parts) == 2 && strings.TrimSpace(parts[1]) != "" {
		label = strings.TrimSpace(parts[1])
	}
	return name, label
}

func comparableEntityName(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(value) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}
