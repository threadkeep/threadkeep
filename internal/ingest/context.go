package ingest

import (
	"encoding/json"
	"fmt"
	"strings"
)

type EntitySnapshot struct {
	ID                int64           `json:"id"`
	Type              string          `json:"type"`
	Name              string          `json:"name"`
	NameKnown         bool            `json:"name_known"`
	Status            string          `json:"status,omitempty"`
	CurrentLocationID *int64          `json:"current_location_id,omitempty"`
	ParentID          *int64          `json:"parent_id,omitempty"`
	Content           json.RawMessage `json:"content"`
	Archived          bool            `json:"archived,omitempty"`
}

type ContextAssemblyResult struct {
	Summary           ContextAssemblySummary `json:"summary"`
	Entities          []EntityContext        `json:"entities"`
	NewMentions       []ContextMention       `json:"new_mentions"`
	AmbiguousMentions []ContextMention       `json:"ambiguous_mentions"`
}

type ContextAssemblySummary struct {
	EntityCount           int `json:"entity_count"`
	NewMentionCount       int `json:"new_mention_count"`
	AmbiguousMentionCount int `json:"ambiguous_mention_count"`
}

type EntityContext struct {
	EntitySnapshot
	Mentions []ContextMention `json:"mentions"`
}

type ContextMention struct {
	Text       string        `json:"text"`
	RoughType  string        `json:"rough_type,omitempty"`
	Context    string        `json:"context,omitempty"`
	Confidence string        `json:"confidence,omitempty"`
	Reason     string        `json:"reason,omitempty"`
	Candidates []EntityMatch `json:"candidates,omitempty"`
}

func AssembleContext(resolution EntityResolutionResult, snapshots []EntitySnapshot) ContextAssemblyResult {
	byID := make(map[int64]EntitySnapshot, len(snapshots))
	for _, snapshot := range snapshots {
		snapshot.Name = strings.TrimSpace(snapshot.Name)
		snapshot.Type = strings.TrimSpace(snapshot.Type)
		if snapshot.ID == 0 || snapshot.Name == "" {
			continue
		}
		snapshot.Content = normalizedRawJSON(snapshot.Content)
		byID[snapshot.ID] = snapshot
	}

	result := ContextAssemblyResult{}
	entityIndexes := map[int64]int{}
	for _, mention := range resolution.Mentions {
		contextMention := ContextMention{
			Text:       mention.Text,
			RoughType:  mention.RoughType,
			Context:    mention.Context,
			Confidence: mention.Confidence,
			Reason:     mention.Reason,
		}
		switch mention.Status {
		case ResolutionStatusResolved:
			if mention.Match == nil {
				result.NewMentions = append(result.NewMentions, contextMention)
				continue
			}
			snapshot, ok := byID[mention.Match.ID]
			if !ok {
				snapshot = EntitySnapshot{
					ID:        mention.Match.ID,
					Type:      mention.Match.Type,
					Name:      mention.Match.Name,
					NameKnown: true,
					Content:   json.RawMessage(`{}`),
					Archived:  mention.Match.Archived,
				}
			}
			index, ok := entityIndexes[snapshot.ID]
			if !ok {
				index = len(result.Entities)
				entityIndexes[snapshot.ID] = index
				result.Entities = append(result.Entities, EntityContext{EntitySnapshot: snapshot})
			}
			result.Entities[index].Mentions = append(result.Entities[index].Mentions, contextMention)
		case ResolutionStatusAmbiguous:
			contextMention.Candidates = mention.Candidates
			result.AmbiguousMentions = append(result.AmbiguousMentions, contextMention)
		default:
			result.NewMentions = append(result.NewMentions, contextMention)
		}
	}
	result.Summary = ContextAssemblySummary{
		EntityCount:           len(result.Entities),
		NewMentionCount:       len(result.NewMentions),
		AmbiguousMentionCount: len(result.AmbiguousMentions),
	}
	return result
}

func MarshalContextAssemblyResult(result ContextAssemblyResult) (json.RawMessage, error) {
	data, err := json.Marshal(result)
	if err != nil {
		return nil, fmt.Errorf("marshal context assembly result: %w", err)
	}
	return data, nil
}

func UnmarshalContextAssemblyResult(data json.RawMessage) (ContextAssemblyResult, error) {
	if len(data) == 0 {
		return ContextAssemblyResult{}, nil
	}
	var result ContextAssemblyResult
	if err := json.Unmarshal(data, &result); err != nil {
		return ContextAssemblyResult{}, fmt.Errorf("decode context assembly result: %w", err)
	}
	result.Summary = ContextAssemblySummary{
		EntityCount:           len(result.Entities),
		NewMentionCount:       len(result.NewMentions),
		AmbiguousMentionCount: len(result.AmbiguousMentions),
	}
	return result, nil
}

func normalizedRawJSON(value json.RawMessage) json.RawMessage {
	if len(value) == 0 || !json.Valid(value) {
		return json.RawMessage(`{}`)
	}
	return value
}
