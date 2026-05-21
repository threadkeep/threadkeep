package storage

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

func (s *SQLite) CreateKnowledgeFact(ctx context.Context, input KnowledgeFactInput) (KnowledgeFact, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return KnowledgeFact{}, fmt.Errorf("begin create knowledge fact: %w", err)
	}
	defer tx.Rollback()

	fact, err := createKnowledgeFactTx(ctx, tx, input)
	if err != nil {
		return KnowledgeFact{}, err
	}
	if err := tx.Commit(); err != nil {
		return KnowledgeFact{}, fmt.Errorf("commit create knowledge fact: %w", err)
	}
	return fact, nil
}

func (s *SQLite) GetKnowledgeFact(ctx context.Context, id int64) (KnowledgeFact, error) {
	campaignID, err := campaignIDForContext(ctx, s.db)
	if err != nil {
		return KnowledgeFact{}, err
	}
	fact, err := scanKnowledgeFact(s.db.QueryRowContext(ctx, knowledgeFactSelectSQL+` WHERE id = ? AND campaign_id = ?;`, id, campaignID))
	if err != nil {
		return KnowledgeFact{}, rowNotFound(fmt.Errorf("get knowledge fact %d: %w", id, err))
	}
	return fact, nil
}

func (s *SQLite) ListKnowledgeFacts(ctx context.Context, filter KnowledgeFactFilter) ([]KnowledgeFact, error) {
	campaignID, err := campaignIDForContext(ctx, s.db)
	if err != nil {
		return nil, err
	}
	query := knowledgeFactSelectSQL
	clauses := []string{`campaign_id = ?`}
	args := make([]any, 0, 3)
	args = append(args, campaignID)
	if !filter.IncludeDeprecated {
		clauses = append(clauses, `deprecated_at IS NULL`)
	}
	if filter.HolderID != 0 {
		clauses = append(clauses, `holder_id = ?`)
		args = append(args, filter.HolderID)
	}
	if filter.RelatedEntityID != 0 {
		clauses = append(clauses, `related_entity_id = ?`)
		args = append(args, filter.RelatedEntityID)
	}
	query += ` WHERE ` + strings.Join(clauses, ` AND `)
	query += ` ORDER BY id;`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list knowledge facts: %w", err)
	}
	defer rows.Close()

	var facts []KnowledgeFact
	for rows.Next() {
		fact, err := scanKnowledgeFact(rows)
		if err != nil {
			return nil, fmt.Errorf("scan knowledge fact: %w", err)
		}
		facts = append(facts, fact)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate knowledge facts: %w", err)
	}
	return facts, nil
}

func (s *SQLite) UpdateKnowledgeFact(ctx context.Context, id int64, input KnowledgeFactUpdateInput) (KnowledgeFact, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return KnowledgeFact{}, fmt.Errorf("begin update knowledge fact: %w", err)
	}
	defer tx.Rollback()

	fact, err := updateKnowledgeFactTx(ctx, tx, id, input)
	if err != nil {
		return KnowledgeFact{}, err
	}
	if err := tx.Commit(); err != nil {
		return KnowledgeFact{}, fmt.Errorf("commit update knowledge fact: %w", err)
	}
	return fact, nil
}

func (s *SQLite) DeprecateKnowledgeFact(ctx context.Context, id int64, sessionID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin deprecate knowledge fact: %w", err)
	}
	defer tx.Rollback()

	if err := deprecateKnowledgeFactTx(ctx, tx, id, sessionID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit deprecate knowledge fact: %w", err)
	}
	return nil
}

func createKnowledgeFactTx(ctx context.Context, tx *sql.Tx, input KnowledgeFactInput) (KnowledgeFact, error) {
	campaignID, err := campaignIDForContext(ctx, tx)
	if err != nil {
		return KnowledgeFact{}, err
	}
	if input.HolderID == 0 {
		return KnowledgeFact{}, fmt.Errorf("knowledge fact holder_id is required")
	}
	if strings.TrimSpace(input.Fact) == "" {
		return KnowledgeFact{}, fmt.Errorf("knowledge fact is required")
	}
	if input.CreatedInSessionID == 0 {
		activeID, err := activeSessionIDTx(ctx, tx)
		if err != nil {
			return KnowledgeFact{}, fmt.Errorf("active session id: %w", err)
		}
		input.CreatedInSessionID = activeID
	}
	if input.LastModifiedInSessionID == 0 {
		input.LastModifiedInSessionID = input.CreatedInSessionID
	}
	if input.Confidence == "" {
		input.Confidence = ConfidenceEstablished
	}
	if err := ensureSession(ctx, tx, input.CreatedInSessionID); err != nil {
		return KnowledgeFact{}, fmt.Errorf("created_in_session_id: %w", err)
	}
	if err := ensureSession(ctx, tx, input.LastModifiedInSessionID); err != nil {
		return KnowledgeFact{}, fmt.Errorf("last_modified_in_session_id: %w", err)
	}
	if err := ensureEntityExists(ctx, tx, input.HolderID); err != nil {
		return KnowledgeFact{}, fmt.Errorf("holder_id: %w", err)
	}
	if input.RelatedEntityID != nil {
		if err := ensureEntityExists(ctx, tx, *input.RelatedEntityID); err != nil {
			return KnowledgeFact{}, fmt.Errorf("related_entity_id: %w", err)
		}
	}

	now := nowString()
	result, err := tx.ExecContext(ctx, `
		INSERT INTO knowledge_facts (
			campaign_id, holder_id, related_entity_id, fact, evidence_strength, shared_with_party,
			confidence, created_at, updated_at, created_in_session_id, last_modified_in_session_id
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);
	`, campaignID, input.HolderID, nullableInt(input.RelatedEntityID), input.Fact, input.EvidenceStrength, boolInt(input.SharedWithParty), input.Confidence, now, now, input.CreatedInSessionID, input.LastModifiedInSessionID)
	if err != nil {
		return KnowledgeFact{}, fmt.Errorf("insert knowledge fact: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return KnowledgeFact{}, fmt.Errorf("read knowledge fact id: %w", err)
	}

	fact, err := scanKnowledgeFact(tx.QueryRowContext(ctx, knowledgeFactSelectSQL+` WHERE id = ? AND campaign_id = ?;`, id, campaignID))
	if err != nil {
		return KnowledgeFact{}, fmt.Errorf("read inserted knowledge fact: %w", err)
	}
	return fact, nil
}

func updateKnowledgeFactTx(ctx context.Context, tx *sql.Tx, id int64, input KnowledgeFactUpdateInput) (KnowledgeFact, error) {
	campaignID, err := campaignIDForContext(ctx, tx)
	if err != nil {
		return KnowledgeFact{}, err
	}
	if id == 0 {
		return KnowledgeFact{}, fmt.Errorf("knowledge fact id is required")
	}
	if input.HolderID == 0 {
		return KnowledgeFact{}, fmt.Errorf("knowledge fact holder_id is required")
	}
	if strings.TrimSpace(input.Fact) == "" {
		return KnowledgeFact{}, fmt.Errorf("knowledge fact is required")
	}
	if input.ModifiedInSessionID == 0 {
		activeID, err := activeSessionIDTx(ctx, tx)
		if err != nil {
			return KnowledgeFact{}, fmt.Errorf("active session id: %w", err)
		}
		input.ModifiedInSessionID = activeID
	}
	if input.Confidence == "" {
		input.Confidence = ConfidenceEstablished
	}
	if err := ensureSession(ctx, tx, input.ModifiedInSessionID); err != nil {
		return KnowledgeFact{}, fmt.Errorf("modified_in_session_id: %w", err)
	}
	if err := ensureEntityExists(ctx, tx, input.HolderID); err != nil {
		return KnowledgeFact{}, fmt.Errorf("holder_id: %w", err)
	}
	if input.RelatedEntityID != nil {
		if err := ensureEntityExists(ctx, tx, *input.RelatedEntityID); err != nil {
			return KnowledgeFact{}, fmt.Errorf("related_entity_id: %w", err)
		}
	}

	now := nowString()
	result, err := tx.ExecContext(ctx, `
		UPDATE knowledge_facts
		SET
			holder_id = ?,
			related_entity_id = ?,
			fact = ?,
			evidence_strength = ?,
			shared_with_party = ?,
			confidence = ?,
			updated_at = ?,
			last_modified_in_session_id = ?
		WHERE id = ? AND campaign_id = ? AND deprecated_at IS NULL;
	`, input.HolderID, nullableInt(input.RelatedEntityID), input.Fact, input.EvidenceStrength, boolInt(input.SharedWithParty), input.Confidence, now, input.ModifiedInSessionID, id, campaignID)
	if err != nil {
		return KnowledgeFact{}, fmt.Errorf("update knowledge fact %d: %w", id, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return KnowledgeFact{}, fmt.Errorf("read updated knowledge fact count: %w", err)
	}
	if affected == 0 {
		return KnowledgeFact{}, ErrNotFound
	}

	fact, err := scanKnowledgeFact(tx.QueryRowContext(ctx, knowledgeFactSelectSQL+` WHERE id = ? AND campaign_id = ?;`, id, campaignID))
	if err != nil {
		return KnowledgeFact{}, fmt.Errorf("read updated knowledge fact: %w", err)
	}
	return fact, nil
}

func deprecateKnowledgeFactTx(ctx context.Context, tx *sql.Tx, id int64, sessionID int64) error {
	campaignID, err := campaignIDForContext(ctx, tx)
	if err != nil {
		return err
	}
	if id == 0 {
		return fmt.Errorf("knowledge fact id is required")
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
		UPDATE knowledge_facts
		SET deprecated_at = ?, updated_at = ?, last_modified_in_session_id = ?
		WHERE id = ? AND campaign_id = ? AND deprecated_at IS NULL;
	`, now, now, sessionID, id, campaignID)
	if err != nil {
		return fmt.Errorf("deprecate knowledge fact %d: %w", id, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read deprecated knowledge fact count: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

const knowledgeFactSelectSQL = `
SELECT
	id, holder_id, related_entity_id, fact, evidence_strength, shared_with_party,
	confidence, created_at, updated_at, deprecated_at, created_in_session_id, last_modified_in_session_id
FROM knowledge_facts`

func scanKnowledgeFact(row scanner) (KnowledgeFact, error) {
	var fact KnowledgeFact
	var relatedEntityID sql.NullInt64
	var sharedWithParty int
	var confidence string
	var createdAt string
	var updatedAt string
	var deprecatedAt sql.NullString
	if err := row.Scan(
		&fact.ID,
		&fact.HolderID,
		&relatedEntityID,
		&fact.Fact,
		&fact.EvidenceStrength,
		&sharedWithParty,
		&confidence,
		&createdAt,
		&updatedAt,
		&deprecatedAt,
		&fact.CreatedInSessionID,
		&fact.LastModifiedInSessionID,
	); err != nil {
		return KnowledgeFact{}, err
	}
	parsedCreatedAt, err := parseTime(createdAt)
	if err != nil {
		return KnowledgeFact{}, fmt.Errorf("parse knowledge fact created_at: %w", err)
	}
	parsedUpdatedAt, err := parseTime(updatedAt)
	if err != nil {
		return KnowledgeFact{}, fmt.Errorf("parse knowledge fact updated_at: %w", err)
	}
	parsedDeprecatedAt, err := parseNullableTime(deprecatedAt)
	if err != nil {
		return KnowledgeFact{}, fmt.Errorf("parse knowledge fact deprecated_at: %w", err)
	}
	if relatedEntityID.Valid {
		fact.RelatedEntityID = &relatedEntityID.Int64
	}
	fact.SharedWithParty = sharedWithParty == 1
	fact.Confidence = Confidence(confidence)
	fact.CreatedAt = parsedCreatedAt
	fact.UpdatedAt = parsedUpdatedAt
	fact.DeprecatedAt = parsedDeprecatedAt
	return fact, nil
}
