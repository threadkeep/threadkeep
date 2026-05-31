package storage

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	schemapkg "github.com/threadkeep/threadkeep/internal/schema"
)

func TestSQLiteMigrate(t *testing.T) {
	ctx, store := openMigratedSQLite(t)

	// Migrations should be idempotent.
	must(t, store.Migrate(ctx))

	rows, err := store.db.QueryContext(ctx, `SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatalf("query migrations: %v", err)
	}
	defer rows.Close()

	var versions []string
	for rows.Next() {
		var version string
		if err := rows.Scan(&version); err != nil {
			t.Fatalf("scan migration version: %v", err)
		}
		versions = append(versions, version)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate migrations: %v", err)
	}

	for _, expected := range []string{"phase0", "001_phase1_storage", "002_phase1_deprecated_state", "003_phase1_entity_lifecycle", "008_search_fts"} {
		if !slices.Contains(versions, expected) {
			t.Fatalf("migration versions = %#v, want %q", versions, expected)
		}
	}

	for _, table := range []string{
		"campaign",
		"entities",
		"relationships",
		"relationship_provenance",
		"claim_provenance",
		"entity_lifecycle",
		"knowledge_facts",
		"entity_links",
		"entity_search",
		"ingest_runs",
	} {
		if !tableExists(ctx, t, store, table) {
			t.Fatalf("expected table %q to exist", table)
		}
	}
}

func TestCreateCampaignSeedsInitialManualSession(t *testing.T) {
	ctx, store := openMigratedSQLite(t)

	campaign, err := store.CreateCampaign(ctx, CampaignInput{
		Name:    "The Veshren Inheritance",
		System:  "D&D 5e",
		Premise: "A low-magic inheritance campaign.",
	})
	if err != nil {
		t.Fatalf("create campaign: %v", err)
	}
	if campaign.ID == "" || campaign.ID == "1" {
		t.Fatalf("campaign id = %q, want generated non-singleton id", campaign.ID)
	}
	if campaign.SchemaVersion != 1 {
		t.Fatalf("schema version = %d, want 1", campaign.SchemaVersion)
	}
	if campaign.Premise != "A low-magic inheritance campaign." {
		t.Fatalf("campaign premise = %q", campaign.Premise)
	}
	if len(campaign.ShareToken) < 32 {
		t.Fatalf("campaign share token = %q, want generated token", campaign.ShareToken)
	}
	if campaign.LLM.Configured || campaign.LLM.Provider != LLMProviderOpenAICompatible || campaign.LLM.BaseURL != "" || campaign.LLM.Model != "" {
		t.Fatalf("new campaign llm settings = %#v, want unconfigured", campaign.LLM)
	}

	updated, err := store.UpdateCampaign(ctx, CampaignUpdateInput{
		Name:    "The Veshren Inheritance Revised",
		System:  "Pathfinder 2e",
		Premise: "A revised campaign.",
	})
	if err != nil {
		t.Fatalf("update campaign: %v", err)
	}
	if updated.Name != "The Veshren Inheritance Revised" || updated.System != "Pathfinder 2e" || updated.Premise != "A revised campaign." {
		t.Fatalf("updated campaign = %#v", updated)
	}
	if updated.ShareToken != campaign.ShareToken {
		t.Fatalf("update campaign changed share token: got %q, want %q", updated.ShareToken, campaign.ShareToken)
	}

	llmUpdated, err := store.UpdateCampaignLLMSettings(ctx, LLMSettingsInput{
		Provider: LLMProviderOpenAICompatible,
		BaseURL:  "http://127.0.0.1:1234",
		APIKey:   "local-key",
		Model:    "chat-model",
	})
	if err != nil {
		t.Fatalf("update campaign llm settings: %v", err)
	}
	if !llmUpdated.LLM.Configured ||
		llmUpdated.LLM.Provider != LLMProviderOpenAICompatible ||
		llmUpdated.LLM.BaseURL != "http://127.0.0.1:1234" ||
		llmUpdated.LLM.APIKey != "local-key" ||
		llmUpdated.LLM.Model != "chat-model" {
		t.Fatalf("updated llm settings = %#v", llmUpdated.LLM)
	}

	rotatedToken, err := NewCampaignShareToken()
	if err != nil {
		t.Fatalf("generate rotated token: %v", err)
	}
	rotated, err := store.SetCampaignShareToken(ctx, rotatedToken)
	if err != nil {
		t.Fatalf("set campaign share token: %v", err)
	}
	if rotated.ShareToken != rotatedToken || rotated.ShareToken == campaign.ShareToken {
		t.Fatalf("rotated share token = %q, previous %q", rotated.ShareToken, campaign.ShareToken)
	}

	sessions, err := store.ListEntities(ctx, EntityFilter{Type: EntityTypeSession})
	if err != nil {
		t.Fatalf("list sessions: %v", err)
	}
	if len(sessions) != 1 {
		t.Fatalf("sessions len = %d, want 1", len(sessions))
	}
	session := sessions[0]
	if session.Name != "Campaign created" {
		t.Fatalf("initial session name = %q", session.Name)
	}
	if campaign.ActiveSessionID != session.ID || updated.ActiveSessionID != session.ID {
		t.Fatalf("active session ids = (%d, %d), want %d", campaign.ActiveSessionID, updated.ActiveSessionID, session.ID)
	}
	if session.Status == nil || *session.Status != SessionStatusDraft {
		t.Fatalf("initial session status = %#v, want draft", session.Status)
	}
	if session.CreatedInSessionID != session.ID || session.LastModifiedInSessionID != session.ID {
		t.Fatalf("initial session provenance = (%d, %d), want self id %d", session.CreatedInSessionID, session.LastModifiedInSessionID, session.ID)
	}
	assertEntityLifecycleCount(t, ctx, store, session.ID, session.ID, EntityLifecycleCreated, 1)
}

func TestWithTxCommitsBatchAndPreservesProvenance(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	initialSession := createCampaignAndInitialSession(t, ctx, store)

	var mira Entity
	var pell Entity
	var relationship Relationship
	err := store.WithTx(ctx, func(tx Tx) error {
		var err error
		mira, err = tx.CreateEntity(ctx, EntityInput{
			Type:               EntityTypeNPC,
			Name:               "Mira Tannen",
			Status:             strPtr("alive"),
			CreatedInSessionID: initialSession.ID,
			Content:            []byte(`{"description":"Mira runs the apothecary."}`),
		})
		if err != nil {
			return err
		}
		pell, err = tx.CreateEntity(ctx, EntityInput{
			Type:               EntityTypeNPC,
			Name:               "Pell Tannen",
			Status:             strPtr("alive"),
			CreatedInSessionID: initialSession.ID,
		})
		if err != nil {
			return err
		}
		relationship, err = tx.CreateRelationship(ctx, RelationshipInput{
			FromID:             pell.ID,
			ToID:               mira.ID,
			Type:               "family_of",
			CreatedInSessionID: initialSession.ID,
		})
		return err
	})
	if err != nil {
		t.Fatalf("with tx commit: %v", err)
	}

	npcs, err := store.ListEntities(ctx, EntityFilter{Type: EntityTypeNPC})
	if err != nil {
		t.Fatalf("list npcs: %v", err)
	}
	if len(npcs) != 2 {
		t.Fatalf("npcs len = %d, want 2", len(npcs))
	}
	assertEntityLifecycleCount(t, ctx, store, mira.ID, initialSession.ID, EntityLifecycleCreated, 1)
	assertClaimProvenanceCount(t, ctx, store, mira.ID, initialSession.ID, ProvenanceEstablished, 1)

	provenanceRecords, err := store.ListRelationshipProvenance(ctx, RelationshipProvenanceFilter{
		RelationshipID: relationship.ID,
		EventType:      ProvenanceEstablished,
	})
	if err != nil {
		t.Fatalf("list relationship provenance: %v", err)
	}
	if len(provenanceRecords) != 1 {
		t.Fatalf("relationship provenance len = %d, want 1", len(provenanceRecords))
	}
}

func TestWithTxRollsBackBatch(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	initialSession := createCampaignAndInitialSession(t, ctx, store)
	sentinel := fmt.Errorf("stop batch")

	err := store.WithTx(ctx, func(tx Tx) error {
		if _, err := tx.CreateEntity(ctx, EntityInput{
			Type:               EntityTypeNPC,
			Name:               "Rolled Back NPC",
			Status:             strPtr("alive"),
			CreatedInSessionID: initialSession.ID,
			Content:            []byte(`{"description":"Should not persist."}`),
		}); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("with tx err = %v, want sentinel", err)
	}

	npcs, err := store.ListEntities(ctx, EntityFilter{Type: EntityTypeNPC})
	if err != nil {
		t.Fatalf("list npcs: %v", err)
	}
	if len(npcs) != 0 {
		t.Fatalf("npcs len = %d, want 0", len(npcs))
	}
	claimRecords, err := store.ListClaimProvenance(ctx, ClaimProvenanceFilter{SessionID: initialSession.ID})
	if err != nil {
		t.Fatalf("list claim provenance: %v", err)
	}
	for _, record := range claimRecords {
		if record.EntityID != initialSession.ID {
			t.Fatalf("unexpected claim provenance after rollback: %#v", record)
		}
	}
}

func TestIngestRunCreateAndList(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	initialSession := createCampaignAndInitialSession(t, ctx, store)

	run, err := store.CreateIngestRun(ctx, IngestRunInput{
		SessionID:        initialSession.ID,
		RawInput:         "Mira met Pell at Bramwell Docks.",
		MentionOutput:    []byte(`{"mentions":[{"text":"Mira","rough_type":"npc","context":"met Pell"}],"ignored_or_meta":[]}`),
		ResolutionOutput: []byte(`{"mentions":[{"text":"Mira","rough_type":"npc","status":"resolved","confidence":"high","match":{"id":7,"type":"npc","name":"Mira","score":1}}]}`),
		ContextOutput:    []byte(`{"summary":{"entity_count":1,"new_mention_count":0,"ambiguous_mention_count":0},"entities":[{"id":7,"type":"npc","name":"Mira","name_known":true,"content":{},"mentions":[{"text":"Mira"}]}],"new_mentions":[],"ambiguous_mentions":[]}`),
		ProposalOutput:   []byte(`{"proposals":[{"id":"update_entity:7","kind":"update_entity","entity_id":7,"entity_type":"npc","entity_name":"Mira","source_mentions":["Mira"],"summary":"Add session note.","changes":[{"section":"session_history","operation":"append","after":"Mira met Pell."}]}],"skipped":[]}`),
		ContinuityOutput: []byte(`{"warnings":[{"id":"info:unknown","severity":"info","type":"unknown_entity_created","message":"Check future identity.","related_entities":["Mira"],"related_proposals":["update_entity:7"]}],"contradictions":[],"missing_dependencies":[]}`),
		RecapOutput:      []byte(`{"summary":"Mira met Pell.","player_recap":"The party met Mira."}`),
		ReviewState:      []byte(`{"proposals":{"update_entity:7":"discarded"}}`),
		LLMModel:         "qwen-local",
		Usage: IngestUsage{
			PromptTokens:     10,
			CompletionTokens: 5,
			TotalTokens:      15,
			Requests:         1,
		},
	})
	if err != nil {
		t.Fatalf("create ingest run: %v", err)
	}
	if run.ID == 0 || run.SessionID != initialSession.ID || run.Status != IngestRunStatusInProgress || run.CurrentStage != IngestStageMentionExtraction {
		t.Fatalf("ingest run = %#v", run)
	}
	if run.LLMModel != "qwen-local" || run.Usage.TotalTokens != 15 || string(run.MentionOutput) == "" {
		t.Fatalf("ingest run model/usage/output = %#v", run)
	}
	if !strings.Contains(string(run.ResolutionOutput), `"status":"resolved"`) {
		t.Fatalf("ingest run resolution output = %s", string(run.ResolutionOutput))
	}
	if !strings.Contains(string(run.ContextOutput), `"entity_count":1`) {
		t.Fatalf("ingest run context output = %s", string(run.ContextOutput))
	}
	if !strings.Contains(string(run.ProposalOutput), `"kind":"update_entity"`) {
		t.Fatalf("ingest run proposal output = %s", string(run.ProposalOutput))
	}
	if !strings.Contains(string(run.ContinuityOutput), `"unknown_entity_created"`) {
		t.Fatalf("ingest run continuity output = %s", string(run.ContinuityOutput))
	}
	if !strings.Contains(string(run.RecapOutput), `"player_recap"`) {
		t.Fatalf("ingest run recap output = %s", string(run.RecapOutput))
	}
	if !strings.Contains(string(run.ReviewState), `"discarded"`) {
		t.Fatalf("ingest run review state = %s", string(run.ReviewState))
	}

	runs, err := store.ListIngestRuns(ctx, IngestRunFilter{SessionID: initialSession.ID, Limit: 1})
	if err != nil {
		t.Fatalf("list ingest runs: %v", err)
	}
	if len(runs) != 1 || runs[0].ID != run.ID {
		t.Fatalf("runs = %#v, want run %d", runs, run.ID)
	}
	loaded, err := store.GetIngestRun(ctx, run.ID)
	if err != nil {
		t.Fatalf("get ingest run: %v", err)
	}
	if loaded.ID != run.ID || loaded.SessionID != initialSession.ID {
		t.Fatalf("loaded ingest run = %#v", loaded)
	}
	ready, err := store.UpdateIngestRunResult(ctx, run.ID, IngestRunResultInput{
		Status:           IngestRunStatusInProgress,
		CurrentStage:     IngestStageReadyForReview,
		MentionOutput:    []byte(`{"mentions":[],"ignored_or_meta":[]}`),
		ResolutionOutput: []byte(`{"mentions":[]}`),
		ContextOutput:    []byte(`{"summary":{"entity_count":0},"entities":[],"new_mentions":[],"ambiguous_mentions":[]}`),
		ProposalOutput:   []byte(`{"proposals":[],"skipped":[]}`),
		ContinuityOutput: []byte(`{"warnings":[],"contradictions":[],"missing_dependencies":[]}`),
		RecapOutput:      []byte(`{"summary":"Ready summary.","player_recap":"Ready recap."}`),
		ReviewState:      []byte(`{"recap":"applied"}`),
		LLMModel:         "qwen-ready",
		Usage:            IngestUsage{TotalTokens: 20, Requests: 3},
	})
	if err != nil {
		t.Fatalf("update ingest run result: %v", err)
	}
	if ready.Status != IngestRunStatusInProgress || ready.CurrentStage != IngestStageReadyForReview || ready.LLMModel != "qwen-ready" || ready.Usage.Requests != 3 {
		t.Fatalf("ready ingest run = %#v", ready)
	}
	if !strings.Contains(string(ready.ProposalOutput), `"proposals":[]`) {
		t.Fatalf("ready proposal output = %s", string(ready.ProposalOutput))
	}
	if !strings.Contains(string(ready.RecapOutput), `"Ready recap."`) {
		t.Fatalf("ready recap output = %s", string(ready.RecapOutput))
	}
	if !strings.Contains(string(ready.ReviewState), `"recap":"applied"`) {
		t.Fatalf("ready review state = %s", string(ready.ReviewState))
	}
	updated, err := store.UpdateIngestRunStatus(ctx, run.ID, IngestRunStatusInput{
		Status:       IngestRunStatusCompleted,
		CurrentStage: IngestStageApplied,
	})
	if err != nil {
		t.Fatalf("update ingest run status: %v", err)
	}
	if updated.Status != IngestRunStatusCompleted || updated.CurrentStage != IngestStageApplied {
		t.Fatalf("updated ingest run = %#v", updated)
	}

	if _, err := store.CreateIngestRun(ctx, IngestRunInput{
		SessionID:     initialSession.ID,
		Status:        "bad",
		MentionOutput: []byte(`{}`),
	}); err == nil || !strings.Contains(err.Error(), "invalid ingest run status") {
		t.Fatalf("invalid ingest status err = %v", err)
	}

	if _, err := store.CreateIngestRun(ctx, IngestRunInput{
		SessionID:        initialSession.ID,
		MentionOutput:    []byte(`{}`),
		ResolutionOutput: []byte(`not json`),
	}); err == nil || !strings.Contains(err.Error(), "resolution output") {
		t.Fatalf("invalid ingest resolution err = %v", err)
	}

	if _, err := store.CreateIngestRun(ctx, IngestRunInput{
		SessionID:     initialSession.ID,
		MentionOutput: []byte(`{}`),
		ContextOutput: []byte(`not json`),
	}); err == nil || !strings.Contains(err.Error(), "context output") {
		t.Fatalf("invalid ingest context err = %v", err)
	}

	if _, err := store.CreateIngestRun(ctx, IngestRunInput{
		SessionID:      initialSession.ID,
		MentionOutput:  []byte(`{}`),
		ProposalOutput: []byte(`not json`),
	}); err == nil || !strings.Contains(err.Error(), "proposal output") {
		t.Fatalf("invalid ingest proposal err = %v", err)
	}

	if _, err := store.CreateIngestRun(ctx, IngestRunInput{
		SessionID:        initialSession.ID,
		MentionOutput:    []byte(`{}`),
		ContinuityOutput: []byte(`not json`),
	}); err == nil || !strings.Contains(err.Error(), "continuity output") {
		t.Fatalf("invalid ingest continuity err = %v", err)
	}
}

func TestWithTxRollsBackCampaignCreation(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	sentinel := fmt.Errorf("stop campaign")

	err := store.WithTx(ctx, func(tx Tx) error {
		if _, err := tx.CreateCampaign(ctx, CampaignInput{Name: "Rolled Back Campaign"}); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("with tx err = %v, want sentinel", err)
	}
	if _, err := store.GetCampaign(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get campaign err = %v, want ErrNotFound", err)
	}
	if _, err := store.ListEntities(ctx, EntityFilter{Type: EntityTypeSession, IncludeArchived: true}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("list sessions err = %v, want ErrNotFound", err)
	}
}

func TestMultipleCampaignsSwitchActiveScope(t *testing.T) {
	ctx, store := openMigratedSQLite(t)

	first, err := store.CreateCampaign(ctx, CampaignInput{Name: "First Campaign"})
	if err != nil {
		t.Fatalf("create first campaign: %v", err)
	}
	if first.ID == "" || first.ID == "1" {
		t.Fatalf("first campaign id = %q, want generated guid-like id", first.ID)
	}
	alive := "alive"
	firstNPC, err := store.CreateEntity(ctx, EntityInput{
		Type:    EntityTypeNPC,
		Name:    "First NPC",
		Status:  &alive,
		Content: []byte(`{"sections":{"identity":"First NPC"}}`),
	})
	if err != nil {
		t.Fatalf("create first npc: %v", err)
	}

	second, err := store.CreateCampaign(ctx, CampaignInput{Name: "Second Campaign"})
	if err != nil {
		t.Fatalf("create second campaign: %v", err)
	}
	secondCtx := WithCampaignID(ctx, second.ID)
	secondNPC, err := store.CreateEntity(secondCtx, EntityInput{
		Type:    EntityTypeNPC,
		Name:    "Second NPC",
		Status:  &alive,
		Content: []byte(`{"sections":{"identity":"Second NPC"}}`),
	})
	if err != nil {
		t.Fatalf("create second npc: %v", err)
	}

	active, err := store.GetCampaign(ctx)
	if err != nil {
		t.Fatalf("get active campaign: %v", err)
	}
	if active.ID != first.ID {
		t.Fatalf("active campaign id = %q, want first %q", active.ID, first.ID)
	}
	activeNPCs, err := store.ListEntities(ctx, EntityFilter{Type: EntityTypeNPC})
	if err != nil {
		t.Fatalf("list active npcs: %v", err)
	}
	if len(activeNPCs) != 1 || activeNPCs[0].ID != firstNPC.ID {
		t.Fatalf("active npcs = %#v, want only first npc", activeNPCs)
	}
	if _, err := store.GetEntity(ctx, secondNPC.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get second npc while first active err = %v, want ErrNotFound", err)
	}

	firstCtx := WithCampaignID(ctx, first.ID)
	scopedNPCs, err := store.ListEntities(firstCtx, EntityFilter{Type: EntityTypeNPC})
	if err != nil {
		t.Fatalf("list first scoped npcs: %v", err)
	}
	if len(scopedNPCs) != 1 || scopedNPCs[0].ID != firstNPC.ID {
		t.Fatalf("first scoped npcs = %#v, want only first npc", scopedNPCs)
	}

	if _, err := store.SetActiveCampaign(ctx, second.ID); err != nil {
		t.Fatalf("set active second campaign: %v", err)
	}
	activeNPCs, err = store.ListEntities(ctx, EntityFilter{Type: EntityTypeNPC})
	if err != nil {
		t.Fatalf("list second active npcs: %v", err)
	}
	if len(activeNPCs) != 1 || activeNPCs[0].ID != secondNPC.ID {
		t.Fatalf("second active npcs = %#v, want only second npc", activeNPCs)
	}

	if _, err := store.SetActiveCampaign(ctx, first.ID); err != nil {
		t.Fatalf("set active campaign: %v", err)
	}
	activeNPCs, err = store.ListEntities(ctx, EntityFilter{Type: EntityTypeNPC})
	if err != nil {
		t.Fatalf("list switched active npcs: %v", err)
	}
	if len(activeNPCs) != 1 || activeNPCs[0].ID != firstNPC.ID {
		t.Fatalf("switched active npcs = %#v, want only first npc", activeNPCs)
	}

	campaigns, err := store.ListCampaigns(ctx)
	if err != nil {
		t.Fatalf("list campaigns: %v", err)
	}
	if len(campaigns) != 2 {
		t.Fatalf("campaigns len = %d, want 2", len(campaigns))
	}
}

func TestCreateEntityUsesActiveSessionProvenance(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	initialSession := createCampaignAndInitialSession(t, ctx, store)

	status := "alive"
	npc, err := store.CreateEntity(ctx, EntityInput{
		Type:    EntityTypeNPC,
		Name:    "Mira Tannen",
		Status:  &status,
		Content: []byte(`{"identity":{"role":"apothecary"}}`),
	})
	if err != nil {
		t.Fatalf("create npc: %v", err)
	}
	if npc.ID == 0 {
		t.Fatal("npc id is zero")
	}
	if !npc.NameKnown {
		t.Fatal("npc name_known = false, want default true")
	}
	if npc.Status == nil || *npc.Status != "alive" {
		t.Fatalf("npc status = %#v, want alive", npc.Status)
	}
	if npc.CreatedInSessionID != initialSession.ID || npc.LastModifiedInSessionID != initialSession.ID {
		t.Fatalf("npc provenance = (%d, %d), want %d", npc.CreatedInSessionID, npc.LastModifiedInSessionID, initialSession.ID)
	}
	assertEntityLifecycleCount(t, ctx, store, npc.ID, initialSession.ID, EntityLifecycleCreated, 1)

	got, err := store.GetEntity(ctx, npc.ID)
	if err != nil {
		t.Fatalf("get npc: %v", err)
	}
	if got.Name != npc.Name || got.Type != EntityTypeNPC {
		t.Fatalf("got entity = %#v, want npc %#v", got, npc)
	}

	npcs, err := store.ListEntities(ctx, EntityFilter{Type: EntityTypeNPC})
	if err != nil {
		t.Fatalf("list npcs: %v", err)
	}
	if len(npcs) != 1 || npcs[0].ID != npc.ID {
		t.Fatalf("npcs = %#v, want one npc id %d", npcs, npc.ID)
	}

	playSession := createPlaySession(t, ctx, store, "Session 1")
	if _, err := store.SetActiveSession(ctx, playSession.ID); err != nil {
		t.Fatalf("set active session: %v", err)
	}
	updated, err := store.UpdateEntity(ctx, npc.ID, EntityUpdateInput{
		Name:      npc.Name,
		NameKnown: true,
		Status:    npc.Status,
		Content:   npc.Content,
	})
	if err != nil {
		t.Fatalf("update npc with active provenance: %v", err)
	}
	if updated.LastModifiedInSessionID != playSession.ID {
		t.Fatalf("updated last modified session = %d, want %d", updated.LastModifiedInSessionID, playSession.ID)
	}

	if _, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeItem,
		Name:               "Bad Provenance",
		CreatedInSessionID: npc.ID,
	}); err == nil {
		t.Fatal("create entity with non-session provenance succeeded")
	}
}

func TestAllDefaultEntityTypesSupportPhase1Lifecycle(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	initialSession := createCampaignAndInitialSession(t, ctx, store)
	playSession := createPlaySession(t, ctx, store, "Session 1")

	cases := []struct {
		entityType EntityType
		name       string
		status     *string
	}{
		{EntityTypeNPC, "NPC", strPtr("alive")},
		{EntityTypePC, "PC", strPtr("active")},
		{EntityTypeLocation, "Location", strPtr("intact")},
		{EntityTypeFaction, "Faction", strPtr("active")},
		{EntityTypeItem, "Item", strPtr("in_use")},
		{EntityTypePlotThread, "Plot Thread", strPtr("open")},
		{EntityTypeSession, "Session Entity", strPtr(SessionStatusDraft)},
		{EntityTypeLoreConcept, "Lore Concept", strPtr("established")},
	}

	for _, tc := range cases {
		t.Run(string(tc.entityType), func(t *testing.T) {
			input := EntityInput{
				Type:    tc.entityType,
				Name:    tc.name,
				Status:  tc.status,
				Content: []byte(`{"summary":"initial"}`),
			}
			if tc.entityType != EntityTypeSession {
				input.CreatedInSessionID = initialSession.ID
			}

			entity, err := store.CreateEntity(ctx, input)
			if err != nil {
				t.Fatalf("create entity: %v", err)
			}
			got, err := store.GetEntity(ctx, entity.ID)
			if err != nil {
				t.Fatalf("get entity: %v", err)
			}
			if got.Type != tc.entityType || got.Name != tc.name {
				t.Fatalf("got entity = %#v, want type %q name %q", got, tc.entityType, tc.name)
			}

			updated, err := store.UpdateEntity(ctx, entity.ID, EntityUpdateInput{
				Name:                tc.name + " Updated",
				NameKnown:           true,
				Status:              tc.status,
				Content:             []byte(`{"summary":"updated"}`),
				ModifiedInSessionID: playSession.ID,
			})
			if err != nil {
				t.Fatalf("update entity: %v", err)
			}
			if updated.Name != tc.name+" Updated" {
				t.Fatalf("updated name = %q", updated.Name)
			}

			if err := store.ArchiveEntity(ctx, entity.ID, playSession.ID); err != nil {
				t.Fatalf("archive entity: %v", err)
			}
			archived, err := store.GetEntity(ctx, entity.ID)
			if err != nil {
				t.Fatalf("get archived entity: %v", err)
			}
			if archived.ArchivedAt == nil {
				t.Fatal("archived_at is nil")
			}
			if err := store.RestoreEntity(ctx, entity.ID, playSession.ID); err != nil {
				t.Fatalf("restore entity: %v", err)
			}
			restored, err := store.GetEntity(ctx, entity.ID)
			if err != nil {
				t.Fatalf("get restored entity: %v", err)
			}
			if restored.ArchivedAt != nil {
				t.Fatalf("restored archived_at = %#v, want nil", restored.ArchivedAt)
			}
		})
	}
}

func TestCustomEntityTypeSupportsPhase1Lifecycle(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	initialSession := createCampaignAndInitialSession(t, ctx, store)
	playSession := createPlaySession(t, ctx, store, "Session 1")

	entity, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityType("deity"),
		Name:               "The Ashen Moon",
		Status:             strPtr("slumbering"),
		CreatedInSessionID: initialSession.ID,
		Content:            []byte(`{"domains":["ash","memory"]}`),
	})
	if err != nil {
		t.Fatalf("create custom entity: %v", err)
	}
	updated, err := store.UpdateEntity(ctx, entity.ID, EntityUpdateInput{
		Name:                "The Ashen Moon",
		NameKnown:           true,
		Status:              strPtr("awake"),
		Content:             []byte(`{"domains":["ash","memory"],"omens":["red moon"]}`),
		ModifiedInSessionID: playSession.ID,
	})
	if err != nil {
		t.Fatalf("update custom entity: %v", err)
	}
	if updated.Status == nil || *updated.Status != "awake" {
		t.Fatalf("updated status = %#v, want awake", updated.Status)
	}
	if err := store.ArchiveEntity(ctx, entity.ID, playSession.ID); err != nil {
		t.Fatalf("archive custom entity: %v", err)
	}
	if err := store.RestoreEntity(ctx, entity.ID, playSession.ID); err != nil {
		t.Fatalf("restore custom entity: %v", err)
	}
}

func TestCustomEntityTypeStatusCanBeSchemaValidated(t *testing.T) {
	ctx := context.Background()
	effective, err := schemapkg.LoadDefault()
	if err != nil {
		t.Fatalf("load default schema: %v", err)
	}
	effective.EntityTypes["deity"] = schemapkg.EntityType{
		DisplayName:      "Deity",
		Sections:         []string{"identity", "domains"},
		RequiredSections: []string{"identity"},
		StatusValues:     []string{"active", "slumbering", "dead"},
	}
	store, err := OpenSQLiteWithSchema(ctx, filepath.Join(t.TempDir(), "threadkeep.db"), effective)
	if err != nil {
		t.Fatalf("open sqlite with custom schema: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Fatalf("close sqlite: %v", err)
		}
	})
	if err := store.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	initialSession := createCampaignAndInitialSession(t, ctx, store)

	if _, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityType("deity"),
		Name:               "The Ashen Moon",
		Status:             strPtr("slumbering"),
		CreatedInSessionID: initialSession.ID,
	}); err != nil {
		t.Fatalf("create deity with valid status: %v", err)
	}
	if _, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityType("deity"),
		Name:               "The False Sun",
		Status:             strPtr("awake"),
		CreatedInSessionID: initialSession.ID,
	}); err == nil || !strings.Contains(err.Error(), "not valid") {
		t.Fatalf("create deity invalid status err = %v, want not valid", err)
	}
}

func TestDefaultEntityStatusValidation(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	initialSession := createCampaignAndInitialSession(t, ctx, store)

	validCases := []struct {
		entityType EntityType
		name       string
		status     string
	}{
		{EntityTypeNPC, "NPC", "alive"},
		{EntityTypePC, "PC", "active"},
		{EntityTypeLocation, "Location", "intact"},
		{EntityTypeFaction, "Faction", "active"},
		{EntityTypeItem, "Item", "in_use"},
		{EntityTypePlotThread, "Plot Thread", "open"},
		{EntityTypeLoreConcept, "Lore", "established"},
	}
	for _, tc := range validCases {
		t.Run(string(tc.entityType), func(t *testing.T) {
			entity, err := store.CreateEntity(ctx, EntityInput{
				Type:               tc.entityType,
				Name:               tc.name,
				Status:             &tc.status,
				CreatedInSessionID: initialSession.ID,
			})
			if err != nil {
				t.Fatalf("create %s: %v", tc.entityType, err)
			}
			if entity.Status == nil || *entity.Status != tc.status {
				t.Fatalf("status = %#v, want %q", entity.Status, tc.status)
			}
		})
	}

	if _, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeNPC,
		Name:               "Missing Status",
		CreatedInSessionID: initialSession.ID,
	}); err == nil || !strings.Contains(err.Error(), "npc status is required") {
		t.Fatalf("missing status err = %v, want npc status required", err)
	}

	invalidStatus := "politically_disgraced"
	if _, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeNPC,
		Name:               "Invalid Status",
		Status:             &invalidStatus,
		CreatedInSessionID: initialSession.ID,
	}); err == nil || !strings.Contains(err.Error(), "not valid") {
		t.Fatalf("invalid status err = %v, want not valid", err)
	}

	sessionStatus := "recorded"
	if _, err := store.CreateEntity(ctx, EntityInput{
		Type:   EntityTypeSession,
		Name:   "Invalid Session Status",
		Status: &sessionStatus,
	}); err == nil || !strings.Contains(err.Error(), "not valid") {
		t.Fatalf("session status err = %v, want not valid", err)
	}

	customStatus := "slumbering"
	custom, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityType("deity"),
		Name:               "The Ashen Moon",
		Status:             &customStatus,
		CreatedInSessionID: initialSession.ID,
	})
	if err != nil {
		t.Fatalf("create custom entity with status: %v", err)
	}
	if custom.Type != EntityType("deity") || custom.Status == nil || *custom.Status != customStatus {
		t.Fatalf("custom entity = %#v, want deity with status %q", custom, customStatus)
	}
}

func TestUpdateEntityStatusValidation(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	initialSession := createCampaignAndInitialSession(t, ctx, store)
	playSession := createPlaySession(t, ctx, store, "Session 1")

	entity, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeNPC,
		Name:               "Mira Tannen",
		Status:             strPtr("alive"),
		CreatedInSessionID: initialSession.ID,
	})
	if err != nil {
		t.Fatalf("create npc: %v", err)
	}

	if _, err := store.UpdateEntity(ctx, entity.ID, EntityUpdateInput{
		Name:                "Mira Tannen",
		NameKnown:           true,
		Content:             []byte(`{}`),
		ModifiedInSessionID: playSession.ID,
	}); err == nil || !strings.Contains(err.Error(), "npc status is required") {
		t.Fatalf("update missing status err = %v, want npc status required", err)
	}

	if _, err := store.UpdateEntity(ctx, entity.ID, EntityUpdateInput{
		Name:                "Mira Tannen",
		NameKnown:           true,
		Status:              strPtr("politically_disgraced"),
		Content:             []byte(`{}`),
		ModifiedInSessionID: playSession.ID,
	}); err == nil || !strings.Contains(err.Error(), "not valid") {
		t.Fatalf("update invalid status err = %v, want not valid", err)
	}

	sessionStatus := "recorded"
	if _, err := store.UpdateEntity(ctx, playSession.ID, EntityUpdateInput{
		Name:                playSession.Name,
		NameKnown:           true,
		Status:              &sessionStatus,
		Content:             playSession.Content,
		ModifiedInSessionID: playSession.ID,
	}); err == nil || !strings.Contains(err.Error(), "not valid") {
		t.Fatalf("update session status err = %v, want not valid", err)
	}
}

func TestArchiveAndRestoreEntityTrackLifecycle(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	initialSession := createCampaignAndInitialSession(t, ctx, store)
	playSession := createPlaySession(t, ctx, store, "Session 1")

	npc, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeNPC,
		Name:               "Captain Hess",
		Status:             strPtr("alive"),
		CreatedInSessionID: initialSession.ID,
	})
	if err != nil {
		t.Fatalf("create npc: %v", err)
	}

	if err := store.ArchiveEntity(ctx, npc.ID, playSession.ID); err != nil {
		t.Fatalf("archive entity: %v", err)
	}
	archived, err := store.GetEntity(ctx, npc.ID)
	if err != nil {
		t.Fatalf("get archived entity: %v", err)
	}
	if archived.ArchivedAt == nil {
		t.Fatal("archived_at is nil")
	}
	if archived.ArchivedInSessionID == nil || *archived.ArchivedInSessionID != playSession.ID {
		t.Fatalf("archived_in_session_id = %#v, want %d", archived.ArchivedInSessionID, playSession.ID)
	}
	if archived.LastModifiedInSessionID != playSession.ID {
		t.Fatalf("last modified session = %d, want %d", archived.LastModifiedInSessionID, playSession.ID)
	}
	assertEntityLifecycleCount(t, ctx, store, npc.ID, playSession.ID, EntityLifecycleArchived, 1)

	live, err := store.ListEntities(ctx, EntityFilter{Type: EntityTypeNPC})
	if err != nil {
		t.Fatalf("list live npcs: %v", err)
	}
	if len(live) != 0 {
		t.Fatalf("live npcs = %#v, want none", live)
	}
	retired, err := store.ListEntities(ctx, EntityFilter{Type: EntityTypeNPC, ArchivedOnly: true})
	if err != nil {
		t.Fatalf("list retired npcs: %v", err)
	}
	if len(retired) != 1 || retired[0].ID != npc.ID {
		t.Fatalf("retired npcs = %#v, want npc id %d", retired, npc.ID)
	}
	all, err := store.ListEntities(ctx, EntityFilter{Type: EntityTypeNPC, IncludeArchived: true})
	if err != nil {
		t.Fatalf("list all npcs: %v", err)
	}
	if len(all) != 1 || all[0].ID != npc.ID {
		t.Fatalf("all npcs = %#v, want npc id %d", all, npc.ID)
	}

	if err := store.ArchiveEntity(ctx, npc.ID, playSession.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("archive already-archived entity err = %v, want ErrNotFound", err)
	}
	if err := store.RestoreEntity(ctx, npc.ID, playSession.ID); err != nil {
		t.Fatalf("restore entity: %v", err)
	}
	restored, err := store.GetEntity(ctx, npc.ID)
	if err != nil {
		t.Fatalf("get restored entity: %v", err)
	}
	if restored.ArchivedAt != nil {
		t.Fatalf("restored archived_at = %#v, want nil", restored.ArchivedAt)
	}
	if restored.ArchivedInSessionID != nil {
		t.Fatalf("restored archived_in_session_id = %#v, want nil", restored.ArchivedInSessionID)
	}
	assertEntityLifecycleCount(t, ctx, store, npc.ID, playSession.ID, EntityLifecycleRestored, 1)

	live, err = store.ListEntities(ctx, EntityFilter{Type: EntityTypeNPC})
	if err != nil {
		t.Fatalf("list restored live npcs: %v", err)
	}
	if len(live) != 1 || live[0].ID != npc.ID {
		t.Fatalf("restored live npcs = %#v, want npc id %d", live, npc.ID)
	}
	if err := store.RestoreEntity(ctx, npc.ID, playSession.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("restore live entity err = %v, want ErrNotFound", err)
	}
}

func TestRelationshipsRemainQueryableWhenEntityArchived(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	initialSession := createCampaignAndInitialSession(t, ctx, store)
	playSession := createPlaySession(t, ctx, store, "Session 1")

	mira, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeNPC,
		Name:               "Mira Tannen",
		Status:             strPtr("alive"),
		CreatedInSessionID: initialSession.ID,
	})
	if err != nil {
		t.Fatalf("create mira: %v", err)
	}
	pell, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeNPC,
		Name:               "Pell Tannen",
		Status:             strPtr("alive"),
		CreatedInSessionID: initialSession.ID,
	})
	if err != nil {
		t.Fatalf("create pell: %v", err)
	}
	relationship, err := store.CreateRelationship(ctx, RelationshipInput{
		FromID:             pell.ID,
		ToID:               mira.ID,
		Type:               "family_of",
		CreatedInSessionID: initialSession.ID,
	})
	if err != nil {
		t.Fatalf("create relationship: %v", err)
	}

	if err := store.ArchiveEntity(ctx, mira.ID, playSession.ID); err != nil {
		t.Fatalf("archive mira: %v", err)
	}
	relationships, err := store.ListRelationships(ctx, RelationshipFilter{EntityID: mira.ID})
	if err != nil {
		t.Fatalf("list relationships: %v", err)
	}
	if len(relationships) != 1 || relationships[0].ID != relationship.ID {
		t.Fatalf("relationships after archive = %#v, want relationship id %d", relationships, relationship.ID)
	}
	if relationships[0].DeprecatedAt != nil {
		t.Fatalf("relationship deprecated_at = %#v, want nil", relationships[0].DeprecatedAt)
	}
}

func TestUpdateEntityTracksModifiedSession(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	initialSession := createCampaignAndInitialSession(t, ctx, store)
	playSession := createPlaySession(t, ctx, store, "Session 1")

	status := "alive"
	npc, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeNPC,
		Name:               "Mira Tannen",
		Status:             &status,
		CreatedInSessionID: initialSession.ID,
		Content:            []byte(`{"identity":{"role":"apothecary"}}`),
	})
	if err != nil {
		t.Fatalf("create npc: %v", err)
	}

	updatedStatus := "missing"
	updated, err := store.UpdateEntity(ctx, npc.ID, EntityUpdateInput{
		Name:                "Mira Tannen",
		NameKnown:           true,
		Status:              &updatedStatus,
		Content:             []byte(`{"identity":{"role":"apothecary"},"current_state":{"status":"missing"}}`),
		ModifiedInSessionID: playSession.ID,
	})
	if err != nil {
		t.Fatalf("update npc: %v", err)
	}
	if updated.LastModifiedInSessionID != playSession.ID {
		t.Fatalf("last modified session = %d, want %d", updated.LastModifiedInSessionID, playSession.ID)
	}
	if updated.CreatedInSessionID != initialSession.ID {
		t.Fatalf("created session = %d, want %d", updated.CreatedInSessionID, initialSession.ID)
	}
	if updated.Status == nil || *updated.Status != "missing" {
		t.Fatalf("updated status = %#v, want missing", updated.Status)
	}

	if _, err := store.UpdateEntity(ctx, 999, EntityUpdateInput{
		Name:                "Missing",
		NameKnown:           true,
		Content:             []byte(`{}`),
		ModifiedInSessionID: playSession.ID,
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update missing entity err = %v, want ErrNotFound", err)
	}
}

func TestCreateEntityRecordsEstablishedClaimProvenance(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	initialSession := createCampaignAndInitialSession(t, ctx, store)

	entity, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeNPC,
		Name:               "Mira Tannen",
		Status:             strPtr("alive"),
		CreatedInSessionID: initialSession.ID,
		Content: []byte(`{
			"identity": {
				"role": "apothecary",
				"home": "Bramwell"
			},
			"description": "Mira runs the apothecary.\n\nShe trusts Bjorn."
		}`),
	})
	if err != nil {
		t.Fatalf("create entity: %v", err)
	}

	assertClaimProvenanceCount(t, ctx, store, entity.ID, initialSession.ID, ProvenanceEstablished, 4)
	assertClaimProvenanceCount(t, ctx, store, entity.ID, initialSession.ID, ProvenanceModified, 0)
	assertClaimProvenanceCount(t, ctx, store, entity.ID, initialSession.ID, ProvenanceDeprecated, 0)
}

func TestUpdateEntityRecordsModifiedAndDeprecatedClaimProvenance(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	initialSession := createCampaignAndInitialSession(t, ctx, store)
	playSession := createPlaySession(t, ctx, store, "Session 1")

	entity, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeNPC,
		Name:               "Mira Tannen",
		Status:             strPtr("alive"),
		CreatedInSessionID: initialSession.ID,
		Content: []byte(`{
			"identity": {
				"role": "apothecary"
			},
			"description": "Mira runs the apothecary.\n\nShe trusts Bjorn."
		}`),
	})
	if err != nil {
		t.Fatalf("create entity: %v", err)
	}

	_, err = store.UpdateEntity(ctx, entity.ID, EntityUpdateInput{
		Name:                "Mira Tannen",
		NameKnown:           true,
		Status:              strPtr("alive"),
		ModifiedInSessionID: playSession.ID,
		Content: []byte(`{
			"identity": {
				"role": "apothecary"
			},
			"description": "Mira runs the apothecary in Bramwell.\n\nShe carries a silver key."
		}`),
	})
	if err != nil {
		t.Fatalf("update entity: %v", err)
	}

	assertClaimProvenanceCount(t, ctx, store, entity.ID, initialSession.ID, ProvenanceEstablished, 3)
	assertClaimProvenanceCount(t, ctx, store, entity.ID, playSession.ID, ProvenanceEstablished, 1)
	assertClaimProvenanceCount(t, ctx, store, entity.ID, playSession.ID, ProvenanceModified, 1)
	assertClaimProvenanceCount(t, ctx, store, entity.ID, playSession.ID, ProvenanceDeprecated, 1)

	var currentClaims int
	if err := store.db.QueryRowContext(ctx, `
		WITH latest AS (
			SELECT cp.*
			FROM claim_provenance cp
			JOIN (
				SELECT section_id, claim_path, MAX(id) AS latest_id
				FROM claim_provenance
				WHERE entity_id = ?
				GROUP BY section_id, claim_path
			) grouped ON grouped.latest_id = cp.id
		)
		SELECT COUNT(*) FROM latest WHERE event_type != 'deprecated';
	`, entity.ID).Scan(&currentClaims); err != nil {
		t.Fatalf("query current claims: %v", err)
	}
	if currentClaims != 3 {
		t.Fatalf("current claims = %d, want 3", currentClaims)
	}

	claimRecords, err := store.ListClaimProvenance(ctx, ClaimProvenanceFilter{
		EntityID:  entity.ID,
		SessionID: playSession.ID,
		EventType: ProvenanceModified,
	})
	if err != nil {
		t.Fatalf("list claim provenance: %v", err)
	}
	if len(claimRecords) != 1 {
		t.Fatalf("modified claim provenance len = %d, want 1", len(claimRecords))
	}
	if claimRecords[0].SectionID != "description" {
		t.Fatalf("modified claim section = %q, want description", claimRecords[0].SectionID)
	}
}

func TestCreateSessionUsesSelfProvenance(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	createCampaignAndInitialSession(t, ctx, store)

	session, err := store.CreateEntity(ctx, EntityInput{
		Type:    EntityTypeSession,
		Name:    "Session 1: Arrival",
		Content: []byte(`{"source":"play","number":1}`),
	})
	if err != nil {
		t.Fatalf("create play session: %v", err)
	}
	if session.CreatedInSessionID != session.ID || session.LastModifiedInSessionID != session.ID {
		t.Fatalf("session provenance = (%d, %d), want self id %d", session.CreatedInSessionID, session.LastModifiedInSessionID, session.ID)
	}
	if session.Status == nil || *session.Status != SessionStatusDraft {
		t.Fatalf("session status = %#v, want draft", session.Status)
	}
}

func TestCreateRelationshipRecordsProvenance(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	initialSession := createCampaignAndInitialSession(t, ctx, store)

	status := "alive"
	mira, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeNPC,
		Name:               "Mira Tannen",
		Status:             &status,
		CreatedInSessionID: initialSession.ID,
	})
	if err != nil {
		t.Fatalf("create mira: %v", err)
	}
	pell, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeNPC,
		Name:               "Pell Tannen",
		Status:             &status,
		CreatedInSessionID: initialSession.ID,
	})
	if err != nil {
		t.Fatalf("create pell: %v", err)
	}

	relationship, err := store.CreateRelationship(ctx, RelationshipInput{
		FromID:             pell.ID,
		ToID:               mira.ID,
		Type:               "family_of",
		Qualifier:          []byte(`{"kinship_term":"cousin"}`),
		CreatedInSessionID: initialSession.ID,
	})
	if err != nil {
		t.Fatalf("create relationship: %v", err)
	}
	if relationship.Confidence != ConfidenceEstablished {
		t.Fatalf("confidence = %q, want established", relationship.Confidence)
	}
	if relationship.Visibility != VisibilityDMOnly {
		t.Fatalf("visibility = %q, want dm_only", relationship.Visibility)
	}

	relationships, err := store.ListRelationships(ctx, RelationshipFilter{EntityID: mira.ID})
	if err != nil {
		t.Fatalf("list relationships: %v", err)
	}
	if len(relationships) != 1 || relationships[0].ID != relationship.ID {
		t.Fatalf("relationships = %#v, want id %d", relationships, relationship.ID)
	}

	var provenanceCount int
	if err := store.db.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM relationship_provenance
		WHERE relationship_id = ? AND session_id = ? AND event_type = 'established';
	`, relationship.ID, initialSession.ID).Scan(&provenanceCount); err != nil {
		t.Fatalf("query relationship provenance: %v", err)
	}
	if provenanceCount != 1 {
		t.Fatalf("relationship provenance count = %d, want 1", provenanceCount)
	}
}

func TestUpdateAndDeprecateRelationshipRecordProvenance(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	initialSession := createCampaignAndInitialSession(t, ctx, store)
	playSession := createPlaySession(t, ctx, store, "Session 1")

	status := "alive"
	mira, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeNPC,
		Name:               "Mira Tannen",
		Status:             &status,
		CreatedInSessionID: initialSession.ID,
	})
	if err != nil {
		t.Fatalf("create mira: %v", err)
	}
	pell, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeNPC,
		Name:               "Pell Tannen",
		Status:             &status,
		CreatedInSessionID: initialSession.ID,
	})
	if err != nil {
		t.Fatalf("create pell: %v", err)
	}

	relationship, err := store.CreateRelationship(ctx, RelationshipInput{
		FromID:             pell.ID,
		ToID:               mira.ID,
		Type:               "family_of",
		Qualifier:          []byte(`{"kinship_term":"cousin"}`),
		CreatedInSessionID: initialSession.ID,
	})
	if err != nil {
		t.Fatalf("create relationship: %v", err)
	}

	updated, err := store.UpdateRelationship(ctx, relationship.ID, RelationshipUpdateInput{
		FromID:              pell.ID,
		ToID:                mira.ID,
		Type:                "associate_of",
		Qualifier:           []byte(`{"note":"Mira vouches for him"}`),
		Confidence:          ConfidenceSuspected,
		Visibility:          VisibilityPublic,
		ModifiedInSessionID: playSession.ID,
	})
	if err != nil {
		t.Fatalf("update relationship: %v", err)
	}
	if updated.Type != "associate_of" {
		t.Fatalf("relationship type = %q, want associate_of", updated.Type)
	}
	if updated.LastModifiedInSessionID != playSession.ID {
		t.Fatalf("relationship last modified session = %d, want %d", updated.LastModifiedInSessionID, playSession.ID)
	}
	var modifiedCount int
	if err := store.db.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM relationship_provenance
		WHERE relationship_id = ? AND session_id = ? AND event_type = 'modified';
	`, relationship.ID, playSession.ID).Scan(&modifiedCount); err != nil {
		t.Fatalf("query modified relationship provenance: %v", err)
	}
	if modifiedCount != 1 {
		t.Fatalf("modified relationship provenance count = %d, want 1", modifiedCount)
	}

	if err := store.DeprecateRelationship(ctx, relationship.ID, playSession.ID); err != nil {
		t.Fatalf("deprecate relationship: %v", err)
	}
	live, err := store.ListRelationships(ctx, RelationshipFilter{EntityID: mira.ID})
	if err != nil {
		t.Fatalf("list live relationships: %v", err)
	}
	if len(live) != 0 {
		t.Fatalf("live relationships = %#v, want none", live)
	}
	all, err := store.ListRelationships(ctx, RelationshipFilter{EntityID: mira.ID, IncludeDeprecated: true})
	if err != nil {
		t.Fatalf("list all relationships: %v", err)
	}
	if len(all) != 1 || all[0].DeprecatedAt == nil {
		t.Fatalf("all relationships = %#v, want one deprecated relationship", all)
	}

	var deprecatedCount int
	if err := store.db.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM relationship_provenance
		WHERE relationship_id = ? AND session_id = ? AND event_type = 'deprecated';
	`, relationship.ID, playSession.ID).Scan(&deprecatedCount); err != nil {
		t.Fatalf("query deprecated relationship provenance: %v", err)
	}
	if deprecatedCount != 1 {
		t.Fatalf("deprecated relationship provenance count = %d, want 1", deprecatedCount)
	}

	provenanceRecords, err := store.ListRelationshipProvenance(ctx, RelationshipProvenanceFilter{
		RelationshipID: relationship.ID,
	})
	if err != nil {
		t.Fatalf("list relationship provenance: %v", err)
	}
	if len(provenanceRecords) != 3 {
		t.Fatalf("relationship provenance records len = %d, want 3", len(provenanceRecords))
	}
	wantEvents := []ProvenanceEventType{ProvenanceEstablished, ProvenanceModified, ProvenanceDeprecated}
	for i, want := range wantEvents {
		if provenanceRecords[i].EventType != want {
			t.Fatalf("relationship provenance event %d = %q, want %q", i, provenanceRecords[i].EventType, want)
		}
	}

	if err := store.DeprecateRelationship(ctx, relationship.ID, playSession.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deprecate already-deprecated relationship err = %v, want ErrNotFound", err)
	}
}

func TestRelationshipRejectsInvalidVisibility(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	initialSession := createCampaignAndInitialSession(t, ctx, store)

	status := "alive"
	mira, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeNPC,
		Name:               "Mira Tannen",
		Status:             &status,
		CreatedInSessionID: initialSession.ID,
	})
	if err != nil {
		t.Fatalf("create mira: %v", err)
	}
	pell, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeNPC,
		Name:               "Pell Tannen",
		Status:             &status,
		CreatedInSessionID: initialSession.ID,
	})
	if err != nil {
		t.Fatalf("create pell: %v", err)
	}

	_, err = store.CreateRelationship(ctx, RelationshipInput{
		FromID:             pell.ID,
		ToID:               mira.ID,
		Type:               "family_of",
		Visibility:         Visibility("party_only"),
		CreatedInSessionID: initialSession.ID,
	})
	if err == nil || !strings.Contains(err.Error(), "not valid") {
		t.Fatalf("create invalid visibility err = %v, want not valid", err)
	}
}

func TestEntityLifecycleQueryHelpers(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	initialSession := createCampaignAndInitialSession(t, ctx, store)
	playSession := createPlaySession(t, ctx, store, "Session 1")

	entity, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeNPC,
		Name:               "Captain Hess",
		Status:             strPtr("alive"),
		CreatedInSessionID: initialSession.ID,
	})
	if err != nil {
		t.Fatalf("create npc: %v", err)
	}
	if err := store.ArchiveEntity(ctx, entity.ID, playSession.ID); err != nil {
		t.Fatalf("archive npc: %v", err)
	}
	if err := store.RestoreEntity(ctx, entity.ID, playSession.ID); err != nil {
		t.Fatalf("restore npc: %v", err)
	}

	events, err := store.ListEntityLifecycle(ctx, EntityLifecycleFilter{EntityID: entity.ID})
	if err != nil {
		t.Fatalf("list entity lifecycle: %v", err)
	}
	if len(events) != 3 {
		t.Fatalf("entity lifecycle len = %d, want 3", len(events))
	}
	wantEvents := []EntityLifecycleEventType{EntityLifecycleCreated, EntityLifecycleArchived, EntityLifecycleRestored}
	for i, want := range wantEvents {
		if events[i].EventType != want {
			t.Fatalf("entity lifecycle event %d = %q, want %q", i, events[i].EventType, want)
		}
	}

	archivedEvents, err := store.ListEntityLifecycle(ctx, EntityLifecycleFilter{
		EntityID:  entity.ID,
		SessionID: playSession.ID,
		EventType: EntityLifecycleArchived,
	})
	if err != nil {
		t.Fatalf("list archived lifecycle: %v", err)
	}
	if len(archivedEvents) != 1 {
		t.Fatalf("archived lifecycle events len = %d, want 1", len(archivedEvents))
	}
}

func TestKnowledgeFactCRUD(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	initialSession := createCampaignAndInitialSession(t, ctx, store)
	playSession := createPlaySession(t, ctx, store, "Session 1")

	pc, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypePC,
		Name:               "Lyra",
		Status:             strPtr("active"),
		CreatedInSessionID: initialSession.ID,
	})
	if err != nil {
		t.Fatalf("create pc: %v", err)
	}
	lore, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeLoreConcept,
		Name:               "Twin Heirs Prophecy",
		Status:             strPtr("established"),
		CreatedInSessionID: initialSession.ID,
	})
	if err != nil {
		t.Fatalf("create lore: %v", err)
	}

	fact, err := store.CreateKnowledgeFact(ctx, KnowledgeFactInput{
		HolderID:           pc.ID,
		RelatedEntityID:    &lore.ID,
		Fact:               "Lyra knows about the Twin Heirs prophecy",
		EvidenceStrength:   "direct",
		Confidence:         ConfidenceEstablished,
		CreatedInSessionID: initialSession.ID,
	})
	if err != nil {
		t.Fatalf("create knowledge fact: %v", err)
	}
	if fact.SharedWithParty {
		t.Fatal("shared_with_party = true, want false")
	}
	if fact.LastModifiedInSessionID != initialSession.ID {
		t.Fatalf("fact last modified session = %d, want %d", fact.LastModifiedInSessionID, initialSession.ID)
	}

	facts, err := store.ListKnowledgeFacts(ctx, KnowledgeFactFilter{HolderID: pc.ID})
	if err != nil {
		t.Fatalf("list knowledge facts: %v", err)
	}
	if len(facts) != 1 || facts[0].ID != fact.ID {
		t.Fatalf("knowledge facts = %#v, want id %d", facts, fact.ID)
	}

	updated, err := store.UpdateKnowledgeFact(ctx, fact.ID, KnowledgeFactUpdateInput{
		HolderID:            pc.ID,
		RelatedEntityID:     &lore.ID,
		Fact:                "Lyra found a second reference to the Twin Heirs prophecy",
		EvidenceStrength:    "ledger",
		SharedWithParty:     true,
		Confidence:          ConfidenceHypothesized,
		ModifiedInSessionID: playSession.ID,
	})
	if err != nil {
		t.Fatalf("update knowledge fact: %v", err)
	}
	if !updated.SharedWithParty {
		t.Fatal("shared_with_party = false, want true")
	}
	if updated.Confidence != ConfidenceHypothesized {
		t.Fatalf("confidence = %q, want hypothesized", updated.Confidence)
	}
	if updated.LastModifiedInSessionID != playSession.ID {
		t.Fatalf("fact last modified session = %d, want %d", updated.LastModifiedInSessionID, playSession.ID)
	}

	if err := store.DeprecateKnowledgeFact(ctx, fact.ID, playSession.ID); err != nil {
		t.Fatalf("deprecate knowledge fact: %v", err)
	}
	live, err := store.ListKnowledgeFacts(ctx, KnowledgeFactFilter{HolderID: pc.ID})
	if err != nil {
		t.Fatalf("list live knowledge facts: %v", err)
	}
	if len(live) != 0 {
		t.Fatalf("live knowledge facts = %#v, want none", live)
	}
	all, err := store.ListKnowledgeFacts(ctx, KnowledgeFactFilter{HolderID: pc.ID, IncludeDeprecated: true})
	if err != nil {
		t.Fatalf("list all knowledge facts: %v", err)
	}
	if len(all) != 1 || all[0].DeprecatedAt == nil {
		t.Fatalf("all knowledge facts = %#v, want one deprecated fact", all)
	}
}

func TestGetMissingRowsReturnsErrNotFound(t *testing.T) {
	ctx, store := openMigratedSQLite(t)

	if _, err := store.GetCampaign(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get missing campaign err = %v, want ErrNotFound", err)
	}
	if _, err := store.GetEntity(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get missing entity err = %v, want ErrNotFound", err)
	}
	if _, err := store.GetRelationship(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get missing relationship err = %v, want ErrNotFound", err)
	}
	if _, err := store.GetKnowledgeFact(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get missing knowledge fact err = %v, want ErrNotFound", err)
	}
}

func openMigratedSQLite(t *testing.T) (context.Context, *SQLite) {
	t.Helper()

	ctx := context.Background()
	store, err := OpenSQLite(ctx, filepath.Join(t.TempDir(), "threadkeep.db"))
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
	return ctx, store
}

func createCampaignAndInitialSession(t *testing.T, ctx context.Context, store *SQLite) Entity {
	t.Helper()

	if _, err := store.CreateCampaign(ctx, CampaignInput{Name: "Test Campaign"}); err != nil {
		t.Fatalf("create campaign: %v", err)
	}
	sessions, err := store.ListEntities(ctx, EntityFilter{Type: EntityTypeSession})
	if err != nil {
		t.Fatalf("list initial sessions: %v", err)
	}
	if len(sessions) != 1 {
		t.Fatalf("initial sessions len = %d, want 1", len(sessions))
	}
	return sessions[0]
}

func createPlaySession(t *testing.T, ctx context.Context, store *SQLite, name string) Entity {
	t.Helper()

	session, err := store.CreateEntity(ctx, EntityInput{
		Type:    EntityTypeSession,
		Name:    name,
		Content: []byte(`{"source":"play"}`),
	})
	if err != nil {
		t.Fatalf("create play session: %v", err)
	}
	return session
}

func assertEntityLifecycleCount(t *testing.T, ctx context.Context, store *SQLite, entityID int64, sessionID int64, eventType EntityLifecycleEventType, want int) {
	t.Helper()

	var count int
	if err := store.db.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM entity_lifecycle
		WHERE entity_id = ? AND session_id = ? AND event_type = ?;
	`, entityID, sessionID, eventType).Scan(&count); err != nil {
		t.Fatalf("query entity lifecycle: %v", err)
	}
	if count != want {
		t.Fatalf("entity lifecycle count for entity=%d session=%d event=%s is %d, want %d", entityID, sessionID, eventType, count, want)
	}
}

func assertClaimProvenanceCount(t *testing.T, ctx context.Context, store *SQLite, entityID int64, sessionID int64, eventType ProvenanceEventType, want int) {
	t.Helper()

	var count int
	if err := store.db.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM claim_provenance
		WHERE entity_id = ? AND session_id = ? AND event_type = ?;
	`, entityID, sessionID, eventType).Scan(&count); err != nil {
		t.Fatalf("query claim provenance: %v", err)
	}
	if count != want {
		t.Fatalf("claim provenance count for entity=%d session=%d event=%s is %d, want %d", entityID, sessionID, eventType, count, want)
	}
}

func strPtr(value string) *string {
	return &value
}

func tableExists(ctx context.Context, t *testing.T, store *SQLite, table string) bool {
	t.Helper()

	var count int
	if err := store.db.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM sqlite_master
		WHERE type = 'table' AND name = ?;
	`, table).Scan(&count); err != nil {
		t.Fatalf("query sqlite_master for %q: %v", table, err)
	}
	return count == 1
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
