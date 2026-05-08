package web

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	schemapkg "github.com/threadkeep/threadkeep/internal/schema"
	"github.com/threadkeep/threadkeep/internal/storage"
)

type entityFormInput struct {
	Type              storage.EntityType
	Name              string
	NameKnown         bool
	Status            *string
	CurrentLocationID *int64
	ParentID          *int64
	Sections          map[string]string
	StructuredFields  map[string]any
}

func (a *App) parseEntityForm(r *http.Request, entityType storage.EntityType, existing *storage.Entity) (entityFormInput, error) {
	if err := r.ParseForm(); err != nil {
		return entityFormInput{}, err
	}
	def, ok := a.schema.EntityTypes[string(entityType)]
	if !ok {
		return entityFormInput{}, fmt.Errorf("unknown entity type %q", entityType)
	}
	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" {
		return entityFormInput{}, fmt.Errorf("name is required")
	}

	input := entityFormInput{
		Type:             entityType,
		Name:             name,
		NameKnown:        true,
		Sections:         make(map[string]string, len(def.Sections)),
		StructuredFields: make(map[string]any),
	}
	if existing != nil {
		input.NameKnown = existing.NameKnown
	}
	if _, ok := a.schema.StatusVocabularyForEntity(string(entityType)); ok && !hasStructuredField(def, "status") {
		raw := strings.TrimSpace(r.FormValue("field_status"))
		if raw != "" {
			status := raw
			input.Status = &status
		}
	}

	for _, field := range def.StructuredFields {
		raw := strings.TrimSpace(r.FormValue("field_" + field.Name))
		switch {
		case field.Name == "status" && field.Type == "status":
			if raw != "" {
				status := raw
				input.Status = &status
			}
		case field.Name == "name_known" && field.Type == "bool":
			input.NameKnown = r.FormValue("field_"+field.Name) == "on"
		case field.Name == "current_location" && field.Type == "ref:location":
			id, err := optionalEntityID(raw, field.Name)
			if err != nil {
				return entityFormInput{}, err
			}
			input.CurrentLocationID = id
		case field.Name == "parent_location" && field.Type == "ref:location":
			id, err := optionalEntityID(raw, field.Name)
			if err != nil {
				return entityFormInput{}, err
			}
			input.ParentID = id
		case field.Type == "bool":
			input.StructuredFields[field.Name] = r.FormValue("field_"+field.Name) == "on"
		case field.Type == "visibility":
			if raw == "" {
				raw = string(storage.VisibilityDMOnly)
			}
			if !isVisibilityValue(raw) {
				return entityFormInput{}, fmt.Errorf("%s is invalid", displayLabel(field.Name))
			}
			input.StructuredFields[field.Name] = raw
		case strings.HasPrefix(field.Type, "integer"):
			if raw == "" {
				continue
			}
			parsed, err := strconv.Atoi(raw)
			if err != nil {
				return entityFormInput{}, fmt.Errorf("%s must be an integer", displayLabel(field.Name))
			}
			input.StructuredFields[field.Name] = parsed
		case strings.HasPrefix(field.Type, "ref:"):
			if raw != "" {
				input.StructuredFields[field.Name] = raw
			}
		default:
			if raw != "" {
				input.StructuredFields[field.Name] = raw
			}
		}
	}

	for _, section := range def.Sections {
		input.Sections[section] = strings.TrimSpace(r.FormValue("section_" + section))
	}
	required := make(map[string]bool, len(def.RequiredSections))
	for _, section := range def.RequiredSections {
		required[section] = true
	}
	for section := range required {
		if strings.TrimSpace(input.Sections[section]) == "" {
			return entityFormInput{}, fmt.Errorf("%s is required", displayLabel(section))
		}
	}

	return input, nil
}

func optionalEntityID(raw string, field string) (*int64, error) {
	if raw == "" {
		return nil, nil
	}
	parsed, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || parsed <= 0 {
		return nil, fmt.Errorf("%s is invalid", displayLabel(field))
	}
	return &parsed, nil
}

func (a *App) entityFormData(ctx context.Context, campaign storage.Campaign, entityType storage.EntityType, entity *storage.Entity, action string, submitLabel string) (EntityFormPageData, error) {
	def, ok := a.schema.EntityTypes[string(entityType)]
	if !ok {
		return EntityFormPageData{}, fmt.Errorf("unknown entity type %q", entityType)
	}
	allEntities, err := a.store.ListEntities(ctx, storage.EntityFilter{IncludeArchived: true})
	if err != nil {
		return EntityFormPageData{}, err
	}
	data := EntityFormPageData{
		Campaign:    campaign,
		Action:      action,
		SubmitLabel: submitLabel,
		CancelURL:   "/wiki",
		CancelLabel: "Back to wiki",
		Type:        entityType,
		TypeID:      string(entityType),
		TypeName:    a.entityTypeName(entityType),
		Fields:      a.formFields(def, entityType, entity, allEntities),
		Sections:    formSections(def, entity),
	}
	if entity != nil {
		data.Entity = *entity
		data.Name = entity.Name
		data.CancelURL = "/entities/" + strconv.FormatInt(entity.ID, 10)
		data.CancelLabel = "Cancel"
	}
	return data, nil
}

func (a *App) formFields(def schemapkg.EntityType, entityType storage.EntityType, entity *storage.Entity, allEntities []storage.Entity) []FormField {
	content := entityContent{}
	if entity != nil {
		content = parseEntityContent(entity.Content)
	}
	fields := make([]FormField, 0, len(def.StructuredFields))
	if _, ok := a.schema.StatusVocabularyForEntity(string(entityType)); ok && !hasStructuredField(def, "status") {
		field := schemapkg.StructuredField{Name: "status", Type: "status"}
		fields = append(fields, a.formField(field, entityType, entity, content, allEntities))
	}
	for _, field := range def.StructuredFields {
		fields = append(fields, a.formField(field, entityType, entity, content, allEntities))
	}
	return fields
}

func (a *App) formField(field schemapkg.StructuredField, entityType storage.EntityType, entity *storage.Entity, content entityContent, allEntities []storage.Entity) FormField {
	formField := FormField{
		Name:      "field_" + field.Name,
		Label:     displayLabel(field.Name),
		Kind:      fieldKind(field),
		FieldType: field.Type,
		Required:  field.Name == "status" && field.Type == "status",
		Promoted:  isPromotedField(field),
		Options:   a.fieldOptions(field, allEntities),
	}
	if field.Name == "status" && field.Type == "status" {
		formField.Options = statusOptions(a.schema, string(entityType))
	}
	switch {
	case field.Name == "status" && field.Type == "status":
		formField.Value = defaultStatusValue(a.schema, string(entityType))
		if entity != nil {
			formField.Value = statusString(entity.Status)
		}
	case field.Name == "name_known" && field.Type == "bool":
		formField.Checked = true
		if entity != nil {
			formField.Checked = entity.NameKnown
		}
	case field.Name == "current_location" && field.Type == "ref:location":
		if entity != nil && entity.CurrentLocationID != nil {
			formField.Value = strconv.FormatInt(*entity.CurrentLocationID, 10)
		}
	case field.Name == "parent_location" && field.Type == "ref:location":
		if entity != nil && entity.ParentID != nil {
			formField.Value = strconv.FormatInt(*entity.ParentID, 10)
		}
	case field.Type == "visibility":
		formField.Value = string(storage.VisibilityDMOnly)
		if entity != nil {
			formField.Value = formValue(content.StructuredFields[field.Name])
		}
	default:
		value := content.StructuredFields[field.Name]
		if field.Type == "bool" {
			formField.Checked, _ = value.(bool)
		} else {
			formField.Value = formValue(value)
		}
	}
	return formField
}

func hasStructuredField(def schemapkg.EntityType, name string) bool {
	for _, field := range def.StructuredFields {
		if field.Name == name {
			return true
		}
	}
	return false
}

func fieldKind(field schemapkg.StructuredField) string {
	switch {
	case field.Name == "status" && field.Type == "status":
		return "select"
	case strings.HasPrefix(field.Type, "enum:"):
		return "select"
	case strings.HasPrefix(field.Type, "ref:"):
		return "select"
	case field.Type == "visibility":
		return "select"
	case field.Type == "bool":
		return "checkbox"
	case field.Type == "integer":
		return "number"
	case field.Type == "date":
		return "date"
	default:
		return "text"
	}
}

func isPromotedField(field schemapkg.StructuredField) bool {
	return (field.Name == "status" && field.Type == "status") ||
		(field.Name == "name_known" && field.Type == "bool") ||
		(field.Name == "current_location" && field.Type == "ref:location") ||
		(field.Name == "parent_location" && field.Type == "ref:location")
}

func (a *App) fieldOptions(field schemapkg.StructuredField, allEntities []storage.Entity) []FormOption {
	switch {
	case field.Name == "status" && field.Type == "status":
		return nil
	case strings.HasPrefix(field.Type, "enum:"):
		values := strings.Split(strings.TrimPrefix(field.Type, "enum:"), "|")
		options := make([]FormOption, 0, len(values))
		for _, value := range values {
			value = strings.TrimSpace(value)
			if value != "" {
				options = append(options, FormOption{Value: value, Label: displayLabel(value)})
			}
		}
		return options
	case field.Type == "visibility":
		return visibilityOptions()
	case strings.HasPrefix(field.Type, "ref:"):
		allowed := refAllowedTypes(field.Type)
		options := []FormOption{{Value: "", Label: "None"}}
		for _, entity := range allEntities {
			if !allowsRefType(allowed, entity.Type) {
				continue
			}
			value := strconv.FormatInt(entity.ID, 10)
			if !isPromotedField(field) {
				value = "[[" + entity.Name + "]]"
			}
			options = append(options, FormOption{Value: value, Label: entity.Name})
		}
		return options
	default:
		return nil
	}
}

func visibilityOptions() []FormOption {
	return []FormOption{
		{Value: string(storage.VisibilityDMOnly), Label: "DM Only"},
		{Value: string(storage.VisibilityPartialPublic), Label: "Partial Public"},
		{Value: string(storage.VisibilityPublic), Label: "Public"},
	}
}

func isVisibilityValue(value string) bool {
	switch storage.Visibility(value) {
	case storage.VisibilityDMOnly, storage.VisibilityPartialPublic, storage.VisibilityPublic:
		return true
	default:
		return false
	}
}

func refAllowedTypes(fieldType string) []storage.EntityType {
	raw := strings.TrimPrefix(fieldType, "ref:")
	parts := strings.Split(raw, "|")
	allowed := make([]storage.EntityType, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			allowed = append(allowed, storage.EntityType(part))
		}
	}
	return allowed
}

func allowsRefType(allowed []storage.EntityType, entityType storage.EntityType) bool {
	for _, value := range allowed {
		if value == entityType {
			return true
		}
	}
	return false
}

func formValue(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case float64:
		if typed == float64(int64(typed)) {
			return strconv.FormatInt(int64(typed), 10)
		}
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	default:
		return fmt.Sprint(typed)
	}
}

func defaultStatusValue(effective schemapkg.Schema, entityType string) string {
	values, ok := effective.StatusVocabularyForEntity(entityType)
	if !ok || len(values) == 0 {
		return ""
	}
	return values[0]
}

func statusOptions(effective schemapkg.Schema, entityType string) []FormOption {
	values, ok := effective.StatusVocabularyForEntity(entityType)
	if !ok {
		return nil
	}
	options := make([]FormOption, 0, len(values))
	for _, value := range values {
		options = append(options, FormOption{Value: value, Label: displayLabel(value)})
	}
	return options
}

func (a *App) renderEntityFormError(w http.ResponseWriter, r *http.Request, campaign storage.Campaign, entityType storage.EntityType, entity *storage.Entity, action string, submitLabel string, title string, err error) {
	data, loadErr := a.entityFormData(r.Context(), campaign, entityType, entity, action, submitLabel)
	if loadErr != nil {
		a.serverError(w, loadErr)
		return
	}
	data.PageData = PageData{Title: title}
	data.Error = userFacingError(err)
	data.IsNew = entity == nil
	data.Name = strings.TrimSpace(r.FormValue("name"))
	for i := range data.Fields {
		if data.Fields[i].Kind == "checkbox" {
			data.Fields[i].Checked = r.FormValue(data.Fields[i].Name) == "on"
		} else {
			data.Fields[i].Value = strings.TrimSpace(r.FormValue(data.Fields[i].Name))
		}
	}
	for i := range data.Sections {
		data.Sections[i].Value = strings.TrimSpace(r.FormValue(data.Sections[i].FieldName))
	}
	a.render(w, r, EntityFormPage(data))
}

func (a *App) entityGroups(entities []storage.Entity) []EntityGroup {
	groups := make([]EntityGroup, 0)
	for _, id := range a.entityTypeIDs() {
		entityType := storage.EntityType(id)
		filtered := filterEntities(entities, entityType)
		if len(filtered) == 0 {
			continue
		}
		groups = append(groups, EntityGroup{
			Type:     entityType,
			TypeID:   id,
			Label:    a.entityTypeName(entityType),
			Entities: filtered,
		})
	}
	return groups
}

func (a *App) allRetiredGroups(ctx context.Context) ([]EntityGroup, error) {
	all := make([]storage.Entity, 0)
	for _, id := range a.entityTypeIDs() {
		entities, err := a.store.ListEntities(ctx, storage.EntityFilter{Type: storage.EntityType(id), ArchivedOnly: true})
		if err != nil {
			return nil, err
		}
		all = append(all, entities...)
	}
	return a.entityGroups(all), nil
}

func (a *App) entityCounts(entities []storage.Entity) []EntityTypeCount {
	countsByType := make(map[storage.EntityType]int)
	for _, entity := range entities {
		countsByType[entity.Type]++
	}
	ids := a.entityTypeIDs()
	counts := make([]EntityTypeCount, 0, len(ids))
	for _, id := range ids {
		entityType := storage.EntityType(id)
		counts = append(counts, EntityTypeCount{
			Type:   entityType,
			TypeID: id,
			Label:  a.entityTypeName(entityType),
			Count:  countsByType[entityType],
		})
	}
	return counts
}

func (a *App) entityTypeIDs() []string {
	preferred := []storage.EntityType{
		storage.EntityTypeNPC,
		storage.EntityTypePC,
		storage.EntityTypeLocation,
		storage.EntityTypeFaction,
		storage.EntityTypeItem,
		storage.EntityTypePlotThread,
		storage.EntityTypeSession,
		storage.EntityTypeLoreConcept,
	}
	seen := make(map[string]bool, len(a.schema.EntityTypes))
	ids := make([]string, 0, len(a.schema.EntityTypes))
	for _, entityType := range preferred {
		id := string(entityType)
		if _, ok := a.schema.EntityTypes[id]; ok {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	var extras []string
	for id := range a.schema.EntityTypes {
		if !seen[id] {
			extras = append(extras, id)
		}
	}
	sort.SliceStable(extras, func(i, j int) bool {
		return a.entityTypeName(storage.EntityType(extras[i])) < a.entityTypeName(storage.EntityType(extras[j]))
	})
	return append(ids, extras...)
}

func filterEntities(entities []storage.Entity, entityType storage.EntityType) []storage.Entity {
	filtered := make([]storage.Entity, 0)
	for _, entity := range entities {
		if entity.Type == entityType {
			filtered = append(filtered, entity)
		}
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		return filtered[i].Name < filtered[j].Name
	})
	return filtered
}

func recentSessions(entities []storage.Entity, limit int) []storage.Entity {
	sessions := filterEntities(entities, storage.EntityTypeSession)
	sort.SliceStable(sessions, func(i, j int) bool {
		if sessions[i].CreatedAt.Equal(sessions[j].CreatedAt) {
			return sessions[i].ID > sessions[j].ID
		}
		return sessions[i].CreatedAt.After(sessions[j].CreatedAt)
	})
	if limit > 0 && len(sessions) > limit {
		sessions = sessions[:limit]
	}
	return sessions
}

func (a *App) entityTypeName(entityType storage.EntityType) string {
	if def, ok := a.schema.EntityTypes[string(entityType)]; ok && def.DisplayName != "" {
		return def.DisplayName
	}
	return displayLabel(string(entityType))
}
