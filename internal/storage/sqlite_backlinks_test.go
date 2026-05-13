package storage

import "testing"

func TestBacklinksRebuildOnEntitySave(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	initialSession := createCampaignAndInitialSession(t, ctx, store)

	mira, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeNPC,
		Name:               "Mira Tannen",
		Status:             strPtr("alive"),
		CreatedInSessionID: initialSession.ID,
		Content:            []byte(`{"sections":{"identity":"Mira needs [[Pell Tannen]] at the docks."}}`),
	})
	if err != nil {
		t.Fatalf("create mira: %v", err)
	}
	pell, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeNPC,
		Name:               "Pell Tannen",
		Status:             strPtr("alive"),
		CreatedInSessionID: initialSession.ID,
		Content:            []byte(`{"sections":{"identity":"Pell knows Mira."}}`),
	})
	if err != nil {
		t.Fatalf("create pell: %v", err)
	}

	backlinks, err := store.ListBacklinks(ctx, BacklinkFilter{TargetEntityID: pell.ID})
	if err != nil {
		t.Fatalf("list backlinks: %v", err)
	}
	if len(backlinks) != 1 {
		t.Fatalf("backlinks len = %d, want 1: %#v", len(backlinks), backlinks)
	}
	if backlinks[0].SourceEntityID != mira.ID || backlinks[0].SourceEntityName != "Mira Tannen" {
		t.Fatalf("backlink source = %#v, want Mira", backlinks[0])
	}

	_, err = store.UpdateEntity(ctx, mira.ID, EntityUpdateInput{
		Name:                "Mira Tannen",
		NameKnown:           true,
		Status:              strPtr("alive"),
		Content:             []byte(`{"sections":{"identity":"Mira no longer mentions Pell."}}`),
		ModifiedInSessionID: initialSession.ID,
	})
	if err != nil {
		t.Fatalf("update mira: %v", err)
	}
	backlinks, err = store.ListBacklinks(ctx, BacklinkFilter{TargetEntityID: pell.ID})
	if err != nil {
		t.Fatalf("list backlinks after update: %v", err)
	}
	if len(backlinks) != 0 {
		t.Fatalf("backlinks after update len = %d, want 0: %#v", len(backlinks), backlinks)
	}
}

func TestRebuildBacklinksIndexesExplicitLinksOnly(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	initialSession := createCampaignAndInitialSession(t, ctx, store)

	pell, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeNPC,
		Name:               "Pell Tannen",
		Status:             strPtr("alive"),
		CreatedInSessionID: initialSession.ID,
		Content:            []byte(`{"sections":{"identity":"Pell self-links to [[Pell Tannen]]."}}`),
	})
	if err != nil {
		t.Fatalf("create pell: %v", err)
	}
	mira, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeNPC,
		Name:               "Mira Tannen",
		Status:             strPtr("alive"),
		CreatedInSessionID: initialSession.ID,
		Content:            []byte(`{"sections":{"identity":"Mira mentions [[Pell Tannen|Pell]] and unresolved [[Nobody]]."},"structured_fields":{"note":"Pell Tannen without brackets is not explicit."}}`),
	})
	if err != nil {
		t.Fatalf("create mira: %v", err)
	}

	if _, err := store.db.ExecContext(ctx, `DELETE FROM entity_links;`); err != nil {
		t.Fatalf("clear entity links: %v", err)
	}
	count, err := store.RebuildBacklinks(ctx)
	if err != nil {
		t.Fatalf("rebuild backlinks: %v", err)
	}
	if count != 1 {
		t.Fatalf("rebuild count = %d, want 1", count)
	}

	backlinks, err := store.ListBacklinks(ctx, BacklinkFilter{TargetEntityID: pell.ID})
	if err != nil {
		t.Fatalf("list backlinks: %v", err)
	}
	if len(backlinks) != 1 {
		t.Fatalf("backlinks len = %d, want 1: %#v", len(backlinks), backlinks)
	}
	if backlinks[0].SourceEntityID != mira.ID {
		t.Fatalf("backlink source id = %d, want %d", backlinks[0].SourceEntityID, mira.ID)
	}
	if backlinks[0].TargetText != "Pell Tannen" {
		t.Fatalf("backlink target text = %q, want Pell Tannen", backlinks[0].TargetText)
	}
}

func TestBacklinksHideArchivedSourcesByDefault(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	initialSession := createCampaignAndInitialSession(t, ctx, store)

	pell, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeNPC,
		Name:               "Pell Tannen",
		Status:             strPtr("alive"),
		CreatedInSessionID: initialSession.ID,
	})
	if err != nil {
		t.Fatalf("create pell: %v", err)
	}
	mira, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeNPC,
		Name:               "Mira Tannen",
		Status:             strPtr("alive"),
		CreatedInSessionID: initialSession.ID,
		Content:            []byte(`{"sections":{"identity":"Mira mentions [[Pell Tannen]]."}}`),
	})
	if err != nil {
		t.Fatalf("create mira: %v", err)
	}
	if err := store.ArchiveEntity(ctx, mira.ID, initialSession.ID); err != nil {
		t.Fatalf("archive mira: %v", err)
	}

	backlinks, err := store.ListBacklinks(ctx, BacklinkFilter{TargetEntityID: pell.ID})
	if err != nil {
		t.Fatalf("list live backlinks: %v", err)
	}
	if len(backlinks) != 0 {
		t.Fatalf("live backlinks len = %d, want 0", len(backlinks))
	}
	backlinks, err = store.ListBacklinks(ctx, BacklinkFilter{TargetEntityID: pell.ID, IncludeArchived: true})
	if err != nil {
		t.Fatalf("list all backlinks: %v", err)
	}
	if len(backlinks) != 1 || backlinks[0].SourceArchivedAt == nil {
		t.Fatalf("archived backlinks = %#v, want one archived source", backlinks)
	}
}
