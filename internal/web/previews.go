package web

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	schemapkg "github.com/threadkeep/threadkeep/internal/schema"
	"github.com/threadkeep/threadkeep/internal/storage"
)

const wikilinkPreviewExcerptLimit = 200

type wikilinkPreviewView struct {
	URL          string `json:"url"`
	Name         string `json:"name"`
	Type         string `json:"type"`
	Status       string `json:"status,omitempty"`
	Meta         string `json:"meta"`
	Excerpt      string `json:"excerpt,omitempty"`
	ThumbnailURL string `json:"thumbnail_url,omitempty"`
}

func (a *App) wikilinkPreviewJSONForEntities(ctx context.Context, entities []storage.Entity) string {
	return a.wikilinkPreviewJSONForEntitiesForPage(ctx, entities, PageData{})
}

func (a *App) wikilinkPreviewJSONForEntitiesForPage(ctx context.Context, entities []storage.Entity, page PageData) string {
	if len(entities) == 0 {
		return "{}"
	}
	images, err := a.loadEntityImageHashes(ctx)
	if err != nil {
		images = nil
	}
	previews := make(map[string]wikilinkPreviewView, len(entities))
	for _, entity := range entities {
		if entity.ID == 0 {
			continue
		}
		previews[strconv.FormatInt(entity.ID, 10)] = a.wikilinkPreviewView(entity, images[entity.ID], page)
	}
	data, err := json.Marshal(previews)
	if err != nil {
		return "{}"
	}
	return string(data)
}

func previewEntitiesForText(text string, allEntities []storage.Entity) []storage.Entity {
	linkIndex := newLinkIndex(allEntities)
	out := make(map[int64]storage.Entity)
	collectLinkedEntitiesFromText(text, linkIndex, out)
	return sortedPreviewEntities(out)
}

func previewEntitiesForEntity(entity storage.Entity, allEntities []storage.Entity) []storage.Entity {
	byID := entitiesByID(allEntities)
	linkIndex := newLinkIndex(allEntities)
	out := make(map[int64]storage.Entity)
	collectPromotedEntityRefs(entity, byID, out)
	content := parseEntityContent(entity.Content)
	for _, value := range content.Sections {
		collectLinkedEntitiesFromText(sectionText(value), linkIndex, out)
	}
	for _, value := range content.StructuredFields {
		collectEntityRefsFromValue(formValue(value), linkIndex, out)
	}
	return sortedPreviewEntities(out)
}

func (a *App) publicPreviewEntitiesForEntity(entity storage.Entity, allEntities []storage.Entity) []storage.Entity {
	def, ok := a.schema.EntityTypes[string(entity.Type)]
	if !ok {
		return nil
	}
	byID := entitiesByID(allEntities)
	linkIndex := newLinkIndex(allEntities)
	out := make(map[int64]storage.Entity)
	content := parseEntityContent(entity.Content)
	for _, field := range a.detailFields(def, entity.Type) {
		if a.effectiveFieldVisibility(entity.Type, field.Name, content.VisibilityOverrides) != storage.VisibilityPublic {
			continue
		}
		collectPublicFieldPreviewEntities(entity, content, field.Name, field.Type, byID, linkIndex, out)
	}
	for _, section := range def.Sections {
		if a.effectiveSectionVisibility(entity.Type, section, content.VisibilityOverrides) != storage.VisibilityPublic {
			continue
		}
		collectLinkedEntitiesFromText(sectionText(content.Sections[section]), linkIndex, out)
	}
	return sortedPreviewEntities(out)
}

func previewEntitiesForIndexRows(rows []IndexRow, allEntities []storage.Entity) []storage.Entity {
	byID := entitiesByID(allEntities)
	linkIndex := newLinkIndex(allEntities)
	out := make(map[int64]storage.Entity)
	for _, row := range rows {
		addPreviewEntity(row.Entity, out)
		collectPromotedEntityRefs(row.Entity, byID, out)
		content := parseEntityContent(row.Entity.Content)
		for _, value := range content.StructuredFields {
			collectEntityRefsFromValue(formValue(value), linkIndex, out)
		}
	}
	return sortedPreviewEntities(out)
}

func (a *App) publicPreviewEntitiesForIndexRows(rows []IndexRow, allEntities []storage.Entity) []storage.Entity {
	byID := entitiesByID(allEntities)
	linkIndex := newLinkIndex(allEntities)
	out := make(map[int64]storage.Entity)
	for _, row := range rows {
		addPreviewEntity(row.Entity, out)
		content := parseEntityContent(row.Entity.Content)
		def := a.schema.EntityTypes[string(row.Entity.Type)]
		for _, cell := range row.Cells {
			fieldName := indexColumnFieldID(cell.ID)
			if fieldName == "" || fieldName == "name" {
				continue
			}
			if !a.publicIndexCellVisible(row.Entity, content, cell.ID) {
				continue
			}
			collectPublicFieldPreviewEntities(row.Entity, content, fieldName, structuredFieldType(def, fieldName), byID, linkIndex, out)
		}
	}
	return sortedPreviewEntities(out)
}

func previewEntitiesForActivityItems(items []ActivityItem) []storage.Entity {
	out := make(map[int64]storage.Entity)
	for _, item := range items {
		addPreviewEntity(item.Entity, out)
	}
	return sortedPreviewEntities(out)
}

func mergePreviewEntities(groups ...[]storage.Entity) []storage.Entity {
	out := make(map[int64]storage.Entity)
	for _, group := range groups {
		for _, entity := range group {
			addPreviewEntity(entity, out)
		}
	}
	return sortedPreviewEntities(out)
}

func structuredFieldType(def schemapkg.EntityType, fieldName string) string {
	for _, field := range def.StructuredFields {
		if field.Name == fieldName {
			return field.Type
		}
	}
	if fieldName == "status" {
		return "status"
	}
	return ""
}

func collectPublicFieldPreviewEntities(entity storage.Entity, content entityContent, fieldName string, fieldType string, byID map[int64]storage.Entity, links entityLinkIndex, out map[int64]storage.Entity) {
	switch fieldName {
	case "current_location":
		if entity.CurrentLocationID != nil {
			addPreviewEntity(byID[*entity.CurrentLocationID], out)
			return
		}
	case "parent_location":
		if entity.ParentID != nil {
			addPreviewEntity(byID[*entity.ParentID], out)
			return
		}
	}
	value := formValue(content.StructuredFields[fieldName])
	if strings.HasPrefix(fieldType, "ref:") {
		collectEntityRefsFromValue(value, links, out)
		return
	}
	collectLinkedEntitiesFromText(value, links, out)
}

func collectPromotedEntityRefs(entity storage.Entity, byID map[int64]storage.Entity, out map[int64]storage.Entity) {
	if entity.CurrentLocationID != nil {
		addPreviewEntity(byID[*entity.CurrentLocationID], out)
	}
	if entity.ParentID != nil {
		addPreviewEntity(byID[*entity.ParentID], out)
	}
}

func collectLinkedEntitiesFromText(text string, links entityLinkIndex, out map[int64]storage.Entity) {
	matches := wikilinkPattern.FindAllStringSubmatch(text, -1)
	for _, match := range matches {
		if len(match) < 2 {
			continue
		}
		name, _ := splitWikilinkTarget(match[1])
		if entity, ok := links.lookup(name); ok {
			addPreviewEntity(entity, out)
		}
	}
}

func collectEntityRefsFromValue(value string, links entityLinkIndex, out map[int64]storage.Entity) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	collectLinkedEntitiesFromText(value, links, out)
	if entity, ok := links.lookup(value); ok {
		addPreviewEntity(entity, out)
	}
}

func entitiesByID(entities []storage.Entity) map[int64]storage.Entity {
	byID := make(map[int64]storage.Entity, len(entities))
	for _, entity := range entities {
		byID[entity.ID] = entity
	}
	return byID
}

func addPreviewEntity(entity storage.Entity, out map[int64]storage.Entity) {
	if entity.ID == 0 {
		return
	}
	out[entity.ID] = entity
}

func sortedPreviewEntities(values map[int64]storage.Entity) []storage.Entity {
	entities := make([]storage.Entity, 0, len(values))
	for _, entity := range values {
		entities = append(entities, entity)
	}
	sort.Slice(entities, func(i, j int) bool {
		return entities[i].ID < entities[j].ID
	})
	return entities
}

func (a *App) wikilinkPreviewView(entity storage.Entity, imageHash string, page PageData) wikilinkPreviewView {
	entityType := a.entityTypeName(entity.Type)
	status := statusLabel(entity.Status)
	if !a.statusVisibleForPage(entity, page) {
		status = ""
	}
	meta := entityType
	if status != "" {
		meta += " · " + status
	}
	excerpt := a.previewPrimarySection(entity)
	if page.PublicView {
		excerpt = a.previewPublicSection(entity)
	}
	return wikilinkPreviewView{
		URL:          page.EntityPath(entity.ID),
		Name:         entity.Name,
		Type:         entityType,
		Status:       status,
		Meta:         meta,
		Excerpt:      excerpt,
		ThumbnailURL: page.ThumbURL(imageHash),
	}
}

func (a *App) previewPrimarySection(entity storage.Entity) string {
	content := parseEntityContent(entity.Content)
	return previewExcerpt(sectionText(content.Sections[a.primarySectionFor(entity.Type)]), wikilinkPreviewExcerptLimit)
}

func (a *App) previewPublicSection(entity storage.Entity) string {
	content := parseEntityContent(entity.Content)
	primary := a.primarySectionFor(entity.Type)
	if a.effectiveSectionVisibility(entity.Type, primary, content.VisibilityOverrides) == storage.VisibilityPublic {
		if excerpt := previewExcerpt(sectionText(content.Sections[primary]), wikilinkPreviewExcerptLimit); excerpt != "" {
			return excerpt
		}
	}
	def, ok := a.schema.EntityTypes[string(entity.Type)]
	if !ok {
		return ""
	}
	for _, section := range def.Sections {
		if a.effectiveSectionVisibility(entity.Type, section, content.VisibilityOverrides) != storage.VisibilityPublic {
			continue
		}
		if excerpt := previewExcerpt(sectionText(content.Sections[section]), wikilinkPreviewExcerptLimit); excerpt != "" {
			return excerpt
		}
	}
	return ""
}

func (a *App) primarySectionFor(entityType storage.EntityType) string {
	def, ok := a.schema.EntityTypes[string(entityType)]
	if !ok {
		return "identity"
	}
	if def.PrimarySection != "" {
		return def.PrimarySection
	}
	for _, section := range def.Sections {
		if section == "identity" {
			return section
		}
	}
	if len(def.RequiredSections) > 0 {
		return def.RequiredSections[0]
	}
	if len(def.Sections) > 0 {
		return def.Sections[0]
	}
	return "identity"
}

func previewExcerpt(value string, limit int) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	value = stripSnippetWikilinkMarkup(value)
	value = strings.ReplaceAll(value, "\r\n", "\n")
	value = strings.ReplaceAll(value, "\r", "\n")
	lines := strings.Split(value, "\n")
	for i, line := range lines {
		line = strings.TrimSpace(line)
		line = strings.TrimPrefix(line, "- ")
		lines[i] = strings.TrimSpace(line)
	}
	value = strings.Join(strings.Fields(strings.Join(lines, " ")), " ")
	if limit <= 0 {
		return value
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	cut := limit - 3
	if cut < 1 {
		cut = limit
	}
	return strings.TrimSpace(string(runes[:cut])) + "..."
}
