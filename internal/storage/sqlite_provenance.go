package storage

import (
	"context"
	"fmt"
	"strings"
)

func (s *SQLite) ListClaimProvenance(ctx context.Context, filter ClaimProvenanceFilter) ([]ClaimProvenance, error) {
	query := `
SELECT id, entity_id, section_id, claim_path, claim_hash, session_id, event_type, occurred_at
FROM claim_provenance`
	var clauses []string
	var args []any
	if filter.EntityID != 0 {
		clauses = append(clauses, `entity_id = ?`)
		args = append(args, filter.EntityID)
	}
	if filter.SessionID != 0 {
		clauses = append(clauses, `session_id = ?`)
		args = append(args, filter.SessionID)
	}
	if filter.EventType != "" {
		clauses = append(clauses, `event_type = ?`)
		args = append(args, filter.EventType)
	}
	if len(clauses) > 0 {
		query += ` WHERE ` + strings.Join(clauses, ` AND `)
	}
	query += ` ORDER BY occurred_at, id;`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list claim provenance: %w", err)
	}
	defer rows.Close()

	var records []ClaimProvenance
	for rows.Next() {
		var record ClaimProvenance
		var eventType string
		var occurredAt string
		if err := rows.Scan(
			&record.ID,
			&record.EntityID,
			&record.SectionID,
			&record.ClaimPath,
			&record.ClaimHash,
			&record.SessionID,
			&eventType,
			&occurredAt,
		); err != nil {
			return nil, fmt.Errorf("scan claim provenance: %w", err)
		}
		parsedOccurredAt, err := parseTime(occurredAt)
		if err != nil {
			return nil, fmt.Errorf("parse claim provenance occurred_at: %w", err)
		}
		record.EventType = ProvenanceEventType(eventType)
		record.OccurredAt = parsedOccurredAt
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate claim provenance: %w", err)
	}
	return records, nil
}

func (s *SQLite) ListRelationshipProvenance(ctx context.Context, filter RelationshipProvenanceFilter) ([]RelationshipProvenance, error) {
	query := `
SELECT id, relationship_id, session_id, event_type, occurred_at
FROM relationship_provenance`
	var clauses []string
	var args []any
	if filter.RelationshipID != 0 {
		clauses = append(clauses, `relationship_id = ?`)
		args = append(args, filter.RelationshipID)
	}
	if filter.SessionID != 0 {
		clauses = append(clauses, `session_id = ?`)
		args = append(args, filter.SessionID)
	}
	if filter.EventType != "" {
		clauses = append(clauses, `event_type = ?`)
		args = append(args, filter.EventType)
	}
	if len(clauses) > 0 {
		query += ` WHERE ` + strings.Join(clauses, ` AND `)
	}
	query += ` ORDER BY occurred_at, id;`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list relationship provenance: %w", err)
	}
	defer rows.Close()

	var records []RelationshipProvenance
	for rows.Next() {
		var record RelationshipProvenance
		var eventType string
		var occurredAt string
		if err := rows.Scan(&record.ID, &record.RelationshipID, &record.SessionID, &eventType, &occurredAt); err != nil {
			return nil, fmt.Errorf("scan relationship provenance: %w", err)
		}
		parsedOccurredAt, err := parseTime(occurredAt)
		if err != nil {
			return nil, fmt.Errorf("parse relationship provenance occurred_at: %w", err)
		}
		record.EventType = ProvenanceEventType(eventType)
		record.OccurredAt = parsedOccurredAt
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate relationship provenance: %w", err)
	}
	return records, nil
}

func (s *SQLite) ListEntityLifecycle(ctx context.Context, filter EntityLifecycleFilter) ([]EntityLifecycleEvent, error) {
	query := `
SELECT id, entity_id, session_id, event_type, occurred_at
FROM entity_lifecycle`
	var clauses []string
	var args []any
	if filter.EntityID != 0 {
		clauses = append(clauses, `entity_id = ?`)
		args = append(args, filter.EntityID)
	}
	if filter.SessionID != 0 {
		clauses = append(clauses, `session_id = ?`)
		args = append(args, filter.SessionID)
	}
	if filter.EventType != "" {
		clauses = append(clauses, `event_type = ?`)
		args = append(args, filter.EventType)
	}
	if len(clauses) > 0 {
		query += ` WHERE ` + strings.Join(clauses, ` AND `)
	}
	query += ` ORDER BY occurred_at, id;`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list entity lifecycle: %w", err)
	}
	defer rows.Close()

	var records []EntityLifecycleEvent
	for rows.Next() {
		var record EntityLifecycleEvent
		var eventType string
		var occurredAt string
		if err := rows.Scan(&record.ID, &record.EntityID, &record.SessionID, &eventType, &occurredAt); err != nil {
			return nil, fmt.Errorf("scan entity lifecycle: %w", err)
		}
		parsedOccurredAt, err := parseTime(occurredAt)
		if err != nil {
			return nil, fmt.Errorf("parse entity lifecycle occurred_at: %w", err)
		}
		record.EventType = EntityLifecycleEventType(eventType)
		record.OccurredAt = parsedOccurredAt
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate entity lifecycle: %w", err)
	}
	return records, nil
}
