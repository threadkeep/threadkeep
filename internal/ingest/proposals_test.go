package ingest

import (
	"context"
	"strings"
	"testing"

	"github.com/threadkeep/threadkeep/internal/llm"
)

func TestProposalContextFiltersSessionsDatesAndAmbiguous(t *testing.T) {
	context := ContextAssemblyResult{
		Entities: []EntityContext{
			{EntitySnapshot: EntitySnapshot{ID: 1, Type: "session", Name: "Session 18"}, Mentions: []ContextMention{{Text: "Session 18", RoughType: "session"}}},
			{EntitySnapshot: EntitySnapshot{ID: 2, Type: "npc", Name: "Mira Tannen"}, Mentions: []ContextMention{{Text: "Mira", RoughType: "npc"}, {Text: "moonrise", RoughType: "date"}}},
		},
		NewMentions: []ContextMention{
			{Text: "silver-masked woman", RoughType: "npc?"},
			{Text: "three days ago", RoughType: "date"},
		},
		AmbiguousMentions: []ContextMention{{Text: "A. Veshren", RoughType: "npc|reference"}},
	}

	filtered := ProposalContext(context)
	if len(filtered.Entities) != 1 || filtered.Entities[0].ID != 2 || len(filtered.Entities[0].Mentions) != 1 {
		t.Fatalf("filtered entities = %#v", filtered.Entities)
	}
	if len(filtered.NewMentions) != 1 || filtered.NewMentions[0].Text != "silver-masked woman" {
		t.Fatalf("filtered new mentions = %#v", filtered.NewMentions)
	}
	if len(filtered.AmbiguousMentions) != 0 {
		t.Fatalf("ambiguous mentions = %#v, want skipped from proposal context", filtered.AmbiguousMentions)
	}
}

func TestDiffProposerUsesStructuredPrompt(t *testing.T) {
	mock := &llm.MockProvider{
		StructuredResponses: []llm.StructuredResponse{
			llm.StructuredMockResponse(DiffProposalResult{
				Proposals: []DiffProposal{
					{
						Kind:           " update_entity ",
						EntityID:       2,
						EntityType:     " npc ",
						EntityName:     " Mira Tannen ",
						SourceMentions: []string{" Mira ", "Mira"},
						Summary:        " Add a session note. ",
						Changes: []DiffProposalChange{
							{Section: " session_history ", Operation: " append ", After: " Mira sent a note through Pell. "},
						},
					},
				},
				Skipped: []SkippedDiffTarget{{Text: " moonrise ", Reason: " date only "}},
			}),
		},
	}
	proposer := DiffProposer{Provider: mock, Model: "structured-local"}

	resp, err := proposer.Propose(context.Background(), DiffProposalRequest{
		SchemaPrompt:   "Entity types:\n- npc",
		CampaignName:   "The Veshren Inheritance",
		CampaignSystem: "D&D 5e",
		SessionName:    "Session 18",
		SessionText:    "Mira sent a note through Pell.",
		Context: ContextAssemblyResult{
			Entities: []EntityContext{
				{EntitySnapshot: EntitySnapshot{ID: 2, Type: "npc", Name: "Mira Tannen", NameKnown: true}, Mentions: []ContextMention{{Text: "Mira", RoughType: "npc", Context: "sent a note"}}},
			},
		},
	})
	if err != nil {
		t.Fatalf("propose diffs: %v", err)
	}
	if len(resp.Result.Proposals) != 1 {
		t.Fatalf("proposals = %#v", resp.Result.Proposals)
	}
	proposal := resp.Result.Proposals[0]
	if proposal.ID != "update_entity:2" || proposal.EntityType != "npc" || len(proposal.SourceMentions) != 1 || proposal.Changes[0].Section != "session_history" {
		t.Fatalf("normalized proposal = %#v", proposal)
	}
	if len(resp.Result.Skipped) != 1 || resp.Result.Skipped[0].Text != "moonrise" {
		t.Fatalf("skipped = %#v", resp.Result.Skipped)
	}
	if len(mock.StructuredRequests) != 1 {
		t.Fatalf("structured requests len = %d, want 1", len(mock.StructuredRequests))
	}
	req := mock.StructuredRequests[0]
	if req.SchemaName != "threadkeep_diff_proposals" || req.Model != "structured-local" {
		t.Fatalf("structured request = %#v", req)
	}
	for _, want := range []string{"wiki diff proposal engine", "Decision objective", "Coverage rule", "Not matched to existing entity", "Formatting and wikilinks", "preserve existing `[[wikilinks]]`", "`[[Entity Name]]`", "`[[Entity Name|alias]]`", "source_mentions", "current response schema does not have separate", "Entity types"} {
		if !strings.Contains(req.Messages[0].Content, want) {
			t.Fatalf("system prompt missing %q:\n%s", want, req.Messages[0].Content)
		}
	}
	for _, want := range []string{"Mira sent a note", "<resolved_mentions_and_bounded_wiki_context>", "current_session_label", "Mira Tannen", "/no_think"} {
		if !strings.Contains(req.Messages[1].Content, want) {
			t.Fatalf("user prompt missing %q:\n%s", want, req.Messages[1].Content)
		}
	}
}

func TestDiffProposerNormalizesLeadingSessionHistoryPrefix(t *testing.T) {
	mock := &llm.MockProvider{
		StructuredResponses: []llm.StructuredResponse{
			llm.StructuredMockResponse(DiffProposalResult{
				Proposals: []DiffProposal{
					{
						Kind:           "update_entity",
						EntityID:       2,
						EntityType:     "npc",
						EntityName:     "Captain Hess",
						SourceMentions: []string{"Hess"},
						Summary:        "Add the current session exchange.",
						Changes: []DiffProposalChange{
							{Section: "session_history", Operation: "append", After: "Session 18: Hess met the silver-masked woman."},
							{Section: "dm_notes", Operation: "append", After: "This references session 14 as prior context."},
							{Section: "history", Operation: "append", After: "Session 14: Sera vanished from the capital."},
						},
					},
				},
			}),
		},
	}

	resp, err := DiffProposer{Provider: mock}.Propose(context.Background(), DiffProposalRequest{
		SessionName: "Session 2: The Bramwell Job",
		SessionText: "Hess met the silver-masked woman. Session 14 was prior context.",
		Context: ContextAssemblyResult{
			Entities: []EntityContext{
				{EntitySnapshot: EntitySnapshot{ID: 2, Type: "npc", Name: "Captain Hess", NameKnown: true}, Mentions: []ContextMention{{Text: "Hess", RoughType: "npc", Context: "met the silver-masked woman"}}},
			},
		},
	})
	if err != nil {
		t.Fatalf("propose diffs: %v", err)
	}
	changes := resp.Result.Proposals[0].Changes
	if changes[0].After != "Session 2: Hess met the silver-masked woman." {
		t.Fatalf("history after = %q", changes[0].After)
	}
	if changes[1].After != "This references session 14 as prior context." {
		t.Fatalf("non-leading session reference = %q", changes[1].After)
	}
	if changes[2].After != "Session 14: Sera vanished from the capital." {
		t.Fatalf("protected leading session reference = %q", changes[2].After)
	}
}

func TestDiffProposerSkipsEmptyProposalContext(t *testing.T) {
	mock := &llm.MockProvider{}
	resp, err := DiffProposer{Provider: mock}.Propose(context.Background(), DiffProposalRequest{
		SessionText: "Session 14 is referenced.",
		Context: ContextAssemblyResult{
			Entities:    []EntityContext{{EntitySnapshot: EntitySnapshot{ID: 1, Type: "session", Name: "Session 14"}, Mentions: []ContextMention{{Text: "session 14", RoughType: "session"}}}},
			NewMentions: []ContextMention{{Text: "moonrise", RoughType: "date"}},
		},
	})
	if err != nil {
		t.Fatalf("propose empty context: %v", err)
	}
	if len(resp.Result.Proposals) != 0 || len(mock.StructuredRequests) != 0 {
		t.Fatalf("resp = %#v requests = %#v, want no LLM call", resp, mock.StructuredRequests)
	}
}
