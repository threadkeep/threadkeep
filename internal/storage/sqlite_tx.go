package storage

import (
	"context"
	"database/sql"
	"fmt"
)

type SQLiteTx struct {
	tx     *sql.Tx
	schema schemaForValidation
}

var _ Tx = (*SQLiteTx)(nil)

func (s *SQLite) WithTx(ctx context.Context, fn func(Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback()

	if err := fn(&SQLiteTx{tx: tx, schema: s.schema}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}

func (t *SQLiteTx) CreateCampaign(ctx context.Context, input CampaignInput) (Campaign, error) {
	return createCampaignTx(ctx, t.tx, t.schema, input)
}

func (t *SQLiteTx) GetCampaign(ctx context.Context) (Campaign, error) {
	return getCampaignTx(ctx, t.tx)
}

func (t *SQLiteTx) GetCampaignByShareToken(ctx context.Context, token string) (Campaign, error) {
	return getCampaignByShareTokenTx(ctx, t.tx, token)
}

func (t *SQLiteTx) ListCampaigns(ctx context.Context) ([]Campaign, error) {
	return listCampaignsTx(ctx, t.tx)
}

func (t *SQLiteTx) UpdateCampaign(ctx context.Context, input CampaignUpdateInput) (Campaign, error) {
	return updateCampaignTx(ctx, t.tx, input)
}

func (t *SQLiteTx) UpdateCampaignLLMSettings(ctx context.Context, input LLMSettingsInput) (Campaign, error) {
	return updateCampaignLLMSettingsTx(ctx, t.tx, input)
}

func (t *SQLiteTx) SetActiveCampaign(ctx context.Context, campaignID string) (Campaign, error) {
	return setActiveCampaignTx(ctx, t.tx, campaignID)
}

func (t *SQLiteTx) SetActiveSession(ctx context.Context, sessionID int64) (Campaign, error) {
	return setActiveSessionTx(ctx, t.tx, sessionID)
}

func (t *SQLiteTx) CreateIngestRun(ctx context.Context, input IngestRunInput) (IngestRun, error) {
	return createIngestRunTx(ctx, t.tx, input)
}

func (t *SQLiteTx) GetIngestRun(ctx context.Context, id int64) (IngestRun, error) {
	return getIngestRunTx(ctx, t.tx, id)
}

func (t *SQLiteTx) ListIngestRuns(ctx context.Context, filter IngestRunFilter) ([]IngestRun, error) {
	return listIngestRunsTx(ctx, t.tx, filter)
}

func (t *SQLiteTx) UpdateIngestRunStatus(ctx context.Context, id int64, input IngestRunStatusInput) (IngestRun, error) {
	return updateIngestRunStatusTx(ctx, t.tx, id, input)
}

func (t *SQLiteTx) UpdateIngestRunResult(ctx context.Context, id int64, input IngestRunResultInput) (IngestRun, error) {
	return updateIngestRunResultTx(ctx, t.tx, id, input)
}

func (t *SQLiteTx) CreateEntity(ctx context.Context, input EntityInput) (Entity, error) {
	return createEntityTx(ctx, t.tx, t.schema, input)
}

func (t *SQLiteTx) GetEntity(ctx context.Context, id int64) (Entity, error) {
	return getEntityTx(ctx, t.tx, id)
}

func (t *SQLiteTx) ListEntities(ctx context.Context, filter EntityFilter) ([]Entity, error) {
	return listEntitiesTx(ctx, t.tx, filter)
}

func (t *SQLiteTx) UpdateEntity(ctx context.Context, id int64, input EntityUpdateInput) (Entity, error) {
	return updateEntityTx(ctx, t.tx, t.schema, id, input)
}

func (t *SQLiteTx) ArchiveEntity(ctx context.Context, id int64, sessionID int64) error {
	return archiveEntityTx(ctx, t.tx, id, sessionID)
}

func (t *SQLiteTx) RestoreEntity(ctx context.Context, id int64, sessionID int64) error {
	return restoreEntityTx(ctx, t.tx, id, sessionID)
}

func (t *SQLiteTx) CreateRelationship(ctx context.Context, input RelationshipInput) (Relationship, error) {
	return createRelationshipTx(ctx, t.tx, input)
}

func (t *SQLiteTx) UpdateRelationship(ctx context.Context, id int64, input RelationshipUpdateInput) (Relationship, error) {
	return updateRelationshipTx(ctx, t.tx, id, input)
}

func (t *SQLiteTx) DeprecateRelationship(ctx context.Context, id int64, sessionID int64) error {
	return deprecateRelationshipTx(ctx, t.tx, id, sessionID)
}

func (t *SQLiteTx) CreateKnowledgeFact(ctx context.Context, input KnowledgeFactInput) (KnowledgeFact, error) {
	return createKnowledgeFactTx(ctx, t.tx, input)
}

func (t *SQLiteTx) UpdateKnowledgeFact(ctx context.Context, id int64, input KnowledgeFactUpdateInput) (KnowledgeFact, error) {
	return updateKnowledgeFactTx(ctx, t.tx, id, input)
}

func (t *SQLiteTx) DeprecateKnowledgeFact(ctx context.Context, id int64, sessionID int64) error {
	return deprecateKnowledgeFactTx(ctx, t.tx, id, sessionID)
}

func (t *SQLiteTx) AttachEntityImage(ctx context.Context, entityID int64, sessionID int64, input AttachmentInput) (Attachment, string, error) {
	return attachEntityImageTx(ctx, t.tx, entityID, sessionID, input)
}

func (t *SQLiteTx) GetEntityImage(ctx context.Context, entityID int64) (Attachment, error) {
	return getEntityImageTx(ctx, t.tx, entityID)
}

func (t *SQLiteTx) RemoveEntityImage(ctx context.Context, entityID int64, sessionID int64) (string, error) {
	return removeEntityImageTx(ctx, t.tx, entityID, sessionID)
}

func (t *SQLiteTx) SetCampaignImage(ctx context.Context, hash string) (string, error) {
	return setCampaignImageTx(ctx, t.tx, hash)
}

func (t *SQLiteTx) IsHashReferenced(ctx context.Context, hash string) (bool, error) {
	return isHashReferencedTx(ctx, t.tx, hash)
}
