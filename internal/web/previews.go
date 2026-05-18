package web

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"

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
		previews[strconv.FormatInt(entity.ID, 10)] = a.wikilinkPreviewView(entity, images[entity.ID])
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

func collectPromotedEntityRefs(entity storage.Entity, byID map[int64]storage.Entity, out map[int64]storage.Entity) {
	if entity.CurrentLocationID != nil {
		addPreviewEntity(byID[*entity.CurrentLocationID], out)
	}
	if entity.ParentID != nil {
		addPreviewEntity(byID[*entity.ParentID], out)
	}
}

func collectLinkedEntitiesFromText(text string, links map[string]storage.Entity, out map[int64]storage.Entity) {
	matches := wikilinkPattern.FindAllStringSubmatch(text, -1)
	for _, match := range matches {
		if len(match) < 2 {
			continue
		}
		name, _ := splitWikilinkTarget(match[1])
		if entity, ok := links[comparableName(name)]; ok {
			addPreviewEntity(entity, out)
		}
	}
}

func collectEntityRefsFromValue(value string, links map[string]storage.Entity, out map[int64]storage.Entity) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	collectLinkedEntitiesFromText(value, links, out)
	if entity, ok := links[comparableName(value)]; ok {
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

func (a *App) wikilinkPreviewView(entity storage.Entity, imageHash string) wikilinkPreviewView {
	entityType := a.entityTypeName(entity.Type)
	status := statusLabel(entity.Status)
	meta := entityType
	if status != "" {
		meta += " · " + status
	}
	return wikilinkPreviewView{
		URL:          "/entities/" + strconv.FormatInt(entity.ID, 10),
		Name:         entity.Name,
		Type:         entityType,
		Status:       status,
		Meta:         meta,
		Excerpt:      a.previewPrimarySection(entity),
		ThumbnailURL: thumbURL(imageHash),
	}
}

func (a *App) previewPrimarySection(entity storage.Entity) string {
	content := parseEntityContent(entity.Content)
	return previewExcerpt(sectionText(content.Sections[a.primarySectionFor(entity.Type)]), wikilinkPreviewExcerptLimit)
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
