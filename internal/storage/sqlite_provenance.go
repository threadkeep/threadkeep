package storage

import (
	"context"
	"fmt"
	"strings"
)

func (s *SQLite) ListClaimProvenance(ctx context.Context, filter ClaimProvenanceFilter) ([]ClaimProvenance, error) {
	campaignID, err := campaignIDForContext(ctx, s.db)
	if err != nil {
		return nil, err
	}
	query := `
SELECT cp.id, cp.entity_id, cp.section_id, cp.claim_path, cp.claim_hash, cp.session_id, cp.event_type, cp.occurred_at
FROM claim_provenance cp
JOIN entities e ON e.id = cp.entity_id`
	clauses := []string{`e.campaign_id = ?`}
	args := []any{campaignID}
	if filter.EntityID != 0 {
		clauses = append(clauses, `cp.entity_id = ?`)
		args = append(args, filter.EntityID)
	}
	if filter.SessionID != 0 {
		clauses = append(clauses, `cp.session_id = ?`)
		args = append(args, filter.SessionID)
	}
	if filter.EventType != "" {
		clauses = append(clauses, `cp.event_type = ?`)
		args = append(args, filter.EventType)
	}
	query += ` WHERE ` + strings.Join(clauses, ` AND `)
	query += ` ORDER BY cp.occurred_at, cp.id;`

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
	campaignID, err := campaignIDForContext(ctx, s.db)
	if err != nil {
		return nil, err
	}
	query := `
SELECT rp.id, rp.relationship_id, rp.session_id, rp.event_type, rp.occurred_at
FROM relationship_provenance rp
JOIN relationships r ON r.id = rp.relationship_id`
	clauses := []string{`r.campaign_id = ?`}
	args := []any{campaignID}
	if filter.RelationshipID != 0 {
		clauses = append(clauses, `rp.relationship_id = ?`)
		args = append(args, filter.RelationshipID)
	}
	if filter.SessionID != 0 {
		clauses = append(clauses, `rp.session_id = ?`)
		args = append(args, filter.SessionID)
	}
	if filter.EventType != "" {
		clauses = append(clauses, `rp.event_type = ?`)
		args = append(args, filter.EventType)
	}
	query += ` WHERE ` + strings.Join(clauses, ` AND `)
	query += ` ORDER BY rp.occurred_at, rp.id;`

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
	campaignID, err := campaignIDForContext(ctx, s.db)
	if err != nil {
		return nil, err
	}
	query := `
SELECT el.id, el.entity_id, el.session_id, el.event_type, el.occurred_at
FROM entity_lifecycle el
JOIN entities e ON e.id = el.entity_id`
	clauses := []string{`e.campaign_id = ?`}
	args := []any{campaignID}
	if filter.EntityID != 0 {
		clauses = append(clauses, `el.entity_id = ?`)
		args = append(args, filter.EntityID)
	}
	if filter.SessionID != 0 {
		clauses = append(clauses, `el.session_id = ?`)
		args = append(args, filter.SessionID)
	}
	if filter.EventType != "" {
		clauses = append(clauses, `el.event_type = ?`)
		args = append(args, filter.EventType)
	}
	query += ` WHERE ` + strings.Join(clauses, ` AND `)
	query += ` ORDER BY el.occurred_at, el.id;`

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
