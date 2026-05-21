package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

func (s *SQLite) CreateRelationship(ctx context.Context, input RelationshipInput) (Relationship, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Relationship{}, fmt.Errorf("begin create relationship: %w", err)
	}
	defer tx.Rollback()

	relationship, err := createRelationshipTx(ctx, tx, input)
	if err != nil {
		return Relationship{}, err
	}
	if err := tx.Commit(); err != nil {
		return Relationship{}, fmt.Errorf("commit create relationship: %w", err)
	}
	return relationship, nil
}

func (s *SQLite) GetRelationship(ctx context.Context, id int64) (Relationship, error) {
	campaignID, err := campaignIDForContext(ctx, s.db)
	if err != nil {
		return Relationship{}, err
	}
	relationship, err := scanRelationship(s.db.QueryRowContext(ctx, relationshipSelectSQL+` WHERE id = ? AND campaign_id = ?;`, id, campaignID))
	if err != nil {
		return Relationship{}, rowNotFound(fmt.Errorf("get relationship %d: %w", id, err))
	}
	return relationship, nil
}

func (s *SQLite) ListRelationships(ctx context.Context, filter RelationshipFilter) ([]Relationship, error) {
	campaignID, err := campaignIDForContext(ctx, s.db)
	if err != nil {
		return nil, err
	}
	query := relationshipSelectSQL
	clauses := []string{`campaign_id = ?`}
	args := make([]any, 0, 4)
	args = append(args, campaignID)
	if !filter.IncludeDeprecated {
		clauses = append(clauses, `deprecated_at IS NULL`)
	}
	if filter.EntityID != 0 {
		clauses = append(clauses, `(from_id = ? OR to_id = ?)`)
		args = append(args, filter.EntityID, filter.EntityID)
	}
	if filter.FromID != 0 {
		clauses = append(clauses, `from_id = ?`)
		args = append(args, filter.FromID)
	}
	if filter.ToID != 0 {
		clauses = append(clauses, `to_id = ?`)
		args = append(args, filter.ToID)
	}
	if filter.Type != "" {
		clauses = append(clauses, `type = ?`)
		args = append(args, filter.Type)
	}
	query += ` WHERE ` + strings.Join(clauses, ` AND `)
	query += ` ORDER BY type, id;`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list relationships: %w", err)
	}
	defer rows.Close()

	var relationships []Relationship
	for rows.Next() {
		relationship, err := scanRelationship(rows)
		if err != nil {
			return nil, fmt.Errorf("scan relationship: %w", err)
		}
		relationships = append(relationships, relationship)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate relationships: %w", err)
	}
	return relationships, nil
}

func (s *SQLite) UpdateRelationship(ctx context.Context, id int64, input RelationshipUpdateInput) (Relationship, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Relationship{}, fmt.Errorf("begin update relationship: %w", err)
	}
	defer tx.Rollback()

	relationship, err := updateRelationshipTx(ctx, tx, id, input)
	if err != nil {
		return Relationship{}, err
	}
	if err := tx.Commit(); err != nil {
		return Relationship{}, fmt.Errorf("commit update relationship: %w", err)
	}
	return relationship, nil
}

func (s *SQLite) DeprecateRelationship(ctx context.Context, id int64, sessionID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin deprecate relationship: %w", err)
	}
	defer tx.Rollback()

	if err := deprecateRelationshipTx(ctx, tx, id, sessionID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit deprecate relationship: %w", err)
	}
	return nil
}

func createRelationshipTx(ctx context.Context, tx *sql.Tx, input RelationshipInput) (Relationship, error) {
	campaignID, err := campaignIDForContext(ctx, tx)
	if err != nil {
		return Relationship{}, err
	}
	if input.FromID == 0 {
		return Relationship{}, fmt.Errorf("relationship from_id is required")
	}
	if input.ToID == 0 {
		return Relationship{}, fmt.Errorf("relationship to_id is required")
	}
	if strings.TrimSpace(input.Type) == "" {
		return Relationship{}, fmt.Errorf("relationship type is required")
	}
	if input.CreatedInSessionID == 0 {
		activeID, err := activeSessionIDTx(ctx, tx)
		if err != nil {
			return Relationship{}, fmt.Errorf("active session id: %w", err)
		}
		input.CreatedInSessionID = activeID
	}
	if input.LastModifiedInSessionID == 0 {
		input.LastModifiedInSessionID = input.CreatedInSessionID
	}
	if input.Confidence == "" {
		input.Confidence = ConfidenceEstablished
	}
	if input.Visibility == "" {
		input.Visibility = VisibilityDMOnly
	}
	if err := validateVisibility(input.Visibility); err != nil {
		return Relationship{}, err
	}
	qualifier, err := normalizedJSON(input.Qualifier)
	if err != nil {
		return Relationship{}, fmt.Errorf("relationship qualifier: %w", err)
	}
	if err := ensureSession(ctx, tx, input.CreatedInSessionID); err != nil {
		return Relationship{}, fmt.Errorf("created_in_session_id: %w", err)
	}
	if err := ensureSession(ctx, tx, input.LastModifiedInSessionID); err != nil {
		return Relationship{}, fmt.Errorf("last_modified_in_session_id: %w", err)
	}
	if err := ensureEntityExists(ctx, tx, input.FromID); err != nil {
		return Relationship{}, fmt.Errorf("from_id: %w", err)
	}
	if err := ensureEntityExists(ctx, tx, input.ToID); err != nil {
		return Relationship{}, fmt.Errorf("to_id: %w", err)
	}

	now := nowString()
	result, err := tx.ExecContext(ctx, `
		INSERT INTO relationships (
			campaign_id, from_id, to_id, type, qualifier, confidence, visibility,
			created_at, updated_at, created_in_session_id, last_modified_in_session_id
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);
	`, campaignID, input.FromID, input.ToID, input.Type, string(qualifier), input.Confidence, input.Visibility, now, now, input.CreatedInSessionID, input.LastModifiedInSessionID)
	if err != nil {
		return Relationship{}, fmt.Errorf("insert relationship: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return Relationship{}, fmt.Errorf("read relationship id: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO relationship_provenance (relationship_id, session_id, event_type, occurred_at)
		VALUES (?, ?, ?, ?);
	`, id, input.CreatedInSessionID, ProvenanceEstablished, now); err != nil {
		return Relationship{}, fmt.Errorf("insert relationship provenance: %w", err)
	}

	relationship, err := scanRelationship(tx.QueryRowContext(ctx, relationshipSelectSQL+` WHERE id = ? AND campaign_id = ?;`, id, campaignID))
	if err != nil {
		return Relationship{}, fmt.Errorf("read inserted relationship: %w", err)
	}
	return relationship, nil
}

func updateRelationshipTx(ctx context.Context, tx *sql.Tx, id int64, input RelationshipUpdateInput) (Relationship, error) {
	campaignID, err := campaignIDForContext(ctx, tx)
	if err != nil {
		return Relationship{}, err
	}
	if id == 0 {
		return Relationship{}, fmt.Errorf("relationship id is required")
	}
	if input.FromID == 0 {
		return Relationship{}, fmt.Errorf("relationship from_id is required")
	}
	if input.ToID == 0 {
		return Relationship{}, fmt.Errorf("relationship to_id is required")
	}
	if strings.TrimSpace(input.Type) == "" {
		return Relationship{}, fmt.Errorf("relationship type is required")
	}
	if input.ModifiedInSessionID == 0 {
		activeID, err := activeSessionIDTx(ctx, tx)
		if err != nil {
			return Relationship{}, fmt.Errorf("active session id: %w", err)
		}
		input.ModifiedInSessionID = activeID
	}
	if input.Confidence == "" {
		input.Confidence = ConfidenceEstablished
	}
	if input.Visibility == "" {
		input.Visibility = VisibilityDMOnly
	}
	if err := validateVisibility(input.Visibility); err != nil {
		return Relationship{}, err
	}
	qualifier, err := normalizedJSON(input.Qualifier)
	if err != nil {
		return Relationship{}, fmt.Errorf("relationship qualifier: %w", err)
	}
	if err := ensureSession(ctx, tx, input.ModifiedInSessionID); err != nil {
		return Relationship{}, fmt.Errorf("modified_in_session_id: %w", err)
	}
	if err := ensureEntityExists(ctx, tx, input.FromID); err != nil {
		return Relationship{}, fmt.Errorf("from_id: %w", err)
	}
	if err := ensureEntityExists(ctx, tx, input.ToID); err != nil {
		return Relationship{}, fmt.Errorf("to_id: %w", err)
	}

	now := nowString()
	result, err := tx.ExecContext(ctx, `
		UPDATE relationships
		SET
			from_id = ?,
			to_id = ?,
			type = ?,
			qualifier = ?,
			confidence = ?,
			visibility = ?,
			updated_at = ?,
			last_modified_in_session_id = ?
		WHERE id = ? AND campaign_id = ? AND deprecated_at IS NULL;
	`, input.FromID, input.ToID, input.Type, string(qualifier), input.Confidence, input.Visibility, now, input.ModifiedInSessionID, id, campaignID)
	if err != nil {
		return Relationship{}, fmt.Errorf("update relationship %d: %w", id, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return Relationship{}, fmt.Errorf("read updated relationship count: %w", err)
	}
	if affected == 0 {
		return Relationship{}, ErrNotFound
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO relationship_provenance (relationship_id, session_id, event_type, occurred_at)
		VALUES (?, ?, ?, ?);
	`, id, input.ModifiedInSessionID, ProvenanceModified, now); err != nil {
		return Relationship{}, fmt.Errorf("insert relationship provenance: %w", err)
	}

	relationship, err := scanRelationship(tx.QueryRowContext(ctx, relationshipSelectSQL+` WHERE id = ? AND campaign_id = ?;`, id, campaignID))
	if err != nil {
		return Relationship{}, fmt.Errorf("read updated relationship: %w", err)
	}
	return relationship, nil
}

func validateVisibility(value Visibility) error {
	switch value {
	case VisibilityDMOnly, VisibilityPublic:
		return nil
	default:
		return fmt.Errorf("visibility %q is not valid", value)
	}
}

func deprecateRelationshipTx(ctx context.Context, tx *sql.Tx, id int64, sessionID int64) error {
	campaignID, err := campaignIDForContext(ctx, tx)
	if err != nil {
		return err
	}
	if id == 0 {
		return fmt.Errorf("relationship id is required")
	}
	if sessionID == 0 {
		activeID, err := activeSessionIDTx(ctx, tx)
		if err != nil {
			return fmt.Errorf("active session id: %w", err)
		}
		sessionID = activeID
	}
	if err := ensureSession(ctx, tx, sessionID); err != nil {
		return fmt.Errorf("session id: %w", err)
	}

	now := nowString()
	result, err := tx.ExecContext(ctx, `
		UPDATE relationships
		SET deprecated_at = ?, updated_at = ?, last_modified_in_session_id = ?
		WHERE id = ? AND campaign_id = ? AND deprecated_at IS NULL;
	`, now, now, sessionID, id, campaignID)
	if err != nil {
		return fmt.Errorf("deprecate relationship %d: %w", id, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read deprecated relationship count: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO relationship_provenance (relationship_id, session_id, event_type, occurred_at)
		VALUES (?, ?, ?, ?);
	`, id, sessionID, ProvenanceDeprecated, now); err != nil {
		return fmt.Errorf("insert relationship provenance: %w", err)
	}
	return nil
}

const relationshipSelectSQL = `
SELECT
	id, from_id, to_id, type, qualifier, confidence, visibility,
	created_at, updated_at, deprecated_at, created_in_session_id, last_modified_in_session_id
FROM relationships`

func scanRelationship(row scanner) (Relationship, error) {
	var relationship Relationship
	var qualifier string
	var confidence string
	var visibility string
	var createdAt string
	var updatedAt string
	var deprecatedAt sql.NullString
	if err := row.Scan(
		&relationship.ID,
		&relationship.FromID,
		&relationship.ToID,
		&relationship.Type,
		&qualifier,
		&confidence,
		&visibility,
		&createdAt,
		&updatedAt,
		&deprecatedAt,
		&relationship.CreatedInSessionID,
		&relationship.LastModifiedInSessionID,
	); err != nil {
		return Relationship{}, err
	}
	parsedCreatedAt, err := parseTime(createdAt)
	if err != nil {
		return Relationship{}, fmt.Errorf("parse relationship created_at: %w", err)
	}
	parsedUpdatedAt, err := parseTime(updatedAt)
	if err != nil {
		return Relationship{}, fmt.Errorf("parse relationship updated_at: %w", err)
	}
	parsedDeprecatedAt, err := parseNullableTime(deprecatedAt)
	if err != nil {
		return Relationship{}, fmt.Errorf("parse relationship deprecated_at: %w", err)
	}
	relationship.Qualifier = json.RawMessage(qualifier)
	relationship.Confidence = Confidence(confidence)
	relationship.Visibility = Visibility(visibility)
	relationship.CreatedAt = parsedCreatedAt
	relationship.UpdatedAt = parsedUpdatedAt
	relationship.DeprecatedAt = parsedDeprecatedAt
	return relationship, nil
}
