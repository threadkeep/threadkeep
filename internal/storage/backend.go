package storage

import "context"

// Backend is the storage boundary used by application code.
// Concrete implementations can expose extra diagnostics, but callers should
// keep core behavior behind this interface.
type Backend interface {
	Close() error
	Ping(context.Context) error
	Migrate(context.Context) error
	WithTx(context.Context, func(Tx) error) error
	CreateCampaign(context.Context, CampaignInput) (Campaign, error)
	GetCampaign(context.Context) (Campaign, error)
	GetCampaignByShareToken(context.Context, string) (Campaign, error)
	ListCampaigns(context.Context) ([]Campaign, error)
	UpdateCampaign(context.Context, CampaignUpdateInput) (Campaign, error)
	UpdateCampaignLLMSettings(context.Context, LLMSettingsInput) (Campaign, error)
	SetCampaignShareToken(context.Context, string) (Campaign, error)
	SetActiveCampaign(context.Context, string) (Campaign, error)
	SetActiveSession(context.Context, int64) (Campaign, error)
	CreateIngestRun(context.Context, IngestRunInput) (IngestRun, error)
	GetIngestRun(context.Context, int64) (IngestRun, error)
	ListIngestRuns(context.Context, IngestRunFilter) ([]IngestRun, error)
	UpdateIngestRunStatus(context.Context, int64, IngestRunStatusInput) (IngestRun, error)
	UpdateIngestRunResult(context.Context, int64, IngestRunResultInput) (IngestRun, error)
	CreateEntity(context.Context, EntityInput) (Entity, error)
	GetEntity(context.Context, int64) (Entity, error)
	ListEntities(context.Context, EntityFilter) ([]Entity, error)
	UpdateEntity(context.Context, int64, EntityUpdateInput) (Entity, error)
	ArchiveEntity(context.Context, int64, int64) error
	RestoreEntity(context.Context, int64, int64) error
	CreateRelationship(context.Context, RelationshipInput) (Relationship, error)
	GetRelationship(context.Context, int64) (Relationship, error)
	ListRelationships(context.Context, RelationshipFilter) ([]Relationship, error)
	UpdateRelationship(context.Context, int64, RelationshipUpdateInput) (Relationship, error)
	DeprecateRelationship(context.Context, int64, int64) error
	CreateKnowledgeFact(context.Context, KnowledgeFactInput) (KnowledgeFact, error)
	GetKnowledgeFact(context.Context, int64) (KnowledgeFact, error)
	ListKnowledgeFacts(context.Context, KnowledgeFactFilter) ([]KnowledgeFact, error)
	UpdateKnowledgeFact(context.Context, int64, KnowledgeFactUpdateInput) (KnowledgeFact, error)
	DeprecateKnowledgeFact(context.Context, int64, int64) error
	ListClaimProvenance(context.Context, ClaimProvenanceFilter) ([]ClaimProvenance, error)
	ListRelationshipProvenance(context.Context, RelationshipProvenanceFilter) ([]RelationshipProvenance, error)
	ListEntityLifecycle(context.Context, EntityLifecycleFilter) ([]EntityLifecycleEvent, error)
	AttachEntityImage(context.Context, int64, int64, AttachmentInput) (Attachment, string, error)
	GetEntityImage(context.Context, int64) (Attachment, error)
	ListAttachments(context.Context, AttachmentFilter) ([]Attachment, error)
	RemoveEntityImage(context.Context, int64, int64) (string, error)
	SetCampaignImage(context.Context, string) (string, error)
	IsHashReferenced(context.Context, string) (bool, error)
	ListBacklinks(context.Context, BacklinkFilter) ([]EntityBacklink, error)
	RebuildBacklinks(context.Context) (int, error)
	SearchEntities(context.Context, SearchInput) ([]SearchResult, error)
	RebuildSearchIndex(context.Context) (int, error)
}

type Tx interface {
	CreateCampaign(context.Context, CampaignInput) (Campaign, error)
	GetCampaign(context.Context) (Campaign, error)
	GetCampaignByShareToken(context.Context, string) (Campaign, error)
	ListCampaigns(context.Context) ([]Campaign, error)
	UpdateCampaign(context.Context, CampaignUpdateInput) (Campaign, error)
	UpdateCampaignLLMSettings(context.Context, LLMSettingsInput) (Campaign, error)
	SetActiveCampaign(context.Context, string) (Campaign, error)
	SetActiveSession(context.Context, int64) (Campaign, error)
	CreateIngestRun(context.Context, IngestRunInput) (IngestRun, error)
	GetIngestRun(context.Context, int64) (IngestRun, error)
	ListIngestRuns(context.Context, IngestRunFilter) ([]IngestRun, error)
	UpdateIngestRunStatus(context.Context, int64, IngestRunStatusInput) (IngestRun, error)
	UpdateIngestRunResult(context.Context, int64, IngestRunResultInput) (IngestRun, error)
	CreateEntity(context.Context, EntityInput) (Entity, error)
	GetEntity(context.Context, int64) (Entity, error)
	ListEntities(context.Context, EntityFilter) ([]Entity, error)
	UpdateEntity(context.Context, int64, EntityUpdateInput) (Entity, error)
	ArchiveEntity(context.Context, int64, int64) error
	RestoreEntity(context.Context, int64, int64) error
	CreateRelationship(context.Context, RelationshipInput) (Relationship, error)
	UpdateRelationship(context.Context, int64, RelationshipUpdateInput) (Relationship, error)
	DeprecateRelationship(context.Context, int64, int64) error
	CreateKnowledgeFact(context.Context, KnowledgeFactInput) (KnowledgeFact, error)
	UpdateKnowledgeFact(context.Context, int64, KnowledgeFactUpdateInput) (KnowledgeFact, error)
	DeprecateKnowledgeFact(context.Context, int64, int64) error
	AttachEntityImage(context.Context, int64, int64, AttachmentInput) (Attachment, string, error)
	GetEntityImage(context.Context, int64) (Attachment, error)
	RemoveEntityImage(context.Context, int64, int64) (string, error)
	SetCampaignImage(context.Context, string) (string, error)
	IsHashReferenced(context.Context, string) (bool, error)
}
