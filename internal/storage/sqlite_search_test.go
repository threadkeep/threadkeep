package storage

import "testing"

func TestSearchEntitiesIndexesEntityContentOnSave(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	initialSession := createCampaignAndInitialSession(t, ctx, store)

	mira, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeNPC,
		Name:               "Mira Tannen",
		Status:             strPtr("alive"),
		CreatedInSessionID: initialSession.ID,
		Content:            []byte(`{"sections":{"identity":"Apothecary in Bramwell."}}`),
	})
	if err != nil {
		t.Fatalf("create mira: %v", err)
	}

	results, err := store.SearchEntities(ctx, SearchInput{Query: "apothecary"})
	if err != nil {
		t.Fatalf("search apothecary: %v", err)
	}
	if len(results) != 1 || results[0].Entity.ID != mira.ID {
		t.Fatalf("results = %#v, want Mira", results)
	}
	if results[0].Snippet == "" {
		t.Fatal("search result snippet is empty")
	}

	_, err = store.UpdateEntity(ctx, mira.ID, EntityUpdateInput{
		Name:                "Mira Tannen",
		NameKnown:           true,
		Status:              strPtr("alive"),
		Content:             []byte(`{"sections":{"identity":"Smuggler contact in Bramwell."}}`),
		ModifiedInSessionID: initialSession.ID,
	})
	if err != nil {
		t.Fatalf("update mira: %v", err)
	}
	results, err = store.SearchEntities(ctx, SearchInput{Query: "apothecary"})
	if err != nil {
		t.Fatalf("search old content: %v", err)
	}
	if len(results) != 0 {
		t.Fatalf("old content results = %#v, want none", results)
	}
	results, err = store.SearchEntities(ctx, SearchInput{Query: "smuggler"})
	if err != nil {
		t.Fatalf("search new content: %v", err)
	}
	if len(results) != 1 || results[0].Entity.ID != mira.ID {
		t.Fatalf("new content results = %#v, want Mira", results)
	}
}

func TestSearchEntitiesIncludesSessionsAndHidesArchivedByDefault(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	initialSession := createCampaignAndInitialSession(t, ctx, store)

	session, err := store.CreateEntity(ctx, EntityInput{
		Type:    EntityTypeSession,
		Name:    "The Harbor Reveal",
		Content: []byte(`{"sections":{"summary":"The party found a moonlit ledger."},"structured_fields":{"number":17}}`),
	})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	if _, err := store.CreateEntity(ctx, EntityInput{
		Type:    EntityTypeSession,
		Name:    "Manual Prep Note",
		Content: []byte(`{"source":"manual","description":"A moonlit note without a session number.","number":null}`),
	}); err != nil {
		t.Fatalf("create manual session: %v", err)
	}
	npc, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeNPC,
		Name:               "Retired Witness",
		Status:             strPtr("alive"),
		CreatedInSessionID: initialSession.ID,
		Content:            []byte(`{"sections":{"identity":"The moonlit witness."}}`),
	})
	if err != nil {
		t.Fatalf("create npc: %v", err)
	}
	if err := store.ArchiveEntity(ctx, npc.ID, initialSession.ID); err != nil {
		t.Fatalf("archive npc: %v", err)
	}

	results, err := store.SearchEntities(ctx, SearchInput{Query: "moonlit"})
	if err != nil {
		t.Fatalf("search live: %v", err)
	}
	if len(results) != 1 || results[0].Entity.ID != session.ID {
		t.Fatalf("live results = %#v, want only session", results)
	}

	results, err = store.SearchEntities(ctx, SearchInput{Query: "moonlit", IncludeArchived: true})
	if err != nil {
		t.Fatalf("search archived: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("all results len = %d, want 2: %#v", len(results), results)
	}
}

func TestSearchEntitiesRemovesSessionWhenNumberCleared(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	createCampaignAndInitialSession(t, ctx, store)

	session, err := store.CreateEntity(ctx, EntityInput{
		Type:    EntityTypeSession,
		Name:    "The Harbor Reveal",
		Content: []byte(`{"sections":{"summary":"The party found a moonlit ledger."},"structured_fields":{"number":17}}`),
	})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	results, err := store.SearchEntities(ctx, SearchInput{Query: "moonlit"})
	if err != nil {
		t.Fatalf("search numbered session: %v", err)
	}
	if len(results) != 1 || results[0].Entity.ID != session.ID {
		t.Fatalf("numbered session results = %#v, want session", results)
	}

	if _, err := store.UpdateEntity(ctx, session.ID, EntityUpdateInput{
		Name:                session.Name,
		NameKnown:           true,
		Status:              session.Status,
		Content:             []byte(`{"source":"manual","description":"A moonlit note without a session number.","number":null}`),
		ModifiedInSessionID: session.ID,
	}); err != nil {
		t.Fatalf("clear session number: %v", err)
	}
	results, err = store.SearchEntities(ctx, SearchInput{Query: "moonlit"})
	if err != nil {
		t.Fatalf("search unnumbered session: %v", err)
	}
	if len(results) != 0 {
		t.Fatalf("unnumbered session results = %#v, want none", results)
	}
}

func TestRebuildSearchIndex(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	initialSession := createCampaignAndInitialSession(t, ctx, store)

	if _, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeNPC,
		Name:               "Captain Hess",
		Status:             strPtr("alive"),
		CreatedInSessionID: initialSession.ID,
		Content:            []byte(`{"sections":{"identity":"Watch captain at Warehouse 6."}}`),
	}); err != nil {
		t.Fatalf("create hess: %v", err)
	}
	if _, err := store.db.ExecContext(ctx, `DELETE FROM entity_search;`); err != nil {
		t.Fatalf("clear search index: %v", err)
	}
	results, err := store.SearchEntities(ctx, SearchInput{Query: "warehouse"})
	if err != nil {
		t.Fatalf("search empty index: %v", err)
	}
	if len(results) != 0 {
		t.Fatalf("empty index results = %#v, want none", results)
	}

	count, err := store.RebuildSearchIndex(ctx)
	if err != nil {
		t.Fatalf("rebuild search index: %v", err)
	}
	if count != 1 {
		t.Fatalf("rebuild count = %d, want 1 indexed entity", count)
	}
	results, err = store.SearchEntities(ctx, SearchInput{Query: "warehouse"})
	if err != nil {
		t.Fatalf("search rebuilt index: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("rebuilt results len = %d, want 1: %#v", len(results), results)
	}
}
