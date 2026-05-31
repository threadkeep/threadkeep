package web

import (
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	schemapkg "github.com/threadkeep/threadkeep/internal/schema"
	"github.com/threadkeep/threadkeep/internal/storage"
)

type PageData struct {
	Title         string
	CreateLinks   []CreateLink
	SearchQuery   string
	ActiveSession ActiveSessionView
	PreviewJSON   string
	PublicView    bool
	ShareBasePath string
}

type CreateLink struct {
	TypeID string
	Label  string
}

type ActiveSessionView struct {
	ID           int64
	Label        string
	Status       string
	BadgeText    string
	BadgeClass   string
	IsProcessing bool
	URL          string
}

func (d PageData) HomePath() string {
	if d.ShareBasePath != "" {
		return d.ShareBasePath
	}
	return "/"
}

func (d PageData) SearchPath() string {
	return d.withShareBase("/search")
}

func (d PageData) SettingsPath() string {
	return d.withShareBase("/settings")
}

func (d PageData) EntityIndexPath(typeID string) string {
	return d.withShareBase("/entities/" + typeID)
}

func (d PageData) EntityPath(id int64) string {
	return d.withShareBase("/entities/" + strconv.FormatInt(id, 10))
}

func (d PageData) EntityNewPath(typeID string) string {
	return "/entities/" + typeID + "/new"
}

func (d PageData) EntityEditPath(id int64) string {
	return "/entities/" + strconv.FormatInt(id, 10) + "/edit"
}

func (d PageData) EntityNotesPath(id int64) string {
	return "/entities/" + strconv.FormatInt(id, 10) + "/notes"
}

func (d PageData) EntityReviewPath(id int64) string {
	return "/entities/" + strconv.FormatInt(id, 10) + "/review"
}

func (d PageData) EntityActionPath(id int64, action string) string {
	return "/entities/" + strconv.FormatInt(id, 10) + "/" + action
}

func (d PageData) ImageURL(hash string) string {
	if hash == "" {
		return ""
	}
	return d.withShareBase("/uploads/" + hash + ".jpg")
}

func (d PageData) ThumbURL(hash string) string {
	if hash == "" {
		return ""
	}
	return d.withShareBase("/uploads/" + hash + "-thumb.jpg")
}

func (d PageData) withShareBase(path string) string {
	if d.ShareBasePath == "" {
		return path
	}
	return strings.TrimRight(d.ShareBasePath, "/") + path
}

type LoginPageData struct {
	PageData
	Next     string
	Username string
	Error    string
}

type CampaignFormPageData struct {
	PageData
	Title               string
	Action              string
	SubmitLabel         string
	CancelURL           string
	CancelLabel         string
	Values              CampaignFormValues
	ImageURL            string
	IsNew               bool
	HasExistingCampaign bool
	Error               string
}

type SettingsPageData struct {
	PageData
	Campaigns           []CampaignOption
	ActiveCampaignID    string
	SwitchCampaignError string
	ShareURL            string
	LLM                 LLMSettingsForm
	LLMError            string
}

type CampaignOption struct {
	ID     string
	Name   string
	System string
	Active bool
}

type LLMSettingsForm struct {
	Provider  string
	BaseURL   string
	Model     string
	HasAPIKey bool
}

func apiKeyPlaceholder(hasAPIKey bool) string {
	if hasAPIKey {
		return "Leave blank to keep saved key"
	}
	return "Bearer token if required"
}

type CampaignFormValues struct {
	Name    string
	System  string
	Premise string
}

func imageFieldOriginalLabel(currentURL string) string {
	if currentURL != "" {
		return "Current image"
	}
	return "No file chosen"
}

type WikiPageData struct {
	PageData
	Campaign             storage.Campaign
	PremiseHTML          string
	BannerURL            string
	Counts               []EntityTypeCount
	ActiveThreadColumns  []IndexColumn
	ActiveThreads        []IndexRow
	RecentSessionColumns []IndexColumn
	RecentSessions       []IndexRow
	RecentActivity       []ActivityItem
}

type SearchPageData struct {
	PageData
	Query           string
	IncludeArchived bool
	Searched        bool
	Results         []SearchResultView
}

type SearchResultView struct {
	URL         string
	Name        string
	TypeName    string
	Status      string
	Archived    bool
	SnippetHTML string
	ThumbURL    string
}

type EntityIndexPageData struct {
	PageData
	Campaign   storage.Campaign
	TypeID     string
	TypeName   string
	PluralName string
	CountLabel string
	Columns    []IndexColumn
	Rows       []IndexRow
	Archived   []IndexRow
}

type IndexColumn struct {
	ID    string
	Label string
}

type IndexRow struct {
	Entity   storage.Entity
	Cells    []IndexCell
	ThumbURL string
}

type IndexCell struct {
	ID    string
	HTML  string
	Muted bool
}

type EntityTypeCount struct {
	Type   storage.EntityType
	TypeID string
	Label  string
	Count  int
}

type EntityGroup struct {
	Type     storage.EntityType
	TypeID   string
	Label    string
	Entities []storage.Entity
}

type ActivityItem struct {
	Entity    storage.Entity
	Event     string
	Timestamp string
	Occurred  time.Time
}

type EntityDetailPageData struct {
	PageData
	Campaign        storage.Campaign
	Entity          storage.Entity
	Type            string
	TypeName        string
	Fields          []FieldView
	Relationships   RelationshipSectionView
	Sections        []SectionView
	BacklinkGroups  []BacklinkGroup
	ImageURL        string
	Archived        bool
	Session         SessionDetailView
	Actions         EntityActionsView
	ReviewNotice    *SessionReviewNotice
	IsActiveSession bool
	ShowBacklinks   bool
}

type EntityActionsView struct {
	Show              bool
	Entity            storage.Entity
	Session           SessionDetailView
	Archived          bool
	CanEdit           bool
	CanArchiveRestore bool
}

type SessionNotesPageData struct {
	PageData
	Campaign storage.Campaign
	Entity   storage.Entity
	Session  SessionDetailView
	Actions  EntityActionsView
	Error    string
}

type SessionReviewPageData struct {
	PageData
	Campaign                storage.Campaign
	Entity                  storage.Entity
	Session                 SessionDetailView
	Actions                 EntityActionsView
	Error                   string
	StartAction             string
	StartLabel              string
	CanStart                bool
	AutoRefresh             bool
	LatestMentionExtraction *MentionExtractionView
}

type MentionExtractionView struct {
	RunID                  int64
	CreatedAt              string
	Status                 string
	StatusLabel            string
	StageLabel             string
	Model                  string
	Usage                  string
	ErrorMessage           string
	IsRunning              bool
	CanApply               bool
	ApplyAction            string
	CompleteAction         string
	PendingReviewItemCount int
	Recap                  *SessionRecapView
	Proposals              *DiffProposalView
	Continuity             *ContinuityCheckView
}

func pendingReviewItemLabel(count int) string {
	if count == 1 {
		return "1 pending item"
	}
	return fmt.Sprintf("%d pending items", count)
}

type SessionRecapView struct {
	Summary       string
	PlayerRecap   string
	State         string
	StateLabel    string
	StateClass    string
	IsPending     bool
	IsApplied     bool
	IsDiscarded   bool
	ApplyAction   string
	DiscardAction string
	UndoAction    string
}

type DiffProposalView struct {
	SummaryLabel string
	Proposals    []DiffProposalCardView
	Skipped      []SkippedDiffTargetView
}

type DiffProposalCardView struct {
	ID            string
	Kind          string
	KindLabel     string
	KindClass     string
	CardClass     string
	State         string
	StateLabel    string
	StateClass    string
	IsPending     bool
	IsApplied     bool
	IsDiscarded   bool
	ApplyAction   string
	DiscardAction string
	UndoAction    string
	EntityID      int64
	EntityType    string
	EntityName    string
	Summary       string
	Warnings      []ContinuityWarningView
	Changes       []DiffProposalChangeView
}

type DiffProposalChangeView struct {
	Section   string
	Operation string
	Field     string
	Label     string
	Before    string
	After     string
	Rationale string
	InputName string
	EditLabel string
	Rows      int
}

type SkippedDiffTargetView struct {
	Text   string
	Reason string
}

type ContinuityCheckView struct {
	SummaryLabel string
	Items        []ContinuityWarningView
}

type ContinuityWarningView struct {
	ID               string
	Severity         string
	SeverityLabel    string
	SeverityClass    string
	Type             string
	Message          string
	RelatedEntities  string
	RelatedProposals string
}

type SessionDetailView struct {
	IsSession      bool
	IsActive       bool
	IsDraft        bool
	IsProcessing   bool
	IsReviewFailed bool
	IsReview       bool
	IsCompleted    bool
	IsArchived     bool
	Label          string
	BadgeText      string
	BadgeClass     string
	RawNotes       string
	RawNotesHTML   string
	RawNotesRows   int
	HasRawNotes    bool
	CanEditNotes   bool
	CanStartReview bool
	CanOpenReview  bool
	CanSetActive   bool
	CanComplete    bool
	CanArchive     bool
	CanRestore     bool
	ShowStatus     bool
}

type SessionReviewNotice struct {
	Title      string
	Message    string
	Detail     string
	Class      string
	ReviewURL  string
	NotesURL   string
	RetryLabel string
}

type FieldView struct {
	Label string
	Value string
	HTML  string
}

type RelationshipSectionView struct {
	Show bool
	Rows []RelationshipView
}

type RelationshipView struct {
	OtherID           int64
	OtherURL          string
	OtherName         string
	RelationshipLabel string
	RelationshipMeta  string
	ConfidenceLabel   string
}

type SectionView struct {
	ID    string
	Label string
	HTML  string
	Empty bool
}

type BacklinkView struct {
	URL      string
	Name     string
	Archived bool
}

type BacklinkGroup struct {
	TypeName  string
	Backlinks []BacklinkView
}

type EntityFormPageData struct {
	PageData
	Campaign      storage.Campaign
	Action        string
	SubmitLabel   string
	CancelURL     string
	CancelLabel   string
	Entity        storage.Entity
	Type          storage.EntityType
	TypeID        string
	TypeName      string
	Name          string
	Fields        []FormField
	Relationships RelationshipFormData
	Sections      []FormSection
	ImageURL      string
	Actions       EntityActionsView
	Error         string
	IsNew         bool
	IsSession     bool
}

type FormField struct {
	Name       string
	Label      string
	Kind       string
	Value      string
	Checked    bool
	Required   bool
	ReadOnly   bool
	Options    []FormOption
	Promoted   bool
	FieldType  string
	Visibility VisibilityControl
}

type FormOption struct {
	Value            string
	Label            string
	EntityType       string
	RelationshipFrom string
	RelationshipTo   string
}

type FormSection struct {
	ID          string
	Label       string
	FieldName   string
	Value       string
	Placeholder string
	Required    bool
	Rows        int
	Visibility  VisibilityControl
}

type RelationshipFormData struct {
	Show              bool
	ShowVisibility    bool
	CurrentType       string
	Rows              []RelationshipFormRow
	TypeOptions       []FormOption
	EntityOptions     []FormOption
	DirectionOptions  []FormOption
	ConfidenceOptions []FormOption
	VisibilityOptions []FormOption
	Count             int
	ExistingCount     int
}

type RelationshipFormRow struct {
	Index             int
	ID                int64
	Direction         string
	Type              string
	OtherID           int64
	ThisLabel         string
	OtherLabel        string
	Confidence        string
	Visibility        string
	TypeOptions       []FormOption
	EntityOptions     []FormOption
	ConfidenceOptions []FormOption
	VisibilityOptions []FormOption
	IsExisting        bool
	IDName            string
	DirectionName     string
	TypeName          string
	OtherName         string
	ThisLabelName     string
	OtherLabelName    string
	ConfidenceName    string
	VisibilityName    string
	RemoveName        string
}

type VisibilityControl struct {
	Name        string
	PresentName string
	Checked     bool
}

type entityContent struct {
	Sections            map[string]any       `json:"sections"`
	StructuredFields    map[string]any       `json:"structured_fields"`
	VisibilityOverrides *visibilityOverrides `json:"visibility_overrides,omitempty"`
}

type visibilityOverrides struct {
	Sections map[string]string `json:"sections,omitempty"`
	Fields   map[string]string `json:"fields,omitempty"`
}

var wikilinkPattern = regexp.MustCompile(`\[\[([^\]]+)\]\]`)

type entityLinkIndex struct {
	entities map[string]storage.Entity
	page     PageData
}

func (l entityLinkIndex) lookup(name string) (storage.Entity, bool) {
	entity, ok := l.entities[comparableName(name)]
	return entity, ok
}

func (l entityLinkIndex) previewAnchorHTML(entity storage.Entity, label string) string {
	id := strconv.FormatInt(entity.ID, 10)
	return `<a data-wikilink-preview="` + id + `" href="` + html.EscapeString(l.page.EntityPath(entity.ID)) + `">` + html.EscapeString(label) + `</a>`
}

func parseEntityContent(raw json.RawMessage) entityContent {
	content := entityContent{
		Sections:         make(map[string]any),
		StructuredFields: make(map[string]any),
	}
	if len(raw) == 0 {
		return content
	}
	if err := json.Unmarshal(raw, &content); err != nil {
		content.Sections["content"] = string(raw)
	}
	if content.Sections == nil {
		content.Sections = make(map[string]any)
	}
	if content.StructuredFields == nil {
		content.StructuredFields = make(map[string]any)
	}
	return content
}

func marshalEntityContent(sections map[string]string, structuredFields map[string]any, overrideArgs ...visibilityOverrides) (json.RawMessage, error) {
	content := entityContent{
		Sections:         make(map[string]any, len(sections)),
		StructuredFields: structuredFields,
	}
	for key, value := range sections {
		content.Sections[key] = value
	}
	if content.StructuredFields == nil {
		content.StructuredFields = make(map[string]any)
	}
	if len(overrideArgs) > 0 {
		overrides := sanitizeVisibilityOverrides(overrideArgs[0])
		if !overrides.empty() {
			content.VisibilityOverrides = &overrides
		}
	}
	data, err := json.Marshal(content)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func sanitizeVisibilityOverrides(overrides visibilityOverrides) visibilityOverrides {
	clean := visibilityOverrides{}
	for key, value := range overrides.Sections {
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key == "" || !isVisibilityOverrideValue(value) {
			continue
		}
		if clean.Sections == nil {
			clean.Sections = make(map[string]string)
		}
		clean.Sections[key] = value
	}
	for key, value := range overrides.Fields {
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key == "" || !isVisibilityOverrideValue(value) {
			continue
		}
		if clean.Fields == nil {
			clean.Fields = make(map[string]string)
		}
		clean.Fields[key] = value
	}
	return clean
}

func cloneVisibilityOverrides(overrides *visibilityOverrides) visibilityOverrides {
	if overrides == nil {
		return visibilityOverrides{}
	}
	return sanitizeVisibilityOverrides(*overrides)
}

func (o visibilityOverrides) empty() bool {
	return len(o.Sections) == 0 && len(o.Fields) == 0
}

func updateEntityContentSection(raw json.RawMessage, sectionID string, value string) (json.RawMessage, error) {
	content := parseEntityContent(raw)
	content.Sections[sectionID] = value
	return json.Marshal(content)
}

func (a *App) sectionViews(def schemapkg.EntityType, entity storage.Entity, allEntities []storage.Entity, page PageData) []SectionView {
	content := parseEntityContent(entity.Content)
	linkIndex := newLinkIndexForPage(allEntities, page)
	known := make(map[string]bool, len(def.Sections))
	views := make([]SectionView, 0, len(def.Sections)+len(content.Sections))
	for _, id := range def.Sections {
		known[id] = true
		if page.PublicView && a.effectiveSectionVisibility(entity.Type, id, content.VisibilityOverrides) != storage.VisibilityPublic {
			continue
		}
		text := sectionText(content.Sections[id])
		views = append(views, SectionView{
			ID:    id,
			Label: sectionDisplayLabel(id),
			HTML:  renderMarkdown(text, linkIndex),
			Empty: strings.TrimSpace(text) == "",
		})
	}
	extraIDs := make([]string, 0)
	for id := range content.Sections {
		if !known[id] {
			extraIDs = append(extraIDs, id)
		}
	}
	sort.Strings(extraIDs)
	for _, id := range extraIDs {
		if page.PublicView {
			continue
		}
		text := sectionText(content.Sections[id])
		views = append(views, SectionView{
			ID:    id,
			Label: sectionDisplayLabel(id),
			HTML:  renderMarkdown(text, linkIndex),
			Empty: strings.TrimSpace(text) == "",
		})
	}
	return views
}

func (a *App) sessionDetailView(entity storage.Entity, campaign storage.Campaign, allEntities []storage.Entity, page PageData) SessionDetailView {
	if entity.Type != storage.EntityTypeSession {
		return SessionDetailView{}
	}
	content := parseEntityContent(entity.Content)
	rawNotes := strings.TrimSpace(sectionText(content.Sections["raw_notes"]))
	isArchived := entity.ArchivedAt != nil
	status := normalizedSessionStatus(entity.Status)
	isDraft := status == storage.SessionStatusDraft
	isProcessing := status == storage.SessionStatusProcessing
	isReviewFailed := status == storage.SessionStatusReviewFailed
	isReview := status == storage.SessionStatusReview
	isCompleted := status == storage.SessionStatusCompleted
	label := sessionShortLabel(entity, content)
	stateLabel, badgeClass := sessionStateBadge(entity.Status, isArchived)
	return SessionDetailView{
		IsSession:      true,
		IsActive:       campaign.ActiveSessionID == entity.ID,
		IsDraft:        isDraft,
		IsProcessing:   isProcessing,
		IsReviewFailed: isReviewFailed,
		IsReview:       isReview,
		IsCompleted:    isCompleted,
		IsArchived:     isArchived,
		Label:          label,
		BadgeText:      stateLabel,
		BadgeClass:     badgeClass,
		RawNotes:       rawNotes,
		RawNotesHTML:   renderMarkdown(rawNotes, newLinkIndex(allEntities)),
		RawNotesRows:   sessionNotesRows(rawNotes),
		HasRawNotes:    rawNotes != "",
		CanEditNotes:   !isArchived && sessionStatusAllowsNotesEdit(status),
		CanStartReview: !isArchived && sessionStatusAllowsReviewStart(status),
		CanOpenReview:  !isArchived && sessionStatusAllowsReviewOpen(status),
		CanSetActive:   !isArchived && campaign.ActiveSessionID != entity.ID,
		CanComplete:    !isArchived && !isCompleted,
		CanArchive:     !isArchived && isCompleted && campaign.ActiveSessionID != entity.ID,
		CanRestore:     isArchived,
		ShowStatus:     a.statusVisibleForPage(entity, page),
	}
}

func (a *App) entityActionsView(entity storage.Entity, campaign storage.Campaign, allEntities []storage.Entity, page PageData) EntityActionsView {
	if entity.ID == 0 || page.PublicView {
		return EntityActionsView{}
	}
	session := a.sessionDetailView(entity, campaign, allEntities, page)
	isActiveSession := session.IsSession && session.IsActive
	return EntityActionsView{
		Show:              true,
		Entity:            entity,
		Session:           session,
		Archived:          entity.ArchivedAt != nil,
		CanEdit:           true,
		CanArchiveRestore: !isActiveSession,
	}
}

func (a *App) statusVisibleForPage(entity storage.Entity, page PageData) bool {
	if !page.PublicView {
		return true
	}
	content := parseEntityContent(entity.Content)
	return a.effectiveFieldVisibility(entity.Type, "status", content.VisibilityOverrides) == storage.VisibilityPublic
}

func sessionStateBadge(status *string, archived bool) (string, string) {
	state := normalizedSessionStatus(status)
	label := displayLabel(state)
	class := "session-state-badge session-state-" + state
	if archived {
		label = "Archived"
		class = "session-state-badge session-state-archived"
	}
	return label, class
}

func normalizedSessionStatus(status *string) string {
	state := strings.ToLower(strings.TrimSpace(statusString(status)))
	if state == "" {
		return storage.SessionStatusDraft
	}
	return state
}

func sessionStatusAllowsNotesEdit(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "", storage.SessionStatusDraft, storage.SessionStatusReviewFailed, storage.SessionStatusReview:
		return true
	default:
		return false
	}
}

func sessionStatusAllowsReviewStart(status string) bool {
	return sessionStatusAllowsNotesEdit(status)
}

func sessionStatusAllowsReviewOpen(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case storage.SessionStatusProcessing, storage.SessionStatusReviewFailed, storage.SessionStatusReview:
		return true
	default:
		return false
	}
}

func sessionNotesRows(value string) int {
	value = strings.TrimSpace(value)
	rows := 0
	if value == "" {
		rows = 28
	} else {
		for _, line := range strings.Split(value, "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				rows++
				continue
			}
			rows += (len(line) + 71) / 72
		}
	}
	if rows < 28 {
		return 28
	}
	if rows > 44 {
		return 44
	}
	return rows
}

func sessionShortLabel(entity storage.Entity, content entityContent) string {
	if _, label, ok := sessionNumberParts(content, entity.Content); ok {
		return "Session " + label
	}
	return entity.Name
}

func filterSessionSections(sections []SectionView) []SectionView {
	filtered := sections[:0]
	for _, section := range sections {
		if section.ID == "raw_notes" {
			continue
		}
		filtered = append(filtered, section)
	}
	return filtered
}

func (a *App) backlinkGroups(backlinks []storage.EntityBacklink, page PageData) []BacklinkGroup {
	sorted := append([]storage.EntityBacklink(nil), backlinks...)
	sort.SliceStable(sorted, func(i, j int) bool {
		left := sorted[i]
		right := sorted[j]
		leftRank := backlinkTypeRank(left.SourceEntityType)
		rightRank := backlinkTypeRank(right.SourceEntityType)
		if leftRank != rightRank {
			return leftRank < rightRank
		}
		leftTypeName := a.entityTypeName(left.SourceEntityType)
		rightTypeName := a.entityTypeName(right.SourceEntityType)
		if leftTypeName != rightTypeName {
			return leftTypeName < rightTypeName
		}
		if left.SourceEntityName != right.SourceEntityName {
			return left.SourceEntityName < right.SourceEntityName
		}
		return left.SourceEntityID < right.SourceEntityID
	})

	groups := make([]BacklinkGroup, 0)
	for _, backlink := range sorted {
		typeName := a.entityTypeName(backlink.SourceEntityType)
		view := BacklinkView{
			URL:      page.EntityPath(backlink.SourceEntityID),
			Name:     backlink.SourceEntityName,
			Archived: backlink.SourceArchivedAt != nil,
		}
		if len(groups) == 0 || groups[len(groups)-1].TypeName != typeName {
			groups = append(groups, BacklinkGroup{TypeName: typeName})
		}
		last := len(groups) - 1
		groups[last].Backlinks = append(groups[last].Backlinks, view)
	}
	return groups
}

func backlinkTypeRank(entityType storage.EntityType) int {
	switch entityType {
	case storage.EntityTypeFaction:
		return 0
	case storage.EntityTypeLocation:
		return 1
	case storage.EntityTypeItem:
		return 2
	case storage.EntityTypePlotThread:
		return 3
	case storage.EntityTypeNPC:
		return 4
	case storage.EntityTypePC:
		return 5
	case storage.EntityTypeSession:
		return 6
	case storage.EntityTypeLoreConcept:
		return 7
	default:
		return 100
	}
}

func (a *App) searchResultViews(results []storage.SearchResult, images map[int64]string, page PageData) []SearchResultView {
	views := make([]SearchResultView, 0, len(results))
	for _, result := range results {
		views = append(views, SearchResultView{
			URL:         page.EntityPath(result.Entity.ID),
			Name:        result.Entity.Name,
			TypeName:    a.entityTypeName(result.Entity.Type),
			Status:      statusLabel(result.Entity.Status),
			Archived:    result.Entity.ArchivedAt != nil,
			SnippetHTML: renderSearchSnippet(result.Snippet),
			ThumbURL:    page.ThumbURL(images[result.Entity.ID]),
		})
	}
	return views
}

func (a *App) formSections(entityType storage.EntityType, def schemapkg.EntityType, entity *storage.Entity) []FormSection {
	content := entityContent{Sections: make(map[string]any)}
	if entity != nil {
		content = parseEntityContent(entity.Content)
	}
	required := make(map[string]bool, len(def.RequiredSections))
	for _, id := range def.RequiredSections {
		required[id] = true
	}
	sections := make([]FormSection, 0, len(def.Sections))
	for _, id := range def.Sections {
		value := sectionText(content.Sections[id])
		sections = append(sections, FormSection{
			ID:          id,
			Label:       sectionDisplayLabel(id),
			FieldName:   "section_" + id,
			Value:       value,
			Placeholder: sectionPlaceholder(sectionDisplayLabel(id)),
			Required:    required[id],
			Rows:        textareaRows(value),
			Visibility:  a.sectionVisibilityControl(entityType, id, content.VisibilityOverrides),
		})
	}
	return sections
}

func (a *App) sectionVisibilityControl(entityType storage.EntityType, section string, overrides *visibilityOverrides) VisibilityControl {
	visibility := a.effectiveSectionVisibility(entityType, section, overrides)
	return VisibilityControl{
		Name:        visibilityInputName("section", section),
		PresentName: visibilityPresentInputName("section", section),
		Checked:     visibility == storage.VisibilityPublic,
	}
}

func (a *App) fieldVisibilityControl(entityType storage.EntityType, field schemapkg.StructuredField, overrides *visibilityOverrides) VisibilityControl {
	if !fieldSupportsVisibilityOverride(field) {
		return VisibilityControl{}
	}
	visibility := a.effectiveFieldVisibility(entityType, field.Name, overrides)
	return VisibilityControl{
		Name:        visibilityInputName("field", field.Name),
		PresentName: visibilityPresentInputName("field", field.Name),
		Checked:     visibility == storage.VisibilityPublic,
	}
}

func (a *App) effectiveSectionVisibility(entityType storage.EntityType, section string, overrides *visibilityOverrides) storage.Visibility {
	if overrides != nil {
		if value, ok := visibilityOverrideValue(overrides.Sections, section); ok {
			return value
		}
	}
	return a.defaultSectionVisibility(entityType, section)
}

func (a *App) effectiveFieldVisibility(entityType storage.EntityType, field string, overrides *visibilityOverrides) storage.Visibility {
	if overrides != nil {
		if value, ok := visibilityOverrideValue(overrides.Fields, field); ok {
			return value
		}
	}
	return a.defaultFieldVisibility(entityType, field)
}

func (a *App) defaultSectionVisibility(entityType storage.EntityType, section string) storage.Visibility {
	if def, ok := a.schema.EntityTypes[string(entityType)]; ok {
		return visibilityValue(def.VisibilityDefaults.Sections[section])
	}
	return storage.VisibilityDMOnly
}

func (a *App) defaultFieldVisibility(entityType storage.EntityType, field string) storage.Visibility {
	if def, ok := a.schema.EntityTypes[string(entityType)]; ok {
		if value, ok := def.VisibilityDefaults.Fields[field]; ok {
			return visibilityValue(value)
		}
	}
	if field == "status" {
		switch entityType {
		case storage.EntityTypePC, storage.EntityTypeSession:
			return storage.VisibilityPublic
		}
	}
	return storage.VisibilityDMOnly
}

func visibilityValue(value string) storage.Visibility {
	if strings.TrimSpace(value) == string(storage.VisibilityPublic) {
		return storage.VisibilityPublic
	}
	return storage.VisibilityDMOnly
}

func visibilityOverrideValue(values map[string]string, id string) (storage.Visibility, bool) {
	value := strings.TrimSpace(values[id])
	if !isVisibilityOverrideValue(value) {
		return "", false
	}
	return storage.Visibility(value), true
}

func fieldSupportsVisibilityOverride(field schemapkg.StructuredField) bool {
	return field.Type != "visibility"
}

func visibilityInputName(scope string, id string) string {
	return "visibility_" + scope + "_" + id
}

func visibilityPresentInputName(scope string, id string) string {
	return "visibility_present_" + scope + "_" + id
}

func filterFormSections(sections []FormSection, excluded ...string) []FormSection {
	exclude := make(map[string]bool, len(excluded))
	for _, id := range excluded {
		exclude[id] = true
	}
	filtered := sections[:0]
	for _, section := range sections {
		if exclude[section.ID] {
			continue
		}
		filtered = append(filtered, section)
	}
	return filtered
}

func sectionPlaceholder(label string) string {
	words := strings.Fields(label)
	for i, word := range words {
		if word == strings.ToUpper(word) {
			continue
		}
		words[i] = strings.ToLower(word[:1]) + word[1:]
	}
	label = strings.Join(words, " ")
	switch strings.ToLower(label) {
	case "affected entities", "dm notes", "key events", "knowledge state", "participants", "player recap", "relationship notes", "relationships", "session history", "summary", "voice notes":
		return "Add " + label + "..."
	default:
		return "Add " + label + " details..."
	}
}

func textareaRows(value string) int {
	value = strings.TrimSpace(value)
	if value == "" {
		return 5
	}
	rows := 0
	for _, line := range strings.Split(value, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			rows++
			continue
		}
		rows += (len(line) + 71) / 72
	}
	if rows < 3 {
		return 3
	}
	if rows > 16 {
		return 16
	}
	return rows
}

func (a *App) fieldViews(def schemapkg.EntityType, entity storage.Entity, allEntities []storage.Entity, page PageData) []FieldView {
	content := parseEntityContent(entity.Content)
	byID := make(map[int64]storage.Entity, len(allEntities))
	for _, candidate := range allEntities {
		byID[candidate.ID] = candidate
	}
	linkIndex := newLinkIndexForPage(allEntities, page)
	fields := a.detailFields(def, entity.Type)
	views := make([]FieldView, 0, len(fields))
	for _, field := range fields {
		if page.PublicView && a.effectiveFieldVisibility(entity.Type, field.Name, content.VisibilityOverrides) != storage.VisibilityPublic {
			continue
		}
		value := ""
		valueHTML := ""
		switch {
		case field.Name == "status" && field.Type == "status":
			value = statusLabel(entity.Status)
		case field.Name == "name_known" && field.Type == "bool":
			if entity.NameKnown {
				value = "Yes"
			} else {
				value = "No"
			}
		case field.Name == "current_location" && field.Type == "ref:location":
			if entity.CurrentLocationID != nil {
				if page.PublicView {
					if _, ok := byID[*entity.CurrentLocationID]; !ok {
						break
					}
				}
				value = entityRefLabel(*entity.CurrentLocationID, byID)
				valueHTML = entityRefHTML(*entity.CurrentLocationID, byID, page)
			}
		case field.Name == "parent_location" && field.Type == "ref:location":
			if entity.ParentID != nil {
				if page.PublicView {
					if _, ok := byID[*entity.ParentID]; !ok {
						break
					}
				}
				value = entityRefLabel(*entity.ParentID, byID)
				valueHTML = entityRefHTML(*entity.ParentID, byID, page)
			}
		default:
			value = formValue(content.StructuredFields[field.Name])
			switch {
			case field.Type == "bool":
				if label, ok := boolDisplayLabel(value); ok {
					value = label
				}
			case field.Type == "date":
				value = formatDateValue(value)
			case field.Type == "visibility":
				if value == "" {
					value = string(storage.VisibilityDMOnly)
				}
				value = displayLabel(value)
			case strings.HasPrefix(field.Type, "enum:"):
				value = displayLabel(value)
			case strings.HasPrefix(field.Type, "ref:"):
				valueHTML = renderRefFieldInline(value, linkIndex)
			}
		}
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if valueHTML == "" {
			valueHTML = renderFieldInline(value, linkIndex)
		}
		views = append(views, FieldView{
			Label: displayLabel(field.Name),
			Value: value,
			HTML:  valueHTML,
		})
	}
	return views
}

func (a *App) detailFields(def schemapkg.EntityType, entityType storage.EntityType) []schemapkg.StructuredField {
	fields := make([]schemapkg.StructuredField, 0, len(def.StructuredFields)+1)
	if _, ok := a.schema.StatusValuesForEntity(string(entityType)); ok && !hasStructuredField(def, "status") {
		fields = append(fields, schemapkg.StructuredField{Name: "status", Type: "status"})
	}
	fields = append(fields, def.StructuredFields...)
	return fields
}

func (a *App) relationshipSectionView(entity storage.Entity, relationships []storage.Relationship, allEntities []storage.Entity, page PageData) RelationshipSectionView {
	byID := make(map[int64]storage.Entity, len(allEntities))
	for _, candidate := range allEntities {
		byID[candidate.ID] = candidate
	}
	rows := make([]RelationshipView, 0, len(relationships))
	for _, relationship := range relationships {
		if page.PublicView && relationship.Visibility != storage.VisibilityPublic {
			continue
		}
		otherID := relationshipOtherID(entity.ID, relationship)
		if otherID == 0 {
			continue
		}
		other, ok := byID[otherID]
		if !ok {
			continue
		}
		rule, _ := a.relationshipType(relationship.Type)
		relationshipLabel, relationshipMeta := relationshipDisplayForEntity(entity.ID, relationship, rule)
		rows = append(rows, RelationshipView{
			OtherID:           other.ID,
			OtherURL:          page.EntityPath(other.ID),
			OtherName:         other.Name,
			RelationshipLabel: relationshipLabel,
			RelationshipMeta:  relationshipMeta,
			ConfidenceLabel:   displayLabel(string(relationship.Confidence)),
		})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		leftLabel := strings.ToLower(rows[i].RelationshipLabel)
		rightLabel := strings.ToLower(rows[j].RelationshipLabel)
		if leftLabel != rightLabel {
			return leftLabel < rightLabel
		}
		leftMeta := strings.ToLower(rows[i].RelationshipMeta)
		rightMeta := strings.ToLower(rows[j].RelationshipMeta)
		if leftMeta != rightMeta {
			return leftMeta < rightMeta
		}
		return rows[i].OtherName < rows[j].OtherName
	})
	show := len(rows) > 0 || (!page.PublicView && a.relationshipTypeParticipates(entity.Type))
	return RelationshipSectionView{
		Show: show,
		Rows: rows,
	}
}

func relationshipOtherEntities(entityID int64, relationships []storage.Relationship, allEntities []storage.Entity) []storage.Entity {
	byID := make(map[int64]storage.Entity, len(allEntities))
	for _, entity := range allEntities {
		byID[entity.ID] = entity
	}
	out := make(map[int64]storage.Entity)
	for _, relationship := range relationships {
		otherID := relationshipOtherID(entityID, relationship)
		if otherID == 0 {
			continue
		}
		if entity, ok := byID[otherID]; ok {
			out[entity.ID] = entity
		}
	}
	return sortedPreviewEntities(out)
}

func relationshipOtherID(entityID int64, relationship storage.Relationship) int64 {
	switch entityID {
	case relationship.FromID:
		return relationship.ToID
	case relationship.ToID:
		return relationship.FromID
	default:
		return 0
	}
}

func relationshipTypeLabel(value string) string {
	return displayLabel(strings.TrimSpace(value))
}

func relationshipDirectionLabel(entityID int64, relationship storage.Relationship, rule schemapkg.RelationshipType) string {
	if rule.Symmetric {
		return "Mutual"
	}
	if relationship.FromID == entityID {
		return "Outgoing"
	}
	return "Incoming"
}

func relationshipDisplayForEntity(entityID int64, relationship storage.Relationship, rule schemapkg.RelationshipType) (string, string) {
	if label := relationshipQualifierForEntity(entityID, relationship); label != "" {
		return label, ""
	}
	return relationshipTypeLabel(relationship.Type), relationshipDirectionLabel(entityID, relationship, rule)
}

func relationshipQualifierForEntity(entityID int64, relationship storage.Relationship) string {
	values := relationshipQualifierValues(relationship.Qualifier)
	if relationship.FromID == entityID {
		if label := strings.TrimSpace(values["to_label"]); label != "" {
			return label
		}
	} else if relationship.ToID == entityID {
		if label := strings.TrimSpace(values["from_label"]); label != "" {
			return label
		}
	}
	return strings.TrimSpace(values["label"])
}

func relationshipQualifierValues(raw json.RawMessage) map[string]string {
	out := map[string]string{}
	if len(raw) == 0 {
		return out
	}
	var values map[string]any
	if err := json.Unmarshal(raw, &values); err != nil {
		return out
	}
	for key, value := range values {
		switch typed := value.(type) {
		case string:
			out[key] = typed
		case nil:
		default:
			out[key] = fmt.Sprint(typed)
		}
	}
	return out
}

func (a *App) relationshipFormData(entity storage.Entity, relationships []storage.Relationship, allEntities []storage.Entity) RelationshipFormData {
	if len(relationships) == 0 && !a.relationshipTypeParticipates(entity.Type) {
		return RelationshipFormData{}
	}
	typeOptions := a.relationshipTypeOptionsFor(entity.Type)
	if len(typeOptions) == 0 && len(relationships) == 0 {
		return RelationshipFormData{}
	}
	entityOptions := relationshipEntityOptions(entity.ID, allEntities)
	confidenceOptions := a.confidenceOptions()
	visibilityOptions := visibilityOptions()
	showVisibility := entityFormVisibility(entity) == storage.VisibilityPublic
	rows := make([]RelationshipFormRow, 0, len(relationships)+1)
	for _, relationship := range relationships {
		if relationshipOtherID(entity.ID, relationship) == 0 {
			continue
		}
		rows = append(rows, a.relationshipFormRow(entity, relationship, allEntities, len(rows), true))
	}
	existingCount := len(rows)
	rows = append(rows, RelationshipFormRow{
		Index:             len(rows),
		Direction:         "out",
		Confidence:        string(storage.ConfidenceEstablished),
		Visibility:        string(storage.VisibilityDMOnly),
		TypeOptions:       typeOptions,
		EntityOptions:     entityOptions,
		ConfidenceOptions: confidenceOptions,
		VisibilityOptions: visibilityOptions,
		IsExisting:        false,
		IDName:            relationshipFormFieldName(len(rows), "id"),
		DirectionName:     relationshipFormFieldName(len(rows), "direction"),
		TypeName:          relationshipFormFieldName(len(rows), "type"),
		OtherName:         relationshipFormFieldName(len(rows), "other_id"),
		ThisLabelName:     relationshipFormFieldName(len(rows), "this_label"),
		OtherLabelName:    relationshipFormFieldName(len(rows), "other_label"),
		ConfidenceName:    relationshipFormFieldName(len(rows), "confidence"),
		VisibilityName:    relationshipFormFieldName(len(rows), "visibility"),
		RemoveName:        relationshipFormFieldName(len(rows), "remove"),
	})
	return RelationshipFormData{
		Show:              true,
		ShowVisibility:    showVisibility,
		CurrentType:       string(entity.Type),
		Rows:              rows,
		TypeOptions:       typeOptions,
		EntityOptions:     entityOptions,
		DirectionOptions:  relationshipDirectionOptions(),
		ConfidenceOptions: confidenceOptions,
		VisibilityOptions: visibilityOptions,
		Count:             len(rows),
		ExistingCount:     existingCount,
	}
}

func entityFormVisibility(entity storage.Entity) storage.Visibility {
	value := structuredValue(parseEntityContent(entity.Content), "visibility")
	if strings.TrimSpace(value) != "" {
		return visibilityValue(value)
	}
	return defaultEntityVisibility(entity.Type)
}

func (a *App) relationshipFormRow(entity storage.Entity, relationship storage.Relationship, allEntities []storage.Entity, index int, existing bool) RelationshipFormRow {
	currentID := entity.ID
	direction := "out"
	if relationship.ToID == currentID {
		direction = "in"
	}
	otherID := relationshipOtherID(currentID, relationship)
	thisLabel, otherLabel := relationshipPageLabels(currentID, relationship)
	return RelationshipFormRow{
		Index:             index,
		ID:                relationship.ID,
		Direction:         direction,
		Type:              relationship.Type,
		OtherID:           otherID,
		ThisLabel:         thisLabel,
		OtherLabel:        otherLabel,
		Confidence:        string(relationship.Confidence),
		Visibility:        string(relationship.Visibility),
		TypeOptions:       ensureFormOption(a.relationshipTypeOptionsFor(entity.Type), relationship.Type, relationshipTypeLabel(relationship.Type)),
		EntityOptions:     relationshipEntityOptionsWithSelected(currentID, allEntities, otherID),
		ConfidenceOptions: ensureFormOption(a.confidenceOptions(), string(relationship.Confidence), displayLabel(string(relationship.Confidence))),
		VisibilityOptions: ensureFormOption(visibilityOptions(), string(relationship.Visibility), displayLabel(string(relationship.Visibility))),
		IsExisting:        existing,
		IDName:            relationshipFormFieldName(index, "id"),
		DirectionName:     relationshipFormFieldName(index, "direction"),
		TypeName:          relationshipFormFieldName(index, "type"),
		OtherName:         relationshipFormFieldName(index, "other_id"),
		ThisLabelName:     relationshipFormFieldName(index, "this_label"),
		OtherLabelName:    relationshipFormFieldName(index, "other_label"),
		ConfidenceName:    relationshipFormFieldName(index, "confidence"),
		VisibilityName:    relationshipFormFieldName(index, "visibility"),
		RemoveName:        relationshipFormFieldName(index, "remove"),
	}
}

func relationshipPageLabels(currentID int64, relationship storage.Relationship) (string, string) {
	values := relationshipQualifierValues(relationship.Qualifier)
	if relationship.FromID == currentID {
		return strings.TrimSpace(values["to_label"]), strings.TrimSpace(values["from_label"])
	}
	return strings.TrimSpace(values["from_label"]), strings.TrimSpace(values["to_label"])
}

func relationshipFormFieldName(index int, field string) string {
	return fmt.Sprintf("relationship_%d_%s", index, field)
}

func (a *App) relationshipTypeOptionsFor(entityType storage.EntityType) []FormOption {
	options := make([]FormOption, 0, len(a.schema.RelationshipTypes)+1)
	options = append(options, FormOption{Value: "", Label: "Choose type"})
	for _, relationship := range a.schema.RelationshipTypes {
		if relationship.From != string(entityType) && relationship.From != "any" && !relationshipTargetAllowed(relationship.To, entityType) {
			continue
		}
		options = append(options, relationshipTypeFormOption(relationship))
	}
	return options
}

func relationshipTypeFormOption(relationship schemapkg.RelationshipType) FormOption {
	return FormOption{
		Value:            relationship.Name,
		Label:            relationshipTypeLabel(relationship.Name),
		RelationshipFrom: strings.TrimSpace(relationship.From),
		RelationshipTo:   relationshipTypeTargetValue(relationship.To),
	}
}

func relationshipTypeTargetValue(targets schemapkg.StringList) string {
	values := make([]string, 0, len(targets))
	for _, target := range targets {
		target = strings.TrimSpace(target)
		if target != "" {
			values = append(values, target)
		}
	}
	return strings.Join(values, "|")
}

func relationshipEntityOptions(currentID int64, allEntities []storage.Entity) []FormOption {
	return relationshipEntityOptionsWithSelected(currentID, allEntities, 0)
}

func relationshipEntityOptionsWithSelected(currentID int64, allEntities []storage.Entity, selectedID int64) []FormOption {
	options := []FormOption{{Value: "", Label: "Choose entity"}}
	foundSelected := selectedID == 0
	for _, entity := range allEntities {
		if entity.ID == currentID {
			continue
		}
		if entity.ID == selectedID {
			foundSelected = true
		} else if entity.ArchivedAt != nil || entity.Type == storage.EntityTypeSession {
			continue
		}
		label := entity.Name
		if entity.ArchivedAt != nil {
			label += " (Archived)"
		}
		if entity.Type == storage.EntityTypeSession {
			label += " (Session)"
		}
		options = append(options, FormOption{
			Value:      strconv.FormatInt(entity.ID, 10),
			Label:      label,
			EntityType: string(entity.Type),
		})
	}
	if !foundSelected {
		options = append(options, FormOption{
			Value: strconv.FormatInt(selectedID, 10),
			Label: fmt.Sprintf("Unknown entity %d", selectedID),
		})
	}
	return options
}

func ensureFormOption(options []FormOption, value string, label string) []FormOption {
	value = strings.TrimSpace(value)
	if value == "" {
		return options
	}
	for _, option := range options {
		if option.Value == value {
			return options
		}
	}
	if strings.TrimSpace(label) == "" {
		label = displayLabel(value)
	}
	out := make([]FormOption, 0, len(options)+1)
	if len(options) > 0 && options[0].Value == "" {
		out = append(out, options[0], FormOption{Value: value, Label: label})
		out = append(out, options[1:]...)
		return out
	}
	out = append(out, FormOption{Value: value, Label: label})
	out = append(out, options...)
	return out
}

func relationshipDirectionOptions() []FormOption {
	return []FormOption{
		{Value: "out", Label: "This page -> other"},
		{Value: "in", Label: "Other -> this page"},
	}
}

func (a *App) confidenceOptions() []FormOption {
	values := a.schema.ConfidenceLevels
	if len(values) == 0 {
		values = []string{
			string(storage.ConfidenceEstablished),
			string(storage.ConfidenceHypothesized),
			string(storage.ConfidenceSuspected),
			string(storage.ConfidenceSpeculative),
		}
	}
	options := make([]FormOption, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		options = append(options, FormOption{Value: value, Label: displayLabel(value)})
	}
	return options
}

func (a *App) relationshipType(name string) (schemapkg.RelationshipType, bool) {
	name = strings.TrimSpace(name)
	for _, relationship := range a.schema.RelationshipTypes {
		if relationship.Name == name {
			return relationship, true
		}
	}
	return schemapkg.RelationshipType{}, false
}

func (a *App) relationshipTypeParticipates(entityType storage.EntityType) bool {
	for _, relationship := range a.schema.RelationshipTypes {
		if relationship.From == string(entityType) || relationship.From == "any" {
			return true
		}
		if relationshipTargetExplicitlyAllowed(relationship.To, entityType) {
			return true
		}
	}
	return false
}

func relationshipEditorRowClass(row RelationshipFormRow) string {
	classes := []string{"relationship-editor-row"}
	if row.IsExisting {
		classes = append(classes, "relationship-editor-row-existing")
	} else {
		classes = append(classes, "relationship-editor-row-new")
	}
	return strings.Join(classes, " ")
}

func relationshipExistingValue(row RelationshipFormRow) string {
	if row.IsExisting {
		return "1"
	}
	return "0"
}

func relationshipTargetExplicitlyAllowed(allowed schemapkg.StringList, entityType storage.EntityType) bool {
	for _, value := range allowed {
		if strings.TrimSpace(value) == string(entityType) {
			return true
		}
	}
	return false
}

func boolDisplayLabel(value string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true":
		return "Yes", true
	case "false":
		return "No", true
	default:
		return "", false
	}
}

func (a *App) indexColumnsFor(entityType storage.EntityType) []IndexColumn {
	def := a.schema.EntityTypes[string(entityType)]
	ids := cleanColumnIDs(def.IndexColumns)
	if len(ids) == 0 {
		if _, ok := a.schema.StatusValuesForEntity(string(entityType)); ok {
			ids = []string{"name", "status", "last_touched"}
		} else {
			ids = []string{"name", "last_touched"}
		}
	}
	if entityType != storage.EntityTypeSession {
		ids = ensureLeadingNameColumn(ids)
	}
	columns := make([]IndexColumn, 0, len(ids))
	for _, id := range ids {
		columns = append(columns, IndexColumn{
			ID:    id,
			Label: indexColumnLabel(id),
		})
	}
	return columns
}

func cleanColumnIDs(values []string) []string {
	seen := make(map[string]bool, len(values))
	ids := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		ids = append(ids, value)
	}
	return ids
}

func ensureLeadingNameColumn(ids []string) []string {
	out := []string{"name"}
	for _, id := range ids {
		if id != "name" {
			out = append(out, id)
		}
	}
	return out
}

func indexColumnLabel(id string) string {
	switch id {
	case "current_location":
		return "Current Location"
	case "current_custodian":
		return "Current Custodian"
	case "current_allegiance":
		return "Current Allegiance"
	case "last_touched":
		return "Last touched"
	case "number":
		return "Number"
	case "date":
		return "Date"
	case "parent":
		return "Parent"
	case "player":
		return "Player"
	case "priority":
		return "Priority"
	case "category":
		return "Category"
	case "status":
		return "Status"
	case "stance":
		return "Stance"
	default:
		return displayLabel(id)
	}
}

func (a *App) indexRowsFor(entityType storage.EntityType, columns []IndexColumn, entities []storage.Entity, allEntities []storage.Entity, images map[int64]string, page PageData) []IndexRow {
	sortEntitiesForIndex(entityType, entities)
	byID := make(map[int64]storage.Entity, len(allEntities))
	for _, entity := range allEntities {
		byID[entity.ID] = entity
	}
	linkIndex := newLinkIndexForPage(allEntities, page)
	rows := make([]IndexRow, 0, len(entities))
	for _, entity := range entities {
		content := parseEntityContent(entity.Content)
		row := IndexRow{
			Entity:   entity,
			Cells:    make([]IndexCell, 0, len(columns)),
			ThumbURL: page.ThumbURL(images[entity.ID]),
		}
		for _, column := range columns {
			if page.PublicView && !a.publicIndexCellVisible(entity, content, column.ID) {
				cell := emptyIndexCell()
				cell.ID = column.ID
				row.Cells = append(row.Cells, cell)
				continue
			}
			row.Cells = append(row.Cells, indexCellFor(column.ID, entity, content, byID, linkIndex, page))
		}
		rows = append(rows, row)
	}
	return rows
}

func displayImageURL(hash string) string {
	return (PageData{}).ImageURL(hash)
}

func thumbURL(hash string) string {
	return (PageData{}).ThumbURL(hash)
}

func (a *App) publicIndexCellVisible(entity storage.Entity, content entityContent, columnID string) bool {
	if columnID == "name" {
		return true
	}
	if columnID == "last_touched" {
		return false
	}
	field := indexColumnFieldID(columnID)
	if field == "" {
		return false
	}
	return a.effectiveFieldVisibility(entity.Type, field, content.VisibilityOverrides) == storage.VisibilityPublic
}

func indexColumnFieldID(columnID string) string {
	switch columnID {
	case "date":
		return "real_date"
	case "parent":
		return "parent_location"
	case "stance":
		return "stance_toward_party"
	default:
		return columnID
	}
}

func sortEntitiesForIndex(entityType storage.EntityType, entities []storage.Entity) {
	sort.SliceStable(entities, func(i, j int) bool {
		left := entities[i]
		right := entities[j]
		switch entityType {
		case storage.EntityTypePlotThread:
			leftStatus := plotThreadStatusSort(statusString(left.Status))
			rightStatus := plotThreadStatusSort(statusString(right.Status))
			if leftStatus != rightStatus {
				return leftStatus < rightStatus
			}
			if left.LastModifiedInSessionID != right.LastModifiedInSessionID {
				return left.LastModifiedInSessionID > right.LastModifiedInSessionID
			}
		case storage.EntityTypeSession:
			leftNumber, leftOK := sessionNumber(left)
			rightNumber, rightOK := sessionNumber(right)
			if leftOK && rightOK && leftNumber != rightNumber {
				return leftNumber > rightNumber
			}
			if leftOK != rightOK {
				return leftOK
			}
			if !left.CreatedAt.Equal(right.CreatedAt) {
				return left.CreatedAt.After(right.CreatedAt)
			}
		}
		return strings.ToLower(left.Name) < strings.ToLower(right.Name)
	})
}

func plotThreadStatusSort(status string) int {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "advancing":
		return 0
	case "open":
		return 1
	case "dormant":
		return 2
	case "resolved":
		return 3
	default:
		return 4
	}
}

func indexCellFor(columnID string, entity storage.Entity, content entityContent, entities map[int64]storage.Entity, links entityLinkIndex, page PageData) IndexCell {
	var cell IndexCell
	switch columnID {
	case "name":
		cell = indexHTMLCell(entityLinkHTML(entity, page), false)
	case "status":
		value := statusLabel(entity.Status)
		if value == "" {
			value = displayLabel(structuredValue(content, "status"))
		}
		cell = indexTextCell(value, true)
	case "current_location":
		if entity.CurrentLocationID != nil {
			if page.PublicView {
				if _, ok := entities[*entity.CurrentLocationID]; !ok {
					cell = emptyIndexCell()
					break
				}
			}
			cell = indexHTMLCell(entityRefHTML(*entity.CurrentLocationID, entities, page), false)
			break
		}
		cell = indexRefTextCell(structuredValue(content, "current_location"), links)
	case "parent":
		if entity.ParentID != nil {
			if page.PublicView {
				if _, ok := entities[*entity.ParentID]; !ok {
					cell = emptyIndexCell()
					break
				}
			}
			cell = indexHTMLCell(entityRefHTML(*entity.ParentID, entities, page), false)
			break
		}
		value := structuredValue(content, "parent_location")
		if value == "" {
			value = structuredValue(content, "parent")
		}
		cell = indexRefTextCell(value, links)
	case "current_custodian", "current_allegiance":
		cell = indexRefTextCell(structuredValue(content, columnID), links)
	case "stance":
		value := structuredValue(content, "stance_toward_party")
		if value == "" {
			value = structuredValue(content, "stance")
		}
		cell = indexTextCell(displayLabel(value), true)
	case "priority", "category":
		cell = indexTextCell(displayLabel(structuredValue(content, columnID)), true)
	case "player":
		cell = indexTextCell(structuredValue(content, columnID), true)
	case "number":
		if _, label, ok := sessionNumberParts(content, entity.Content); ok {
			cell = indexTextCell(label, false)
			break
		}
		cell = emptyIndexCell()
	case "date":
		cell = indexTextCell(sessionIndexDate(content), true)
	case "last_touched":
		cell = lastTouchedCell(entity, entities, page)
	default:
		cell = indexTextCell(structuredValue(content, columnID), true)
	}
	cell.ID = columnID
	return cell
}

func indexTextCell(value string, muted bool) IndexCell {
	value = strings.TrimSpace(value)
	if value == "" {
		return emptyIndexCell()
	}
	return IndexCell{HTML: html.EscapeString(value), Muted: muted}
}

func indexHTMLCell(value string, muted bool) IndexCell {
	value = strings.TrimSpace(value)
	if value == "" {
		return emptyIndexCell()
	}
	return IndexCell{HTML: value, Muted: muted}
}

func indexRefTextCell(value string, links entityLinkIndex) IndexCell {
	value = strings.TrimSpace(value)
	if value == "" {
		return emptyIndexCell()
	}
	return indexHTMLCell(renderRefFieldInline(value, links), false)
}

func emptyIndexCell() IndexCell {
	return IndexCell{HTML: "&mdash;", Muted: true}
}

func homeIndexCellClass(cell IndexCell) string {
	classes := []string{"home-index-cell", "home-index-cell-" + cssToken(cell.ID)}
	if cell.Muted {
		classes = append(classes, "index-cell-muted")
	}
	return strings.Join(classes, " ")
}

func cssToken(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(value) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

func entityLinkHTML(entity storage.Entity, page PageData) string {
	return entityPreviewAnchorHTML(entity, entity.Name, page)
}

func entityPreviewAnchorHTML(entity storage.Entity, label string, page PageData) string {
	return (entityLinkIndex{page: page}).previewAnchorHTML(entity, label)
}

func structuredValue(content entityContent, field string) string {
	return formValue(content.StructuredFields[field])
}

func sessionIndexDate(content entityContent) string {
	if value := formatDateValue(structuredValue(content, "real_date")); value != "" {
		return value
	}
	return structuredValue(content, "in_world_date")
}

func lastTouchedCell(entity storage.Entity, entities map[int64]storage.Entity, page PageData) IndexCell {
	session, ok := entities[entity.LastModifiedInSessionID]
	if !ok || session.Type != storage.EntityTypeSession {
		return indexTextCell("manual", true)
	}
	if _, label, ok := sessionNumberParts(parseEntityContent(session.Content), session.Content); ok {
		return indexHTMLCell(`<a href="`+html.EscapeString(page.EntityPath(session.ID))+`">session #`+html.EscapeString(label)+`</a>`, false)
	}
	if session.Name == "Campaign created" {
		return indexTextCell("Campaign created", true)
	}
	return indexTextCell("manual", true)
}

func sessionNumber(entity storage.Entity) (int, bool) {
	number, _, ok := sessionNumberParts(parseEntityContent(entity.Content), entity.Content)
	return number, ok
}

func sessionNumberParts(content entityContent, raw json.RawMessage) (int, string, bool) {
	value := structuredValue(content, "number")
	if value == "" && len(raw) > 0 {
		var topLevel map[string]any
		if err := json.Unmarshal(raw, &topLevel); err == nil {
			value = formValue(topLevel["number"])
		}
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, "", false
	}
	number, err := strconv.Atoi(value)
	if err != nil {
		return 0, value, true
	}
	return number, strconv.Itoa(number), true
}

func entityRefLabel(id int64, entities map[int64]storage.Entity) string {
	if entity, ok := entities[id]; ok {
		return entity.Name
	}
	return "entity #" + strconv.FormatInt(id, 10)
}

func entityRefHTML(id int64, entities map[int64]storage.Entity, page PageData) string {
	if entity, ok := entities[id]; ok {
		return entityPreviewAnchorHTML(entity, entity.Name, page)
	}
	return html.EscapeString("entity #" + strconv.FormatInt(id, 10))
}

func renderFieldInline(value string, links entityLinkIndex) string {
	return renderInline(value, links)
}

func renderRefFieldInline(value string, links entityLinkIndex) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if wikilinkPattern.MatchString(value) {
		return renderInline(value, links)
	}
	if entity, ok := links.lookup(value); ok {
		return links.previewAnchorHTML(entity, value)
	}
	return renderInline(value, links)
}

func formatDateValue(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return parsed.Format("January 2, 2006")
	}
	if parsed, err := time.Parse("2006-01-02", value); err == nil {
		return parsed.Format("January 2, 2006")
	}
	return value
}

func sectionText(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	default:
		data, err := json.MarshalIndent(typed, "", "  ")
		if err != nil {
			return fmt.Sprint(typed)
		}
		return string(data)
	}
}

func renderMarkdown(input string, links entityLinkIndex) string {
	input = strings.TrimSpace(input)
	if input == "" {
		return ""
	}
	blocks := splitBlocks(input)
	var out strings.Builder
	for _, block := range blocks {
		lines := strings.Split(block, "\n")
		if allBulletLines(lines) {
			out.WriteString("<ul>")
			for _, line := range lines {
				item := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "-"))
				out.WriteString("<li>")
				out.WriteString(renderInline(item, links))
				out.WriteString("</li>")
			}
			out.WriteString("</ul>")
			continue
		}
		out.WriteString("<p>")
		for i, line := range lines {
			if i > 0 {
				out.WriteString("<br>")
			}
			out.WriteString(renderInline(line, links))
		}
		out.WriteString("</p>")
	}
	return out.String()
}

func splitBlocks(input string) []string {
	normalized := strings.ReplaceAll(input, "\r\n", "\n")
	rawBlocks := regexp.MustCompile(`\n\s*\n`).Split(normalized, -1)
	blocks := make([]string, 0, len(rawBlocks))
	for _, block := range rawBlocks {
		block = strings.TrimSpace(block)
		if block != "" {
			blocks = append(blocks, block)
		}
	}
	return blocks
}

func allBulletLines(lines []string) bool {
	if len(lines) == 0 {
		return false
	}
	for _, line := range lines {
		if !strings.HasPrefix(strings.TrimSpace(line), "- ") {
			return false
		}
	}
	return true
}

func renderInline(input string, links entityLinkIndex) string {
	var out strings.Builder
	last := 0
	matches := wikilinkPattern.FindAllStringSubmatchIndex(input, -1)
	for _, match := range matches {
		out.WriteString(html.EscapeString(input[last:match[0]]))
		target := input[match[2]:match[3]]
		name, label := splitWikilinkTarget(target)
		if entity, ok := links.lookup(name); ok {
			out.WriteString(links.previewAnchorHTML(entity, label))
		} else if links.page.PublicView {
			out.WriteString(html.EscapeString(label))
		} else {
			out.WriteString(`<span class="unresolved">[[`)
			out.WriteString(html.EscapeString(label))
			out.WriteString(`]]</span>`)
		}
		last = match[1]
	}
	out.WriteString(html.EscapeString(input[last:]))
	return out.String()
}

func renderSearchSnippet(snippet string) string {
	snippet = strings.TrimSpace(snippet)
	if snippet == "" {
		return ""
	}
	snippet = stripSnippetWikilinkMarkup(snippet)
	escaped := html.EscapeString(snippet)
	escaped = strings.ReplaceAll(escaped, "__THREADKEEP_SEARCH_HIGHLIGHT_START__", "<mark>")
	escaped = strings.ReplaceAll(escaped, "__THREADKEEP_SEARCH_HIGHLIGHT_END__", "</mark>")
	return escaped
}

func stripSnippetWikilinkMarkup(snippet string) string {
	stripped := wikilinkPattern.ReplaceAllStringFunc(snippet, func(raw string) string {
		target := strings.TrimSuffix(strings.TrimPrefix(raw, "[["), "]]")
		_, label := splitWikilinkTarget(target)
		return label
	})
	return stripPartialSnippetWikilinks(stripped)
}

func stripPartialSnippetWikilinks(snippet string) string {
	var out strings.Builder
	remaining := snippet
	for {
		start := strings.Index(remaining, "[[")
		if start == -1 {
			out.WriteString(stripDanglingClosingSnippetWikilinks(remaining))
			return out.String()
		}
		out.WriteString(stripDanglingClosingSnippetWikilinks(remaining[:start]))
		remaining = remaining[start+2:]
		end := strings.Index(remaining, "]]")
		if end == -1 {
			_, label := splitWikilinkTarget(remaining)
			out.WriteString(label)
			return out.String()
		}
		_, label := splitWikilinkTarget(remaining[:end])
		out.WriteString(label)
		remaining = remaining[end+2:]
	}
}

func stripDanglingClosingSnippetWikilinks(snippet string) string {
	for {
		end := strings.Index(snippet, "]]")
		if end == -1 {
			return snippet
		}
		prefix := snippet[:end]
		replacement := prefix
		if strings.HasPrefix(prefix, "...") {
			fragment := strings.TrimPrefix(prefix, "...")
			if pipe := strings.LastIndex(fragment, "|"); pipe != -1 {
				replacement = "..." + strings.TrimSpace(fragment[pipe+1:])
			}
		}
		snippet = replacement + snippet[end+2:]
	}
}

func splitWikilinkTarget(target string) (string, string) {
	parts := strings.SplitN(target, "|", 2)
	name := strings.TrimSpace(parts[0])
	label := name
	if len(parts) == 2 && strings.TrimSpace(parts[1]) != "" {
		label = strings.TrimSpace(parts[1])
	}
	return name, label
}

func newLinkIndex(entities []storage.Entity) entityLinkIndex {
	return newLinkIndexForPage(entities, PageData{})
}

func newLinkIndexForPage(entities []storage.Entity, page PageData) entityLinkIndex {
	index := make(map[string]storage.Entity, len(entities))
	for _, entity := range entities {
		key := comparableName(entity.Name)
		if key != "" {
			index[key] = entity
		}
	}
	return entityLinkIndex{entities: index, page: page}
}

func comparableName(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(value) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func displayLabel(id string) string {
	initialisms := map[string]string{
		"dm":  "DM",
		"npc": "NPC",
		"pc":  "PC",
		"id":  "ID",
	}
	parts := strings.Split(id, "_")
	for i, part := range parts {
		if part == "" {
			continue
		}
		lower := strings.ToLower(part)
		if value, ok := initialisms[lower]; ok {
			parts[i] = value
			continue
		}
		parts[i] = strings.ToUpper(part[:1]) + part[1:]
	}
	return strings.Join(parts, " ")
}

func sectionDisplayLabel(id string) string {
	if id == "relationships" {
		return "Relationship Notes"
	}
	return displayLabel(id)
}

func statusString(status *string) string {
	if status == nil {
		return ""
	}
	return *status
}

func statusLabel(status *string) string {
	return displayLabel(statusString(status))
}

func statusToneClass(status *string) string {
	switch strings.ToLower(statusString(status)) {
	case "dead", "destroyed", "resolved", "closed":
		return "status-text status-muted"
	case "missing", "unknown", "dormant":
		return "status-text status-uncertain"
	case "hidden":
		return "status-text status-hidden"
	default:
		return "status-text"
	}
}

func intString(value int64) string {
	return strconv.FormatInt(value, 10)
}
