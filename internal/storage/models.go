package storage

import (
	"encoding/json"
	"errors"
	"time"
)

var ErrNotFound = errors.New("not found")

type EntityType string

const (
	EntityTypeNPC         EntityType = "npc"
	EntityTypePC          EntityType = "pc"
	EntityTypeLocation    EntityType = "location"
	EntityTypeFaction     EntityType = "faction"
	EntityTypeItem        EntityType = "item"
	EntityTypePlotThread  EntityType = "plot_thread"
	EntityTypeSession     EntityType = "session"
	EntityTypeLoreConcept EntityType = "lore_concept"
)

const (
	SessionStatusDraft        = "draft"
	SessionStatusProcessing   = "processing"
	SessionStatusReviewFailed = "review_failed"
	SessionStatusReview       = "review"
	SessionStatusCompleted    = "completed"
)

type Visibility string

const (
	VisibilityDMOnly Visibility = "dm_only"
	VisibilityPublic Visibility = "public"
)

type Confidence string

const (
	ConfidenceEstablished  Confidence = "established"
	ConfidenceHypothesized Confidence = "hypothesized"
	ConfidenceSuspected    Confidence = "suspected"
	ConfidenceSpeculative  Confidence = "speculative"
)

type ProvenanceEventType string

const (
	ProvenanceEstablished ProvenanceEventType = "established"
	ProvenanceModified    ProvenanceEventType = "modified"
	ProvenanceDeprecated  ProvenanceEventType = "deprecated"
)

type EntityLifecycleEventType string

const (
	EntityLifecycleCreated  EntityLifecycleEventType = "created"
	EntityLifecycleArchived EntityLifecycleEventType = "archived"
	EntityLifecycleRestored EntityLifecycleEventType = "restored"
)

type ClaimProvenance struct {
	ID         int64
	EntityID   int64
	SectionID  string
	ClaimPath  string
	ClaimHash  string
	SessionID  int64
	EventType  ProvenanceEventType
	OccurredAt time.Time
}

type ClaimProvenanceFilter struct {
	EntityID  int64
	SessionID int64
	EventType ProvenanceEventType
}

type RelationshipProvenance struct {
	ID             int64
	RelationshipID int64
	SessionID      int64
	EventType      ProvenanceEventType
	OccurredAt     time.Time
}

type RelationshipProvenanceFilter struct {
	RelationshipID int64
	SessionID      int64
	EventType      ProvenanceEventType
}

type EntityLifecycleEvent struct {
	ID         int64
	EntityID   int64
	SessionID  int64
	EventType  EntityLifecycleEventType
	OccurredAt time.Time
}

type EntityLifecycleFilter struct {
	EntityID  int64
	SessionID int64
	EventType EntityLifecycleEventType
}

type Campaign struct {
	ID              string
	Name            string
	System          string
	Premise         string
	SchemaVersion   int
	ImageHash       string
	ShareToken      string
	ActiveSessionID int64
	LLM             LLMSettings
	CreatedAt       time.Time
}

type LLMSettings struct {
	Configured bool
	Provider   string
	BaseURL    string
	APIKey     string
	Model      string
}

const LLMProviderOpenAICompatible = "openai_compatible"

type IngestRunStatus string

const (
	IngestRunStatusInProgress IngestRunStatus = "in_progress"
	IngestRunStatusCompleted  IngestRunStatus = "completed"
	IngestRunStatusCanceled   IngestRunStatus = "canceled"
	IngestRunStatusFailed     IngestRunStatus = "failed"
)

const (
	IngestStageMentionExtraction = "mention_extraction"
	IngestStageContextAssembly   = "context_assembly"
	IngestStageDiffProposal      = "diff_proposal"
	IngestStageContinuityCheck   = "continuity_check"
	IngestStageSessionRecap      = "session_recap"
	IngestStageReadyForReview    = "ready_for_review"
	IngestStageApplied           = "applied"
	IngestStageReviewed          = "reviewed"
)

type IngestUsage struct {
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
	Requests         int
}

type IngestRun struct {
	ID               int64
	SessionID        int64
	Status           IngestRunStatus
	CurrentStage     string
	RawInput         string
	MentionOutput    json.RawMessage
	ResolutionOutput json.RawMessage
	ContextOutput    json.RawMessage
	ProposalOutput   json.RawMessage
	ContinuityOutput json.RawMessage
	RecapOutput      json.RawMessage
	ReviewState      json.RawMessage
	LLMModel         string
	Usage            IngestUsage
	ErrorMessage     string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

type IngestRunInput struct {
	SessionID        int64
	Status           IngestRunStatus
	CurrentStage     string
	RawInput         string
	MentionOutput    json.RawMessage
	ResolutionOutput json.RawMessage
	ContextOutput    json.RawMessage
	ProposalOutput   json.RawMessage
	ContinuityOutput json.RawMessage
	RecapOutput      json.RawMessage
	ReviewState      json.RawMessage
	LLMModel         string
	Usage            IngestUsage
	ErrorMessage     string
}

type IngestRunStatusInput struct {
	Status       IngestRunStatus
	CurrentStage string
	ErrorMessage string
}

type IngestRunResultInput struct {
	Status           IngestRunStatus
	CurrentStage     string
	MentionOutput    json.RawMessage
	ResolutionOutput json.RawMessage
	ContextOutput    json.RawMessage
	ProposalOutput   json.RawMessage
	ContinuityOutput json.RawMessage
	RecapOutput      json.RawMessage
	ReviewState      json.RawMessage
	LLMModel         string
	Usage            IngestUsage
	ErrorMessage     string
}

type IngestRunFilter struct {
	SessionID int64
	Limit     int
}

type AttachmentKind string

const (
	AttachmentKindPrimaryImage AttachmentKind = "primary_image"
)

type Attachment struct {
	ID          int64
	EntityID    int64
	Kind        AttachmentKind
	Hash        string
	ContentType string
	SizeBytes   int64
	CreatedAt   time.Time
}

type AttachmentInput struct {
	Hash        string
	ContentType string
	SizeBytes   int64
}

type AttachmentFilter struct {
	EntityID int64
	Kind     AttachmentKind
}

type EntityBacklink struct {
	ID               int64
	SourceEntityID   int64
	TargetEntityID   int64
	SourceEntityType EntityType
	SourceEntityName string
	SourceArchivedAt *time.Time
	TargetText       string
	CreatedAt        time.Time
}

type BacklinkFilter struct {
	SourceEntityID  int64
	TargetEntityID  int64
	IncludeArchived bool
}

type SearchInput struct {
	Query           string
	Type            EntityType
	IncludeArchived bool
	Limit           int
}

type SearchResult struct {
	Entity  Entity
	Snippet string
	Rank    float64
}

type CampaignInput struct {
	ID            string
	Name          string
	System        string
	Premise       string
	SchemaVersion int
	ShareToken    string
	Activate      bool
}

type CampaignUpdateInput struct {
	Name    string
	System  string
	Premise string
}

type LLMSettingsInput struct {
	Provider string
	BaseURL  string
	APIKey   string
	Model    string
}

type Entity struct {
	ID                      int64
	Type                    EntityType
	Name                    string
	NameKnown               bool
	Status                  *string
	CurrentLocationID       *int64
	ParentID                *int64
	Content                 json.RawMessage
	CreatedAt               time.Time
	UpdatedAt               time.Time
	ArchivedAt              *time.Time
	ArchivedInSessionID     *int64
	CreatedInSessionID      int64
	LastModifiedInSessionID int64
}

type EntityInput struct {
	Type                    EntityType
	Name                    string
	NameKnown               *bool
	Status                  *string
	CurrentLocationID       *int64
	ParentID                *int64
	Content                 json.RawMessage
	CreatedInSessionID      int64
	LastModifiedInSessionID int64
}

type EntityUpdateInput struct {
	Name                string
	NameKnown           bool
	Status              *string
	CurrentLocationID   *int64
	ParentID            *int64
	Content             json.RawMessage
	ModifiedInSessionID int64
}

type EntityFilter struct {
	Type            EntityType
	IncludeArchived bool
	ArchivedOnly    bool
}

type Relationship struct {
	ID                      int64
	FromID                  int64
	ToID                    int64
	Type                    string
	Qualifier               json.RawMessage
	Confidence              Confidence
	Visibility              Visibility
	CreatedAt               time.Time
	UpdatedAt               time.Time
	DeprecatedAt            *time.Time
	CreatedInSessionID      int64
	LastModifiedInSessionID int64
}

type RelationshipInput struct {
	FromID                  int64
	ToID                    int64
	Type                    string
	Qualifier               json.RawMessage
	Confidence              Confidence
	Visibility              Visibility
	CreatedInSessionID      int64
	LastModifiedInSessionID int64
}

type RelationshipUpdateInput struct {
	FromID              int64
	ToID                int64
	Type                string
	Qualifier           json.RawMessage
	Confidence          Confidence
	Visibility          Visibility
	ModifiedInSessionID int64
}

type RelationshipFilter struct {
	EntityID          int64
	FromID            int64
	ToID              int64
	Type              string
	IncludeDeprecated bool
}

type KnowledgeFact struct {
	ID                      int64
	HolderID                int64
	RelatedEntityID         *int64
	Fact                    string
	EvidenceStrength        string
	SharedWithParty         bool
	Confidence              Confidence
	CreatedAt               time.Time
	UpdatedAt               time.Time
	DeprecatedAt            *time.Time
	CreatedInSessionID      int64
	LastModifiedInSessionID int64
}

type KnowledgeFactInput struct {
	HolderID                int64
	RelatedEntityID         *int64
	Fact                    string
	EvidenceStrength        string
	SharedWithParty         bool
	Confidence              Confidence
	CreatedInSessionID      int64
	LastModifiedInSessionID int64
}

type KnowledgeFactUpdateInput struct {
	HolderID            int64
	RelatedEntityID     *int64
	Fact                string
	EvidenceStrength    string
	SharedWithParty     bool
	Confidence          Confidence
	ModifiedInSessionID int64
}

type KnowledgeFactFilter struct {
	HolderID          int64
	RelatedEntityID   int64
	IncludeDeprecated bool
}
