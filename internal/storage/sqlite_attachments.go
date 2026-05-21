package storage

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

const (
	AttachmentSectionID   = "attachment"
	PrimaryImageClaimPath = "attachment:primary_image"
)

func (s *SQLite) AttachEntityImage(ctx context.Context, entityID int64, sessionID int64, input AttachmentInput) (Attachment, string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Attachment{}, "", fmt.Errorf("begin attach entity image: %w", err)
	}
	defer tx.Rollback()

	attachment, prev, err := attachEntityImageTx(ctx, tx, entityID, sessionID, input)
	if err != nil {
		return Attachment{}, "", err
	}
	if err := tx.Commit(); err != nil {
		return Attachment{}, "", fmt.Errorf("commit attach entity image: %w", err)
	}
	return attachment, prev, nil
}

func (s *SQLite) GetEntityImage(ctx context.Context, entityID int64) (Attachment, error) {
	return getEntityImageTx(ctx, s.db, entityID)
}

func (s *SQLite) ListAttachments(ctx context.Context, filter AttachmentFilter) ([]Attachment, error) {
	return listAttachmentsTx(ctx, s.db, filter)
}

func listAttachmentsTx(ctx context.Context, q queryer, filter AttachmentFilter) ([]Attachment, error) {
	campaignID, err := campaignIDForContext(ctx, q)
	if err != nil {
		return nil, err
	}
	query := `SELECT id, entity_id, kind, hash, content_type, size_bytes, created_at FROM attachments WHERE campaign_id = ?`
	args := []any{campaignID}
	if filter.EntityID != 0 {
		query += ` AND entity_id = ?`
		args = append(args, filter.EntityID)
	}
	if filter.Kind != "" {
		query += ` AND kind = ?`
		args = append(args, filter.Kind)
	}
	query += ` ORDER BY entity_id, kind;`

	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list attachments: %w", err)
	}
	defer rows.Close()
	var attachments []Attachment
	for rows.Next() {
		var attachment Attachment
		var kind string
		var createdAt string
		if err := rows.Scan(&attachment.ID, &attachment.EntityID, &kind, &attachment.Hash, &attachment.ContentType, &attachment.SizeBytes, &createdAt); err != nil {
			return nil, fmt.Errorf("scan attachment: %w", err)
		}
		attachment.Kind = AttachmentKind(kind)
		parsed, err := parseTime(createdAt)
		if err != nil {
			return nil, fmt.Errorf("parse attachment created_at: %w", err)
		}
		attachment.CreatedAt = parsed
		attachments = append(attachments, attachment)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate attachments: %w", err)
	}
	return attachments, nil
}

func (s *SQLite) RemoveEntityImage(ctx context.Context, entityID int64, sessionID int64) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("begin remove entity image: %w", err)
	}
	defer tx.Rollback()

	prev, err := removeEntityImageTx(ctx, tx, entityID, sessionID)
	if err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("commit remove entity image: %w", err)
	}
	return prev, nil
}

func (s *SQLite) SetCampaignImage(ctx context.Context, hash string) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("begin set campaign image: %w", err)
	}
	defer tx.Rollback()

	prev, err := setCampaignImageTx(ctx, tx, hash)
	if err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("commit set campaign image: %w", err)
	}
	return prev, nil
}

func (s *SQLite) IsHashReferenced(ctx context.Context, hash string) (bool, error) {
	return isHashReferencedTx(ctx, s.db, hash)
}

func attachEntityImageTx(ctx context.Context, tx *sql.Tx, entityID int64, sessionID int64, input AttachmentInput) (Attachment, string, error) {
	campaignID, err := campaignIDForContext(ctx, tx)
	if err != nil {
		return Attachment{}, "", err
	}
	if entityID == 0 {
		return Attachment{}, "", fmt.Errorf("entity id is required")
	}
	if sessionID == 0 {
		activeID, err := activeSessionIDTx(ctx, tx)
		if err != nil {
			return Attachment{}, "", fmt.Errorf("active session id: %w", err)
		}
		sessionID = activeID
	}
	if strings.TrimSpace(input.Hash) == "" {
		return Attachment{}, "", fmt.Errorf("attachment hash is required")
	}
	if input.ContentType == "" {
		return Attachment{}, "", fmt.Errorf("attachment content type is required")
	}
	if err := ensureEntityExists(ctx, tx, entityID); err != nil {
		return Attachment{}, "", err
	}
	if err := ensureSession(ctx, tx, sessionID); err != nil {
		return Attachment{}, "", fmt.Errorf("session id: %w", err)
	}

	prev, hadPrev, err := loadEntityImageHashTx(ctx, tx, entityID)
	if err != nil {
		return Attachment{}, "", err
	}

	now := nowString()
	if hadPrev {
		if _, err := tx.ExecContext(ctx, `
			UPDATE attachments
			SET hash = ?, content_type = ?, size_bytes = ?, created_at = ?
			WHERE entity_id = ? AND kind = ? AND campaign_id = ?;
		`, input.Hash, input.ContentType, input.SizeBytes, now, entityID, AttachmentKindPrimaryImage, campaignID); err != nil {
			return Attachment{}, "", fmt.Errorf("update attachment: %w", err)
		}
	} else {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO attachments (campaign_id, entity_id, kind, hash, content_type, size_bytes, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?);
		`, campaignID, entityID, AttachmentKindPrimaryImage, input.Hash, input.ContentType, input.SizeBytes, now); err != nil {
			return Attachment{}, "", fmt.Errorf("insert attachment: %w", err)
		}
	}

	if err := touchEntityModificationTx(ctx, tx, entityID, sessionID, now); err != nil {
		return Attachment{}, "", err
	}
	if err := recordImageClaimTx(ctx, tx, entityID, sessionID, prev, input.Hash, now); err != nil {
		return Attachment{}, "", err
	}

	attachment, err := getEntityImageTx(ctx, tx, entityID)
	if err != nil {
		return Attachment{}, "", err
	}
	if prev == input.Hash {
		prev = ""
	}
	return attachment, prev, nil
}

func removeEntityImageTx(ctx context.Context, tx *sql.Tx, entityID int64, sessionID int64) (string, error) {
	campaignID, err := campaignIDForContext(ctx, tx)
	if err != nil {
		return "", err
	}
	if entityID == 0 {
		return "", fmt.Errorf("entity id is required")
	}
	if sessionID == 0 {
		activeID, err := activeSessionIDTx(ctx, tx)
		if err != nil {
			return "", fmt.Errorf("active session id: %w", err)
		}
		sessionID = activeID
	}
	if err := ensureSession(ctx, tx, sessionID); err != nil {
		return "", fmt.Errorf("session id: %w", err)
	}

	prev, hadPrev, err := loadEntityImageHashTx(ctx, tx, entityID)
	if err != nil {
		return "", err
	}
	if !hadPrev {
		return "", ErrNotFound
	}

	if _, err := tx.ExecContext(ctx, `
		DELETE FROM attachments
		WHERE entity_id = ? AND kind = ? AND campaign_id = ?;
	`, entityID, AttachmentKindPrimaryImage, campaignID); err != nil {
		return "", fmt.Errorf("delete attachment: %w", err)
	}

	now := nowString()
	if err := touchEntityModificationTx(ctx, tx, entityID, sessionID, now); err != nil {
		return "", err
	}
	if err := recordImageClaimTx(ctx, tx, entityID, sessionID, prev, "", now); err != nil {
		return "", err
	}
	return prev, nil
}

func setCampaignImageTx(ctx context.Context, tx *sql.Tx, hash string) (string, error) {
	campaignID, err := campaignIDForContext(ctx, tx)
	if err != nil {
		return "", err
	}
	prev, _, err := loadCampaignImageHashTx(ctx, tx)
	if err != nil {
		return "", err
	}
	value := nullableHash(hash)
	if _, err := tx.ExecContext(ctx, `UPDATE campaign SET image_hash = ? WHERE id = ?;`, value, campaignID); err != nil {
		return "", fmt.Errorf("update campaign image: %w", err)
	}
	if prev == hash {
		return "", nil
	}
	return prev, nil
}

func nullableHash(hash string) any {
	if strings.TrimSpace(hash) == "" {
		return nil
	}
	return hash
}

func loadEntityImageHashTx(ctx context.Context, tx *sql.Tx, entityID int64) (string, bool, error) {
	campaignID, err := campaignIDForContext(ctx, tx)
	if err != nil {
		return "", false, err
	}
	var hash string
	err = tx.QueryRowContext(ctx, `
		SELECT hash
		FROM attachments
		WHERE entity_id = ? AND kind = ? AND campaign_id = ?;
	`, entityID, AttachmentKindPrimaryImage, campaignID).Scan(&hash)
	if err == nil {
		return hash, true, nil
	}
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	return "", false, fmt.Errorf("load entity image hash: %w", err)
}

func loadCampaignImageHashTx(ctx context.Context, q queryer) (string, bool, error) {
	campaignID, err := campaignIDForContext(ctx, q)
	if err != nil {
		return "", false, err
	}
	var hash sql.NullString
	if err := q.QueryRowContext(ctx, `SELECT image_hash FROM campaign WHERE id = ?;`, campaignID).Scan(&hash); err != nil {
		if err == sql.ErrNoRows {
			return "", false, nil
		}
		return "", false, fmt.Errorf("load campaign image hash: %w", err)
	}
	if !hash.Valid || hash.String == "" {
		return "", false, nil
	}
	return hash.String, true, nil
}

func getEntityImageTx(ctx context.Context, q queryer, entityID int64) (Attachment, error) {
	campaignID, err := campaignIDForContext(ctx, q)
	if err != nil {
		return Attachment{}, err
	}
	row := q.QueryRowContext(ctx, `
		SELECT id, entity_id, kind, hash, content_type, size_bytes, created_at
		FROM attachments
		WHERE entity_id = ? AND kind = ? AND campaign_id = ?;
	`, entityID, AttachmentKindPrimaryImage, campaignID)
	var attachment Attachment
	var kind string
	var createdAt string
	if err := row.Scan(&attachment.ID, &attachment.EntityID, &kind, &attachment.Hash, &attachment.ContentType, &attachment.SizeBytes, &createdAt); err != nil {
		return Attachment{}, rowNotFound(fmt.Errorf("get entity image: %w", err))
	}
	attachment.Kind = AttachmentKind(kind)
	parsed, err := parseTime(createdAt)
	if err != nil {
		return Attachment{}, fmt.Errorf("parse attachment created_at: %w", err)
	}
	attachment.CreatedAt = parsed
	return attachment, nil
}

func isHashReferencedTx(ctx context.Context, q queryer, hash string) (bool, error) {
	if strings.TrimSpace(hash) == "" {
		return false, nil
	}
	var count int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM attachments WHERE hash = ?;`, hash).Scan(&count); err != nil {
		return false, fmt.Errorf("count attachments by hash: %w", err)
	}
	if count > 0 {
		return true, nil
	}
	var campaignCount int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM campaign WHERE image_hash = ?;`, hash).Scan(&campaignCount); err != nil {
		return false, fmt.Errorf("count campaign by hash: %w", err)
	}
	return campaignCount > 0, nil
}

func ensureEntityExists(ctx context.Context, tx *sql.Tx, id int64) error {
	campaignID, err := campaignIDForContext(ctx, tx)
	if err != nil {
		return err
	}
	var existing int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM entities WHERE id = ? AND campaign_id = ?;`, id, campaignID).Scan(&existing); err != nil {
		return rowNotFound(fmt.Errorf("load entity %d: %w", id, err))
	}
	return nil
}

func touchEntityModificationTx(ctx context.Context, tx *sql.Tx, entityID int64, sessionID int64, now string) error {
	campaignID, err := campaignIDForContext(ctx, tx)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE entities
		SET updated_at = ?, last_modified_in_session_id = ?
		WHERE id = ? AND campaign_id = ?;
	`, now, sessionID, entityID, campaignID); err != nil {
		return fmt.Errorf("touch entity modification: %w", err)
	}
	return nil
}

func recordImageClaimTx(ctx context.Context, tx *sql.Tx, entityID int64, sessionID int64, prevHash string, nextHash string, now string) error {
	switch {
	case prevHash == "" && nextHash == "":
		return nil
	case prevHash == "" && nextHash != "":
		return insertClaimProvenanceTx(ctx, tx, entityID, sessionID, entityClaim{
			sectionID: AttachmentSectionID,
			claimPath: PrimaryImageClaimPath,
			claimHash: nextHash,
		}, ProvenanceEstablished, now)
	case prevHash != "" && nextHash == "":
		return insertClaimProvenanceTx(ctx, tx, entityID, sessionID, entityClaim{
			sectionID: AttachmentSectionID,
			claimPath: PrimaryImageClaimPath,
			claimHash: prevHash,
		}, ProvenanceDeprecated, now)
	case prevHash == nextHash:
		return nil
	default:
		return insertClaimProvenanceTx(ctx, tx, entityID, sessionID, entityClaim{
			sectionID: AttachmentSectionID,
			claimPath: PrimaryImageClaimPath,
			claimHash: nextHash,
		}, ProvenanceModified, now)
	}
}
