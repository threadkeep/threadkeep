package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

func (s *SQLite) CreateCampaign(ctx context.Context, input CampaignInput) (Campaign, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Campaign{}, fmt.Errorf("begin create campaign: %w", err)
	}
	defer tx.Rollback()

	campaign, err := createCampaignTx(ctx, tx, s.schema, input)
	if err != nil {
		return Campaign{}, err
	}
	if err := tx.Commit(); err != nil {
		return Campaign{}, fmt.Errorf("commit create campaign: %w", err)
	}
	return campaign, nil
}

func (s *SQLite) GetCampaign(ctx context.Context) (Campaign, error) {
	return getCampaignTx(ctx, s.db)
}

func (s *SQLite) GetCampaignByShareToken(ctx context.Context, token string) (Campaign, error) {
	return getCampaignByShareTokenTx(ctx, s.db, token)
}

func (s *SQLite) ListCampaigns(ctx context.Context) ([]Campaign, error) {
	return listCampaignsTx(ctx, s.db)
}

func (s *SQLite) UpdateCampaign(ctx context.Context, input CampaignUpdateInput) (Campaign, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Campaign{}, fmt.Errorf("begin update campaign: %w", err)
	}
	defer tx.Rollback()

	campaign, err := updateCampaignTx(ctx, tx, input)
	if err != nil {
		return Campaign{}, err
	}
	if err := tx.Commit(); err != nil {
		return Campaign{}, fmt.Errorf("commit update campaign: %w", err)
	}
	return campaign, nil
}

func (s *SQLite) UpdateCampaignLLMSettings(ctx context.Context, input LLMSettingsInput) (Campaign, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Campaign{}, fmt.Errorf("begin update campaign llm settings: %w", err)
	}
	defer tx.Rollback()

	campaign, err := updateCampaignLLMSettingsTx(ctx, tx, input)
	if err != nil {
		return Campaign{}, err
	}
	if err := tx.Commit(); err != nil {
		return Campaign{}, fmt.Errorf("commit update campaign llm settings: %w", err)
	}
	return campaign, nil
}

func (s *SQLite) SetCampaignShareToken(ctx context.Context, token string) (Campaign, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Campaign{}, fmt.Errorf("begin set campaign share token: %w", err)
	}
	defer tx.Rollback()

	campaign, err := setCampaignShareTokenTx(ctx, tx, token)
	if err != nil {
		return Campaign{}, err
	}
	if err := tx.Commit(); err != nil {
		return Campaign{}, fmt.Errorf("commit set campaign share token: %w", err)
	}
	return campaign, nil
}

func (s *SQLite) SetActiveCampaign(ctx context.Context, campaignID string) (Campaign, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Campaign{}, fmt.Errorf("begin set active campaign: %w", err)
	}
	defer tx.Rollback()

	campaign, err := setActiveCampaignTx(ctx, tx, campaignID)
	if err != nil {
		return Campaign{}, err
	}
	if err := tx.Commit(); err != nil {
		return Campaign{}, fmt.Errorf("commit set active campaign: %w", err)
	}
	return campaign, nil
}

func getCampaignTx(ctx context.Context, q queryer) (Campaign, error) {
	campaignID, err := campaignIDForContext(ctx, q)
	if err != nil {
		return Campaign{}, err
	}
	return getCampaignByIDTx(ctx, q, campaignID)
}

func getCampaignByIDTx(ctx context.Context, q queryer, campaignID string) (Campaign, error) {
	campaign, err := scanCampaign(q.QueryRowContext(ctx, campaignSelectSQL+` WHERE id = ?;`, campaignID))
	if err != nil {
		return Campaign{}, rowNotFound(fmt.Errorf("get campaign: %w", err))
	}
	return campaign, nil
}

func getCampaignByShareTokenTx(ctx context.Context, q queryer, token string) (Campaign, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return Campaign{}, ErrNotFound
	}
	campaign, err := scanCampaign(q.QueryRowContext(ctx, campaignSelectSQL+` WHERE share_token = ?;`, token))
	if err != nil {
		return Campaign{}, rowNotFound(fmt.Errorf("get campaign by share token: %w", err))
	}
	return campaign, nil
}

func listCampaignsTx(ctx context.Context, q queryer) ([]Campaign, error) {
	rows, err := q.QueryContext(ctx, campaignSelectSQL+` ORDER BY name, created_at, id;`)
	if err != nil {
		return nil, fmt.Errorf("list campaigns: %w", err)
	}
	defer rows.Close()

	var campaigns []Campaign
	for rows.Next() {
		campaign, err := scanCampaign(rows)
		if err != nil {
			return nil, fmt.Errorf("scan campaign: %w", err)
		}
		campaigns = append(campaigns, campaign)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate campaigns: %w", err)
	}
	return campaigns, nil
}

func (s *SQLite) SetActiveSession(ctx context.Context, sessionID int64) (Campaign, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Campaign{}, fmt.Errorf("begin set active session: %w", err)
	}
	defer tx.Rollback()

	campaign, err := setActiveSessionTx(ctx, tx, sessionID)
	if err != nil {
		return Campaign{}, err
	}
	if err := tx.Commit(); err != nil {
		return Campaign{}, fmt.Errorf("commit set active session: %w", err)
	}
	return campaign, nil
}

func (s *SQLite) CreateEntity(ctx context.Context, input EntityInput) (Entity, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Entity{}, fmt.Errorf("begin create entity: %w", err)
	}
	defer tx.Rollback()

	entity, err := createEntityTx(ctx, tx, s.schema, input)
	if err != nil {
		return Entity{}, err
	}
	if err := tx.Commit(); err != nil {
		return Entity{}, fmt.Errorf("commit create entity: %w", err)
	}
	return entity, nil
}

func (s *SQLite) GetEntity(ctx context.Context, id int64) (Entity, error) {
	return getEntityTx(ctx, s.db, id)
}

func getEntityTx(ctx context.Context, q queryer, id int64) (Entity, error) {
	campaignID, err := campaignIDForContext(ctx, q)
	if err != nil {
		return Entity{}, err
	}
	entity, err := scanEntity(q.QueryRowContext(ctx, entitySelectSQL+` WHERE id = ? AND campaign_id = ?;`, id, campaignID))
	if err != nil {
		return Entity{}, rowNotFound(fmt.Errorf("get entity %d: %w", id, err))
	}
	return entity, nil
}

func (s *SQLite) ListEntities(ctx context.Context, filter EntityFilter) ([]Entity, error) {
	return listEntitiesTx(ctx, s.db, filter)
}

func listEntitiesTx(ctx context.Context, q queryer, filter EntityFilter) ([]Entity, error) {
	campaignID, err := campaignIDForContext(ctx, q)
	if err != nil {
		return nil, err
	}
	query := entitySelectSQL
	clauses := []string{`campaign_id = ?`}
	args := make([]any, 0, 1)
	args = append(args, campaignID)
	if filter.ArchivedOnly {
		clauses = append(clauses, `archived_at IS NOT NULL`)
	} else if !filter.IncludeArchived {
		clauses = append(clauses, `archived_at IS NULL`)
	}
	if filter.Type != "" {
		clauses = append(clauses, `type = ?`)
		args = append(args, string(filter.Type))
	}
	query += ` WHERE ` + strings.Join(clauses, ` AND `)
	query += ` ORDER BY type, name, id;`

	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list entities: %w", err)
	}
	defer rows.Close()

	var entities []Entity
	for rows.Next() {
		entity, err := scanEntity(rows)
		if err != nil {
			return nil, fmt.Errorf("scan entity: %w", err)
		}
		entities = append(entities, entity)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate entities: %w", err)
	}
	return entities, nil
}

func (s *SQLite) ArchiveEntity(ctx context.Context, id int64, sessionID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin archive entity: %w", err)
	}
	defer tx.Rollback()

	if err := archiveEntityTx(ctx, tx, id, sessionID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit archive entity: %w", err)
	}
	return nil
}

func (s *SQLite) RestoreEntity(ctx context.Context, id int64, sessionID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin restore entity: %w", err)
	}
	defer tx.Rollback()

	if err := restoreEntityTx(ctx, tx, id, sessionID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit restore entity: %w", err)
	}
	return nil
}

func (s *SQLite) UpdateEntity(ctx context.Context, id int64, input EntityUpdateInput) (Entity, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Entity{}, fmt.Errorf("begin update entity: %w", err)
	}
	defer tx.Rollback()

	entity, err := updateEntityTx(ctx, tx, s.schema, id, input)
	if err != nil {
		return Entity{}, err
	}
	if err := tx.Commit(); err != nil {
		return Entity{}, fmt.Errorf("commit update entity: %w", err)
	}
	return entity, nil
}

func createCampaignTx(ctx context.Context, tx *sql.Tx, effective schemaForValidation, input CampaignInput) (Campaign, error) {
	if strings.TrimSpace(input.Name) == "" {
		return Campaign{}, fmt.Errorf("campaign name is required")
	}
	if input.SchemaVersion == 0 {
		input.SchemaVersion = 1
	}
	campaignID := strings.TrimSpace(input.ID)
	if campaignID == "" {
		var err error
		campaignID, err = NewCampaignID()
		if err != nil {
			return Campaign{}, err
		}
	}
	if err := validateCampaignID(campaignID); err != nil {
		return Campaign{}, err
	}

	createdAt := nowString()
	shareToken := strings.TrimSpace(input.ShareToken)
	if shareToken == "" {
		var err error
		shareToken, err = NewCampaignShareToken()
		if err != nil {
			return Campaign{}, err
		}
	}
	if err := validateCampaignShareToken(shareToken); err != nil {
		return Campaign{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO campaign (id, name, system, premise, schema_version, share_token, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?);
	`, campaignID, input.Name, input.System, input.Premise, input.SchemaVersion, shareToken, createdAt); err != nil {
		return Campaign{}, fmt.Errorf("insert campaign: %w", err)
	}

	campaignCtx := WithCampaignID(ctx, campaignID)
	initialSession := EntityInput{
		Type:   EntityTypeSession,
		Name:   "Campaign created",
		Status: stringPtr(SessionStatusDraft),
		Content: json.RawMessage(`{
			"sections": {
				"identity": "Campaign created"
			},
			"structured_fields": {
				"number": null
			}
		}`),
	}
	if _, err := createEntityTx(campaignCtx, tx, effective, initialSession); err != nil {
		return Campaign{}, fmt.Errorf("create initial session: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE campaign
		SET active_session_id = (
			SELECT id FROM entities
			WHERE type = ? AND name = ? AND campaign_id = ?
			LIMIT 1
		)
		WHERE id = ?;
	`, EntityTypeSession, "Campaign created", campaignID, campaignID); err != nil {
		return Campaign{}, fmt.Errorf("set initial active session: %w", err)
	}
	activate := input.Activate
	if !activate {
		activeID, err := activeCampaignIDTx(ctx, tx)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return Campaign{}, err
		}
		if activeID == "" {
			activate = true
		}
	}
	if activate {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO app_state (id, active_campaign_id)
			VALUES (1, ?)
			ON CONFLICT(id) DO UPDATE SET active_campaign_id = excluded.active_campaign_id;
		`, campaignID); err != nil {
			return Campaign{}, fmt.Errorf("set active campaign: %w", err)
		}
	}

	campaign, err := getCampaignByIDTx(ctx, tx, campaignID)
	if err != nil {
		return Campaign{}, fmt.Errorf("read inserted campaign: %w", err)
	}
	return campaign, nil
}

func setCampaignShareTokenTx(ctx context.Context, tx *sql.Tx, token string) (Campaign, error) {
	campaignID, err := campaignIDForContext(ctx, tx)
	if err != nil {
		return Campaign{}, err
	}
	token = strings.TrimSpace(token)
	if err := validateCampaignShareToken(token); err != nil {
		return Campaign{}, err
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE campaign
		SET share_token = ?
		WHERE id = ?;
	`, token, campaignID)
	if err != nil {
		return Campaign{}, fmt.Errorf("set campaign share token: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return Campaign{}, fmt.Errorf("campaign share token rows affected: %w", err)
	}
	if affected == 0 {
		return Campaign{}, ErrNotFound
	}
	return getCampaignTx(ctx, tx)
}

func updateCampaignTx(ctx context.Context, tx *sql.Tx, input CampaignUpdateInput) (Campaign, error) {
	campaignID, err := campaignIDForContext(ctx, tx)
	if err != nil {
		return Campaign{}, err
	}
	if strings.TrimSpace(input.Name) == "" {
		return Campaign{}, fmt.Errorf("campaign name is required")
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE campaign
		SET name = ?, system = ?, premise = ?
		WHERE id = ?;
	`, input.Name, input.System, input.Premise, campaignID)
	if err != nil {
		return Campaign{}, fmt.Errorf("update campaign: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return Campaign{}, fmt.Errorf("campaign rows affected: %w", err)
	}
	if affected == 0 {
		return Campaign{}, ErrNotFound
	}
	campaign, err := getCampaignTx(ctx, tx)
	if err != nil {
		return Campaign{}, err
	}
	return campaign, nil
}

func updateCampaignLLMSettingsTx(ctx context.Context, tx *sql.Tx, input LLMSettingsInput) (Campaign, error) {
	campaignID, err := campaignIDForContext(ctx, tx)
	if err != nil {
		return Campaign{}, err
	}
	provider := input.Provider
	if provider == "" {
		provider = LLMProviderOpenAICompatible
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE campaign
		SET
			llm_configured = 1,
			llm_provider = ?,
			llm_base_url = ?,
			llm_api_key = ?,
			llm_chat_model = ?,
			llm_structured_model = ?,
			llm_embedding_model = ?
		WHERE id = ?;
	`, provider, input.BaseURL, input.APIKey, input.Model, input.Model, "", campaignID)
	if err != nil {
		return Campaign{}, fmt.Errorf("update campaign llm settings: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return Campaign{}, fmt.Errorf("campaign llm settings rows affected: %w", err)
	}
	if affected == 0 {
		return Campaign{}, ErrNotFound
	}
	return getCampaignTx(ctx, tx)
}

func setActiveCampaignTx(ctx context.Context, tx *sql.Tx, campaignID string) (Campaign, error) {
	campaignID = strings.TrimSpace(campaignID)
	if err := validateCampaignID(campaignID); err != nil {
		return Campaign{}, err
	}
	campaign, err := getCampaignByIDTx(ctx, tx, campaignID)
	if err != nil {
		return Campaign{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO app_state (id, active_campaign_id)
		VALUES (1, ?)
		ON CONFLICT(id) DO UPDATE SET active_campaign_id = excluded.active_campaign_id;
	`, campaignID); err != nil {
		return Campaign{}, fmt.Errorf("set active campaign: %w", err)
	}
	return campaign, nil
}

func setActiveSessionTx(ctx context.Context, tx *sql.Tx, sessionID int64) (Campaign, error) {
	campaignID, err := campaignIDForContext(ctx, tx)
	if err != nil {
		return Campaign{}, err
	}
	if sessionID == 0 {
		return Campaign{}, fmt.Errorf("session id is required")
	}
	if err := ensureSession(ctx, tx, sessionID); err != nil {
		return Campaign{}, fmt.Errorf("session id: %w", err)
	}
	var archivedAt sql.NullString
	if err := tx.QueryRowContext(ctx, `
		SELECT archived_at
		FROM entities
		WHERE id = ? AND campaign_id = ?;
	`, sessionID, campaignID).Scan(&archivedAt); err != nil {
		return Campaign{}, rowNotFound(fmt.Errorf("load active session candidate: %w", err))
	}
	if archivedAt.Valid {
		return Campaign{}, fmt.Errorf("archived sessions cannot be active")
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE campaign
		SET active_session_id = ?
		WHERE id = ?;
	`, sessionID, campaignID)
	if err != nil {
		return Campaign{}, fmt.Errorf("set active session: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return Campaign{}, fmt.Errorf("active session rows affected: %w", err)
	}
	if affected == 0 {
		return Campaign{}, ErrNotFound
	}
	return getCampaignTx(ctx, tx)
}

func archiveEntityTx(ctx context.Context, tx *sql.Tx, id int64, sessionID int64) error {
	campaignID, err := campaignIDForContext(ctx, tx)
	if err != nil {
		return err
	}
	if id == 0 {
		return fmt.Errorf("entity id is required")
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
	activeID, err := activeSessionIDTx(ctx, tx)
	if err != nil {
		return fmt.Errorf("active session id: %w", err)
	}
	if id == activeID {
		return fmt.Errorf("active session cannot be archived")
	}

	now := nowString()
	result, err := tx.ExecContext(ctx, `
		UPDATE entities
		SET
			archived_at = ?,
			archived_in_session_id = ?,
			updated_at = ?,
			last_modified_in_session_id = ?
		WHERE id = ? AND campaign_id = ? AND archived_at IS NULL;
	`, now, sessionID, now, sessionID, id, campaignID)
	if err != nil {
		return fmt.Errorf("archive entity %d: %w", id, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read archived entity count: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}

	return insertEntityLifecycleTx(ctx, tx, id, sessionID, EntityLifecycleArchived, now)
}

func restoreEntityTx(ctx context.Context, tx *sql.Tx, id int64, sessionID int64) error {
	campaignID, err := campaignIDForContext(ctx, tx)
	if err != nil {
		return err
	}
	if id == 0 {
		return fmt.Errorf("entity id is required")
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
		UPDATE entities
		SET
			archived_at = NULL,
			archived_in_session_id = NULL,
			updated_at = ?,
			last_modified_in_session_id = ?
		WHERE id = ? AND campaign_id = ? AND archived_at IS NOT NULL;
	`, now, sessionID, id, campaignID)
	if err != nil {
		return fmt.Errorf("restore entity %d: %w", id, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read restored entity count: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}

	return insertEntityLifecycleTx(ctx, tx, id, sessionID, EntityLifecycleRestored, now)
}

func updateEntityTx(ctx context.Context, tx *sql.Tx, effective schemaForValidation, id int64, input EntityUpdateInput) (Entity, error) {
	campaignID, err := campaignIDForContext(ctx, tx)
	if err != nil {
		return Entity{}, err
	}
	if id == 0 {
		return Entity{}, fmt.Errorf("entity id is required")
	}
	if strings.TrimSpace(input.Name) == "" {
		return Entity{}, fmt.Errorf("entity name is required")
	}
	if input.ModifiedInSessionID == 0 {
		activeID, err := activeSessionIDTx(ctx, tx)
		if err != nil {
			return Entity{}, fmt.Errorf("active session id: %w", err)
		}
		input.ModifiedInSessionID = activeID
	}
	content, err := normalizedJSON(input.Content)
	if err != nil {
		return Entity{}, fmt.Errorf("entity content: %w", err)
	}
	if err := ensureSession(ctx, tx, input.ModifiedInSessionID); err != nil {
		return Entity{}, fmt.Errorf("modified_in_session_id: %w", err)
	}
	if input.CurrentLocationID != nil {
		if err := ensureEntityExists(ctx, tx, *input.CurrentLocationID); err != nil {
			return Entity{}, fmt.Errorf("current_location_id: %w", err)
		}
	}
	if input.ParentID != nil {
		if err := ensureEntityExists(ctx, tx, *input.ParentID); err != nil {
			return Entity{}, fmt.Errorf("parent_id: %w", err)
		}
	}

	var oldContent string
	var entityTypeValue string
	if err := tx.QueryRowContext(ctx, `SELECT type, content FROM entities WHERE id = ? AND campaign_id = ?;`, id, campaignID).Scan(&entityTypeValue, &oldContent); err != nil {
		return Entity{}, rowNotFound(fmt.Errorf("load existing entity content: %w", err))
	}
	if err := validateEntityStatus(effective, EntityType(entityTypeValue), input.Status); err != nil {
		return Entity{}, err
	}

	result, err := tx.ExecContext(ctx, `
		UPDATE entities
		SET
			name = ?,
			name_known = ?,
			status = ?,
			current_location_id = ?,
			parent_id = ?,
			content = ?,
			updated_at = ?,
			last_modified_in_session_id = ?
		WHERE id = ? AND campaign_id = ?;
	`, input.Name, boolInt(input.NameKnown), nullableString(input.Status), nullableInt(input.CurrentLocationID), nullableInt(input.ParentID), string(content), nowString(), input.ModifiedInSessionID, id, campaignID)
	if err != nil {
		return Entity{}, fmt.Errorf("update entity %d: %w", id, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return Entity{}, fmt.Errorf("read updated entity count: %w", err)
	}
	if affected == 0 {
		return Entity{}, ErrNotFound
	}

	if err := recordEntityClaimsTx(ctx, tx, id, input.ModifiedInSessionID, json.RawMessage(oldContent), content); err != nil {
		return Entity{}, err
	}
	entity, err := scanEntity(tx.QueryRowContext(ctx, entitySelectSQL+` WHERE id = ? AND campaign_id = ?;`, id, campaignID))
	if err != nil {
		return Entity{}, fmt.Errorf("read updated entity: %w", err)
	}
	if err := indexEntitySearchTx(ctx, tx, entity); err != nil {
		return Entity{}, err
	}
	if _, err := rebuildBacklinksTx(ctx, tx); err != nil {
		return Entity{}, err
	}
	return entity, nil
}

func createEntityTx(ctx context.Context, tx *sql.Tx, effective schemaForValidation, input EntityInput) (Entity, error) {
	campaignID, err := campaignIDForContext(ctx, tx)
	if err != nil {
		return Entity{}, err
	}
	if input.Type == "" {
		return Entity{}, fmt.Errorf("entity type is required")
	}
	if strings.TrimSpace(input.Name) == "" {
		return Entity{}, fmt.Errorf("entity name is required")
	}
	if input.Type == EntityTypeSession && input.Status == nil {
		input.Status = stringPtr(SessionStatusDraft)
	}
	if err := validateEntityStatus(effective, input.Type, input.Status); err != nil {
		return Entity{}, err
	}
	content, err := normalizedJSON(input.Content)
	if err != nil {
		return Entity{}, fmt.Errorf("entity content: %w", err)
	}
	nameKnown := true
	if input.NameKnown != nil {
		nameKnown = *input.NameKnown
	}

	now := nowString()
	createdInSessionID := input.CreatedInSessionID
	lastModifiedInSessionID := input.LastModifiedInSessionID
	if lastModifiedInSessionID == 0 {
		lastModifiedInSessionID = createdInSessionID
	}

	var id int64
	if input.Type == EntityTypeSession && createdInSessionID == 0 {
		id, err = nextEntityID(ctx, tx)
		if err != nil {
			return Entity{}, err
		}
		createdInSessionID = id
		lastModifiedInSessionID = id
	} else {
		if createdInSessionID == 0 {
			activeID, err := activeSessionIDTx(ctx, tx)
			if err != nil {
				return Entity{}, fmt.Errorf("active session id: %w", err)
			}
			createdInSessionID = activeID
			lastModifiedInSessionID = activeID
		}
		if err := ensureSession(ctx, tx, createdInSessionID); err != nil {
			return Entity{}, fmt.Errorf("created_in_session_id: %w", err)
		}
		if err := ensureSession(ctx, tx, lastModifiedInSessionID); err != nil {
			return Entity{}, fmt.Errorf("last_modified_in_session_id: %w", err)
		}
	}
	if input.CurrentLocationID != nil {
		if err := ensureEntityExists(ctx, tx, *input.CurrentLocationID); err != nil {
			return Entity{}, fmt.Errorf("current_location_id: %w", err)
		}
	}
	if input.ParentID != nil {
		if err := ensureEntityExists(ctx, tx, *input.ParentID); err != nil {
			return Entity{}, fmt.Errorf("parent_id: %w", err)
		}
	}

	if id == 0 {
		result, err := tx.ExecContext(ctx, `
			INSERT INTO entities (
				campaign_id, type, name, name_known, status, current_location_id, parent_id, content,
				created_at, updated_at, created_in_session_id, last_modified_in_session_id
			)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);
		`, campaignID, input.Type, input.Name, boolInt(nameKnown), nullableString(input.Status), nullableInt(input.CurrentLocationID), nullableInt(input.ParentID), string(content), now, now, createdInSessionID, lastModifiedInSessionID)
		if err != nil {
			return Entity{}, fmt.Errorf("insert entity: %w", err)
		}
		id, err = result.LastInsertId()
		if err != nil {
			return Entity{}, fmt.Errorf("read entity id: %w", err)
		}
	} else {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO entities (
				id, campaign_id, type, name, name_known, status, current_location_id, parent_id, content,
				created_at, updated_at, created_in_session_id, last_modified_in_session_id
			)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);
		`, id, campaignID, input.Type, input.Name, boolInt(nameKnown), nullableString(input.Status), nullableInt(input.CurrentLocationID), nullableInt(input.ParentID), string(content), now, now, createdInSessionID, lastModifiedInSessionID); err != nil {
			return Entity{}, fmt.Errorf("insert session entity: %w", err)
		}
	}

	if err := insertEntityLifecycleTx(ctx, tx, id, createdInSessionID, EntityLifecycleCreated, now); err != nil {
		return Entity{}, err
	}
	if err := recordEntityClaimsTx(ctx, tx, id, createdInSessionID, nil, content); err != nil {
		return Entity{}, err
	}
	entity, err := scanEntity(tx.QueryRowContext(ctx, entitySelectSQL+` WHERE id = ? AND campaign_id = ?;`, id, campaignID))
	if err != nil {
		return Entity{}, fmt.Errorf("read inserted entity: %w", err)
	}
	if err := indexEntitySearchTx(ctx, tx, entity); err != nil {
		return Entity{}, err
	}
	if _, err := rebuildBacklinksTx(ctx, tx); err != nil {
		return Entity{}, err
	}
	return entity, nil
}

const entitySelectSQL = `
SELECT
	id, type, name, name_known, status, current_location_id, parent_id, content,
	created_at, updated_at, archived_at, archived_in_session_id, created_in_session_id, last_modified_in_session_id
FROM entities`

const campaignSelectSQL = `
SELECT
	id, name, system, premise, schema_version, image_hash, share_token, active_session_id,
	llm_configured, llm_provider, llm_base_url, llm_api_key, llm_chat_model, llm_structured_model, llm_embedding_model,
	created_at
FROM campaign`

func scanCampaign(row scanner) (Campaign, error) {
	var campaign Campaign
	var premise sql.NullString
	var imageHash sql.NullString
	var shareToken string
	var activeSessionID sql.NullInt64
	var llmConfigured int
	var llmChatModel string
	var llmStructuredModel string
	var llmEmbeddingModel string
	var createdAt string
	if err := row.Scan(
		&campaign.ID,
		&campaign.Name,
		&campaign.System,
		&premise,
		&campaign.SchemaVersion,
		&imageHash,
		&shareToken,
		&activeSessionID,
		&llmConfigured,
		&campaign.LLM.Provider,
		&campaign.LLM.BaseURL,
		&campaign.LLM.APIKey,
		&llmChatModel,
		&llmStructuredModel,
		&llmEmbeddingModel,
		&createdAt,
	); err != nil {
		return Campaign{}, err
	}
	if premise.Valid {
		campaign.Premise = premise.String
	}
	if imageHash.Valid {
		campaign.ImageHash = imageHash.String
	}
	campaign.ShareToken = shareToken
	if activeSessionID.Valid {
		campaign.ActiveSessionID = activeSessionID.Int64
	}
	campaign.LLM.Configured = llmConfigured == 1
	if campaign.LLM.Provider == "" {
		campaign.LLM.Provider = LLMProviderOpenAICompatible
	}
	campaign.LLM.Model = firstNonEmpty(llmChatModel, llmStructuredModel, llmEmbeddingModel)
	parsed, err := parseTime(createdAt)
	if err != nil {
		return Campaign{}, fmt.Errorf("parse campaign created_at: %w", err)
	}
	campaign.CreatedAt = parsed
	return campaign, nil
}

func scanEntity(row scanner) (Entity, error) {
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
	); err != nil {
		return Entity{}, err
	}
	parsedCreatedAt, err := parseTime(createdAt)
	if err != nil {
		return Entity{}, fmt.Errorf("parse entity created_at: %w", err)
	}
	parsedUpdatedAt, err := parseTime(updatedAt)
	if err != nil {
		return Entity{}, fmt.Errorf("parse entity updated_at: %w", err)
	}
	parsedArchivedAt, err := parseNullableTime(archivedAt)
	if err != nil {
		return Entity{}, fmt.Errorf("parse entity archived_at: %w", err)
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
	return entity, nil
}

func nextEntityID(ctx context.Context, tx *sql.Tx) (int64, error) {
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(id), 0) + 1 FROM entities;`).Scan(&id); err != nil {
		return 0, fmt.Errorf("allocate entity id: %w", err)
	}
	return id, nil
}

func ensureSession(ctx context.Context, tx *sql.Tx, id int64) error {
	campaignID, err := campaignIDForContext(ctx, tx)
	if err != nil {
		return err
	}
	var entityType string
	err = tx.QueryRowContext(ctx, `SELECT type FROM entities WHERE id = ? AND campaign_id = ?;`, id, campaignID).Scan(&entityType)
	if err != nil {
		return rowNotFound(err)
	}
	if EntityType(entityType) != EntityTypeSession {
		return fmt.Errorf("entity %d is %q, not %q", id, entityType, EntityTypeSession)
	}
	return nil
}

func activeSessionIDTx(ctx context.Context, q queryer) (int64, error) {
	campaignID, err := campaignIDForContext(ctx, q)
	if err != nil {
		return 0, err
	}
	var sessionID sql.NullInt64
	if err := q.QueryRowContext(ctx, `
		SELECT active_session_id
		FROM campaign
		WHERE id = ?;
	`, campaignID).Scan(&sessionID); err != nil {
		return 0, rowNotFound(fmt.Errorf("load active session: %w", err))
	}
	if !sessionID.Valid || sessionID.Int64 == 0 {
		return 0, fmt.Errorf("campaign has no active session")
	}
	return sessionID.Int64, nil
}

func campaignIDForContext(ctx context.Context, q queryer) (string, error) {
	if campaignID, ok := campaignIDFromContext(ctx); ok {
		return campaignID, nil
	}
	return activeCampaignIDTx(ctx, q)
}

func activeCampaignIDTx(ctx context.Context, q queryer) (string, error) {
	var campaignID sql.NullString
	if err := q.QueryRowContext(ctx, `
		SELECT active_campaign_id
		FROM app_state
		WHERE id = 1;
	`).Scan(&campaignID); err != nil {
		return "", rowNotFound(fmt.Errorf("load active campaign: %w", err))
	}
	if !campaignID.Valid || strings.TrimSpace(campaignID.String) == "" {
		return "", ErrNotFound
	}
	return campaignID.String, nil
}

type scanner interface {
	Scan(dest ...any) error
}

type queryer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func normalizedJSON(value json.RawMessage) (json.RawMessage, error) {
	if len(value) == 0 {
		return json.RawMessage(`{}`), nil
	}
	if !json.Valid(value) {
		return nil, fmt.Errorf("invalid JSON")
	}
	return value, nil
}

func nullableString(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func stringPtr(value string) *string {
	return &value
}

func nullableInt(value *int64) any {
	if value == nil {
		return nil
	}
	return *value
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func insertEntityLifecycleTx(ctx context.Context, tx *sql.Tx, entityID int64, sessionID int64, eventType EntityLifecycleEventType, occurredAt string) error {
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO entity_lifecycle (entity_id, session_id, event_type, occurred_at)
		VALUES (?, ?, ?, ?);
	`, entityID, sessionID, eventType, occurredAt); err != nil {
		return fmt.Errorf("insert entity lifecycle: %w", err)
	}
	return nil
}
