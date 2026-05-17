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
}

type CreateLink struct {
	TypeID string
	Label  string
}

type ActiveSessionView struct {
	ID         int64
	Label      string
	Status     string
	BadgeText  string
	BadgeClass string
	URL        string
}

type OnboardingPageData struct {
	PageData
	Values OnboardingValues
	Error  string
}

type LoginPageData struct {
	PageData
	Next     string
	Username string
	Error    string
}

type OnboardingValues struct {
	Name    string
	System  string
	Premise string
	PCs     string
}

type CampaignFormPageData struct {
	PageData
	Values   CampaignFormValues
	ImageURL string
	Error    string
}

type CampaignFormValues struct {
	Name    string
	System  string
	Premise string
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
	Campaign          storage.Campaign
	Entity            storage.Entity
	Type              string
	TypeName          string
	Fields            []FieldView
	Sections          []SectionView
	BacklinkGroups    []BacklinkGroup
	ImageURL          string
	Archived          bool
	Session           SessionDetailView
	IsActiveSession   bool
	CanEdit           bool
	CanArchiveRestore bool
}

type SessionNotesPageData struct {
	PageData
	Campaign storage.Campaign
	Entity   storage.Entity
	Session  SessionDetailView
}

type SessionDetailView struct {
	IsSession    bool
	IsActive     bool
	IsDraft      bool
	IsCompleted  bool
	IsArchived   bool
	Label        string
	BadgeText    string
	BadgeClass   string
	RawNotes     string
	RawNotesHTML string
	RawNotesRows int
	HasRawNotes  bool
	CanSetActive bool
	CanComplete  bool
	CanArchive   bool
	CanRestore   bool
}

type FieldView struct {
	Label string
	Value string
	HTML  string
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
	Campaign    storage.Campaign
	Action      string
	SubmitLabel string
	CancelURL   string
	CancelLabel string
	Entity      storage.Entity
	Type        storage.EntityType
	TypeID      string
	TypeName    string
	Name        string
	Fields      []FormField
	Sections    []FormSection
	ImageURL    string
	Error       string
	IsNew       bool
	IsSession   bool
}

type FormField struct {
	Name      string
	Label     string
	Kind      string
	Value     string
	Checked   bool
	Required  bool
	ReadOnly  bool
	Options   []FormOption
	Promoted  bool
	FieldType string
}

type FormOption struct {
	Value string
	Label string
}

type FormSection struct {
	ID          string
	Label       string
	FieldName   string
	Value       string
	Placeholder string
	Required    bool
	Rows        int
}

type entityContent struct {
	Sections         map[string]any `json:"sections"`
	StructuredFields map[string]any `json:"structured_fields"`
}

var wikilinkPattern = regexp.MustCompile(`\[\[([^\]]+)\]\]`)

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

func marshalEntityContent(sections map[string]string, structuredFields map[string]any) (json.RawMessage, error) {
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
	data, err := json.Marshal(content)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func updateEntityContentSection(raw json.RawMessage, sectionID string, value string) (json.RawMessage, error) {
	content := parseEntityContent(raw)
	content.Sections[sectionID] = value
	return json.Marshal(content)
}

func sectionViews(def schemapkg.EntityType, entity storage.Entity, allEntities []storage.Entity) []SectionView {
	content := parseEntityContent(entity.Content)
	linkIndex := newLinkIndex(allEntities)
	known := make(map[string]bool, len(def.Sections))
	views := make([]SectionView, 0, len(def.Sections)+len(content.Sections))
	for _, id := range def.Sections {
		known[id] = true
		text := sectionText(content.Sections[id])
		views = append(views, SectionView{
			ID:    id,
			Label: displayLabel(id),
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
		text := sectionText(content.Sections[id])
		views = append(views, SectionView{
			ID:    id,
			Label: displayLabel(id),
			HTML:  renderMarkdown(text, linkIndex),
			Empty: strings.TrimSpace(text) == "",
		})
	}
	return views
}

func sessionDetailView(entity storage.Entity, campaign storage.Campaign, allEntities []storage.Entity) SessionDetailView {
	if entity.Type != storage.EntityTypeSession {
		return SessionDetailView{}
	}
	content := parseEntityContent(entity.Content)
	rawNotes := strings.TrimSpace(sectionText(content.Sections["raw_notes"]))
	isArchived := entity.ArchivedAt != nil
	status := strings.ToLower(statusString(entity.Status))
	if status == "" {
		status = storage.SessionStatusDraft
	}
	isDraft := status == storage.SessionStatusDraft
	isCompleted := status == storage.SessionStatusCompleted
	label := sessionShortLabel(entity, content)
	stateLabel, badgeClass := sessionStateBadge(entity.Status, isArchived)
	return SessionDetailView{
		IsSession:    true,
		IsActive:     campaign.ActiveSessionID == entity.ID,
		IsDraft:      isDraft,
		IsCompleted:  isCompleted,
		IsArchived:   isArchived,
		Label:        label,
		BadgeText:    stateLabel,
		BadgeClass:   badgeClass,
		RawNotes:     rawNotes,
		RawNotesHTML: renderMarkdown(rawNotes, newLinkIndex(allEntities)),
		RawNotesRows: sessionNotesRows(rawNotes),
		HasRawNotes:  rawNotes != "",
		CanSetActive: !isArchived && campaign.ActiveSessionID != entity.ID,
		CanComplete:  !isArchived && !isCompleted,
		CanArchive:   !isArchived && isCompleted && campaign.ActiveSessionID != entity.ID,
		CanRestore:   isArchived,
	}
}

func sessionStateBadge(status *string, archived bool) (string, string) {
	state := strings.ToLower(statusString(status))
	if state == "" {
		state = storage.SessionStatusDraft
	}
	label := displayLabel(state)
	class := "session-state-badge session-state-" + state
	if archived {
		label = "Archived"
		class = "session-state-badge session-state-archived"
	}
	return label, class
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

func (a *App) backlinkGroups(backlinks []storage.EntityBacklink) []BacklinkGroup {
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
			URL:      "/entities/" + strconv.FormatInt(backlink.SourceEntityID, 10),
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

func (a *App) searchResultViews(results []storage.SearchResult, images map[int64]string) []SearchResultView {
	views := make([]SearchResultView, 0, len(results))
	for _, result := range results {
		views = append(views, SearchResultView{
			URL:         "/entities/" + strconv.FormatInt(result.Entity.ID, 10),
			Name:        result.Entity.Name,
			TypeName:    a.entityTypeName(result.Entity.Type),
			Status:      statusLabel(result.Entity.Status),
			Archived:    result.Entity.ArchivedAt != nil,
			SnippetHTML: renderSearchSnippet(result.Snippet),
			ThumbURL:    thumbURL(images[result.Entity.ID]),
		})
	}
	return views
}

func formSections(def schemapkg.EntityType, entity *storage.Entity) []FormSection {
	values := make(map[string]any)
	if entity != nil {
		values = parseEntityContent(entity.Content).Sections
	}
	required := make(map[string]bool, len(def.RequiredSections))
	for _, id := range def.RequiredSections {
		required[id] = true
	}
	sections := make([]FormSection, 0, len(def.Sections))
	for _, id := range def.Sections {
		value := sectionText(values[id])
		sections = append(sections, FormSection{
			ID:          id,
			Label:       displayLabel(id),
			FieldName:   "section_" + id,
			Value:       value,
			Placeholder: sectionPlaceholder(displayLabel(id)),
			Required:    required[id],
			Rows:        textareaRows(value),
		})
	}
	return sections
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
	case "affected entities", "dm notes", "key events", "knowledge state", "participants", "player recap", "relationships", "session history", "summary", "voice notes":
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

func fieldViews(def schemapkg.EntityType, entity storage.Entity, allEntities []storage.Entity) []FieldView {
	content := parseEntityContent(entity.Content)
	byID := make(map[int64]storage.Entity, len(allEntities))
	for _, candidate := range allEntities {
		byID[candidate.ID] = candidate
	}
	linkIndex := newLinkIndex(allEntities)
	views := make([]FieldView, 0, len(def.StructuredFields))
	for _, field := range def.StructuredFields {
		value := ""
		valueHTML := ""
		switch {
		case field.Name == "status" && field.Type == "status":
			value = statusLabel(entity.Status)
		case field.Name == "name_known" && field.Type == "bool":
			if entity.NameKnown {
				value = "yes"
			} else {
				value = "no"
			}
		case field.Name == "current_location" && field.Type == "ref:location":
			if entity.CurrentLocationID != nil {
				value = entityRefLabel(*entity.CurrentLocationID, byID)
				valueHTML = entityRefHTML(*entity.CurrentLocationID, byID)
			}
		case field.Name == "parent_location" && field.Type == "ref:location":
			if entity.ParentID != nil {
				value = entityRefLabel(*entity.ParentID, byID)
				valueHTML = entityRefHTML(*entity.ParentID, byID)
			}
		default:
			value = formValue(content.StructuredFields[field.Name])
			switch {
			case field.Type == "date":
				value = formatDateValue(value)
			case field.Type == "visibility" || strings.HasPrefix(field.Type, "enum:"):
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

func (a *App) indexColumnsFor(entityType storage.EntityType) []IndexColumn {
	def := a.schema.EntityTypes[string(entityType)]
	ids := cleanColumnIDs(def.IndexColumns)
	if len(ids) == 0 {
		if _, ok := a.schema.StatusVocabularyForEntity(string(entityType)); ok {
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

func (a *App) indexRowsFor(entityType storage.EntityType, columns []IndexColumn, entities []storage.Entity, allEntities []storage.Entity, images map[int64]string) []IndexRow {
	sortEntitiesForIndex(entityType, entities)
	byID := make(map[int64]storage.Entity, len(allEntities))
	for _, entity := range allEntities {
		byID[entity.ID] = entity
	}
	linkIndex := newLinkIndex(allEntities)
	rows := make([]IndexRow, 0, len(entities))
	for _, entity := range entities {
		content := parseEntityContent(entity.Content)
		row := IndexRow{
			Entity:   entity,
			Cells:    make([]IndexCell, 0, len(columns)),
			ThumbURL: thumbURL(images[entity.ID]),
		}
		for _, column := range columns {
			row.Cells = append(row.Cells, indexCellFor(column.ID, entity, content, byID, linkIndex))
		}
		rows = append(rows, row)
	}
	return rows
}

func displayImageURL(hash string) string {
	if hash == "" {
		return ""
	}
	return "/uploads/" + hash + ".jpg"
}

func thumbURL(hash string) string {
	if hash == "" {
		return ""
	}
	return "/uploads/" + hash + "-thumb.jpg"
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

func indexCellFor(columnID string, entity storage.Entity, content entityContent, entities map[int64]storage.Entity, links map[string]storage.Entity) IndexCell {
	var cell IndexCell
	switch columnID {
	case "name":
		cell = indexHTMLCell(entityLinkHTML(entity), false)
	case "status":
		value := statusLabel(entity.Status)
		if value == "" {
			value = displayLabel(structuredValue(content, "status"))
		}
		cell = indexTextCell(value, true)
	case "current_location":
		if entity.CurrentLocationID != nil {
			cell = indexHTMLCell(entityRefHTML(*entity.CurrentLocationID, entities), false)
			break
		}
		cell = indexRefTextCell(structuredValue(content, "current_location"), links)
	case "parent":
		if entity.ParentID != nil {
			cell = indexHTMLCell(entityRefHTML(*entity.ParentID, entities), false)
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
		cell = lastTouchedCell(entity, entities)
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

func indexRefTextCell(value string, links map[string]storage.Entity) IndexCell {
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

func entityLinkHTML(entity storage.Entity) string {
	return `<a href="/entities/` + strconv.FormatInt(entity.ID, 10) + `">` + html.EscapeString(entity.Name) + `</a>`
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

func lastTouchedCell(entity storage.Entity, entities map[int64]storage.Entity) IndexCell {
	session, ok := entities[entity.LastModifiedInSessionID]
	if !ok || session.Type != storage.EntityTypeSession {
		return indexTextCell("manual", true)
	}
	if _, label, ok := sessionNumberParts(parseEntityContent(session.Content), session.Content); ok {
		return indexHTMLCell(`<a href="/entities/`+strconv.FormatInt(session.ID, 10)+`">session #`+html.EscapeString(label)+`</a>`, false)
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

func entityRefHTML(id int64, entities map[int64]storage.Entity) string {
	if entity, ok := entities[id]; ok {
		return `<a href="/entities/` + strconv.FormatInt(entity.ID, 10) + `">` + html.EscapeString(entity.Name) + `</a>`
	}
	return html.EscapeString("entity #" + strconv.FormatInt(id, 10))
}

func renderFieldInline(value string, links map[string]storage.Entity) string {
	return renderInline(value, links)
}

func renderRefFieldInline(value string, links map[string]storage.Entity) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if wikilinkPattern.MatchString(value) {
		return renderInline(value, links)
	}
	if entity, ok := links[comparableName(value)]; ok {
		return `<a href="/entities/` + strconv.FormatInt(entity.ID, 10) + `">` + html.EscapeString(value) + `</a>`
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

func renderMarkdown(input string, links map[string]storage.Entity) string {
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

func renderInline(input string, links map[string]storage.Entity) string {
	var out strings.Builder
	last := 0
	matches := wikilinkPattern.FindAllStringSubmatchIndex(input, -1)
	for _, match := range matches {
		out.WriteString(html.EscapeString(input[last:match[0]]))
		target := input[match[2]:match[3]]
		name, label := splitWikilinkTarget(target)
		if entity, ok := links[comparableName(name)]; ok {
			out.WriteString(`<a href="/entities/`)
			out.WriteString(strconv.FormatInt(entity.ID, 10))
			out.WriteString(`">`)
			out.WriteString(html.EscapeString(label))
			out.WriteString(`</a>`)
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

func newLinkIndex(entities []storage.Entity) map[string]storage.Entity {
	index := make(map[string]storage.Entity, len(entities))
	for _, entity := range entities {
		key := comparableName(entity.Name)
		if key != "" {
			index[key] = entity
		}
	}
	return index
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
