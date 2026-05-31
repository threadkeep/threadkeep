package ingest

import "testing"

func TestResolveMentionsClassifiesExistingNewAndAmbiguous(t *testing.T) {
	extraction := MentionExtractionResult{
		Mentions: []Mention{
			{Text: "Mira", RoughType: "npc", Context: "misclassified local output"},
			{Text: "Lord Aldric", RoughType: "npc", Context: "short form"},
			{Text: "Glass Lanterns Safehouse", RoughType: "location", Context: "new place"},
			{Text: "Rook", RoughType: "npc", Context: "unclear short name"},
			{Text: "Bramwell Docks", RoughType: "location", Context: "exact page plus broader place"},
			{Text: "Midwinter", RoughType: "date", Context: "date-like mention"},
			{Text: "Dockside Watch toughs", RoughType: "group", Context: "members of a faction"},
		},
	}
	candidates := []EntityCandidate{
		{ID: 1, Type: "pc", Name: "Mira"},
		{ID: 2, Type: "npc", Name: "Lord Aldric Veshren"},
		{ID: 3, Type: "faction", Name: "Glass Lanterns"},
		{ID: 4, Type: "npc", Name: "Rook Marrow"},
		{ID: 5, Type: "npc", Name: "Rook Vale"},
		{ID: 6, Type: "location", Name: "Bramwell Docks"},
		{ID: 7, Type: "location", Name: "Bramwell"},
		{ID: 8, Type: "lore_concept", Name: "Midwinter Compact"},
		{ID: 9, Type: "faction", Name: "Dockside Watch"},
	}

	result := ResolveMentions(extraction, candidates)
	if len(result.Mentions) != 7 {
		t.Fatalf("mentions len = %d, want 7", len(result.Mentions))
	}
	if got := result.Mentions[0]; got.Status != ResolutionStatusResolved || got.Match == nil || got.Match.ID != 1 {
		t.Fatalf("Mira resolution = %#v, want resolved to PC despite rough type", got)
	}
	if got := result.Mentions[1]; got.Status != ResolutionStatusResolved || got.Match == nil || got.Match.ID != 2 {
		t.Fatalf("Lord Aldric resolution = %#v, want fuzzy resolved", got)
	}
	if got := result.Mentions[2]; got.Status != ResolutionStatusNew {
		t.Fatalf("safehouse resolution = %#v, want new location instead of faction match", got)
	}
	if got := result.Mentions[3]; got.Status != ResolutionStatusAmbiguous || len(got.Candidates) != 2 {
		t.Fatalf("Rook resolution = %#v, want ambiguous candidates", got)
	}
	if got := result.Mentions[4]; got.Status != ResolutionStatusResolved || got.Match == nil || got.Match.ID != 6 {
		t.Fatalf("Bramwell Docks resolution = %#v, want exact page to beat broader place", got)
	}
	if got := result.Mentions[5]; got.Status != ResolutionStatusNew {
		t.Fatalf("Midwinter resolution = %#v, want date mention not to fuzzy-match lore page", got)
	}
	if got := result.Mentions[6]; got.Status != ResolutionStatusNew {
		t.Fatalf("Dockside Watch toughs resolution = %#v, want member/group phrase not to auto-resolve to faction", got)
	}
}

func TestEntityResolutionRoundTripNormalizes(t *testing.T) {
	raw := []byte(`{"mentions":[{"text":" Mira ","rough_type":" pc ","status":"resolved","confidence":"high","match":{"id":1,"type":"pc","name":"Mira","score":1}},{"text":" ","status":"new","confidence":"none"}]}`)

	result, err := UnmarshalEntityResolutionResult(raw)
	if err != nil {
		t.Fatalf("unmarshal resolution: %v", err)
	}
	if len(result.Mentions) != 1 || result.Mentions[0].Text != "Mira" || result.Mentions[0].RoughType != "pc" {
		t.Fatalf("normalized result = %#v", result)
	}
	marshaled, err := MarshalEntityResolutionResult(result)
	if err != nil {
		t.Fatalf("marshal resolution: %v", err)
	}
	if len(marshaled) == 0 {
		t.Fatalf("marshaled resolution is empty")
	}
}

func TestResolveMentionsAllowsPlotThreadLoreConceptOverlap(t *testing.T) {
	extraction := MentionExtractionResult{
		Mentions: []Mention{
			{Text: "Crimson Oath reference", RoughType: "plot_thread", Context: "Possible clue to an existing lore concept."},
		},
	}
	candidates := []EntityCandidate{
		{ID: 1, Type: "lore_concept", Name: "The Crimson Oath"},
	}

	result := ResolveMentions(extraction, candidates)
	if len(result.Mentions) != 1 {
		t.Fatalf("mentions len = %d, want 1", len(result.Mentions))
	}
	got := result.Mentions[0]
	if got.Status != ResolutionStatusResolved || got.Match == nil || got.Match.ID != 1 {
		t.Fatalf("resolution = %#v, want plot-thread clue phrase resolved to lore concept", got)
	}
}
