package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	schemapkg "github.com/threadkeep/threadkeep/internal/schema"
	"github.com/threadkeep/threadkeep/internal/storage"
)

type entityFormInput struct {
	Type                storage.EntityType
	Name                string
	NameKnown           bool
	Status              *string
	CurrentLocationID   *int64
	ParentID            *int64
	Sections            map[string]string
	StructuredFields    map[string]any
	VisibilityOverrides visibilityOverrides
}

func (a *App) parseEntityForm(r *http.Request, entityType storage.EntityType, existing *storage.Entity) (entityFormInput, error) {
	if err := parseEntityMultipartForm(r); err != nil {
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
	if _, ok := a.schema.StatusValuesForEntity(string(entityType)); ok && !hasStructuredField(def, "status") {
		if entityType == storage.EntityTypeSession {
			status := storage.SessionStatusDraft
			if existing != nil && strings.TrimSpace(statusString(existing.Status)) != "" {
				status = statusString(existing.Status)
			}
			input.Status = &status
		} else {
			raw := strings.TrimSpace(r.FormValue("field_status"))
			if raw == "" {
				raw = defaultStatusValue(a.schema, string(entityType))
			}
			status := raw
			input.Status = &status
		}
	}

	for _, field := range def.StructuredFields {
		raw := strings.TrimSpace(r.FormValue("field_" + field.Name))
		switch {
		case entityType == storage.EntityTypeSession && field.Name == "number":
			if existing != nil {
				preserveExistingSessionNumber(input.StructuredFields, *existing)
			}
		case field.Name == "status" && field.Type == "status":
			if raw == "" {
				raw = defaultStatusValue(a.schema, string(entityType))
			}
			if raw != "" {
				status := raw
				input.Status = &status
			}
		case field.Name == "name_known" && field.Type == "bool":
			input.NameKnown = parseBoolFormValue(raw)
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
			input.StructuredFields[field.Name] = parseBoolFormValue(raw)
		case field.Type == "visibility":
			if raw == "" {
				raw = string(defaultEntityVisibility(entityType))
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

	existingSections := map[string]any(nil)
	if existing != nil {
		existingSections = parseEntityContent(existing.Content).Sections
	}
	for _, section := range def.Sections {
		if entityType == storage.EntityTypeSession && section == "raw_notes" {
			if existing != nil {
				input.Sections[section] = sectionText(existingSections[section])
			}
			continue
		}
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
	if pageVisibility, ok := selectedPageVisibility(input, def); ok && pageVisibility == storage.VisibilityDMOnly {
		if existing != nil {
			input.VisibilityOverrides = cloneVisibilityOverrides(parseEntityContent(existing.Content).VisibilityOverrides)
		}
	} else {
		input.VisibilityOverrides = a.parseVisibilityOverrides(r, entityType, def, existing)
	}

	return input, nil
}

func selectedPageVisibility(input entityFormInput, def schemapkg.EntityType) (storage.Visibility, bool) {
	for _, field := range def.StructuredFields {
		if field.Name != "visibility" || field.Type != "visibility" {
			continue
		}
		value := strings.TrimSpace(formValue(input.StructuredFields[field.Name]))
		if value == string(storage.VisibilityPublic) {
			return storage.VisibilityPublic, true
		}
		return storage.VisibilityDMOnly, true
	}
	return "", false
}

type relationshipFormInput struct {
	ID         int64
	FromID     int64
	ToID       int64
	Type       string
	Qualifier  json.RawMessage
	Confidence storage.Confidence
	Visibility storage.Visibility
	Remove     bool
}

func (a *App) parseRelationshipForm(r *http.Request, entity storage.Entity, allEntities []storage.Entity) ([]relationshipFormInput, error) {
	rawCount := strings.TrimSpace(r.FormValue("relationship_count"))
	if rawCount == "" {
		return nil, nil
	}
	count, err := strconv.Atoi(rawCount)
	if err != nil || count < 0 || count > 200 {
		return nil, fmt.Errorf("relationships are invalid")
	}
	byID := make(map[int64]storage.Entity, len(allEntities))
	for _, candidate := range allEntities {
		byID[candidate.ID] = candidate
	}
	inputs := make([]relationshipFormInput, 0, count)
	for index := range count {
		parsed, err := a.parseRelationshipFormRow(r, entity, byID, index)
		if err != nil {
			return nil, err
		}
		if parsed == nil {
			continue
		}
		inputs = append(inputs, *parsed)
	}
	return inputs, nil
}

func (a *App) parseRelationshipFormRow(r *http.Request, entity storage.Entity, entities map[int64]storage.Entity, index int) (*relationshipFormInput, error) {
	prefix := fmt.Sprintf("relationship_%d_", index)
	id := parseOptionalInt64(r.FormValue(prefix + "id"))
	remove := r.FormValue(prefix+"remove") == "on"
	relationshipType := strings.TrimSpace(r.FormValue(prefix + "type"))
	otherID := parseOptionalInt64(r.FormValue(prefix + "other_id"))
	direction := strings.TrimSpace(r.FormValue(prefix + "direction"))
	thisLabel := strings.TrimSpace(r.FormValue(prefix + "this_label"))
	otherLabel := strings.TrimSpace(r.FormValue(prefix + "other_label"))
	confidence := storage.Confidence(strings.TrimSpace(r.FormValue(prefix + "confidence")))
	visibility := storage.Visibility(strings.TrimSpace(r.FormValue(prefix + "visibility")))

	if id == 0 && relationshipType == "" && otherID == 0 && thisLabel == "" && otherLabel == "" && !remove {
		return nil, nil
	}
	if remove {
		if id == 0 {
			return nil, nil
		}
		return &relationshipFormInput{ID: id, Remove: true}, nil
	}
	if relationshipType == "" {
		return nil, fmt.Errorf("relationship type is required")
	}
	rule, ok := a.relationshipType(relationshipType)
	if !ok {
		return nil, fmt.Errorf("relationship type %q is not defined", relationshipType)
	}
	if otherID == 0 {
		return nil, fmt.Errorf("relationship target is required")
	}
	other, ok := entities[otherID]
	if !ok || other.ArchivedAt != nil {
		return nil, fmt.Errorf("relationship target is invalid")
	}
	if other.ID == entity.ID {
		return nil, fmt.Errorf("relationship target cannot be the same page")
	}
	if direction != "in" {
		direction = "out"
	}
	fromID := entity.ID
	toID := other.ID
	fromType := entity.Type
	toType := other.Type
	if direction == "in" {
		fromID, toID = other.ID, entity.ID
		fromType, toType = other.Type, entity.Type
	}
	if !relationshipEndpointAllowed(rule, fromType, toType) {
		return nil, fmt.Errorf("%s cannot connect %s to %s", relationshipTypeLabel(relationshipType), a.entityTypeName(fromType), a.entityTypeName(toType))
	}
	if confidence == "" {
		confidence = storage.ConfidenceEstablished
	}
	if !validConfidence(confidence, a.schema.ConfidenceLevels) {
		return nil, fmt.Errorf("relationship confidence is invalid")
	}
	if visibility == "" {
		visibility = storage.VisibilityDMOnly
	}
	if !isVisibilityValue(string(visibility)) {
		return nil, fmt.Errorf("relationship visibility is invalid")
	}
	qualifier, err := relationshipQualifierFromPageLabels(direction, thisLabel, otherLabel)
	if err != nil {
		return nil, err
	}
	return &relationshipFormInput{
		ID:         id,
		FromID:     fromID,
		ToID:       toID,
		Type:       relationshipType,
		Qualifier:  qualifier,
		Confidence: confidence,
		Visibility: visibility,
	}, nil
}

func parseOptionalInt64(raw string) int64 {
	parsed, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || parsed < 0 {
		return 0
	}
	return parsed
}

func relationshipEndpointAllowed(rule schemapkg.RelationshipType, fromType storage.EntityType, toType storage.EntityType) bool {
	if rule.From != "any" && rule.From != string(fromType) {
		return false
	}
	return relationshipTargetAllowed(rule.To, toType)
}

func relationshipTargetAllowed(allowed schemapkg.StringList, entityType storage.EntityType) bool {
	for _, value := range allowed {
		value = strings.TrimSpace(value)
		if value == "any" {
			return entityType != storage.EntityTypeSession
		}
		if value == string(entityType) {
			return true
		}
	}
	return false
}

func validConfidence(value storage.Confidence, configured []string) bool {
	if len(configured) == 0 {
		switch value {
		case storage.ConfidenceEstablished, storage.ConfidenceHypothesized, storage.ConfidenceSuspected, storage.ConfidenceSpeculative:
			return true
		default:
			return false
		}
	}
	for _, allowed := range configured {
		if string(value) == strings.TrimSpace(allowed) {
			return true
		}
	}
	return false
}

func relationshipQualifierFromPageLabels(direction string, thisLabel string, otherLabel string) (json.RawMessage, error) {
	values := make(map[string]string)
	switch direction {
	case "in":
		if thisLabel != "" {
			values["from_label"] = thisLabel
		}
		if otherLabel != "" {
			values["to_label"] = otherLabel
		}
	default:
		if thisLabel != "" {
			values["to_label"] = thisLabel
		}
		if otherLabel != "" {
			values["from_label"] = otherLabel
		}
	}
	if len(values) == 0 {
		return nil, nil
	}
	data, err := json.Marshal(values)
	if err != nil {
		return nil, fmt.Errorf("relationship qualifier: %w", err)
	}
	return data, nil
}

func applyRelationshipFormInputs(ctx context.Context, tx storage.Tx, inputs []relationshipFormInput) error {
	for _, input := range inputs {
		if input.Remove {
			if err := tx.DeprecateRelationship(ctx, input.ID, 0); err != nil {
				return err
			}
			continue
		}
		if input.ID == 0 {
			if _, err := tx.CreateRelationship(ctx, storage.RelationshipInput{
				FromID:     input.FromID,
				ToID:       input.ToID,
				Type:       input.Type,
				Qualifier:  input.Qualifier,
				Confidence: input.Confidence,
				Visibility: input.Visibility,
			}); err != nil {
				return err
			}
			continue
		}
		if _, err := tx.UpdateRelationship(ctx, input.ID, storage.RelationshipUpdateInput{
			FromID:     input.FromID,
			ToID:       input.ToID,
			Type:       input.Type,
			Qualifier:  input.Qualifier,
			Confidence: input.Confidence,
			Visibility: input.Visibility,
		}); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) parseVisibilityOverrides(r *http.Request, entityType storage.EntityType, def schemapkg.EntityType, existing *storage.Entity) visibilityOverrides {
	overrides := visibilityOverrides{}
	if existing != nil {
		overrides = cloneVisibilityOverrides(parseEntityContent(existing.Content).VisibilityOverrides)
	}
	if _, ok := a.schema.StatusValuesForEntity(string(entityType)); ok && !hasStructuredField(def, "status") {
		a.applyFieldVisibilityOverrideFromForm(r, &overrides, entityType, "status")
	}
	for _, field := range def.StructuredFields {
		if !fieldSupportsVisibilityOverride(field) {
			continue
		}
		a.applyFieldVisibilityOverrideFromForm(r, &overrides, entityType, field.Name)
	}
	for _, section := range def.Sections {
		a.applySectionVisibilityOverrideFromForm(r, &overrides, entityType, section)
	}
	return sanitizeVisibilityOverrides(overrides)
}

func (a *App) applyFieldVisibilityOverrideFromForm(r *http.Request, overrides *visibilityOverrides, entityType storage.EntityType, field string) {
	if r.FormValue(visibilityPresentInputName("field", field)) == "" {
		return
	}
	desired := visibilityFromCheckbox(r.FormValue(visibilityInputName("field", field)))
	setVisibilityOverride(&overrides.Fields, field, desired, a.defaultFieldVisibility(entityType, field))
}

func (a *App) applySectionVisibilityOverrideFromForm(r *http.Request, overrides *visibilityOverrides, entityType storage.EntityType, section string) {
	if r.FormValue(visibilityPresentInputName("section", section)) == "" {
		return
	}
	desired := visibilityFromCheckbox(r.FormValue(visibilityInputName("section", section)))
	setVisibilityOverride(&overrides.Sections, section, desired, a.defaultSectionVisibility(entityType, section))
}

func visibilityFromCheckbox(value string) storage.Visibility {
	if value == "on" {
		return storage.VisibilityPublic
	}
	return storage.VisibilityDMOnly
}

func setVisibilityOverride(values *map[string]string, id string, desired storage.Visibility, defaultValue storage.Visibility) {
	if desired == defaultValue {
		if *values != nil {
			delete(*values, id)
		}
		return
	}
	if *values == nil {
		*values = make(map[string]string)
	}
	(*values)[id] = string(desired)
}

func preserveExistingSessionNumber(structuredFields map[string]any, existing storage.Entity) {
	value := structuredValue(parseEntityContent(existing.Content), "number")
	if value == "" {
		return
	}
	number, err := strconv.Atoi(value)
	if err != nil {
		structuredFields["number"] = value
		return
	}
	structuredFields["number"] = number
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
		Type:        entityType,
		TypeID:      string(entityType),
		TypeName:    a.entityTypeName(entityType),
		Fields:      a.formFields(def, entityType, entity, allEntities),
		Sections:    a.formSections(entityType, def, entity),
		IsSession:   entityType == storage.EntityTypeSession,
	}
	if entityType == storage.EntityTypeSession {
		data.Sections = filterFormSections(data.Sections, "raw_notes")
	}
	if entity != nil {
		data.Entity = *entity
		data.Name = entity.Name
		data.CancelURL = "/entities/" + strconv.FormatInt(entity.ID, 10)
		data.CancelLabel = "Cancel"
		data.ImageURL = displayImageURL(a.entityImageHash(ctx, entity.ID))
		data.Actions = a.entityActionsView(*entity, campaign, allEntities, PageData{})
		relationships, err := a.store.ListRelationships(ctx, storage.RelationshipFilter{EntityID: entity.ID})
		if err != nil {
			return EntityFormPageData{}, err
		}
		data.Relationships = a.relationshipFormData(*entity, relationships, allEntities)
	}
	return data, nil
}

func (a *App) formFields(def schemapkg.EntityType, entityType storage.EntityType, entity *storage.Entity, allEntities []storage.Entity) []FormField {
	content := entityContent{}
	if entity != nil {
		content = parseEntityContent(entity.Content)
	}
	fields := make([]FormField, 0, len(def.StructuredFields))
	if _, ok := a.schema.StatusValuesForEntity(string(entityType)); ok && !hasStructuredField(def, "status") {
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
		Name:       "field_" + field.Name,
		Label:      displayLabel(field.Name),
		Kind:       fieldKind(field),
		FieldType:  field.Type,
		Required:   field.Name == "status" && field.Type == "status",
		Promoted:   isPromotedField(field),
		Options:    a.fieldOptions(field, allEntities),
		Visibility: a.fieldVisibilityControl(entityType, field, content.VisibilityOverrides),
	}
	if field.Name == "status" && field.Type == "status" {
		formField.Options = statusOptions(a.schema, string(entityType))
		if entityType == storage.EntityTypeSession {
			formField.ReadOnly = true
		}
	}
	switch {
	case entityType == storage.EntityTypeSession && field.Name == "number":
		formField.ReadOnly = true
		if entity != nil {
			formField.Value = formValue(content.StructuredFields[field.Name])
		} else {
			formField.Value = strconv.Itoa(nextSessionNumber(allEntities))
		}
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
		formField.Value = boolFormValue(formField.Checked)
	case field.Name == "current_location" && field.Type == "ref:location":
		if entity != nil && entity.CurrentLocationID != nil {
			formField.Value = strconv.FormatInt(*entity.CurrentLocationID, 10)
		}
	case field.Name == "parent_location" && field.Type == "ref:location":
		if entity != nil && entity.ParentID != nil {
			formField.Value = strconv.FormatInt(*entity.ParentID, 10)
		}
	case field.Type == "visibility":
		formField.Value = string(defaultEntityVisibility(entityType))
		if entity != nil {
			if value := formValue(content.StructuredFields[field.Name]); value != "" {
				formField.Value = value
			}
		}
	default:
		value := content.StructuredFields[field.Name]
		if field.Type == "bool" {
			formField.Checked, _ = value.(bool)
			formField.Value = boolFormValue(formField.Checked)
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
		return "select"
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
	case field.Type == "bool":
		return boolOptions()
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
		{Value: string(storage.VisibilityPublic), Label: "Public"},
	}
}

func boolOptions() []FormOption {
	return []FormOption{
		{Value: "true", Label: "Yes"},
		{Value: "false", Label: "No"},
	}
}

func boolFormValue(value bool) string {
	if value {
		return "true"
	}
	return "false"
}

func parseBoolFormValue(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func isVisibilityValue(value string) bool {
	switch storage.Visibility(strings.TrimSpace(value)) {
	case storage.VisibilityDMOnly, storage.VisibilityPublic:
		return true
	default:
		return false
	}
}

func isVisibilityOverrideValue(value string) bool {
	switch storage.Visibility(strings.TrimSpace(value)) {
	case storage.VisibilityDMOnly, storage.VisibilityPublic:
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
	values, ok := effective.StatusValuesForEntity(entityType)
	if !ok || len(values) == 0 {
		return ""
	}
	return values[0]
}

func statusOptions(effective schemapkg.Schema, entityType string) []FormOption {
	values, ok := effective.StatusValuesForEntity(entityType)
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
	data.PageData = a.pageData(r.Context(), title)
	data.Error = userFacingError(err)
	data.IsNew = entity == nil
	data.Name = strings.TrimSpace(r.FormValue("name"))
	for i := range data.Fields {
		if data.Fields[i].Visibility.Name != "" && r.FormValue(data.Fields[i].Visibility.PresentName) != "" {
			data.Fields[i].Visibility.Checked = r.FormValue(data.Fields[i].Visibility.Name) == "on"
		}
		if data.Fields[i].ReadOnly {
			continue
		}
		if data.Fields[i].Kind == "checkbox" {
			data.Fields[i].Checked = r.FormValue(data.Fields[i].Name) == "on"
		} else {
			data.Fields[i].Value = strings.TrimSpace(r.FormValue(data.Fields[i].Name))
		}
	}
	for i := range data.Sections {
		data.Sections[i].Value = strings.TrimSpace(r.FormValue(data.Sections[i].FieldName))
		if data.Sections[i].Visibility.Name != "" && r.FormValue(data.Sections[i].Visibility.PresentName) != "" {
			data.Sections[i].Visibility.Checked = r.FormValue(data.Sections[i].Visibility.Name) == "on"
		}
	}
	a.render(w, r, EntityFormPage(data))
}

func (a *App) entityGroups(entities []storage.Entity) []EntityGroup {
	groups := make([]EntityGroup, 0)
	for _, id := range a.entityTypeIDs() {
		entityType := storage.EntityType(id)
		if entityType == storage.EntityTypeSession {
			continue
		}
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

func (a *App) allArchivedGroups(ctx context.Context) ([]EntityGroup, error) {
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
		if entity.Type == storage.EntityTypeSession && !isNumberedSession(entity) {
			continue
		}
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

func (a *App) nonZeroEntityCounts(entities []storage.Entity) []EntityTypeCount {
	counts := a.entityCounts(entities)
	filtered := make([]EntityTypeCount, 0, len(counts))
	for _, count := range counts {
		if count.Count == 0 {
			continue
		}
		filtered = append(filtered, count)
	}
	return filtered
}

func defaultEntityVisibility(entityType storage.EntityType) storage.Visibility {
	switch entityType {
	case storage.EntityTypePC, storage.EntityTypeSession:
		return storage.VisibilityPublic
	default:
		return storage.VisibilityDMOnly
	}
}

func (a *App) pageData(ctx context.Context, title string) PageData {
	data := PageData{
		Title:       title,
		CreateLinks: a.createLinks(),
	}
	campaign, err := a.store.GetCampaign(ctx)
	if err != nil || campaign.ActiveSessionID == 0 {
		return data
	}
	session, err := a.store.GetEntity(ctx, campaign.ActiveSessionID)
	if err != nil || session.Type != storage.EntityTypeSession {
		return data
	}
	data.ActiveSession = activeSessionView(session)
	return data
}

func activeSessionView(session storage.Entity) ActiveSessionView {
	badgeText, badgeClass := sessionStateBadge(session.Status, session.ArchivedAt != nil)
	return ActiveSessionView{
		ID:           session.ID,
		Label:        activeSessionLabel(session),
		Status:       badgeText,
		BadgeText:    badgeText,
		BadgeClass:   badgeClass,
		IsProcessing: normalizedSessionStatus(session.Status) == storage.SessionStatusProcessing,
		URL:          "/entities/" + strconv.FormatInt(session.ID, 10),
	}
}

func (a *App) createLinks() []CreateLink {
	ids := a.entityTypeIDs()
	links := make([]CreateLink, 0, len(ids))
	for _, id := range ids {
		links = append(links, CreateLink{
			TypeID: id,
			Label:  a.entityTypeName(storage.EntityType(id)),
		})
	}
	return links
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

func indexEntitiesByType(entities []storage.Entity, entityType storage.EntityType, archived bool) []storage.Entity {
	filtered := make([]storage.Entity, 0)
	for _, entity := range entities {
		if entity.Type != entityType {
			continue
		}
		if entity.Type == storage.EntityTypeSession && !isNumberedSession(entity) {
			continue
		}
		if archived != (entity.ArchivedAt != nil) {
			continue
		}
		filtered = append(filtered, entity)
	}
	return filtered
}

func pluralEntityTypeName(label string) string {
	switch label {
	case "NPC":
		return "NPCs"
	case "PC":
		return "PCs"
	}
	if strings.HasSuffix(label, "s") {
		return label
	}
	if strings.HasSuffix(label, "y") && len(label) > 1 {
		beforeY := strings.ToLower(label[len(label)-2 : len(label)-1])
		if !strings.ContainsAny(beforeY, "aeiou") {
			return label[:len(label)-1] + "ies"
		}
	}
	return label + "s"
}

func entityCountLabel(count int, singular string, plural string) string {
	if count == 1 {
		return "1 " + singular
	}
	return strconv.Itoa(count) + " " + plural
}

func recentSessions(entities []storage.Entity, limit int) []storage.Entity {
	sessions := filterEntities(entities, storage.EntityTypeSession)
	numbered := sessions[:0]
	for _, session := range sessions {
		if isNumberedSession(session) {
			numbered = append(numbered, session)
		}
	}
	sessions = numbered
	sortEntitiesForIndex(storage.EntityTypeSession, sessions)
	if limit > 0 && len(sessions) > limit {
		sessions = sessions[:limit]
	}
	return sessions
}

func isNumberedSession(entity storage.Entity) bool {
	if entity.Type != storage.EntityTypeSession {
		return false
	}
	_, ok := sessionNumber(entity)
	return ok
}

func nextSessionNumber(entities []storage.Entity) int {
	numbered := 0
	used := make(map[int]bool)
	for _, entity := range entities {
		if entity.Type != storage.EntityTypeSession {
			continue
		}
		number, ok := sessionNumber(entity)
		if !ok {
			continue
		}
		numbered++
		used[number] = true
	}
	next := numbered + 1
	for used[next] {
		next++
	}
	return next
}

func sessionLabel(entity storage.Entity) string {
	if _, label, ok := sessionNumberParts(parseEntityContent(entity.Content), entity.Content); ok {
		if strings.TrimSpace(entity.Name) != "" {
			return "Session " + label + ": " + entity.Name
		}
		return "Session " + label
	}
	return entity.Name
}

func activeSessionLabel(entity storage.Entity) string {
	if _, label, ok := sessionNumberParts(parseEntityContent(entity.Content), entity.Content); ok {
		if strings.TrimSpace(entity.Name) != "" {
			return "S" + label + ": " + entity.Name
		}
		return "S" + label
	}
	return entity.Name
}

type entityActivity struct {
	event    string
	occurred time.Time
	priority int
}

func (a *App) latestEntityActivity(ctx context.Context, entities []storage.Entity) (map[int64]entityActivity, error) {
	byID := make(map[int64]storage.Entity, len(entities))
	for _, entity := range entities {
		byID[entity.ID] = entity
	}
	latest := make(map[int64]entityActivity)

	lifecycle, err := a.store.ListEntityLifecycle(ctx, storage.EntityLifecycleFilter{})
	if err != nil {
		return nil, err
	}
	for _, event := range lifecycle {
		if _, ok := byID[event.EntityID]; !ok {
			continue
		}
		record := entityActivity{
			event:    lifecycleActivityLabel(event.EventType),
			occurred: event.OccurredAt,
			priority: 2,
		}
		setLatestActivity(latest, event.EntityID, record)
	}

	claims, err := a.store.ListClaimProvenance(ctx, storage.ClaimProvenanceFilter{})
	if err != nil {
		return nil, err
	}
	for _, claim := range claims {
		if _, ok := byID[claim.EntityID]; !ok {
			continue
		}
		record := entityActivity{
			event:    claimActivityLabel(claim.EventType),
			occurred: claim.OccurredAt,
			priority: 1,
		}
		setLatestActivity(latest, claim.EntityID, record)
	}

	return latest, nil
}

func setLatestActivity(latest map[int64]entityActivity, entityID int64, candidate entityActivity) {
	current, ok := latest[entityID]
	if !ok ||
		candidate.occurred.After(current.occurred) ||
		(candidate.occurred.Equal(current.occurred) && candidate.priority > current.priority) {
		latest[entityID] = candidate
	}
}

func lifecycleActivityLabel(event storage.EntityLifecycleEventType) string {
	switch event {
	case storage.EntityLifecycleCreated:
		return "added"
	case storage.EntityLifecycleArchived:
		return "archived"
	case storage.EntityLifecycleRestored:
		return "restored"
	default:
		return "changed"
	}
}

func claimActivityLabel(event storage.ProvenanceEventType) string {
	switch event {
	case storage.ProvenanceDeprecated, storage.ProvenanceEstablished, storage.ProvenanceModified:
		return "updated"
	default:
		return "changed"
	}
}

func activePlotThreads(entities []storage.Entity, latest map[int64]entityActivity, limit int) []storage.Entity {
	threads := make([]storage.Entity, 0)
	for _, entity := range entities {
		if entity.Type != storage.EntityTypePlotThread {
			continue
		}
		switch strings.ToLower(statusString(entity.Status)) {
		case "open", "advancing":
			threads = append(threads, entity)
		}
	}
	sort.SliceStable(threads, func(i, j int) bool {
		left := entityActivityTime(threads[i], latest)
		right := entityActivityTime(threads[j], latest)
		if left.Equal(right) {
			return threads[i].Name < threads[j].Name
		}
		return left.After(right)
	})
	if limit > 0 && len(threads) > limit {
		threads = threads[:limit]
	}
	return threads
}

func recentActivityItems(entities []storage.Entity, latest map[int64]entityActivity, limit int) []ActivityItem {
	items := make([]ActivityItem, 0, len(entities))
	for _, entity := range entities {
		if entity.Type == storage.EntityTypeSession {
			continue
		}
		activity, ok := latest[entity.ID]
		if !ok {
			continue
		}
		items = append(items, ActivityItem{
			Entity:    entity,
			Event:     activity.event,
			Timestamp: relativeTime(activity.occurred),
			Occurred:  activity.occurred,
		})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Occurred.Equal(items[j].Occurred) {
			return items[i].Entity.Name < items[j].Entity.Name
		}
		return items[i].Occurred.After(items[j].Occurred)
	})
	if limit > 0 && len(items) > limit {
		items = items[:limit]
	}
	return items
}

func entityActivityTime(entity storage.Entity, latest map[int64]entityActivity) time.Time {
	if activity, ok := latest[entity.ID]; ok {
		return activity.occurred
	}
	return entity.UpdatedAt
}

func relativeTime(occurred time.Time) string {
	if occurred.IsZero() {
		return ""
	}
	duration := time.Since(occurred)
	if duration < time.Minute {
		return "just now"
	}
	if duration < time.Hour {
		minutes := int(duration.Minutes())
		if minutes == 1 {
			return "1m ago"
		}
		return strconv.Itoa(minutes) + "m ago"
	}
	if duration < 24*time.Hour {
		hours := int(duration.Hours())
		if hours == 1 {
			return "1h ago"
		}
		return strconv.Itoa(hours) + "h ago"
	}
	days := int(duration.Hours() / 24)
	if days == 1 {
		return "1d ago"
	}
	return strconv.Itoa(days) + "d ago"
}

func (a *App) entityTypeName(entityType storage.EntityType) string {
	if def, ok := a.schema.EntityTypes[string(entityType)]; ok && def.DisplayName != "" {
		return def.DisplayName
	}
	return displayLabel(string(entityType))
}
