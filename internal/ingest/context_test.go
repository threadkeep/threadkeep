package ingest

import (
	"encoding/json"
	"testing"
)

func TestAssembleContextUsesOnlyResolvedMentionedEntities(t *testing.T) {
	locationID := int64(42)
	resolution := EntityResolutionResult{
		Mentions: []MentionResolution{
			{
				Text:       "Mira",
				RoughType:  "npc",
				Context:    "met Pell",
				Status:     ResolutionStatusResolved,
				Confidence: "medium",
				Match:      &EntityMatch{ID: 1, Type: "npc", Name: "Mira Tannen", Score: 0.92},
			},
			{
				Text:       "Bramwell Docks",
				RoughType:  "location",
				Context:    "shipment site",
				Status:     ResolutionStatusResolved,
				Confidence: "high",
				Match:      &EntityMatch{ID: 2, Type: "location", Name: "Bramwell Docks", Score: 1},
			},
			{
				Text:      "silver-masked woman",
				RoughType: "npc?",
				Status:    ResolutionStatusNew,
				Reason:    "no existing page matched strongly enough",
			},
			{
				Text:      "A. Veshren",
				RoughType: "npc|reference",
				Status:    ResolutionStatusAmbiguous,
				Candidates: []EntityMatch{
					{ID: 3, Type: "npc", Name: "Lord Aldric Veshren", Score: 0.8},
					{ID: 4, Type: "faction", Name: "House Veshren", Score: 0.79},
				},
			},
		},
	}
	snapshots := []EntitySnapshot{
		{ID: 1, Type: "npc", Name: "Mira Tannen", NameKnown: true, Status: "alive", CurrentLocationID: &locationID, Content: json.RawMessage(`{"sections":{"identity":{"body":"Mira."}}}`)},
		{ID: 2, Type: "location", Name: "Bramwell Docks", NameKnown: true, Status: "intact", Content: json.RawMessage(`{"sections":{"identity":{"body":"Docks."}}}`)},
		{ID: 99, Type: "npc", Name: "Unmentioned NPC", NameKnown: true, Status: "alive", Content: json.RawMessage(`{"sections":{"identity":{"body":"Ignored."}}}`)},
	}

	result := AssembleContext(resolution, snapshots)
	if result.Summary.EntityCount != 2 || len(result.Entities) != 2 {
		t.Fatalf("entities = %#v, want only two resolved mentioned entities", result.Entities)
	}
	if result.Entities[0].ID != 1 || result.Entities[0].Name != "Mira Tannen" || result.Entities[0].Mentions[0].Context != "met Pell" {
		t.Fatalf("first entity context = %#v", result.Entities[0])
	}
	if result.Summary.NewMentionCount != 1 || result.NewMentions[0].Text != "silver-masked woman" {
		t.Fatalf("new mentions = %#v", result.NewMentions)
	}
	if result.Summary.AmbiguousMentionCount != 1 || len(result.AmbiguousMentions[0].Candidates) != 2 {
		t.Fatalf("ambiguous mentions = %#v", result.AmbiguousMentions)
	}
}

func TestContextAssemblyRoundTripRefreshesSummary(t *testing.T) {
	raw := []byte(`{"summary":{"entity_count":99,"new_mention_count":99,"ambiguous_mention_count":99},"entities":[{"id":1,"type":"npc","name":"Mira","name_known":true,"content":{},"mentions":[{"text":"Mira"}]}],"new_mentions":[{"text":"new"}],"ambiguous_mentions":[]}`)

	result, err := UnmarshalContextAssemblyResult(raw)
	if err != nil {
		t.Fatalf("unmarshal context: %v", err)
	}
	if result.Summary.EntityCount != 1 || result.Summary.NewMentionCount != 1 || result.Summary.AmbiguousMentionCount != 0 {
		t.Fatalf("summary = %#v", result.Summary)
	}
	marshaled, err := MarshalContextAssemblyResult(result)
	if err != nil {
		t.Fatalf("marshal context: %v", err)
	}
	if len(marshaled) == 0 {
		t.Fatalf("marshaled context is empty")
	}
}
