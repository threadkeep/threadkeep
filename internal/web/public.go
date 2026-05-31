package web

import (
	"context"
	"crypto/subtle"
	"errors"
	"html"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/threadkeep/threadkeep/internal/storage"
)

func (a *App) handleRegenerateShareLink(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireCampaign(w, r); !ok {
		return
	}
	token, err := storage.NewCampaignShareToken()
	if err != nil {
		a.serverError(w, err)
		return
	}
	if _, err := a.store.SetCampaignShareToken(r.Context(), token); err != nil {
		a.serverError(w, err)
		return
	}
	http.Redirect(w, r, "/settings", http.StatusSeeOther)
}

func (a *App) handlePublicWiki(w http.ResponseWriter, r *http.Request) {
	campaign, page, ok := a.requirePublicCampaign(w, r)
	if !ok {
		return
	}
	ctx := storage.WithCampaignID(r.Context(), campaign.ID)
	entities, err := a.store.ListEntities(ctx, storage.EntityFilter{})
	if err != nil {
		a.serverError(w, err)
		return
	}
	visibleEntities := a.playerVisibleEntities(entities)
	page.CreateLinks = a.publicBrowseLinks(visibleEntities)
	images, err := a.loadEntityImageHashes(ctx)
	if err != nil {
		a.serverError(w, err)
		return
	}
	recentSessionEntities := recentSessions(visibleEntities, 5)
	sessionColumns := a.publicIndexColumnsFor(storage.EntityTypeSession, recentSessionEntities, visibleEntities)
	recentSessionRows := a.indexRowsFor(storage.EntityTypeSession, sessionColumns, recentSessionEntities, visibleEntities, images, page)
	page.PreviewJSON = a.wikilinkPreviewJSONForEntitiesForPage(ctx, mergePreviewEntities(
		previewEntitiesForText(campaign.Premise, visibleEntities),
		a.publicPreviewEntitiesForIndexRows(recentSessionRows, visibleEntities),
	), page)
	a.render(w, r, WikiPage(WikiPageData{
		PageData:             page,
		Campaign:             campaign,
		PremiseHTML:          renderMarkdown(campaign.Premise, newLinkIndexForPage(visibleEntities, page)),
		BannerURL:            page.ImageURL(campaign.ImageHash),
		Counts:               a.nonZeroEntityCounts(visibleEntities),
		RecentSessionColumns: sessionColumns,
		RecentSessions:       recentSessionRows,
	}))
}

func (a *App) handlePublicSearch(w http.ResponseWriter, r *http.Request) {
	campaign, page, ok := a.requirePublicCampaign(w, r)
	if !ok {
		return
	}
	ctx := storage.WithCampaignID(r.Context(), campaign.ID)
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	entities, err := a.store.ListEntities(ctx, storage.EntityFilter{})
	if err != nil {
		a.serverError(w, err)
		return
	}
	images, err := a.loadEntityImageHashes(ctx)
	if err != nil {
		a.serverError(w, err)
		return
	}
	visibleEntities := a.playerVisibleEntities(entities)
	page.CreateLinks = a.publicBrowseLinks(visibleEntities)
	page.Title = "Search"
	page.SearchQuery = query
	a.render(w, r, SearchPage(SearchPageData{
		PageData: page,
		Query:    query,
		Searched: query != "",
		Results:  a.publicSearchResultViews(query, visibleEntities, images, page),
	}))
}

func (a *App) handlePublicSettings(w http.ResponseWriter, r *http.Request) {
	campaign, page, ok := a.requirePublicCampaign(w, r)
	if !ok {
		return
	}
	ctx := storage.WithCampaignID(r.Context(), campaign.ID)
	entities, err := a.store.ListEntities(ctx, storage.EntityFilter{})
	if err != nil {
		a.serverError(w, err)
		return
	}
	page.Title = "Settings"
	page.CreateLinks = a.publicBrowseLinks(a.playerVisibleEntities(entities))
	a.render(w, r, SettingsPage(SettingsPageData{
		PageData: page,
	}))
}

func (a *App) handlePublicEntityDetail(w http.ResponseWriter, r *http.Request) {
	campaign, page, ok := a.requirePublicCampaign(w, r)
	if !ok {
		return
	}
	ctx := storage.WithCampaignID(r.Context(), campaign.ID)
	idValue := r.PathValue("id")
	id, err := strconv.ParseInt(idValue, 10, 64)
	if err != nil || id <= 0 {
		a.handlePublicEntityTypeIndex(w, r, campaign, page, idValue)
		return
	}
	entity, err := a.store.GetEntity(ctx, id)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		a.serverError(w, err)
		return
	}
	if !a.isPlayerVisibleEntity(entity) {
		http.NotFound(w, r)
		return
	}
	allEntities, err := a.store.ListEntities(ctx, storage.EntityFilter{})
	if err != nil {
		a.serverError(w, err)
		return
	}
	visibleEntities := a.playerVisibleEntities(allEntities)
	page.CreateLinks = a.publicBrowseLinks(visibleEntities)
	backlinks, err := a.store.ListBacklinks(ctx, storage.BacklinkFilter{TargetEntityID: entity.ID})
	if err != nil {
		a.serverError(w, err)
		return
	}
	backlinks = a.publicBacklinksForEntity(entity, backlinks, visibleEntities)
	relationships, err := a.store.ListRelationships(ctx, storage.RelationshipFilter{EntityID: entity.ID})
	if err != nil {
		a.serverError(w, err)
		return
	}
	def := a.schema.EntityTypes[string(entity.Type)]
	page.Title = entity.Name
	sections := a.sectionViews(def, entity, visibleEntities, page)
	session := a.sessionDetailView(entity, campaign, visibleEntities, page)
	if session.IsSession {
		sections = filterSessionSections(sections)
	}
	page.PreviewJSON = a.wikilinkPreviewJSONForEntitiesForPage(ctx, mergePreviewEntities(
		a.publicPreviewEntitiesForEntity(entity, visibleEntities),
		relationshipOtherEntities(entity.ID, relationships, visibleEntities),
	), page)
	a.render(w, r, EntityDetailPage(EntityDetailPageData{
		PageData:        page,
		Campaign:        campaign,
		Entity:          entity,
		Type:            string(entity.Type),
		TypeName:        a.entityTypeName(entity.Type),
		Fields:          a.fieldViews(def, entity, visibleEntities, page),
		Relationships:   a.relationshipSectionView(entity, relationships, visibleEntities, page),
		Sections:        sections,
		ImageURL:        page.ImageURL(a.entityImageHash(ctx, entity.ID)),
		BacklinkGroups:  a.backlinkGroups(backlinks, page),
		Archived:        entity.ArchivedAt != nil,
		Session:         session,
		IsActiveSession: false,
		ShowBacklinks:   true,
	}))
}

func (a *App) handlePublicEntityTypeIndex(w http.ResponseWriter, r *http.Request, campaign storage.Campaign, page PageData, typeID string) {
	ctx := storage.WithCampaignID(r.Context(), campaign.ID)
	entityType, ok := a.entityTypeFromID(typeID)
	if !ok {
		http.NotFound(w, r)
		return
	}
	allEntities, err := a.store.ListEntities(ctx, storage.EntityFilter{})
	if err != nil {
		a.serverError(w, err)
		return
	}
	images, err := a.loadEntityImageHashes(ctx)
	if err != nil {
		a.serverError(w, err)
		return
	}
	visibleEntities := a.playerVisibleEntities(allEntities)
	page.CreateLinks = a.publicBrowseLinks(visibleEntities)
	entities := indexEntitiesByType(visibleEntities, entityType, false)
	label := a.entityTypeName(entityType)
	plural := pluralEntityTypeName(label)
	page.Title = plural
	columns := a.publicIndexColumnsFor(entityType, entities, visibleEntities)
	rows := a.indexRowsFor(entityType, columns, entities, visibleEntities, images, page)
	page.PreviewJSON = a.wikilinkPreviewJSONForEntitiesForPage(ctx, a.publicPreviewEntitiesForIndexRows(rows, visibleEntities), page)
	a.render(w, r, EntityIndexPage(EntityIndexPageData{
		PageData:   page,
		Campaign:   campaign,
		TypeID:     string(entityType),
		TypeName:   label,
		PluralName: plural,
		CountLabel: entityCountLabel(len(entities), label, plural),
		Columns:    columns,
		Rows:       rows,
	}))
}

func (a *App) handlePublicServeUpload(w http.ResponseWriter, r *http.Request) {
	campaign, _, ok := a.requirePublicCampaign(w, r)
	if !ok {
		return
	}
	hash := uploadHashFromFilename(r.PathValue("filename"))
	if hash == "" {
		http.NotFound(w, r)
		return
	}
	ctx := storage.WithCampaignID(r.Context(), campaign.ID)
	allowed, err := a.publicUploadAllowed(ctx, campaign, hash)
	if err != nil {
		a.serverError(w, err)
		return
	}
	if !allowed {
		http.NotFound(w, r)
		return
	}
	a.handleServeUpload(w, r)
}

func (a *App) handlePublicNotFound(w http.ResponseWriter, r *http.Request) {
	http.NotFound(w, r)
}

func (a *App) requirePublicCampaign(w http.ResponseWriter, r *http.Request) (storage.Campaign, PageData, bool) {
	token := strings.TrimSpace(r.PathValue("token"))
	campaign, err := a.store.GetCampaignByShareToken(r.Context(), token)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			http.NotFound(w, r)
			return storage.Campaign{}, PageData{}, false
		}
		a.serverError(w, err)
		return storage.Campaign{}, PageData{}, false
	}
	return campaign, a.publicPageData(campaign.Name, token), true
}

func (a *App) publicPageData(title string, token string) PageData {
	return PageData{
		Title:         title,
		PublicView:    true,
		ShareBasePath: "/share/" + url.PathEscape(token),
	}
}

func (a *App) ensureCampaignShareToken(ctx context.Context, campaign storage.Campaign) (storage.Campaign, error) {
	if strings.TrimSpace(campaign.ShareToken) != "" {
		return campaign, nil
	}
	token, err := storage.NewCampaignShareToken()
	if err != nil {
		return storage.Campaign{}, err
	}
	return a.store.SetCampaignShareToken(ctx, token)
}

func shareTokenMatches(input string, stored string) bool {
	input = strings.TrimSpace(input)
	stored = strings.TrimSpace(stored)
	if input == "" || stored == "" || len(input) != len(stored) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(input), []byte(stored)) == 1
}

func absoluteShareURL(r *http.Request, token string) string {
	scheme := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0])
	if scheme == "" {
		if r.TLS != nil {
			scheme = "https"
		} else {
			scheme = "http"
		}
	}
	host := r.Host
	if host == "" {
		host = "localhost"
	}
	return scheme + "://" + host + "/share/" + url.PathEscape(token)
}

func (a *App) playerVisibleEntities(entities []storage.Entity) []storage.Entity {
	visible := make([]storage.Entity, 0, len(entities))
	for _, entity := range entities {
		if a.isPlayerVisibleEntity(entity) {
			visible = append(visible, entity)
		}
	}
	return visible
}

func (a *App) publicBrowseLinks(entities []storage.Entity) []CreateLink {
	counts := a.nonZeroEntityCounts(entities)
	links := make([]CreateLink, 0, len(counts))
	for _, count := range counts {
		links = append(links, CreateLink{
			TypeID: count.TypeID,
			Label:  count.Label,
		})
	}
	return links
}

func (a *App) isPlayerVisibleEntity(entity storage.Entity) bool {
	if entity.ArchivedAt != nil {
		return false
	}
	return entityVisibility(entity) == storage.VisibilityPublic
}

func entityVisibility(entity storage.Entity) storage.Visibility {
	value := strings.TrimSpace(formValue(parseEntityContent(entity.Content).StructuredFields["visibility"]))
	if value == string(storage.VisibilityPublic) {
		return storage.VisibilityPublic
	}
	return storage.VisibilityDMOnly
}

func (a *App) publicIndexColumnsFor(entityType storage.EntityType, entities []storage.Entity, allEntities []storage.Entity) []IndexColumn {
	columns := a.indexColumnsFor(entityType)
	filtered := make([]IndexColumn, 0, len(columns))
	byID := entitiesByID(allEntities)
	for _, column := range columns {
		if column.ID == "name" {
			filtered = append(filtered, column)
			continue
		}
		if column.ID == "last_touched" {
			continue
		}
		if a.publicIndexColumnHasVisibleValue(column.ID, entities, byID) {
			filtered = append(filtered, column)
		}
	}
	if len(filtered) == 0 {
		return []IndexColumn{{ID: "name", Label: indexColumnLabel("name")}}
	}
	return filtered
}

func (a *App) publicIndexColumnHasVisibleValue(columnID string, entities []storage.Entity, allEntities map[int64]storage.Entity) bool {
	for _, entity := range entities {
		content := parseEntityContent(entity.Content)
		if !a.publicIndexCellVisible(entity, content, columnID) {
			continue
		}
		switch columnID {
		case "status":
			if statusLabel(entity.Status) != "" || structuredValue(content, "status") != "" {
				return true
			}
		case "current_location":
			if entity.CurrentLocationID != nil {
				if _, ok := allEntities[*entity.CurrentLocationID]; ok {
					return true
				}
				continue
			}
			if structuredValue(content, "current_location") != "" {
				return true
			}
		case "parent":
			if entity.ParentID != nil {
				if _, ok := allEntities[*entity.ParentID]; ok {
					return true
				}
				continue
			}
			if structuredValue(content, "parent_location") != "" || structuredValue(content, "parent") != "" {
				return true
			}
		case "stance":
			if structuredValue(content, "stance_toward_party") != "" || structuredValue(content, "stance") != "" {
				return true
			}
		case "number":
			if _, _, ok := sessionNumberParts(content, entity.Content); ok {
				return true
			}
		case "date":
			if sessionIndexDate(content) != "" {
				return true
			}
		default:
			if structuredValue(content, indexColumnFieldID(columnID)) != "" {
				return true
			}
		}
	}
	return false
}

func (a *App) publicSearchResultViews(query string, entities []storage.Entity, images map[int64]string, page PageData) []SearchResultView {
	tokens := publicSearchTokens(query)
	if len(tokens) == 0 {
		return nil
	}
	results := make([]SearchResultView, 0)
	for _, entity := range entities {
		parts := a.publicSearchParts(entity)
		if !publicSearchMatches(parts, tokens) {
			continue
		}
		results = append(results, SearchResultView{
			URL:         page.EntityPath(entity.ID),
			Name:        entity.Name,
			TypeName:    a.entityTypeName(entity.Type),
			Status:      publicStatusLabel(entity, a.statusVisibleForPage(entity, page)),
			Archived:    false,
			SnippetHTML: publicSearchSnippetHTML(parts, tokens),
			ThumbURL:    page.ThumbURL(images[entity.ID]),
		})
		if len(results) >= 50 {
			break
		}
	}
	sort.SliceStable(results, func(i, j int) bool {
		if results[i].TypeName != results[j].TypeName {
			return results[i].TypeName < results[j].TypeName
		}
		return strings.ToLower(results[i].Name) < strings.ToLower(results[j].Name)
	})
	return results
}

func (a *App) publicSearchParts(entity storage.Entity) []string {
	content := parseEntityContent(entity.Content)
	parts := []string{entity.Name, a.entityTypeName(entity.Type)}
	def, ok := a.schema.EntityTypes[string(entity.Type)]
	if !ok {
		return parts
	}
	for _, field := range def.StructuredFields {
		if a.effectiveFieldVisibility(entity.Type, field.Name, content.VisibilityOverrides) != storage.VisibilityPublic {
			continue
		}
		switch {
		case field.Name == "status" && field.Type == "status":
			parts = append(parts, statusLabel(entity.Status))
		case field.Type == "visibility":
			continue
		default:
			parts = append(parts, formValue(content.StructuredFields[field.Name]))
		}
	}
	for _, section := range def.Sections {
		if a.effectiveSectionVisibility(entity.Type, section, content.VisibilityOverrides) != storage.VisibilityPublic {
			continue
		}
		parts = append(parts, sectionText(content.Sections[section]))
	}
	return parts
}

func (a *App) publicBacklinksForEntity(target storage.Entity, backlinks []storage.EntityBacklink, visibleEntities []storage.Entity) []storage.EntityBacklink {
	if len(backlinks) == 0 {
		return nil
	}
	visibleByID := entitiesByID(visibleEntities)
	linkIndex := newLinkIndex(visibleEntities)
	filtered := make([]storage.EntityBacklink, 0, len(backlinks))
	for _, backlink := range backlinks {
		source, ok := visibleByID[backlink.SourceEntityID]
		if !ok {
			continue
		}
		if a.publicEntityLinksToTarget(source, target.ID, linkIndex) {
			filtered = append(filtered, backlink)
		}
	}
	return filtered
}

func (a *App) publicEntityLinksToTarget(source storage.Entity, targetID int64, linkIndex entityLinkIndex) bool {
	def, ok := a.schema.EntityTypes[string(source.Type)]
	if !ok {
		return false
	}
	content := parseEntityContent(source.Content)
	for _, field := range def.StructuredFields {
		if a.effectiveFieldVisibility(source.Type, field.Name, content.VisibilityOverrides) != storage.VisibilityPublic {
			continue
		}
		if textLinksToEntity(formValue(content.StructuredFields[field.Name]), linkIndex, targetID) {
			return true
		}
	}
	for _, section := range def.Sections {
		if a.effectiveSectionVisibility(source.Type, section, content.VisibilityOverrides) != storage.VisibilityPublic {
			continue
		}
		if textLinksToEntity(sectionText(content.Sections[section]), linkIndex, targetID) {
			return true
		}
	}
	return false
}

func textLinksToEntity(text string, linkIndex entityLinkIndex, targetID int64) bool {
	if strings.TrimSpace(text) == "" {
		return false
	}
	matches := wikilinkPattern.FindAllStringSubmatch(text, -1)
	for _, match := range matches {
		if len(match) < 2 {
			continue
		}
		name, _ := splitWikilinkTarget(match[1])
		entity, ok := linkIndex.lookup(name)
		if ok && entity.ID == targetID {
			return true
		}
	}
	return false
}

func publicStatusLabel(entity storage.Entity, visible bool) string {
	if !visible {
		return ""
	}
	return statusLabel(entity.Status)
}

func publicSearchMatches(parts []string, tokens []string) bool {
	joined := strings.ToLower(strings.Join(parts, "\n"))
	for _, token := range tokens {
		if !strings.Contains(joined, token) {
			return false
		}
	}
	return true
}

func publicSearchSnippetHTML(parts []string, tokens []string) string {
	for _, part := range parts {
		if publicSearchMatches([]string{part}, tokens) {
			return html.EscapeString(publicSnippetText(part, tokens))
		}
	}
	for _, part := range parts {
		for _, token := range tokens {
			if strings.Contains(strings.ToLower(part), token) {
				return html.EscapeString(publicSnippetText(part, []string{token}))
			}
		}
	}
	return ""
}

func publicSnippetText(value string, tokens []string) string {
	value = stripSnippetWikilinkMarkup(value)
	value = strings.Join(strings.Fields(value), " ")
	if value == "" {
		return ""
	}
	lower := strings.ToLower(value)
	first := -1
	for _, token := range tokens {
		if idx := strings.Index(lower, token); idx >= 0 && (first == -1 || idx < first) {
			first = idx
		}
	}
	if first == -1 || len([]rune(value)) <= 180 {
		return value
	}
	start := first - 70
	if start < 0 {
		start = 0
	}
	end := start + 180
	if end > len(value) {
		end = len(value)
	}
	snippet := strings.TrimSpace(value[start:end])
	if start > 0 {
		snippet = "..." + snippet
	}
	if end < len(value) {
		snippet += "..."
	}
	return snippet
}

func publicSearchTokens(query string) []string {
	query = strings.ToLower(query)
	var tokens []string
	var current strings.Builder
	flush := func() {
		if current.Len() == 0 {
			return
		}
		tokens = append(tokens, current.String())
		current.Reset()
	}
	for _, r := range query {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			current.WriteRune(r)
			continue
		}
		flush()
	}
	flush()
	return tokens
}

func (a *App) publicUploadAllowed(ctx context.Context, campaign storage.Campaign, hash string) (bool, error) {
	if hash == "" {
		return false, nil
	}
	if campaign.ImageHash == hash {
		return true, nil
	}
	attachments, err := a.store.ListAttachments(ctx, storage.AttachmentFilter{Kind: storage.AttachmentKindPrimaryImage})
	if err != nil {
		return false, err
	}
	entities, err := a.store.ListEntities(ctx, storage.EntityFilter{})
	if err != nil {
		return false, err
	}
	visibleIDs := make(map[int64]bool, len(entities))
	for _, entity := range entities {
		if a.isPlayerVisibleEntity(entity) {
			visibleIDs[entity.ID] = true
		}
	}
	for _, attachment := range attachments {
		if attachment.Hash == hash && visibleIDs[attachment.EntityID] {
			return true, nil
		}
	}
	return false, nil
}

func uploadHashFromFilename(filename string) string {
	filename = strings.TrimSpace(filename)
	filename = strings.TrimSuffix(filename, ".jpg")
	filename = strings.TrimSuffix(filename, "-thumb")
	if filename == "" || strings.Contains(filename, "/") || strings.Contains(filename, ".") {
		return ""
	}
	return filename
}
