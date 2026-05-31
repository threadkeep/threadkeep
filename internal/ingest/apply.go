package ingest

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	schemapkg "github.com/threadkeep/threadkeep/internal/schema"
	"github.com/threadkeep/threadkeep/internal/storage"
)

type ApplyRequest struct {
	SessionID           int64
	Proposals           DiffProposalResult
	SelectedProposalIDs []string
}

type ApplyResult struct {
	Applied   int
	Created   int
	Updated   int
	EntityIDs []int64
}

type ApplyRecapRequest struct {
	SessionID int64
	Recap     SessionRecapResult
}

type ApplyRecapResult struct {
	Applied bool
}

type applyEntityContent struct {
	Sections            map[string]any  `json:"sections"`
	StructuredFields    map[string]any  `json:"structured_fields"`
	VisibilityOverrides json.RawMessage `json:"visibility_overrides,omitempty"`
}

func ApplyProposals(ctx context.Context, tx storage.Tx, schema schemapkg.Schema, req ApplyRequest) (ApplyResult, error) {
	if tx == nil {
		return ApplyResult{}, fmt.Errorf("apply proposals requires storage transaction")
	}
	if req.SessionID == 0 {
		return ApplyResult{}, fmt.Errorf("session id is required")
	}
	selected := selectedProposalSet(req.SelectedProposalIDs)
	if len(selected) == 0 {
		return ApplyResult{}, fmt.Errorf("at least one proposal must be selected")
	}

	var result ApplyResult
	for _, proposal := range req.Proposals.Proposals {
		if _, ok := selected[proposal.ID]; !ok {
			continue
		}
		switch proposal.Kind {
		case "create_entity":
			entity, err := applyCreateProposal(ctx, tx, schema, req.SessionID, proposal)
			if err != nil {
				return ApplyResult{}, err
			}
			result.Applied++
			result.Created++
			result.EntityIDs = append(result.EntityIDs, entity.ID)
		case "update_entity":
			entity, err := applyUpdateProposal(ctx, tx, schema, req.SessionID, proposal)
			if err != nil {
				return ApplyResult{}, err
			}
			result.Applied++
			result.Updated++
			result.EntityIDs = append(result.EntityIDs, entity.ID)
		default:
			return ApplyResult{}, fmt.Errorf("proposal %q has unsupported kind %q", proposal.ID, proposal.Kind)
		}
	}
	if result.Applied == 0 {
		return ApplyResult{}, fmt.Errorf("selected proposals were not found")
	}
	return result, nil
}

func ApplySessionRecap(ctx context.Context, tx storage.Tx, req ApplyRecapRequest) (ApplyRecapResult, error) {
	if tx == nil {
		return ApplyRecapResult{}, fmt.Errorf("apply session recap requires storage transaction")
	}
	if req.SessionID == 0 {
		return ApplyRecapResult{}, fmt.Errorf("session id is required")
	}
	recap := NormalizeSessionRecapResult(req.Recap)
	if !SessionRecapHasContent(recap) {
		return ApplyRecapResult{}, fmt.Errorf("session recap is empty")
	}
	session, err := tx.GetEntity(ctx, req.SessionID)
	if err != nil {
		return ApplyRecapResult{}, err
	}
	if session.Type != storage.EntityTypeSession {
		return ApplyRecapResult{}, fmt.Errorf("entity %d is not a session", req.SessionID)
	}
	content := parseApplyEntityContent(session.Content)
	if recap.Summary != "" {
		content.Sections["summary"] = recap.Summary
	}
	if recap.PlayerRecap != "" {
		content.Sections["player_recap"] = recap.PlayerRecap
	}
	raw, err := json.Marshal(content)
	if err != nil {
		return ApplyRecapResult{}, fmt.Errorf("marshal session recap content: %w", err)
	}
	if _, err := tx.UpdateEntity(ctx, session.ID, storage.EntityUpdateInput{
		Name:                session.Name,
		NameKnown:           session.NameKnown,
		Status:              session.Status,
		CurrentLocationID:   session.CurrentLocationID,
		ParentID:            session.ParentID,
		Content:             raw,
		ModifiedInSessionID: session.ID,
	}); err != nil {
		return ApplyRecapResult{}, err
	}
	return ApplyRecapResult{Applied: true}, nil
}

func selectedProposalSet(ids []string) map[string]struct{} {
	selected := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id != "" {
			selected[id] = struct{}{}
		}
	}
	return selected
}

func applyCreateProposal(ctx context.Context, tx storage.Tx, schema schemapkg.Schema, sessionID int64, proposal DiffProposal) (storage.Entity, error) {
	entityType := storage.EntityType(strings.TrimSpace(proposal.EntityType))
	def, ok := schema.EntityTypes[string(entityType)]
	if !ok {
		return storage.Entity{}, fmt.Errorf("proposal %q uses unknown entity type %q", proposal.ID, proposal.EntityType)
	}
	content := newApplyEntityContent()
	status := defaultStatusForEntity(schema, string(entityType))
	for _, change := range proposal.Changes {
		applyChangeToContent(schema, def, &content, &status, change)
	}
	primary := primarySection(def)
	if strings.TrimSpace(sectionTextForApply(content.Sections[primary])) == "" {
		if strings.TrimSpace(proposal.Summary) != "" {
			content.Sections[primary] = proposal.Summary
		} else {
			content.Sections[primary] = proposal.EntityName
		}
	}
	raw, err := json.Marshal(content)
	if err != nil {
		return storage.Entity{}, fmt.Errorf("marshal proposal %q content: %w", proposal.ID, err)
	}
	nameKnown := !strings.Contains(strings.ToLower(proposal.EntityName), "unknown")
	return tx.CreateEntity(ctx, storage.EntityInput{
		Type:                    entityType,
		Name:                    strings.TrimSpace(proposal.EntityName),
		NameKnown:               &nameKnown,
		Status:                  status,
		Content:                 raw,
		CreatedInSessionID:      sessionID,
		LastModifiedInSessionID: sessionID,
	})
}

func applyUpdateProposal(ctx context.Context, tx storage.Tx, schema schemapkg.Schema, sessionID int64, proposal DiffProposal) (storage.Entity, error) {
	entity, err := proposalTargetEntity(ctx, tx, proposal)
	if err != nil {
		return storage.Entity{}, err
	}
	def, ok := schema.EntityTypes[string(entity.Type)]
	if !ok {
		return storage.Entity{}, fmt.Errorf("proposal %q target has unknown entity type %q", proposal.ID, entity.Type)
	}
	content := parseApplyEntityContent(entity.Content)
	status := cloneStringPtr(entity.Status)
	for _, change := range proposal.Changes {
		applyChangeToContent(schema, def, &content, &status, change)
	}
	raw, err := json.Marshal(content)
	if err != nil {
		return storage.Entity{}, fmt.Errorf("marshal proposal %q content: %w", proposal.ID, err)
	}
	return tx.UpdateEntity(ctx, entity.ID, storage.EntityUpdateInput{
		Name:                entity.Name,
		NameKnown:           entity.NameKnown,
		Status:              status,
		CurrentLocationID:   entity.CurrentLocationID,
		ParentID:            entity.ParentID,
		Content:             raw,
		ModifiedInSessionID: sessionID,
	})
}

func proposalTargetEntity(ctx context.Context, tx storage.Tx, proposal DiffProposal) (storage.Entity, error) {
	if proposal.EntityID != 0 {
		return tx.GetEntity(ctx, proposal.EntityID)
	}
	entities, err := tx.ListEntities(ctx, storage.EntityFilter{IncludeArchived: true})
	if err != nil {
		return storage.Entity{}, fmt.Errorf("list entities for proposal %q: %w", proposal.ID, err)
	}
	wantName := comparableEntityName(proposal.EntityName)
	wantType := strings.TrimSpace(proposal.EntityType)
	for _, entity := range entities {
		if wantType != "" && string(entity.Type) != wantType {
			continue
		}
		if comparableEntityName(entity.Name) == wantName {
			return entity, nil
		}
	}
	return storage.Entity{}, fmt.Errorf("proposal %q target %q was not found", proposal.ID, proposal.EntityName)
}

func applyChangeToContent(schema schemapkg.Schema, def schemapkg.EntityType, content *applyEntityContent, status **string, change DiffProposalChange) {
	field := strings.TrimSpace(change.Field)
	section := strings.TrimSpace(change.Section)
	after := strings.TrimSpace(change.After)
	if after == "" {
		return
	}
	if isStatusChange(field, section) {
		if statusValueAllowed(def, after) {
			*status = stringPtr(after)
			return
		}
	}
	if field != "" && hasApplyStructuredField(def, field) {
		applyStructuredField(content.StructuredFields, field, after, change.Operation)
		return
	}
	if section == "" {
		return
	}
	applySectionChange(content.Sections, section, after, change.Before, change.Operation)
}

func applyStructuredField(fields map[string]any, field string, after string, operation string) {
	if strings.EqualFold(strings.TrimSpace(operation), "append") {
		existing := sectionTextForApply(fields[field])
		fields[field] = appendText(existing, after)
		return
	}
	fields[field] = after
}

func applySectionChange(sections map[string]any, section string, after string, before string, operation string) {
	existing := sectionTextForApply(sections[section])
	switch strings.ToLower(strings.TrimSpace(operation)) {
	case "set":
		sections[section] = after
	case "update":
		before = strings.TrimSpace(before)
		if before != "" && strings.Contains(existing, before) {
			sections[section] = strings.Replace(existing, before, after, 1)
		} else if existing == "" {
			sections[section] = after
		} else {
			sections[section] = appendText(existing, after)
		}
	default:
		sections[section] = appendText(existing, after)
	}
}

func appendText(existing string, next string) string {
	existing = strings.TrimSpace(existing)
	next = strings.TrimSpace(next)
	if existing == "" {
		return next
	}
	if next == "" || strings.Contains(existing, next) {
		return existing
	}
	return existing + "\n\n" + next
}

func newApplyEntityContent() applyEntityContent {
	return applyEntityContent{
		Sections:         make(map[string]any),
		StructuredFields: make(map[string]any),
	}
}

func parseApplyEntityContent(raw json.RawMessage) applyEntityContent {
	content := newApplyEntityContent()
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

func sectionTextForApply(value any) string {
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

func primarySection(def schemapkg.EntityType) string {
	if strings.TrimSpace(def.PrimarySection) != "" {
		return strings.TrimSpace(def.PrimarySection)
	}
	if len(def.Sections) > 0 {
		return def.Sections[0]
	}
	return "identity"
}

func defaultStatusForEntity(schema schemapkg.Schema, entityType string) *string {
	values, ok := schema.StatusValuesForEntity(entityType)
	if !ok || len(values) == 0 {
		return nil
	}
	return stringPtr(values[0])
}

func statusValueAllowed(def schemapkg.EntityType, value string) bool {
	for _, allowed := range def.StatusValues {
		if allowed == value {
			return true
		}
	}
	return false
}

func isStatusChange(field string, section string) bool {
	return strings.EqualFold(field, "status") || strings.EqualFold(section, "status")
}

func hasApplyStructuredField(def schemapkg.EntityType, field string) bool {
	for _, structured := range def.StructuredFields {
		if structured.Name == field {
			return true
		}
	}
	return false
}

func comparableEntityName(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(value)), " "))
}

func stringPtr(value string) *string {
	return &value
}

func cloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}
