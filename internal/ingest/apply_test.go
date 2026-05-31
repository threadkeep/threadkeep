package ingest

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	schemapkg "github.com/threadkeep/threadkeep/internal/schema"
	"github.com/threadkeep/threadkeep/internal/storage"
)

func TestApplyProposalsCreatesAndUpdatesSelectedCards(t *testing.T) {
	ctx := context.Background()
	effective, err := schemapkg.LoadDefault()
	if err != nil {
		t.Fatalf("load schema: %v", err)
	}
	store, err := storage.OpenSQLiteWithSchema(ctx, t.TempDir()+"/threadkeep.db", effective)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Fatalf("close sqlite: %v", err)
		}
	})
	if err := store.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	campaign, err := store.CreateCampaign(ctx, storage.CampaignInput{Name: "The Test Campaign"})
	if err != nil {
		t.Fatalf("create campaign: %v", err)
	}
	status := "alive"
	mira, err := store.CreateEntity(ctx, storage.EntityInput{
		Type:               storage.EntityTypeNPC,
		Name:               "Mira Tannen",
		Status:             &status,
		Content:            json.RawMessage(`{"sections":{"identity":"Apothecary in Bramwell."},"structured_fields":{}}`),
		CreatedInSessionID: campaign.ActiveSessionID,
	})
	if err != nil {
		t.Fatalf("create Mira: %v", err)
	}
	session, err := store.CreateEntity(ctx, storage.EntityInput{
		Type:               storage.EntityTypeSession,
		Name:               "New Moon Work",
		Status:             stringPtr(storage.SessionStatusDraft),
		Content:            json.RawMessage(`{"sections":{"identity":"New Moon Work"},"structured_fields":{}}`),
		CreatedInSessionID: campaign.ActiveSessionID,
	})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	proposals := DiffProposalResult{
		Proposals: []DiffProposal{
			{
				ID:             "update_entity:mira",
				Kind:           "update_entity",
				EntityID:       mira.ID,
				EntityType:     "npc",
				EntityName:     "Mira Tannen",
				SourceMentions: []string{"Mira Tannen"},
				Summary:        "Add warning.",
				Changes: []DiffProposalChange{
					{Section: "session_history", Operation: "append", After: "Session 3: Mira sent Pell with a warning."},
				},
			},
			{
				ID:             "create_entity:black-ledger",
				Kind:           "create_entity",
				EntityType:     "item",
				EntityName:     "Black Ledger",
				SourceMentions: []string{"black ledger"},
				Summary:        "Create a clue-item stub.",
				Changes: []DiffProposalChange{
					{Section: "identity", Operation: "create", After: "A black ledger stamped with river-oath knots."},
					{Section: "properties", Operation: "create", After: "Pell did not see inside it."},
				},
			},
		},
	}

	var result ApplyResult
	err = store.WithTx(ctx, func(tx storage.Tx) error {
		var applyErr error
		result, applyErr = ApplyProposals(ctx, tx, effective, ApplyRequest{
			SessionID:           session.ID,
			Proposals:           proposals,
			SelectedProposalIDs: []string{"update_entity:mira", "create_entity:black-ledger"},
		})
		return applyErr
	})
	if err != nil {
		t.Fatalf("apply proposals: %v", err)
	}
	if result.Applied != 2 || result.Created != 1 || result.Updated != 1 {
		t.Fatalf("apply result = %#v", result)
	}

	updatedMira, err := store.GetEntity(ctx, mira.ID)
	if err != nil {
		t.Fatalf("get Mira: %v", err)
	}
	if !strings.Contains(string(updatedMira.Content), "Mira sent Pell with a warning") {
		t.Fatalf("updated Mira content = %s", string(updatedMira.Content))
	}
	entities, err := store.ListEntities(ctx, storage.EntityFilter{Type: storage.EntityTypeItem})
	if err != nil {
		t.Fatalf("list items: %v", err)
	}
	var ledger storage.Entity
	for _, entity := range entities {
		if entity.Name == "Black Ledger" {
			ledger = entity
		}
	}
	if ledger.ID == 0 {
		t.Fatalf("Black Ledger was not created: %#v", entities)
	}
	if ledger.Status == nil || *ledger.Status != "in_use" {
		t.Fatalf("ledger status = %#v, want in_use", ledger.Status)
	}
	if !strings.Contains(string(ledger.Content), "river-oath knots") {
		t.Fatalf("ledger content = %s", string(ledger.Content))
	}
}

func TestApplySessionRecapUpdatesSessionSections(t *testing.T) {
	ctx := context.Background()
	effective, err := schemapkg.LoadDefault()
	if err != nil {
		t.Fatalf("load schema: %v", err)
	}
	store, err := storage.OpenSQLiteWithSchema(ctx, t.TempDir()+"/threadkeep.db", effective)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Fatalf("close sqlite: %v", err)
		}
	})
	if err := store.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	campaign, err := store.CreateCampaign(ctx, storage.CampaignInput{Name: "The Test Campaign"})
	if err != nil {
		t.Fatalf("create campaign: %v", err)
	}
	session, err := store.CreateEntity(ctx, storage.EntityInput{
		Type:               storage.EntityTypeSession,
		Name:               "New Moon Work",
		Status:             stringPtr(storage.SessionStatusDraft),
		Content:            json.RawMessage(`{"sections":{"identity":"New Moon Work","raw_notes":"Mira met Pell."},"structured_fields":{},"visibility_overrides":{"sections":{"raw_notes":"dm_only"}}}`),
		CreatedInSessionID: campaign.ActiveSessionID,
	})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	err = store.WithTx(ctx, func(tx storage.Tx) error {
		_, err := ApplySessionRecap(ctx, tx, ApplyRecapRequest{
			SessionID: session.ID,
			Recap: SessionRecapResult{
				Summary:     "Mira met Pell and raised a smuggling lead.",
				PlayerRecap: "The party picked up a smuggling lead from Mira.",
			},
		})
		return err
	})
	if err != nil {
		t.Fatalf("apply recap: %v", err)
	}
	updated, err := store.GetEntity(ctx, session.ID)
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	content := parseApplyEntityContent(updated.Content)
	if sectionTextForApply(content.Sections["summary"]) != "Mira met Pell and raised a smuggling lead." {
		t.Fatalf("summary = %#v", content.Sections["summary"])
	}
	if sectionTextForApply(content.Sections["player_recap"]) != "The party picked up a smuggling lead from Mira." {
		t.Fatalf("player recap = %#v", content.Sections["player_recap"])
	}
	if !strings.Contains(string(updated.Content), "visibility_overrides") {
		t.Fatalf("updated content dropped visibility overrides: %s", string(updated.Content))
	}
}

func TestApplyProposalsRequiresSelectedKnownProposal(t *testing.T) {
	if _, err := ApplyProposals(context.Background(), nil, schemapkg.Schema{}, ApplyRequest{}); err == nil || !strings.Contains(err.Error(), "storage transaction") {
		t.Fatalf("nil tx err = %v", err)
	}
}
