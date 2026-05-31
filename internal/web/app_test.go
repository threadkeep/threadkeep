package web

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	authpkg "github.com/threadkeep/threadkeep/internal/auth"
	"github.com/threadkeep/threadkeep/internal/config"
	"github.com/threadkeep/threadkeep/internal/ingest"
	"github.com/threadkeep/threadkeep/internal/llm"
	schemapkg "github.com/threadkeep/threadkeep/internal/schema"
	"github.com/threadkeep/threadkeep/internal/storage"
	"github.com/threadkeep/threadkeep/internal/uploadstore"
)

func TestCampaignNewCreatesSingleCampaign(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), "/login") {
		t.Fatalf("unauthenticated GET / = %d %q", rec.Code, rec.Header().Get("Location"))
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/campaign/new" {
		t.Fatalf("GET / status = %d location = %q", rec.Code, rec.Header().Get("Location"))
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/campaign/new", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /campaign/new status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Create Campaign") {
		t.Fatalf("GET /campaign/new body did not contain campaign form:\n%s", rec.Body.String())
	}
	for _, want := range []string{
		`enctype="multipart/form-data"`,
		`class="form document-form"`,
		`<section class="image-field"`,
		`<input id="image" class="image-field-input" type="file" name="image"`,
		`<label class="button secondary image-field-picker" for="image">Choose file</label>`,
		`data-image-filename`,
	} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("GET /campaign/new body missing %q:\n%s", want, rec.Body.String())
		}
	}
	if !strings.Contains(rec.Body.String(), `name="activate" value="1">Create</button>`) {
		t.Fatalf("first campaign form missing create button:\n%s", rec.Body.String())
	}
	for _, unwanted := range []string{
		"Create and switch",
		`>Cancel</a>`,
		`name="pcs"`,
		"Create the first campaign for this Threadkeep database.",
		`action="/onboarding"`,
	} {
		if strings.Contains(rec.Body.String(), unwanted) {
			t.Fatalf("first campaign form contained %q:\n%s", unwanted, rec.Body.String())
		}
	}

	form := url.Values{
		"name":    {"The Veshren Inheritance"},
		"system":  {"D&D 5e"},
		"premise": {"A low-magic political inheritance campaign."},
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/campaign/new", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /campaign/new status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Location"); got != "/" {
		t.Fatalf("redirect location = %q", got)
	}

	campaign, err := store.GetCampaign(ctx)
	if err != nil {
		t.Fatalf("get campaign: %v", err)
	}
	if campaign.Name != "The Veshren Inheritance" {
		t.Fatalf("campaign name = %q", campaign.Name)
	}
	if campaign.Premise != "A low-magic political inheritance campaign." {
		t.Fatalf("campaign premise = %q", campaign.Premise)
	}
	pcs, err := store.ListEntities(ctx, storage.EntityFilter{Type: storage.EntityTypePC})
	if err != nil {
		t.Fatalf("list pcs: %v", err)
	}
	if len(pcs) != 0 {
		t.Fatalf("pc count = %d, want 0", len(pcs))
	}
	lore, err := store.ListEntities(ctx, storage.EntityFilter{Type: storage.EntityTypeLoreConcept})
	if err != nil {
		t.Fatalf("list lore: %v", err)
	}
	if len(lore) != 0 {
		t.Fatalf("premise should not create lore entity: %#v", lore)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "A low-magic political inheritance campaign.") {
		t.Fatalf("wiki body missing campaign premise:\n%s", rec.Body.String())
	}

	editForm := url.Values{
		"name":    {"The Veshren Inheritance Revised"},
		"system":  {"Pathfinder 2e"},
		"premise": {"A revised campaign about [[Bjorn]]."},
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/campaign", strings.NewReader(editForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /campaign status = %d, body = %s", rec.Code, rec.Body.String())
	}
	campaign, err = store.GetCampaign(ctx)
	if err != nil {
		t.Fatalf("get updated campaign: %v", err)
	}
	if campaign.Name != "The Veshren Inheritance Revised" || campaign.System != "Pathfinder 2e" || campaign.Premise != "A revised campaign about [[Bjorn]]." {
		t.Fatalf("updated campaign = %#v", campaign)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / after campaign create = %d", rec.Code)
	}
}

func TestNPCLifecycle(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)

	createForm := url.Values{
		"name":             {"Mira Tannen"},
		"field_status":     {"alive"},
		"field_name_known": {"on"},
		"section_identity": {"Apothecary in Bramwell."},
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/entities/npc/new", strings.NewReader(createForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("create npc status = %d, body = %s", rec.Code, rec.Body.String())
	}
	npcs, err := store.ListEntities(ctx, storage.EntityFilter{Type: storage.EntityTypeNPC})
	if err != nil {
		t.Fatalf("list npcs: %v", err)
	}
	if len(npcs) != 1 {
		t.Fatalf("npc count = %d, want 1", len(npcs))
	}
	npc := npcs[0]

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(npc.ID), nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("detail status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Apothecary in Bramwell.") {
		t.Fatalf("detail body missing NPC content:\n%s", rec.Body.String())
	}

	editForm := url.Values{
		"name":             {"Mira Tannen"},
		"field_status":     {"missing"},
		"field_name_known": {"on"},
		"section_identity": {"Apothecary in Bramwell, currently missing."},
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/entities/"+intString(npc.ID), strings.NewReader(editForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("edit npc status = %d, body = %s", rec.Code, rec.Body.String())
	}
	updated, err := store.GetEntity(ctx, npc.ID)
	if err != nil {
		t.Fatalf("get edited npc: %v", err)
	}
	if updated.Status == nil || *updated.Status != "missing" {
		t.Fatalf("updated status = %#v, want missing", updated.Status)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/entities/"+intString(npc.ID)+"/archive", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("archive status = %d, body = %s", rec.Code, rec.Body.String())
	}
	live, err := store.ListEntities(ctx, storage.EntityFilter{Type: storage.EntityTypeNPC})
	if err != nil {
		t.Fatalf("list live npcs: %v", err)
	}
	if len(live) != 0 {
		t.Fatalf("live npcs after archive = %d, want 0", len(live))
	}
	archived, err := store.ListEntities(ctx, storage.EntityFilter{Type: storage.EntityTypeNPC, ArchivedOnly: true})
	if err != nil {
		t.Fatalf("list archived npcs: %v", err)
	}
	if len(archived) != 1 {
		t.Fatalf("archived npcs = %d, want 1", len(archived))
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/entities/"+intString(npc.ID)+"/restore", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("restore status = %d, body = %s", rec.Code, rec.Body.String())
	}
	live, err = store.ListEntities(ctx, storage.EntityFilter{Type: storage.EntityTypeNPC})
	if err != nil {
		t.Fatalf("list restored npcs: %v", err)
	}
	if len(live) != 1 {
		t.Fatalf("live npcs after restore = %d, want 1", len(live))
	}
}

func TestAllDefaultEntityTypesCanBeCreated(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)

	cases := []struct {
		entityType storage.EntityType
		name       string
		values     url.Values
	}{
		{
			entityType: storage.EntityTypePC,
			name:       "Lyra",
			values: url.Values{
				"name":                    {"Lyra"},
				"field_status":            {"active"},
				"section_identity":        {"Wizard PC."},
				"section_knowledge_state": {"No private facts recorded."},
			},
		},
		{
			entityType: storage.EntityTypeLocation,
			name:       "Bramwell",
			values: url.Values{
				"name":                {"Bramwell"},
				"field_status":        {"intact"},
				"field_location_type": {"city"},
				"section_identity":    {"Capital city."},
			},
		},
		{
			entityType: storage.EntityTypeFaction,
			name:       "The Crown",
			values: url.Values{
				"name":               {"The Crown"},
				"field_status":       {"active"},
				"field_faction_type": {"monarchy"},
				"section_identity":   {"Royal authority."},
				"section_goals":      {"Force a clean succession."},
			},
		},
		{
			entityType: storage.EntityTypeItem,
			name:       "Veshren Signet",
			values: url.Values{
				"name":               {"Veshren Signet"},
				"field_status":       {"in_use"},
				"field_significance": {"high"},
				"section_identity":   {"Seal of House Veshren."},
			},
		},
		{
			entityType: storage.EntityTypePlotThread,
			name:       "The Inheritance",
			values: url.Values{
				"name":            {"The Inheritance"},
				"field_status":    {"open"},
				"field_priority":  {"high"},
				"section_summary": {"Who inherits the estate."},
			},
		},
		{
			entityType: storage.EntityTypeSession,
			name:       "Arrival",
			values: url.Values{
				"name":                 {"Arrival"},
				"field_number":         {"99"},
				"section_identity":     {"Session 1."},
				"section_summary":      {"The party arrived."},
				"section_player_recap": {"Previously, the party arrived."},
			},
		},
		{
			entityType: storage.EntityTypeLoreConcept,
			name:       "Twin Heirs Prophecy",
			values: url.Values{
				"name":             {"Twin Heirs Prophecy"},
				"field_status":     {"established"},
				"field_category":   {"prophecy"},
				"section_identity": {"A prophecy about heirs."},
			},
		},
	}

	for _, tc := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/entities/"+string(tc.entityType)+"/new", strings.NewReader(tc.values.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(manager.LoginCookie())
		app.ServeHTTP(rec, req)
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("create %s status = %d, body = %s", tc.entityType, rec.Code, rec.Body.String())
		}
		entities, err := store.ListEntities(ctx, storage.EntityFilter{Type: tc.entityType})
		if err != nil {
			t.Fatalf("list %s: %v", tc.entityType, err)
		}
		found := false
		for _, entity := range entities {
			if entity.Name == tc.name {
				found = true
			}
		}
		if !found {
			t.Fatalf("created %s %q not found in %#v", tc.entityType, tc.name, entities)
		}
	}
}

func TestSessionCreateUsesSelfProvenanceInWeb(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/entities/session/new", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("new session form status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`<label for="name">Name</label>`,
		`<label for="field_status">Status</label>`,
		`<label for="field_number">Number</label>`,
		`<input id="field_number" name="field_number" type="number" value="1" readonly aria-readonly>`,
		`<label for="field_real_date">Real Date</label>`,
		`<label for="field_in_world_date">In World Date</label>`,
		`id="section_identity"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("new session form missing %q:\n%s", want, body)
		}
	}
	for _, unwanted := range []string{
		`<section class="image-field"`,
		`id="section_raw_notes"`,
		`id="section_summary"`,
	} {
		if strings.Contains(body, unwanted) {
			t.Fatalf("new session form should not include %q:\n%s", unwanted, body)
		}
	}

	form := url.Values{
		"name":                 {"Arrival"},
		"field_number":         {"99"},
		"section_identity":     {"Session 1."},
		"section_summary":      {"The party arrived."},
		"section_player_recap": {"Previously, the party arrived."},
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/entities/session/new", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("create session status = %d, body = %s", rec.Code, rec.Body.String())
	}

	sessions, err := store.ListEntities(ctx, storage.EntityFilter{Type: storage.EntityTypeSession, IncludeArchived: true})
	if err != nil {
		t.Fatalf("list sessions: %v", err)
	}
	if len(sessions) != 2 {
		t.Fatalf("sessions after create = %d, want initial campaign session plus created session", len(sessions))
	}
	var created storage.Entity
	for _, session := range sessions {
		if session.Name == "Created Arrival" {
			t.Fatalf("web session create wrote an extra provenance session: %#v", session)
		}
		if session.Name == "Arrival" {
			created = session
		}
	}
	if created.ID == 0 {
		t.Fatalf("created session not found in %#v", sessions)
	}
	if created.CreatedInSessionID != created.ID || created.LastModifiedInSessionID != created.ID {
		t.Fatalf("session provenance = (%d, %d), want self id %d", created.CreatedInSessionID, created.LastModifiedInSessionID, created.ID)
	}
	if number, ok := sessionNumber(created); !ok || number != 1 {
		t.Fatalf("created session number = (%d, %v), want 1", number, ok)
	}
	if identity := sectionText(parseEntityContent(created.Content).Sections["identity"]); identity != "Session 1." {
		t.Fatalf("created session identity = %q, want Session 1.", identity)
	}
}

func TestSessionCanBeCreatedActivatedAndCompleted(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)

	form := url.Values{
		"name":             {"The Harbor Reveal"},
		"field_number":     {"17"},
		"section_identity": {"Session 1."},
		"activate":         {"1"},
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/entities/session/new", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("create and activate status = %d, body = %s", rec.Code, rec.Body.String())
	}

	campaign, err := store.GetCampaign(ctx)
	if err != nil {
		t.Fatalf("get campaign: %v", err)
	}
	session, err := store.GetEntity(ctx, campaign.ActiveSessionID)
	if err != nil {
		t.Fatalf("get active session: %v", err)
	}
	if session.Name != "The Harbor Reveal" {
		t.Fatalf("active session = %q, want The Harbor Reveal", session.Name)
	}
	if session.Status == nil || *session.Status != storage.SessionStatusDraft {
		t.Fatalf("new active session status = %#v, want draft", session.Status)
	}
	if number, ok := sessionNumber(session); !ok || number != 1 {
		t.Fatalf("new active session number = (%d, %v), want 1", number, ok)
	}

	editForm := url.Values{
		"name":             {"The Harbor Reveal"},
		"field_status":     {storage.SessionStatusCompleted},
		"field_number":     {"99"},
		"section_identity": {"Session 1."},
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/entities/"+intString(session.ID), strings.NewReader(editForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("edit session status = %d, body = %s", rec.Code, rec.Body.String())
	}
	session, err = store.GetEntity(ctx, session.ID)
	if err != nil {
		t.Fatalf("get edited session: %v", err)
	}
	if number, ok := sessionNumber(session); !ok || number != 1 {
		t.Fatalf("edited session number = (%d, %v), want preserved 1", number, ok)
	}
	if session.Status == nil || *session.Status != storage.SessionStatusDraft {
		t.Fatalf("edited session status = %#v, want draft", session.Status)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(session.ID)+"/edit", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("edit session page status = %d", rec.Code)
	}
	for _, want := range []string{`id="field_status"`, `value="Draft"`, `readonly`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("edit session page missing read-only status %q:\n%s", want, rec.Body.String())
		}
	}
	if strings.Contains(rec.Body.String(), `<select id="field_status"`) {
		t.Fatalf("session status should not render as editable select:\n%s", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(session.ID), nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("session detail status = %d", rec.Code)
	}
	for _, want := range []string{"The Harbor Reveal", "active", `<a class="active-session-link" href="/entities/` + intString(session.ID) + `">`, `<span class="active-session-label">S1: The Harbor Reveal</span>`, `<span class="session-state-badge session-state-draft">Draft</span>`, `<summary class="button secondary">Actions</summary>`, `href="/entities/` + intString(session.ID) + `/edit">Edit</a>`, `href="/entities/` + intString(session.ID) + `/notes">Notes</a>`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("active session detail missing %q:\n%s", want, rec.Body.String())
		}
	}
	for _, unwanted := range []string{"While this session is active", "Dismiss", "When you're done, finalize this session", "Ingest session", "You're working in this session", `href="/entities/` + intString(session.ID) + `/review">Review</a>`, "Set as active", "Archive", "Complete session"} {
		if strings.Contains(rec.Body.String(), unwanted) {
			t.Fatalf("session detail should not include %q:\n%s", unwanted, rec.Body.String())
		}
	}
	if strings.Contains(rec.Body.String(), `id="raw_notes"`) {
		t.Fatalf("session detail should not render raw notes editor:\n%s", rec.Body.String())
	}

	inactiveForm := url.Values{
		"name":             {"The Follow-up Draft"},
		"section_identity": {"Session 2."},
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/entities/session/new", strings.NewReader(inactiveForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("create inactive draft session status = %d, body = %s", rec.Code, rec.Body.String())
	}
	sessions, err := store.ListEntities(ctx, storage.EntityFilter{Type: storage.EntityTypeSession, IncludeArchived: true})
	if err != nil {
		t.Fatalf("list sessions: %v", err)
	}
	var inactiveDraft storage.Entity
	for _, candidate := range sessions {
		if candidate.Name == "The Follow-up Draft" {
			inactiveDraft = candidate
			break
		}
	}
	if inactiveDraft.ID == 0 {
		t.Fatalf("inactive draft session was not created")
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(inactiveDraft.ID), nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("inactive draft session detail status = %d", rec.Code)
	}
	for _, want := range []string{`<summary class="button secondary">Actions</summary>`, `href="/entities/` + intString(inactiveDraft.ID) + `/edit">Edit</a>`, `href="/entities/` + intString(inactiveDraft.ID) + `/notes">Notes</a>`, `action="/entities/` + intString(inactiveDraft.ID) + `/set-active"`, "Set as active"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("inactive draft session detail missing %q:\n%s", want, rec.Body.String())
		}
	}
	for _, unwanted := range []string{"Draft session", "You're working in this session", `href="/entities/` + intString(inactiveDraft.ID) + `/review">Review</a>`, "Archive", "Complete session"} {
		if strings.Contains(rec.Body.String(), unwanted) {
			t.Fatalf("inactive draft session should not include %q:\n%s", unwanted, rec.Body.String())
		}
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(session.ID)+"/notes", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("session notes page status = %d", rec.Code)
	}
	for _, want := range []string{`<h1>Session notes</h1>`, `<summary class="button secondary">Actions</summary>`, `href="/entities/` + intString(session.ID) + `/edit">Edit</a>`, `href="/entities/` + intString(session.ID) + `/notes">Notes</a>`, `textarea id="raw_notes" name="raw_notes" rows="28"`, `aria-label="Session notes"`, "Save", `href="/entities/` + intString(session.ID) + `">Cancel</a>`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("session notes page missing %q:\n%s", want, rec.Body.String())
		}
	}
	if strings.Contains(rec.Body.String(), `<h1>Session notes</h1><span`) {
		t.Fatalf("session notes heading should not include a status badge:\n%s", rec.Body.String())
	}
	for _, unwanted := range []string{`<label class="form-section-label" for="raw_notes">Notes</label>`, `href="/entities/` + intString(session.ID) + `/review">Review</a>`, "Complete session"} {
		if strings.Contains(rec.Body.String(), unwanted) {
			t.Fatalf("session notes page should not include %q:\n%s", unwanted, rec.Body.String())
		}
	}

	notesForm := url.Values{
		"raw_notes": {"A masked patron interrupted the reveal."},
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/entities/"+intString(session.ID)+"/raw-notes", strings.NewReader(notesForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("save raw notes status = %d, body = %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(session.ID)+"/edit", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("session edit form status = %d", rec.Code)
	}
	for _, unwanted := range []string{`id="section_raw_notes"`, `name="section_raw_notes"`, "A masked patron interrupted the reveal."} {
		if strings.Contains(rec.Body.String(), unwanted) {
			t.Fatalf("session edit form should not include raw notes %q:\n%s", unwanted, rec.Body.String())
		}
	}

	editForm = url.Values{
		"name":             {"The Harbor Reveal"},
		"field_status":     {storage.SessionStatusDraft},
		"field_number":     {"99"},
		"section_identity": {"Session 1, edited without touching notes."},
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/entities/"+intString(session.ID), strings.NewReader(editForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("edit session with notes status = %d, body = %s", rec.Code, rec.Body.String())
	}
	session, err = store.GetEntity(ctx, session.ID)
	if err != nil {
		t.Fatalf("get session after notes-preserving edit: %v", err)
	}
	if notes := sectionText(parseEntityContent(session.Content).Sections["raw_notes"]); notes != "A masked patron interrupted the reveal." {
		t.Fatalf("raw notes after normal edit = %q, want preserved notes", notes)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(session.ID), nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("session detail with notes status = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "A masked patron interrupted the reveal.") {
		t.Fatalf("session detail should not render raw notes text:\n%s", rec.Body.String())
	}
	for _, unwanted := range []string{"Ingest session", "Use AI to update the wiki and generate a summary", "Or finalize manually", "Complete session"} {
		if strings.Contains(rec.Body.String(), unwanted) {
			t.Fatalf("session detail with notes should not include %q:\n%s", unwanted, rec.Body.String())
		}
	}

	notesForm = url.Values{
		"raw_notes": {"A masked patron interrupted the reveal.\nThe patron carried a silver key."},
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/entities/"+intString(session.ID)+"/raw-notes", strings.NewReader(notesForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("save notes before completion status = %d, body = %s", rec.Code, rec.Body.String())
	}
	completionRun := createReadyReviewRunForTest(t, ctx, store, session.ID)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/entities/"+intString(session.ID)+"/review/runs/"+intString(completionRun.ID)+"/complete", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("complete session status = %d, body = %s", rec.Code, rec.Body.String())
	}
	completed, err := store.GetEntity(ctx, session.ID)
	if err != nil {
		t.Fatalf("get completed session: %v", err)
	}
	if completed.Status == nil || *completed.Status != storage.SessionStatusCompleted {
		t.Fatalf("completed session status = %#v, want completed", completed.Status)
	}
	if notes := sectionText(parseEntityContent(completed.Content).Sections["raw_notes"]); !strings.Contains(notes, "silver key") {
		t.Fatalf("completed raw notes = %q, want saved completion notes", notes)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(session.ID), nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("completed session detail status = %d", rec.Code)
	}
	for _, want := range []string{`<span class="session-state-badge session-state-completed">Completed</span>`, `<summary class="button secondary">Actions</summary>`, `href="/entities/` + intString(session.ID) + `/edit">Edit</a>`, `href="/entities/` + intString(session.ID) + `/notes">Notes</a>`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("completed session detail missing %q:\n%s", want, rec.Body.String())
		}
	}
	for _, unwanted := range []string{"Completed ", "Set as active", "Archive", "<summary>Raw notes</summary>"} {
		if strings.Contains(rec.Body.String(), unwanted) {
			t.Fatalf("active completed detail should not include %q:\n%s", unwanted, rec.Body.String())
		}
	}

	notesForm = url.Values{
		"raw_notes": {"Inactive session wrapped."},
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/entities/"+intString(inactiveDraft.ID)+"/raw-notes", strings.NewReader(notesForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("save inactive draft notes status = %d, body = %s", rec.Code, rec.Body.String())
	}
	inactiveCompletionRun := createReadyReviewRunForTest(t, ctx, store, inactiveDraft.ID)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/entities/"+intString(inactiveDraft.ID)+"/review/runs/"+intString(inactiveCompletionRun.ID)+"/complete", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("complete inactive draft status = %d, body = %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(inactiveDraft.ID), nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("inactive completed session detail status = %d", rec.Code)
	}
	for _, want := range []string{`<span class="session-state-badge session-state-completed">Completed</span>`, `href="/entities/` + intString(inactiveDraft.ID) + `/edit">Edit</a>`, `href="/entities/` + intString(inactiveDraft.ID) + `/notes">Notes</a>`, `action="/entities/` + intString(inactiveDraft.ID) + `/set-active"`, "Set as active", `action="/entities/` + intString(inactiveDraft.ID) + `/archive"`, "Archive"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("inactive completed session detail missing %q:\n%s", want, rec.Body.String())
		}
	}
	for _, unwanted := range []string{"Completed ", "Archived session", "<summary>Raw notes</summary>"} {
		if strings.Contains(rec.Body.String(), unwanted) {
			t.Fatalf("inactive completed detail should not include %q:\n%s", unwanted, rec.Body.String())
		}
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(session.ID)+"/notes", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("completed session notes status = %d", rec.Code)
	}
	for _, want := range []string{"<h1>Session notes</h1>", "The patron carried a silver key.", "Cancel"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("completed notes page missing %q:\n%s", want, rec.Body.String())
		}
	}
	if strings.Contains(rec.Body.String(), `id="raw_notes"`) {
		t.Fatalf("completed notes page should render notes as prose, not a textarea:\n%s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `<h1>Session notes</h1><span`) {
		t.Fatalf("completed notes heading should not include a status badge:\n%s", rec.Body.String())
	}
	for _, unwanted := range []string{"<h2>Notes</h2>", "Save</button>", "Complete session</button>"} {
		if strings.Contains(rec.Body.String(), unwanted) {
			t.Fatalf("completed notes page should not include %q:\n%s", unwanted, rec.Body.String())
		}
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/entities/"+intString(session.ID)+"/raw-notes", strings.NewReader(url.Values{"raw_notes": {"Changed."}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("completed notes update status = %d, want bad request", rec.Code)
	}
}

func TestSessionMentionExtractionCreatesIngestRun(t *testing.T) {
	ctx := context.Background()
	effective, err := schemapkg.LoadDefault()
	if err != nil {
		t.Fatalf("load schema: %v", err)
	}
	dir := t.TempDir()
	store, err := storage.OpenSQLiteWithSchema(ctx, dir+"/threadkeep.db", effective)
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
	manager, err := authpkg.NewManager(config.AuthConfig{
		Username:        "keeper",
		Password:        "secret",
		CookieSecret:    "test-cookie-secret",
		CookieName:      "tk_test",
		SessionTTLHours: 24,
	})
	if err != nil {
		t.Fatalf("new auth manager: %v", err)
	}
	mockResp := llm.StructuredMockResponse(ingest.MentionExtractionResult{
		Mentions: []ingest.Mention{
			{Text: "Mira", RoughType: "npc", Context: "met the party"},
			{Text: "Bramwell Docks", RoughType: "location", Context: "shipment site"},
		},
		IgnoredOrMeta: []string{"Probably not wiki-worthy."},
	})
	mockResp.Model = "qwen-local"
	mockResp.Usage = llm.Usage{PromptTokens: 12, CompletionTokens: 8, TotalTokens: 20, Requests: 1}
	proposalResp := llm.StructuredMockResponse(ingest.DiffProposalResult{
		Proposals: []ingest.DiffProposal{
			{
				Kind:           "update_entity",
				EntityID:       0,
				EntityType:     "pc",
				EntityName:     "Mira",
				SourceMentions: []string{"Mira"},
				Summary:        "Record that Mira met the party.",
				Changes: []ingest.DiffProposalChange{
					{Section: "session_history", Operation: "update", Before: "Mira avoided Bramwell Docks.", After: "Mira met the party near Bramwell Docks."},
				},
			},
			{
				Kind:           "create_entity",
				EntityType:     "item",
				EntityName:     "Black Ledger",
				SourceMentions: []string{"Black Ledger"},
				Summary:        "Create a clue item.",
				Changes: []ingest.DiffProposalChange{
					{Section: "identity", Operation: "create", After: "A black ledger stamped with river-oath knots."},
				},
			},
		},
		Skipped: []ingest.SkippedDiffTarget{{Text: "Bramwell Docks", Reason: "Location was only context for this note."}},
	})
	proposalResp.Model = "qwen-local"
	proposalResp.Usage = llm.Usage{PromptTokens: 3, CompletionTokens: 2, TotalTokens: 5, Requests: 1}
	continuityResp := llm.StructuredMockResponse(ingest.ContinuityCheckResult{
		Warnings: []ingest.ContinuityWarning{
			{
				Severity:         "warn",
				Type:             "knowledge_leak",
				Message:          "Mira may know about Bramwell Docks before the rest of the party.",
				RelatedEntities:  []string{"Mira"},
				RelatedProposals: []string{"update_entity:mira"},
			},
		},
	})
	continuityResp.Model = "qwen-local"
	continuityResp.Usage = llm.Usage{PromptTokens: 4, CompletionTokens: 3, TotalTokens: 7, Requests: 1}
	recapResp := llm.StructuredMockResponse(ingest.SessionRecapResult{
		Summary:     "Mira met the party near Bramwell Docks and pointed them toward a smuggling lead.",
		PlayerRecap: "The party crossed paths with Mira near Bramwell Docks and picked up a smuggling lead.",
	})
	recapResp.Model = "qwen-local"
	recapResp.Usage = llm.Usage{PromptTokens: 6, CompletionTokens: 5, TotalTokens: 11, Requests: 1}
	mock := &llm.MockProvider{StructuredResponses: []llm.StructuredResponse{mockResp, proposalResp, continuityResp, recapResp}}
	webApp := New(store, effective, manager, uploadstore.New(dir+"/uploads"), storage.LLMSettings{
		Provider: storage.LLMProviderOpenAICompatible,
		BaseURL:  "http://127.0.0.1:1234",
		Model:    "qwen-local",
	})
	webApp.llmProvider = func(settings storage.LLMSettings) (llm.Provider, error) {
		if settings.BaseURL != "http://127.0.0.1:1234" || settings.Model != "qwen-local" {
			t.Fatalf("llm settings = %#v", settings)
		}
		return mock, nil
	}
	mux := http.NewServeMux()
	webApp.RegisterRoutes(mux)

	session := createCampaignForTest(t, ctx, store)
	mira := createEntityForTest(t, ctx, store, storage.EntityTypePC, "Mira", "active")
	createEntityForTest(t, ctx, store, storage.EntityTypeLocation, "Bramwell Docks", "intact")
	notesForm := url.Values{
		"raw_notes": {"Mira met Pell at Bramwell Docks.\nProbably not wiki-worthy."},
		"intent":    {"extract_mentions"},
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/entities/"+intString(session.ID)+"/raw-notes", strings.NewReader(notesForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/entities/"+intString(session.ID) {
		t.Fatalf("start review status = %d location = %q body = %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}

	runs := waitForLatestIngestRun(t, ctx, store, session.ID, func(run storage.IngestRun) bool {
		return run.Status == storage.IngestRunStatusFailed || run.CurrentStage == storage.IngestStageReadyForReview
	})
	if len(runs) != 1 {
		t.Fatalf("ingest runs len = %d, want 1", len(runs))
	}
	if runs[0].Status != storage.IngestRunStatusInProgress || runs[0].CurrentStage != storage.IngestStageReadyForReview || runs[0].LLMModel != "qwen-local" {
		t.Fatalf("ingest run = %#v", runs[0])
	}
	if runs[0].Usage.TotalTokens != 43 || runs[0].Usage.Requests != 4 || !strings.Contains(runs[0].RawInput, "Bramwell Docks") {
		t.Fatalf("ingest run usage/input = %#v", runs[0])
	}
	if !strings.Contains(string(runs[0].ResolutionOutput), `"status":"resolved"`) || !strings.Contains(string(runs[0].ResolutionOutput), `"name":"Mira"`) {
		t.Fatalf("ingest run resolution output = %s", string(runs[0].ResolutionOutput))
	}
	if !strings.Contains(string(runs[0].ContextOutput), `"entity_count":2`) || !strings.Contains(string(runs[0].ContextOutput), `"name":"Bramwell Docks"`) {
		t.Fatalf("ingest run context output = %s", string(runs[0].ContextOutput))
	}
	if !strings.Contains(string(runs[0].ProposalOutput), `"kind":"update_entity"`) || !strings.Contains(string(runs[0].ProposalOutput), `"Record that Mira met the party."`) {
		t.Fatalf("ingest run proposal output = %s", string(runs[0].ProposalOutput))
	}
	if !strings.Contains(string(runs[0].ContinuityOutput), `"knowledge_leak"`) || !strings.Contains(string(runs[0].ContinuityOutput), `"severity":"warn"`) {
		t.Fatalf("ingest run continuity output = %s", string(runs[0].ContinuityOutput))
	}
	if !strings.Contains(string(runs[0].RecapOutput), `"player_recap"`) || !strings.Contains(string(runs[0].RecapOutput), "smuggling lead") {
		t.Fatalf("ingest run recap output = %s", string(runs[0].RecapOutput))
	}

	updated, err := store.GetEntity(ctx, session.ID)
	if err != nil {
		t.Fatalf("get updated session: %v", err)
	}
	if updated.Status == nil || *updated.Status != storage.SessionStatusReview {
		t.Fatalf("review-ready session status = %#v", updated.Status)
	}
	if notes := sectionText(parseEntityContent(updated.Content).Sections["raw_notes"]); !strings.Contains(notes, "Mira met Pell") {
		t.Fatalf("saved raw notes = %q", notes)
	}
	if len(mock.StructuredRequests) != 4 {
		t.Fatalf("structured requests len = %d, want 4", len(mock.StructuredRequests))
	}
	if !strings.Contains(mock.StructuredRequests[0].Messages[0].Content, "Entity types") ||
		!strings.Contains(mock.StructuredRequests[0].Messages[1].Content, "Mira met Pell") {
		t.Fatalf("structured prompt = %#v", mock.StructuredRequests[0].Messages)
	}
	if mock.StructuredRequests[1].SchemaName != "threadkeep_diff_proposals" ||
		!strings.Contains(mock.StructuredRequests[1].Messages[1].Content, "<resolved_mentions_and_bounded_wiki_context>") {
		t.Fatalf("proposal prompt = %#v", mock.StructuredRequests[1])
	}
	if mock.StructuredRequests[2].SchemaName != "threadkeep_continuity_check" ||
		!strings.Contains(mock.StructuredRequests[2].Messages[1].Content, "<draft_proposals>") {
		t.Fatalf("continuity prompt = %#v", mock.StructuredRequests[2])
	}
	if mock.StructuredRequests[3].SchemaName != "threadkeep_session_recap" ||
		!strings.Contains(mock.StructuredRequests[3].Messages[1].Content, "<continuity_warnings>") {
		t.Fatalf("recap prompt = %#v", mock.StructuredRequests[3])
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(session.ID)+"/notes", nil)
	req.AddCookie(manager.LoginCookie())
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("notes after extraction status = %d", rec.Code)
	}
	for _, unwanted := range []string{"Extracted mentions", "Draft proposals", "Apply selected"} {
		if strings.Contains(rec.Body.String(), unwanted) {
			t.Fatalf("notes after review should not include %q:\n%s", unwanted, rec.Body.String())
		}
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(session.ID)+"/review", nil)
	req.AddCookie(manager.LoginCookie())
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("review after extraction status = %d", rec.Code)
	}
	for _, want := range []string{"Session review", `<summary class="button secondary">Actions</summary>`, `href="/entities/` + intString(session.ID) + `/edit">Edit</a>`, `href="/entities/` + intString(session.ID) + `/notes">Notes</a>`, `href="/entities/` + intString(session.ID) + `/review">Review</a>`, "Prepared ", "Session log", "DM summary", "Player recap", "smuggling lead", "Needs attention", "WARN / knowledge_leak", "Draft proposals", "Record that Mira met the party.", "Mira avoided Bramwell Docks.", "diff-proposal-card-update", "proposal-kind-update", "diff-proposal-card-create", "proposal-kind-create", "proposal-diff-before", `name="proposal_change_after_0_0"`, "Black Ledger", "Complete session", "Apply all", "Discard all", "Cancel", "Apply session log", "Discard"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("review after extraction missing %q:\n%s", want, rec.Body.String())
		}
	}
	for _, unwanted := range []string{"Review draft", "Ready for review", "43 tokens across 4 requests", "Start new review", "Back to session", "Extracted mentions", "Context assembled", "Fetched 2 existing pages", "Probably not wiki-worthy.", "Resolved", "Apply selected", "Apply all pending", `name="proposal_id"`, `name="apply_recap"`, "Proposals: update_entity:mira"} {
		if strings.Contains(rec.Body.String(), unwanted) {
			t.Fatalf("review after extraction should not include debug text %q:\n%s", unwanted, rec.Body.String())
		}
	}
	body := rec.Body.String()
	miraSummaryIndex := strings.Index(body, "Record that Mira met the party.")
	warningIndex := strings.Index(body, "WARN / knowledge_leak")
	ledgerIndex := strings.Index(body, "Black Ledger")
	if miraSummaryIndex == -1 || warningIndex == -1 || ledgerIndex == -1 || !(miraSummaryIndex < warningIndex && warningIndex < ledgerIndex) {
		t.Fatalf("continuity warning should render inside Mira proposal card before next proposal:\n%s", body)
	}

	blackLedgerProposalID := "create_entity:black-ledger"
	miraProposalID := "update_entity:mira"
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/entities/"+intString(session.ID)+"/review/runs/"+intString(runs[0].ID)+"/proposals/"+url.PathEscape(blackLedgerProposalID)+"/discard", nil)
	req.AddCookie(manager.LoginCookie())
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/entities/"+intString(session.ID)+"/review" {
		t.Fatalf("discard proposal status = %d location = %q body = %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	discardedRuns, err := store.ListIngestRuns(ctx, storage.IngestRunFilter{SessionID: session.ID})
	if err != nil {
		t.Fatalf("list discarded runs: %v", err)
	}
	if discardedRuns[0].Status != storage.IngestRunStatusInProgress || discardedRuns[0].CurrentStage != storage.IngestStageReadyForReview {
		t.Fatalf("discarded run = %#v", discardedRuns[0])
	}
	if !strings.Contains(string(discardedRuns[0].ReviewState), blackLedgerProposalID) || !strings.Contains(string(discardedRuns[0].ReviewState), `"discarded"`) {
		t.Fatalf("discarded review state = %s", string(discardedRuns[0].ReviewState))
	}
	items, err := store.ListEntities(ctx, storage.EntityFilter{Type: storage.EntityTypeItem})
	if err != nil {
		t.Fatalf("list items after discard: %v", err)
	}
	for _, item := range items {
		if item.Name == "Black Ledger" {
			t.Fatalf("discarded Black Ledger should not be created: %#v", items)
		}
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(session.ID)+"/review", nil)
	req.AddCookie(manager.LoginCookie())
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("review after discard status = %d", rec.Code)
	}
	for _, want := range []string{"Black Ledger", "Discarded", "Undo"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("review after discard missing %q:\n%s", want, rec.Body.String())
		}
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/entities/"+intString(session.ID)+"/review/runs/"+intString(runs[0].ID)+"/proposals/"+url.PathEscape(blackLedgerProposalID)+"/undo-discard", nil)
	req.AddCookie(manager.LoginCookie())
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/entities/"+intString(session.ID)+"/review" {
		t.Fatalf("undo discard status = %d location = %q body = %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	undoneRuns, err := store.ListIngestRuns(ctx, storage.IngestRunFilter{SessionID: session.ID})
	if err != nil {
		t.Fatalf("list undone runs: %v", err)
	}
	if strings.Contains(string(undoneRuns[0].ReviewState), "discarded") {
		t.Fatalf("undo review state = %s", string(undoneRuns[0].ReviewState))
	}

	applyMiraForm := url.Values{
		proposalChangeAfterInputName(0, 0): {"Mira chose to trust the party near Bramwell Docks."},
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/entities/"+intString(session.ID)+"/review/runs/"+intString(runs[0].ID)+"/proposals/"+url.PathEscape(miraProposalID)+"/apply", strings.NewReader(applyMiraForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/entities/"+intString(session.ID)+"/review" {
		t.Fatalf("apply proposal status = %d location = %q body = %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	partiallyAppliedRuns, err := store.ListIngestRuns(ctx, storage.IngestRunFilter{SessionID: session.ID})
	if err != nil {
		t.Fatalf("list partially applied runs: %v", err)
	}
	if partiallyAppliedRuns[0].Status != storage.IngestRunStatusInProgress || partiallyAppliedRuns[0].CurrentStage != storage.IngestStageReadyForReview {
		t.Fatalf("partially applied run = %#v", partiallyAppliedRuns[0])
	}
	if !strings.Contains(string(partiallyAppliedRuns[0].ReviewState), miraProposalID) || !strings.Contains(string(partiallyAppliedRuns[0].ReviewState), `"applied"`) {
		t.Fatalf("partially applied review state = %s", string(partiallyAppliedRuns[0].ReviewState))
	}
	if !strings.Contains(string(partiallyAppliedRuns[0].ProposalOutput), "Mira chose to trust the party") {
		t.Fatalf("partially applied proposal output = %s", string(partiallyAppliedRuns[0].ProposalOutput))
	}
	updatedMira, err := store.GetEntity(ctx, mira.ID)
	if err != nil {
		t.Fatalf("get updated Mira: %v", err)
	}
	if !strings.Contains(string(updatedMira.Content), "Mira chose to trust the party near Bramwell Docks.") ||
		strings.Contains(string(updatedMira.Content), "Mira met the party near Bramwell Docks.") {
		t.Fatalf("updated Mira content = %s", string(updatedMira.Content))
	}
	items, err = store.ListEntities(ctx, storage.EntityFilter{Type: storage.EntityTypeItem})
	if err != nil {
		t.Fatalf("list items after single apply: %v", err)
	}
	for _, item := range items {
		if item.Name == "Black Ledger" {
			t.Fatalf("pending Black Ledger should not be created yet: %#v", items)
		}
	}

	completeForm := url.Values{
		"pending_action":                   {"apply_all"},
		proposalChangeAfterInputName(1, 0): {"A black ledger with a waterproof cover."},
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/entities/"+intString(session.ID)+"/review/runs/"+intString(runs[0].ID)+"/complete", strings.NewReader(completeForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/entities/"+intString(session.ID) {
		t.Fatalf("complete with apply-all status = %d location = %q body = %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	appliedRuns, err := store.ListIngestRuns(ctx, storage.IngestRunFilter{SessionID: session.ID})
	if err != nil {
		t.Fatalf("list applied runs: %v", err)
	}
	if appliedRuns[0].Status != storage.IngestRunStatusCompleted || appliedRuns[0].CurrentStage != storage.IngestStageApplied {
		t.Fatalf("applied run = %#v", appliedRuns[0])
	}
	for _, want := range []string{miraProposalID, blackLedgerProposalID, `"recap":"applied"`} {
		if !strings.Contains(string(appliedRuns[0].ReviewState), want) {
			t.Fatalf("applied review state missing %q: %s", want, string(appliedRuns[0].ReviewState))
		}
	}
	appliedSession, err := store.GetEntity(ctx, session.ID)
	if err != nil {
		t.Fatalf("get applied session: %v", err)
	}
	if appliedSession.Status == nil || *appliedSession.Status != storage.SessionStatusCompleted {
		t.Fatalf("completed session status = %#v", appliedSession.Status)
	}
	appliedSessionContent := parseEntityContent(appliedSession.Content)
	if summary := sectionText(appliedSessionContent.Sections["summary"]); !strings.Contains(summary, "smuggling lead") {
		t.Fatalf("session summary = %q", summary)
	}
	if playerRecap := sectionText(appliedSessionContent.Sections["player_recap"]); !strings.Contains(playerRecap, "party crossed paths") {
		t.Fatalf("session player recap = %q", playerRecap)
	}
	items, err = store.ListEntities(ctx, storage.EntityFilter{Type: storage.EntityTypeItem})
	if err != nil {
		t.Fatalf("list items after apply: %v", err)
	}
	foundLedger := false
	for _, item := range items {
		if item.Name == "Black Ledger" {
			foundLedger = true
			if item.Status == nil || *item.Status != "in_use" {
				t.Fatalf("Black Ledger status = %#v", item.Status)
			}
			if !strings.Contains(string(item.Content), "waterproof cover") ||
				strings.Contains(string(item.Content), "river-oath knots") {
				t.Fatalf("Black Ledger content = %s", string(item.Content))
			}
		}
	}
	if !foundLedger {
		t.Fatalf("Black Ledger not created: %#v", items)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(session.ID)+"/review", nil)
	req.AddCookie(manager.LoginCookie())
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("completed review page status = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "Complete session") {
		t.Fatalf("completed review page should not include completion action:\n%s", rec.Body.String())
	}
}

func TestSessionReviewFailureSetsLifecycleStatus(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	effective, err := schemapkg.LoadDefault()
	if err != nil {
		t.Fatalf("load schema: %v", err)
	}
	store, err := storage.OpenSQLiteWithSchema(ctx, dir+"/threadkeep.db", effective)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { store.Close() })
	if err := store.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	manager, err := authpkg.NewManager(config.AuthConfig{
		Username:        "keeper",
		Password:        "secret",
		CookieSecret:    "test-cookie-secret",
		CookieName:      "tk_test",
		SessionTTLHours: 24,
	})
	if err != nil {
		t.Fatalf("new auth manager: %v", err)
	}
	webApp := New(store, effective, manager, uploadstore.New(dir+"/uploads"), storage.LLMSettings{
		Provider: storage.LLMProviderOpenAICompatible,
		BaseURL:  "http://127.0.0.1:1234",
		Model:    "qwen-local",
	})
	webApp.llmProvider = func(settings storage.LLMSettings) (llm.Provider, error) {
		return &llm.MockProvider{}, nil
	}
	mux := http.NewServeMux()
	webApp.RegisterRoutes(mux)

	session := createCampaignForTest(t, ctx, store)
	notesForm := url.Values{
		"raw_notes": {"Mira met Pell at Bramwell Docks."},
		"intent":    {"start_review"},
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/entities/"+intString(session.ID)+"/raw-notes", strings.NewReader(notesForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("start failing review status = %d body = %s", rec.Code, rec.Body.String())
	}
	runs := waitForLatestIngestRun(t, ctx, store, session.ID, func(run storage.IngestRun) bool {
		return run.Status == storage.IngestRunStatusFailed
	})
	if runs[0].ErrorMessage == "" || !strings.Contains(runs[0].ErrorMessage, "mock structured response queue is empty") {
		t.Fatalf("failed run error = %q", runs[0].ErrorMessage)
	}
	failedSession, err := store.GetEntity(ctx, session.ID)
	if err != nil {
		t.Fatalf("get failed session: %v", err)
	}
	if failedSession.Status == nil || *failedSession.Status != storage.SessionStatusReviewFailed {
		t.Fatalf("failed session status = %#v", failedSession.Status)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(session.ID), nil)
	req.AddCookie(manager.LoginCookie())
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("failed session detail status = %d", rec.Code)
	}
	for _, want := range []string{"Review Failed", "The latest review attempt did not complete.", "mock structured response queue is empty", "Open review", "Edit notes", `href="/entities/` + intString(session.ID) + `/review">Review</a>`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("failed session detail missing %q:\n%s", want, rec.Body.String())
		}
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(session.ID)+"/notes", nil)
	req.AddCookie(manager.LoginCookie())
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("failed session notes status = %d", rec.Code)
	}
	for _, want := range []string{`id="raw_notes"`, "Prepare review"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("failed session notes missing %q:\n%s", want, rec.Body.String())
		}
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(session.ID)+"/review", nil)
	req.AddCookie(manager.LoginCookie())
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("failed review page status = %d", rec.Code)
	}
	for _, want := range []string{"Retry review", "mock structured response queue is empty"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("failed review page missing %q:\n%s", want, rec.Body.String())
		}
	}
}

func TestSessionReviewReadyShowsDetailNotice(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	session := createCampaignForTest(t, ctx, store)
	createReadyReviewRunForTest(t, ctx, store, session.ID)
	if err := store.WithTx(ctx, func(tx storage.Tx) error {
		return updateSessionStatusTx(ctx, tx, session.ID, storage.SessionStatusReview)
	}); err != nil {
		t.Fatalf("mark session review: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/entities/"+intString(session.ID), nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("review session detail status = %d", rec.Code)
	}
	for _, want := range []string{
		"review-ready-banner",
		"Ready for review",
		"This session has generated review items waiting for your approval.",
		`href="/entities/` + intString(session.ID) + `/review"`,
		`href="/entities/` + intString(session.ID) + `/review">Review</a>`,
		"Open review",
	} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("review session detail missing %q:\n%s", want, rec.Body.String())
		}
	}
	if strings.Contains(rec.Body.String(), `class="review-status-banner review-failure-banner"`) || strings.Contains(rec.Body.String(), "<h2>Review failed</h2>") {
		t.Fatalf("review session detail should not show failure banner:\n%s", rec.Body.String())
	}
}

func TestSessionReviewRejectsSupersededRuns(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	session := createCampaignForTest(t, ctx, store)
	oldRun := createReadyReviewRunForTest(t, ctx, store, session.ID)
	latestRun := createReadyReviewRunForTest(t, ctx, store, session.ID)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/entities/"+intString(session.ID)+"/review/runs/"+intString(oldRun.ID)+"/complete", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("superseded complete status = %d body = %s", rec.Code, rec.Body.String())
	}
	unchanged, err := store.GetEntity(ctx, session.ID)
	if err != nil {
		t.Fatalf("get unchanged session: %v", err)
	}
	if unchanged.Status == nil || *unchanged.Status != storage.SessionStatusDraft {
		t.Fatalf("superseded complete session status = %#v", unchanged.Status)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/entities/"+intString(session.ID)+"/review/runs/"+intString(latestRun.ID)+"/complete", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/entities/"+intString(session.ID) {
		t.Fatalf("latest complete status = %d location = %q body = %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	completed, err := store.GetEntity(ctx, session.ID)
	if err != nil {
		t.Fatalf("get completed session: %v", err)
	}
	if completed.Status == nil || *completed.Status != storage.SessionStatusCompleted {
		t.Fatalf("latest complete session status = %#v", completed.Status)
	}
}

func TestSessionReviewCompleteCanDiscardPendingItems(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	session := createCampaignForTest(t, ctx, store)
	run, err := store.CreateIngestRun(ctx, storage.IngestRunInput{
		SessionID:        session.ID,
		Status:           storage.IngestRunStatusInProgress,
		CurrentStage:     storage.IngestStageReadyForReview,
		RawInput:         "The party found a ledger, but it was not worth keeping.",
		ProposalOutput:   []byte(`{"proposals":[{"id":"create_entity:black-ledger","kind":"create_entity","entity_type":"item","entity_name":"Black Ledger","source_mentions":["Black Ledger"],"summary":"Create a clue item.","changes":[{"section":"identity","operation":"create","after":"A black ledger stamped with river-oath knots."}]}],"skipped":[]}`),
		ContinuityOutput: []byte(`{"warnings":[],"contradictions":[],"missing_dependencies":[]}`),
		RecapOutput:      []byte(`{"summary":"The party ignored a ledger.","player_recap":"The party moved on."}`),
	})
	if err != nil {
		t.Fatalf("create ingest run: %v", err)
	}

	form := url.Values{"pending_action": {"discard_all"}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/entities/"+intString(session.ID)+"/review/runs/"+intString(run.ID)+"/complete", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/entities/"+intString(session.ID) {
		t.Fatalf("complete discard-all status = %d location = %q body = %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	completed, err := store.GetEntity(ctx, session.ID)
	if err != nil {
		t.Fatalf("get completed session: %v", err)
	}
	if completed.Status == nil || *completed.Status != storage.SessionStatusCompleted {
		t.Fatalf("completed session status = %#v", completed.Status)
	}
	updatedRun, err := store.GetIngestRun(ctx, run.ID)
	if err != nil {
		t.Fatalf("get updated ingest run: %v", err)
	}
	if updatedRun.Status != storage.IngestRunStatusCompleted || updatedRun.CurrentStage != storage.IngestStageReviewed {
		t.Fatalf("discarded run = %#v", updatedRun)
	}
	for _, want := range []string{`"recap":"discarded"`, `"create_entity:black-ledger":"discarded"`} {
		if !strings.Contains(string(updatedRun.ReviewState), want) {
			t.Fatalf("discarded review state missing %q: %s", want, string(updatedRun.ReviewState))
		}
	}
	items, err := store.ListEntities(ctx, storage.EntityFilter{Type: storage.EntityTypeItem})
	if err != nil {
		t.Fatalf("list items: %v", err)
	}
	for _, item := range items {
		if item.Name == "Black Ledger" {
			t.Fatalf("discard-all should not create Black Ledger: %#v", items)
		}
	}
	content := parseEntityContent(completed.Content)
	if summary := sectionText(content.Sections["summary"]); strings.Contains(summary, "ledger") {
		t.Fatalf("discard-all should not apply recap summary: %q", summary)
	}
}

func TestSessionReviewNormalizesStoredProposalSessionPrefix(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)
	session := createSessionForTest(t, ctx, store, "The Bramwell Job", 2, "2026-05-29")
	run, err := store.CreateIngestRun(ctx, storage.IngestRunInput{
		SessionID:        session.ID,
		Status:           storage.IngestRunStatusInProgress,
		CurrentStage:     storage.IngestStageReadyForReview,
		RawInput:         "Hess met the silver-masked woman at the docks.",
		ProposalOutput:   []byte(`{"proposals":[{"id":"update_entity:hess","kind":"update_entity","entity_type":"npc","entity_name":"Captain Hess","source_mentions":["Hess"],"summary":"Record the exchange.","changes":[{"section":"session_history","operation":"append","after":"Session 18: Hess met the silver-masked woman at the docks."}]}],"skipped":[]}`),
		ContinuityOutput: []byte(`{"warnings":[],"contradictions":[],"missing_dependencies":[]}`),
		RecapOutput:      []byte(`{"summary":"","player_recap":""}`),
	})
	if err != nil {
		t.Fatalf("create ingest run: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/entities/"+intString(session.ID)+"/review", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("review status = %d body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Session 2: Hess met the silver-masked woman at the docks.") {
		t.Fatalf("review did not normalize stored proposal for run %d:\n%s", run.ID, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "Session 18: Hess") {
		t.Fatalf("review still shows stale session prefix:\n%s", rec.Body.String())
	}
}

func createReadyReviewRunForTest(t *testing.T, ctx context.Context, store storage.Backend, sessionID int64) storage.IngestRun {
	t.Helper()
	run, err := store.CreateIngestRun(ctx, storage.IngestRunInput{
		SessionID:    sessionID,
		Status:       storage.IngestRunStatusInProgress,
		CurrentStage: storage.IngestStageReadyForReview,
		RawInput:     "Review completed manually.",
	})
	if err != nil {
		t.Fatalf("create ready review run: %v", err)
	}
	return run
}

func waitForLatestIngestRun(t *testing.T, ctx context.Context, store storage.Backend, sessionID int64, done func(storage.IngestRun) bool) []storage.IngestRun {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	var runs []storage.IngestRun
	for time.Now().Before(deadline) {
		var err error
		runs, err = store.ListIngestRuns(ctx, storage.IngestRunFilter{SessionID: sessionID})
		if err != nil {
			t.Fatalf("list ingest runs: %v", err)
		}
		if len(runs) > 0 && done(runs[0]) {
			return runs
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("ingest run did not reach expected state: %#v", runs)
	return nil
}

func TestSessionReviewPagePollsRunningIngestRun(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	session := createCampaignForTest(t, ctx, store)
	if _, err := store.CreateIngestRun(ctx, storage.IngestRunInput{
		SessionID:    session.ID,
		Status:       storage.IngestRunStatusInProgress,
		CurrentStage: storage.IngestStageMentionExtraction,
		RawInput:     "Mira met Pell.",
	}); err != nil {
		t.Fatalf("create ingest run: %v", err)
	}
	if err := store.WithTx(ctx, func(tx storage.Tx) error {
		return updateSessionStatusTx(ctx, tx, session.ID, storage.SessionStatusProcessing)
	}); err != nil {
		t.Fatalf("mark session processing: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/entities/"+intString(session.ID)+"/review", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("running review status = %d", rec.Code)
	}
	for _, want := range []string{`hx-trigger="load delay:2s"`, `href="/entities/` + intString(session.ID) + `/review">Review</a>`, "Prepared ", "Review is being prepared."} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("running review missing %q:\n%s", want, rec.Body.String())
		}
	}
	for _, unwanted := range []string{"Apply selected", "Start new review", "Extracting mentions", "Preparing review"} {
		if strings.Contains(rec.Body.String(), unwanted) {
			t.Fatalf("running review should not render %q:\n%s", unwanted, rec.Body.String())
		}
	}
}

func TestSessionReviewPageDoesNotPollOutsideProcessing(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	session := createCampaignForTest(t, ctx, store)
	if _, err := store.CreateIngestRun(ctx, storage.IngestRunInput{
		SessionID:    session.ID,
		Status:       storage.IngestRunStatusInProgress,
		CurrentStage: storage.IngestStageMentionExtraction,
		RawInput:     "Mira met Pell.",
	}); err != nil {
		t.Fatalf("create ingest run: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/entities/"+intString(session.ID)+"/review", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("running review status = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), `hx-trigger="load delay:2s"`) {
		t.Fatalf("draft session should not poll even with a running run:\n%s", rec.Body.String())
	}
}

func TestSessionStatusBadgePollsWhileProcessing(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	session := createCampaignForTest(t, ctx, store)
	if err := store.WithTx(ctx, func(tx storage.Tx) error {
		return updateSessionStatusTx(ctx, tx, session.ID, storage.SessionStatusProcessing)
	}); err != nil {
		t.Fatalf("mark session processing: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/entities/"+intString(session.ID), nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("processing session detail status = %d", rec.Code)
	}
	for _, want := range []string{"Processing", `hx-get="/entities/` + intString(session.ID) + `/status-badge"`, `hx-trigger="load delay:2s"`, `hx-target="this"`, `hx-select=".session-state-badge"`, `hx-swap="outerHTML"`, `hx-push-url="false"`, `hx-boost="false"`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("processing session detail missing %q:\n%s", want, rec.Body.String())
		}
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(session.ID)+"/status-badge", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("processing status badge status = %d", rec.Code)
	}
	for _, want := range []string{"Processing", `hx-trigger="load delay:2s"`, `hx-target="this"`, `hx-select=".session-state-badge"`, `hx-push-url="false"`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("processing status badge missing %q:\n%s", want, rec.Body.String())
		}
	}
	if strings.Contains(rec.Body.String(), "#app-shell") {
		t.Fatalf("processing status badge should not inherit shell target/select:\n%s", rec.Body.String())
	}

	if err := store.WithTx(ctx, func(tx storage.Tx) error {
		return updateSessionStatusTx(ctx, tx, session.ID, storage.SessionStatusReview)
	}); err != nil {
		t.Fatalf("mark session review: %v", err)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(session.ID)+"/status-badge", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("review status badge status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Review") {
		t.Fatalf("review status badge missing label:\n%s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `hx-trigger="load delay:2s"`) {
		t.Fatalf("review status badge should not poll:\n%s", rec.Body.String())
	}
}

func TestNonNPCEditAndArchive(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)

	createForm := url.Values{
		"name":                {"Bramwell"},
		"field_status":        {"intact"},
		"field_location_type": {"city"},
		"section_identity":    {"Capital city."},
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/entities/location/new", strings.NewReader(createForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("create location status = %d, body = %s", rec.Code, rec.Body.String())
	}
	locations, err := store.ListEntities(ctx, storage.EntityFilter{Type: storage.EntityTypeLocation})
	if err != nil {
		t.Fatalf("list locations: %v", err)
	}
	location := locations[0]

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(location.ID), nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("location detail status = %d", rec.Code)
	}
	viewLink := `href="/entities/` + intString(location.ID) + `">View</a>`
	editLink := `href="/entities/` + intString(location.ID) + `/edit">Edit</a>`
	for _, want := range []string{`<summary class="button secondary">Actions</summary>`, viewLink, editLink, `action="/entities/` + intString(location.ID) + `/archive"`, "Archive"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("location detail missing %q:\n%s", want, rec.Body.String())
		}
	}
	if viewIndex, editIndex := strings.Index(rec.Body.String(), viewLink), strings.Index(rec.Body.String(), editLink); viewIndex == -1 || editIndex == -1 || viewIndex > editIndex {
		t.Fatalf("action menu should show View before Edit:\n%s", rec.Body.String())
	}
	for _, unwanted := range []string{"Notes</a>", "Set as active", "Retire"} {
		if strings.Contains(rec.Body.String(), unwanted) {
			t.Fatalf("location detail should not include %q:\n%s", unwanted, rec.Body.String())
		}
	}

	editForm := url.Values{
		"name":                {"Bramwell"},
		"field_status":        {"damaged"},
		"field_location_type": {"city"},
		"section_identity":    {"Capital city, damaged by riots."},
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/entities/"+intString(location.ID), strings.NewReader(editForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("edit location status = %d, body = %s", rec.Code, rec.Body.String())
	}
	updated, err := store.GetEntity(ctx, location.ID)
	if err != nil {
		t.Fatalf("get location: %v", err)
	}
	if updated.Status == nil || *updated.Status != "damaged" {
		t.Fatalf("location status = %#v, want damaged", updated.Status)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/entities/"+intString(location.ID)+"/archive", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("archive location status = %d, body = %s", rec.Code, rec.Body.String())
	}
	archived, err := store.ListEntities(ctx, storage.EntityFilter{Type: storage.EntityTypeLocation, ArchivedOnly: true})
	if err != nil {
		t.Fatalf("list archived locations: %v", err)
	}
	if len(archived) != 1 {
		t.Fatalf("archived locations = %d, want 1", len(archived))
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(location.ID), nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("archived location detail status = %d", rec.Code)
	}
	for _, want := range []string{`<summary class="button secondary">Actions</summary>`, `href="/entities/` + intString(location.ID) + `/edit">Edit</a>`, `action="/entities/` + intString(location.ID) + `/restore"`, "Restore"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("archived location detail missing %q:\n%s", want, rec.Body.String())
		}
	}
	if strings.Contains(rec.Body.String(), `action="/entities/`+intString(location.ID)+`/archive"`) || strings.Contains(rec.Body.String(), "Retire") {
		t.Fatalf("archived location detail should not include archive action or retire text:\n%s", rec.Body.String())
	}
}

func TestWikiUsesNaturalTypeAndRecentSessionOrdering(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	initialSession := createCampaignForTest(t, ctx, store)

	createEntityForTest(t, ctx, store, storage.EntityTypeNPC, "Mira Tannen", "alive")
	createEntityForTest(t, ctx, store, storage.EntityTypePC, "Lyra", "active")
	createEntityForTest(t, ctx, store, storage.EntityTypeLocation, "Bramwell", "intact")
	createEntityForTest(t, ctx, store, storage.EntityTypeFaction, "The Crown", "active")

	createSessionForTest(t, ctx, store, "Arrival", 1, "2026-01-10")
	createSessionForTest(t, ctx, store, "Meeting", 2, "2026-01-17")
	createSessionForTest(t, ctx, store, "Ambush", 3, "2026-01-24")

	threadStatus := "advancing"
	threadContent, err := marshalEntityContent(map[string]string{"summary": "The thread advances."}, map[string]any{"priority": "high"})
	if err != nil {
		t.Fatalf("marshal thread content: %v", err)
	}
	if _, err := store.CreateEntity(ctx, storage.EntityInput{
		Type:               storage.EntityTypePlotThread,
		Name:               "The Inheritance",
		Status:             &threadStatus,
		Content:            threadContent,
		CreatedInSessionID: initialSession.ID,
	}); err != nil {
		t.Fatalf("create thread: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("wiki status = %d", rec.Code)
	}
	body := rec.Body.String()
	assertAppearsInOrder(t, body,
		`href="/entities/npc">NPC</a>`,
		`href="/entities/pc">PC</a>`,
		`href="/entities/location">Location</a>`,
		`href="/entities/faction">Faction</a>`,
	)
	if strings.Contains(body, "<h2>NPC</h2>") || strings.Contains(body, "<h2>PC</h2>") {
		t.Fatalf("wiki body still contains old per-type home cards:\n%s", body)
	}
	if !strings.Contains(body, "<h2>Browse</h2>") || !strings.Contains(body, "<h2>Active Threads</h2>") || !strings.Contains(body, "<h2>Recent Activity</h2>") {
		t.Fatalf("wiki body missing home sections:\n%s", body)
	}
	recentIndex := strings.Index(body, "<h2>Recent Sessions</h2>")
	if recentIndex == -1 {
		t.Fatalf("wiki body missing recent sessions:\n%s", body)
	}
	if !strings.Contains(body[recentIndex:], `href="/entities/session/new">New</a>`) {
		t.Fatalf("recent sessions missing new-session action:\n%s", body)
	}
	assertAppearsInOrder(t, body[recentIndex:], "<th>Name</th>", "<th>Status</th>", "<th>Date</th>")
	if strings.Contains(body[recentIndex:], "<th>Number</th>") {
		t.Fatalf("recent sessions should not show number column:\n%s", body)
	}
	assertAppearsInOrder(t, body[recentIndex:], "Ambush", "Meeting", "Arrival")
	if strings.Contains(body[recentIndex:], `>`+initialSession.Name+`</a></td>`) {
		t.Fatalf("recent sessions should hide campaign-created session rows:\n%s", body)
	}
	activeIndex := strings.Index(body, "<h2>Active Threads</h2>")
	if activeIndex == -1 {
		t.Fatalf("wiki body missing active threads:\n%s", body)
	}
	assertAppearsInOrder(t, body[activeIndex:recentIndex], "<th>Name</th>", "<th>Status</th>", "<th>Priority</th>")
	for _, want := range []string{"The Inheritance", "Advancing", "High"} {
		if !strings.Contains(body[activeIndex:recentIndex], want) {
			t.Fatalf("active threads missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body[activeIndex:recentIndex], "High Priority") {
		t.Fatalf("active threads should not append priority label:\n%s", body)
	}
	activityIndex := strings.Index(body, "<h2>Recent Activity</h2>")
	if activityIndex == -1 {
		t.Fatalf("wiki body missing recent activity:\n%s", body)
	}
	if !strings.Contains(body[activityIndex:], `data-wikilink-preview=`) {
		t.Fatalf("recent activity links should expose hover preview ids:\n%s", body[activityIndex:])
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/npc", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("npc index status = %d", rec.Code)
	}
	body = rec.Body.String()
	for _, want := range []string{"<h1>NPCs</h1>", "1 NPC", "Mira Tannen", "Current Location", "Last touched", "Campaign created"} {
		if !strings.Contains(body, want) {
			t.Fatalf("npc index body missing %q:\n%s", want, body)
		}
	}
}

func TestEntityIndexUsesSchemaColumnsAndSorts(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	initialSession := createCampaignForTest(t, ctx, store)

	docks := createEntityForTest(t, ctx, store, storage.EntityTypeLocation, "Bramwell Docks", "intact")
	status := "alive"
	npcContent, err := marshalEntityContent(map[string]string{"identity": "Mira Tannen"}, nil)
	if err != nil {
		t.Fatalf("marshal npc content: %v", err)
	}
	npc, err := store.CreateEntity(ctx, storage.EntityInput{
		Type:               storage.EntityTypeNPC,
		Name:               "Mira Tannen",
		Status:             &status,
		CurrentLocationID:  &docks.ID,
		Content:            npcContent,
		CreatedInSessionID: initialSession.ID,
	})
	if err != nil {
		t.Fatalf("create npc: %v", err)
	}

	for _, session := range []struct {
		name string
		num  int
		date string
	}{
		{name: "Arrival in Bramwell", num: 1, date: "2026-01-10"},
		{name: "The Bramwell Job", num: 17, date: "2026-05-05"},
	} {
		content, err := marshalEntityContent(map[string]string{
			"identity":     session.name,
			"summary":      session.name,
			"player_recap": session.name,
		}, map[string]any{
			"number":    session.num,
			"real_date": session.date,
		})
		if err != nil {
			t.Fatalf("marshal session content: %v", err)
		}
		if _, err := store.CreateEntity(ctx, storage.EntityInput{
			Type:    storage.EntityTypeSession,
			Name:    session.name,
			Content: content,
		}); err != nil {
			t.Fatalf("create session %q: %v", session.name, err)
		}
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/entities/npc", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("npc index status = %d", rec.Code)
	}
	body := rec.Body.String()
	assertAppearsInOrder(t, body, "Name", "Status", "Current Location", "Last touched")
	for _, want := range []string{
		"<h1>NPCs</h1>",
		"1 NPC",
		`href="/entities/` + intString(npc.ID) + `">Mira Tannen</a>`,
		`href="/entities/` + intString(docks.ID) + `">Bramwell Docks</a>`,
		`class="row-thumb row-thumb-placeholder"`,
		"Campaign created",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("npc index body missing %q:\n%s", want, body)
		}
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/session", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("session index status = %d", rec.Code)
	}
	body = rec.Body.String()
	assertAppearsInOrder(t, body, "Name", "Status", "Date")
	if strings.Contains(body, "<th>Number</th>") {
		t.Fatalf("session index should not show number column:\n%s", body)
	}
	assertAppearsInOrder(t, body, "The Bramwell Job", "Arrival in Bramwell")
	if strings.Contains(body, `>Campaign created</a></td>`) {
		t.Fatalf("session index should hide campaign-created session rows:\n%s", body)
	}
	for _, want := range []string{
		"<h1>Sessions</h1>",
		"2 Sessions",
		"May 5, 2026",
		"January 10, 2026",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("session index body missing %q:\n%s", want, body)
		}
	}
}

func TestFormPolishLabelsAndCancelTargets(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/entities/npc/new", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("new npc status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"DM Notes", "Name Known"} {
		if !strings.Contains(body, want) {
			t.Fatalf("new form body missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "Back to wiki") {
		t.Fatalf("new form should not render wiki back action:\n%s", body)
	}

	npc := createEntityForTest(t, ctx, store, storage.EntityTypeNPC, "Mira Tannen", "in_hiding")
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(npc.ID)+"/edit", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("edit npc status = %d", rec.Code)
	}
	body = rec.Body.String()
	if !strings.Contains(body, `href="/entities/`+intString(npc.ID)+`">Cancel`) {
		t.Fatalf("edit form body missing detail cancel:\n%s", body)
	}
	for _, want := range []string{
		`<summary class="button secondary">Actions</summary>`,
		`href="/entities/` + intString(npc.ID) + `/edit">Edit</a>`,
		`action="/entities/` + intString(npc.ID) + `/archive"`,
		`<form id="entity_form"`,
		`<dl class="edit-field-list">`,
		`<div class="edit-field-row">`,
		`<dt><label for="field_status">Status</label></dt>`,
		`<dt><label for="field_name_known">Name Known</label></dt>`,
		`<select id="field_name_known" name="field_name_known">`,
		`<option value="true" selected>Yes</option>`,
		`<option value="false">No</option>`,
		`<span class="select-control">`,
		`<span class="select-chevron" aria-hidden="true">▾</span>`,
		`textarea id="section_identity" name="section_identity" rows="3"`,
		`placeholder="Add appearance details..."`,
		`<button type="submit">Save</button>`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("edit form body missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "Save NPC") {
		t.Fatalf("edit form should use generic save label:\n%s", body)
	}
	if strings.Contains(body, `type="checkbox" name="field_name_known"`) || strings.Contains(body, `id="field_name_known" type="checkbox"`) {
		t.Fatalf("bool structured fields should render as Yes/No selects, not checkboxes:\n%s", body)
	}
	if strings.Contains(body, `<div class="field-row">`) {
		t.Fatalf("edit form still uses asymmetric structured field grid:\n%s", body)
	}
}

func TestEntityDetailRendersTopLevelStatusAndControlledLabels(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	initialSession := createCampaignForTest(t, ctx, store)

	npcContent, err := marshalEntityContent(map[string]string{"identity": "Unknown apothecary."}, nil)
	if err != nil {
		t.Fatalf("marshal npc content: %v", err)
	}
	nameKnown := false
	status := "alive"
	npc, err := store.CreateEntity(ctx, storage.EntityInput{
		Type:               storage.EntityTypeNPC,
		Name:               "Mira Tannen",
		NameKnown:          &nameKnown,
		Status:             &status,
		Content:            npcContent,
		CreatedInSessionID: initialSession.ID,
	})
	if err != nil {
		t.Fatalf("create npc: %v", err)
	}

	pc := createEntityForTest(t, ctx, store, storage.EntityTypePC, "Lyra", "active")

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/entities/"+intString(npc.ID), nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("npc detail status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"<dt>Status</dt>",
		"<dd>Alive</dd>",
		"<dt>Name Known</dt>",
		"<dd>No</dd>",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("npc detail missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "<dd>no</dd>") {
		t.Fatalf("controlled bool label should be title-cased:\n%s", body)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(pc.ID), nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("pc detail status = %d", rec.Code)
	}
	body = rec.Body.String()
	for _, want := range []string{"<dt>Status</dt>", "<dd>Active</dd>"} {
		if !strings.Contains(body, want) {
			t.Fatalf("pc detail missing synthetic status %q:\n%s", want, body)
		}
	}
}

func TestMissingVisibilityDefaultsToDMOnlyInViewAndEdit(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)
	npc := createEntityForTest(t, ctx, store, storage.EntityTypeNPC, "Mira Tannen", "alive")

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/entities/"+intString(npc.ID), nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("detail status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"<dt>Visibility</dt>",
		"<dd>DM Only</dd>",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("detail body missing default visibility %q:\n%s", want, body)
		}
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(npc.ID)+"/edit", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("edit status = %d", rec.Code)
	}
	body = rec.Body.String()
	for _, want := range []string{
		`<label for="field_visibility">Visibility</label>`,
		`<option value="dm_only" selected>DM Only</option>`,
		`name="visibility_present_section_identity" value="1"`,
		`name="visibility_present_field_status" value="1"`,
		`name="visibility_present_field_name_known" value="1"`,
		`<span>Player visible</span>`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("edit body missing default visibility %q:\n%s", want, body)
		}
	}
	if !checkboxChecked(body, "visibility_section_identity") {
		t.Fatalf("identity section should inherit public visibility:\n%s", body)
	}
	if !checkboxChecked(body, "visibility_field_status") {
		t.Fatalf("status field should inherit public visibility:\n%s", body)
	}
	if checkboxChecked(body, "visibility_field_name_known") {
		t.Fatalf("name_known field should inherit DM-only visibility:\n%s", body)
	}
	if strings.Contains(body, `name="visibility_field_visibility"`) {
		t.Fatalf("entity-level visibility field should not get a field-level override control:\n%s", body)
	}
}

func TestNewEntityVisibilityDefaultsByType(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)

	for _, tc := range []struct {
		path             string
		wantSelected     string
		unwantedSelected string
	}{
		{
			path:             "/entities/session/new",
			wantSelected:     `<option value="public" selected>Public</option>`,
			unwantedSelected: `<option value="dm_only" selected>DM Only</option>`,
		},
		{
			path:             "/entities/pc/new",
			wantSelected:     `<option value="public" selected>Public</option>`,
			unwantedSelected: `<option value="dm_only" selected>DM Only</option>`,
		},
		{
			path:             "/entities/npc/new",
			wantSelected:     `<option value="dm_only" selected>DM Only</option>`,
			unwantedSelected: `<option value="public" selected>Public</option>`,
		},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		req.AddCookie(manager.LoginCookie())
		app.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d", tc.path, rec.Code)
		}
		body := rec.Body.String()
		if !strings.Contains(body, tc.wantSelected) {
			t.Fatalf("%s missing selected visibility %q:\n%s", tc.path, tc.wantSelected, body)
		}
		if strings.Contains(body, tc.unwantedSelected) {
			t.Fatalf("%s selected wrong visibility %q:\n%s", tc.path, tc.unwantedSelected, body)
		}
	}
}

func TestEntityVisibilityOverridesPersistAndReflectInEditForm(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)
	npc := createEntityForTest(t, ctx, store, storage.EntityTypeNPC, "Mira Tannen", "alive")

	form := url.Values{
		"name":                                {"Mira Tannen"},
		"field_status":                        {"alive"},
		"field_name_known":                    {"on"},
		"field_visibility":                    {string(storage.VisibilityPublic)},
		"section_identity":                    {"Apothecary in Bramwell."},
		"visibility_present_section_identity": {"1"},
		"visibility_present_field_status":     {"1"},
		"visibility_field_status":             {"on"},
		"visibility_present_field_name_known": {"1"},
		"visibility_field_name_known":         {"on"},
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/entities/"+intString(npc.ID), strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("update status = %d, body = %s", rec.Code, rec.Body.String())
	}

	updated, err := store.GetEntity(ctx, npc.ID)
	if err != nil {
		t.Fatalf("get updated entity: %v", err)
	}
	content := parseEntityContent(updated.Content)
	if content.VisibilityOverrides == nil {
		t.Fatalf("expected visibility overrides in content: %s", string(updated.Content))
	}
	if got := formValue(content.StructuredFields["visibility"]); got != string(storage.VisibilityPublic) {
		t.Fatalf("entity visibility = %q, want public; content = %s", got, string(updated.Content))
	}
	if got := content.VisibilityOverrides.Sections["identity"]; got != string(storage.VisibilityDMOnly) {
		t.Fatalf("identity visibility override = %q, want dm_only; content = %s", got, string(updated.Content))
	}
	if got := content.VisibilityOverrides.Fields["name_known"]; got != string(storage.VisibilityPublic) {
		t.Fatalf("name_known visibility override = %q, want public; content = %s", got, string(updated.Content))
	}
	if _, ok := content.VisibilityOverrides.Fields["status"]; ok {
		t.Fatalf("status should not store an override matching its default; content = %s", string(updated.Content))
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(npc.ID)+"/edit", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("edit status = %d", rec.Code)
	}
	body := rec.Body.String()
	if checkboxChecked(body, "visibility_section_identity") {
		t.Fatalf("identity section should reflect saved DM-only override:\n%s", body)
	}
	if !checkboxChecked(body, "visibility_field_name_known") {
		t.Fatalf("name_known field should reflect saved public override:\n%s", body)
	}
	if !strings.Contains(body, `<option value="public" selected>Public</option>`) {
		t.Fatalf("entity visibility should reflect saved public value:\n%s", body)
	}
}

func TestDMOnlyEntityIgnoresSubmittedVisibilityOverrides(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)
	npc := createEntityForTest(t, ctx, store, storage.EntityTypeNPC, "Mira Tannen", "alive")

	form := url.Values{
		"name":                                {"Mira Tannen"},
		"field_status":                        {"alive"},
		"field_name_known":                    {"on"},
		"field_visibility":                    {string(storage.VisibilityDMOnly)},
		"section_identity":                    {"Apothecary in Bramwell."},
		"visibility_present_section_identity": {"1"},
		"visibility_section_identity":         {"on"},
		"visibility_present_field_name_known": {"1"},
		"visibility_field_name_known":         {"on"},
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/entities/"+intString(npc.ID), strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("update status = %d, body = %s", rec.Code, rec.Body.String())
	}

	updated, err := store.GetEntity(ctx, npc.ID)
	if err != nil {
		t.Fatalf("get updated entity: %v", err)
	}
	content := parseEntityContent(updated.Content)
	if content.VisibilityOverrides != nil {
		t.Fatalf("dm-only page should not store submitted visibility overrides: %s", string(updated.Content))
	}
}

func TestWikiRecentActivityPreloadsHoverPreview(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)
	recent := createEntityForTestWithSections(t, ctx, store, storage.EntityTypeNPC, "Recent Only", "alive", map[string]string{
		"identity": "Recent activity-only entry.",
	})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("wiki status = %d", rec.Code)
	}
	body := rec.Body.String()
	activityIndex := strings.Index(body, "<h2>Recent Activity</h2>")
	if activityIndex == -1 {
		t.Fatalf("wiki body missing recent activity:\n%s", body)
	}
	wantLink := `data-wikilink-preview="` + intString(recent.ID) + `" href="/entities/` + intString(recent.ID) + `">Recent Only</a>`
	if !strings.Contains(body[activityIndex:], wantLink) {
		t.Fatalf("recent activity link missing preview markup %q:\n%s", wantLink, body[activityIndex:])
	}
	previews := extractPreviewDataForTest(t, body)
	preview, ok := previews[intString(recent.ID)]
	if !ok {
		t.Fatalf("preview data missing recent activity entry: %#v", previews)
	}
	if preview.Name != "Recent Only" || preview.Excerpt != "Recent activity-only entry." {
		t.Fatalf("unexpected recent activity preview: %#v", preview)
	}
}

func TestEntityDetailRendersWikilinks(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	session := createCampaignForTest(t, ctx, store)

	pell := createEntityForTestWithSections(t, ctx, store, storage.EntityTypeNPC, "Pell Tannen", "alive", map[string]string{
		"identity": "Pell is Mira's cousin and works near [[Bramwell Docks]]. " + strings.Repeat("Keeps talking. ", 20),
	})
	if _, _, err := store.AttachEntityImage(ctx, pell.ID, session.ID, storage.AttachmentInput{
		Hash:        "previewhash",
		ContentType: "image/jpeg",
		SizeBytes:   123,
	}); err != nil {
		t.Fatalf("attach preview image: %v", err)
	}
	mira := createEntityForTestWithSections(t, ctx, store, storage.EntityTypeNPC, "Mira Tannen", "alive", map[string]string{
		"identity": "Mira is looking for [[Pell Tannen]] and watching [[The Smuggler Network]].",
	})
	thread := createEntityForTestWithSections(t, ctx, store, storage.EntityTypePlotThread, "The Smuggler Network", "open", map[string]string{
		"summary": "Smugglers watch [[Bramwell Docks]].",
	})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/entities/"+intString(mira.ID), nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("detail status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`data-wikilink-preview="` + intString(pell.ID) + `" href="/entities/` + intString(pell.ID) + `">Pell Tannen</a>`,
		`data-wikilink-preview="` + intString(thread.ID) + `" href="/entities/` + intString(thread.ID) + `">The Smuggler Network</a>`,
		`id="wikilink-preview-data"`,
		`data-preview-json=`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("detail body missing wikilink preview markup %q:\n%s", want, body)
		}
	}
	previews := extractPreviewDataForTest(t, body)
	preview, ok := previews[intString(pell.ID)]
	if !ok {
		t.Fatalf("preview data missing Pell entry: %#v", previews)
	}
	if preview.Name != "Pell Tannen" || preview.Meta != "NPC · Alive" || preview.ThumbnailURL != "/uploads/previewhash-thumb.jpg" {
		t.Fatalf("unexpected Pell preview: %#v", preview)
	}
	if strings.Contains(preview.Excerpt, "[[") || strings.Contains(preview.Excerpt, "]]") || !strings.Contains(preview.Excerpt, "Bramwell Docks") {
		t.Fatalf("preview excerpt did not flatten nested wikilinks: %q", preview.Excerpt)
	}
	if len([]rune(preview.Excerpt)) > wikilinkPreviewExcerptLimit || !strings.HasSuffix(preview.Excerpt, "...") {
		t.Fatalf("preview excerpt was not truncated as expected: %q", preview.Excerpt)
	}
	threadPreview, ok := previews[intString(thread.ID)]
	if !ok {
		t.Fatalf("preview data missing plot thread entry: %#v", previews)
	}
	if threadPreview.Meta != "Plot Thread · Open" || threadPreview.Excerpt != "Smugglers watch Bramwell Docks." {
		t.Fatalf("plot thread preview should use summary primary section: %#v", threadPreview)
	}
	for _, want := range []string{
		`<article class="entity-detail">`,
		`<p class="entity-kicker">`,
		`href="/entities/npc">NPC</a>`,
		`class="entity-document prose"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("detail body missing document styling %q:\n%s", want, body)
		}
	}
	for _, unwanted := range []string{
		`class="badge">NPC`,
		`<p class="empty">No content.</p>`,
	} {
		if strings.Contains(body, unwanted) {
			t.Fatalf("detail body contains unwanted styling %q:\n%s", unwanted, body)
		}
	}
}

func extractPreviewDataForTest(t *testing.T, body string) map[string]wikilinkPreviewView {
	t.Helper()
	marker := `data-preview-json="`
	start := strings.Index(body, marker)
	if start == -1 {
		t.Fatalf("preview data attribute missing:\n%s", body)
	}
	start += len(marker)
	end := strings.Index(body[start:], `"`)
	if end == -1 {
		t.Fatalf("preview data attribute unterminated:\n%s", body[start:])
	}
	raw := html.UnescapeString(body[start : start+end])
	var previews map[string]wikilinkPreviewView
	if err := json.Unmarshal([]byte(raw), &previews); err != nil {
		t.Fatalf("unmarshal preview data %q: %v", raw, err)
	}
	return previews
}

func TestEntityDetailRendersBacklinks(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)

	pell := createEntityForTest(t, ctx, store, storage.EntityTypeNPC, "Pell Tannen", "alive")
	manor := createEntityForTestWithSections(t, ctx, store, storage.EntityTypeLocation, "Bramwell Manor", "intact", map[string]string{
		"identity": "Pell is hiding in [[Pell Tannen]]'s old manor.",
	})
	mira := createEntityForTestWithSections(t, ctx, store, storage.EntityTypeNPC, "Mira Tannen", "alive", map[string]string{
		"identity": "Mira is looking for [[Pell Tannen]].",
	})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/entities/"+intString(pell.ID), nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("detail status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`<h2>References</h2>`,
		`<h3 class="backlink-type">Location</h3>`,
		`href="/entities/` + intString(manor.ID) + `">Bramwell Manor</a>`,
		`<h3 class="backlink-type">NPC</h3>`,
		`href="/entities/` + intString(mira.ID) + `">Mira Tannen</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("detail body missing backlink markup %q:\n%s", want, body)
		}
	}
	assertAppearsInOrder(t, body, `<h3 class="backlink-type">Location</h3>`, `<h3 class="backlink-type">NPC</h3>`)

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(mira.ID), nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("mira detail status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `<p>No links yet.</p>`) {
		t.Fatalf("empty backlinks section missing:\n%s", rec.Body.String())
	}
}

func TestEntityDetailAndEditUseStructuredRelationships(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	session := createCampaignForTest(t, ctx, store)

	mira := createEntityForTest(t, ctx, store, storage.EntityTypeNPC, "Mira Tannen", "alive")
	pell := createEntityForTest(t, ctx, store, storage.EntityTypeNPC, "Pell Tannen", "alive")
	crown := createEntityForTest(t, ctx, store, storage.EntityTypeFaction, "The Crown", "active")
	relationship, err := store.CreateRelationship(ctx, storage.RelationshipInput{
		FromID:                  mira.ID,
		ToID:                    pell.ID,
		Type:                    "family_of",
		Qualifier:               json.RawMessage(`{"from_label":"apothecary","to_label":"cousin"}`),
		Confidence:              storage.ConfidenceEstablished,
		Visibility:              storage.VisibilityDMOnly,
		CreatedInSessionID:      session.ID,
		LastModifiedInSessionID: session.ID,
	})
	if err != nil {
		t.Fatalf("create relationship: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/entities/"+intString(mira.ID), nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("detail status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`<h2>Connections</h2>`,
		`<table class="table home-index-table relationship-index-table">`,
		`<th>Connection</th>`,
		`<th>Relationship</th>`,
		`<th>Confidence</th>`,
		`data-wikilink-preview="` + intString(pell.ID) + `" href="/entities/` + intString(pell.ID) + `">Pell Tannen</a>`,
		`<span class="relationship-label">cousin</span>`,
		`Established`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("detail missing relationship markup %q:\n%s", want, body)
		}
	}
	tableStart := strings.Index(body, `<table class="table home-index-table relationship-index-table">`)
	if tableStart == -1 {
		t.Fatalf("relationship table missing:\n%s", body)
	}
	tableEnd := strings.Index(body[tableStart:], `</table>`)
	if tableEnd == -1 {
		t.Fatalf("relationship table missing:\n%s", body)
	}
	relationshipTable := body[tableStart : tableStart+tableEnd]
	for _, unwanted := range []string{`<th>Details</th>`, `<th>Type</th>`, `<th>Direction</th>`, `DM Only`, `Family Of`, `Mutual`} {
		if strings.Contains(relationshipTable, unwanted) {
			t.Fatalf("relationship detail grid should not include %q:\n%s", unwanted, relationshipTable)
		}
	}
	if strings.Contains(body, `class="relationship-list"`) {
		t.Fatalf("detail should render relationships as an index-style grid, not the old list:\n%s", body)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(pell.ID), nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("other detail status = %d", rec.Code)
	}
	body = rec.Body.String()
	for _, want := range []string{
		`data-wikilink-preview="` + intString(mira.ID) + `" href="/entities/` + intString(mira.ID) + `">Mira Tannen</a>`,
		`<span class="relationship-label">apothecary</span>`,
		`Established`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("other detail missing relationship grid value %q:\n%s", want, body)
		}
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(mira.ID)+"/edit", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("edit status = %d", rec.Code)
	}
	body = rec.Body.String()
	for _, want := range []string{
		`name="relationship_count" value="2"`,
		`name="relationship_0_id" value="` + intString(relationship.ID) + `"`,
		`class="relationship-editor-row relationship-editor-row-existing" data-relationship-row data-relationship-existing="1">`,
		`class="relationship-editor-row relationship-editor-row-new" data-relationship-row data-relationship-existing="0" hidden>`,
		`data-relationship-collapsed hidden`,
		`class="secondary relationship-undo-button" type="button" data-relationship-undo>Undo</button>`,
		`class="danger relationship-remove-button" type="button" data-relationship-remove>Remove</button>`,
		`data-relationship-add>Add connection</button>`,
		`name="relationship_0_this_label" type="text" value="cousin"`,
		`name="relationship_0_other_label" type="text" value="apothecary"`,
		`data-public-entity-control hidden><label for="relationship_0_visibility">Visibility</label>`,
		`>Relationship Notes</label>`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("edit form missing relationship control %q:\n%s", want, body)
		}
	}
	for _, unwanted := range []string{
		"Typed relationships are stored as graph edges",
		`<h3>Connection</h3>`,
		`type="checkbox" name="relationship_0_remove"`,
	} {
		if strings.Contains(body, unwanted) {
			t.Fatalf("edit form contained unwanted relationship UI %q:\n%s", unwanted, body)
		}
	}

	form := url.Values{
		"name":                       {"Mira Tannen"},
		"field_status":               {"alive"},
		"field_name_known":           {"on"},
		"section_identity":           {"Mira keeps careful records."},
		"relationship_count":         {"2"},
		"relationship_0_id":          {intString(relationship.ID)},
		"relationship_0_direction":   {"out"},
		"relationship_0_type":        {"member_of"},
		"relationship_0_other_id":    {intString(crown.ID)},
		"relationship_0_this_label":  {"patron"},
		"relationship_0_other_label": {"agent"},
		"relationship_0_confidence":  {"suspected"},
		"relationship_0_visibility":  {"public"},
		"relationship_1_direction":   {"out"},
		"relationship_1_type":        {"family_of"},
		"relationship_1_other_id":    {intString(pell.ID)},
		"relationship_1_this_label":  {"cousin"},
		"relationship_1_other_label": {"cousin"},
		"relationship_1_confidence":  {"established"},
		"relationship_1_visibility":  {"dm_only"},
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/entities/"+intString(mira.ID), strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("update status = %d body = %s", rec.Code, rec.Body.String())
	}
	relationships, err := store.ListRelationships(ctx, storage.RelationshipFilter{EntityID: mira.ID})
	if err != nil {
		t.Fatalf("list relationships: %v", err)
	}
	if len(relationships) != 2 {
		t.Fatalf("relationship count = %d, want 2: %#v", len(relationships), relationships)
	}
	var updatedMember, newFamily bool
	for _, rel := range relationships {
		switch {
		case rel.ID == relationship.ID:
			updatedMember = rel.Type == "member_of" && rel.ToID == crown.ID && rel.Confidence == storage.ConfidenceSuspected && rel.Visibility == storage.VisibilityPublic
		case rel.Type == "family_of" && rel.ToID == pell.ID:
			newFamily = relationshipQualifierForEntity(mira.ID, rel) == "cousin"
		}
	}
	if !updatedMember || !newFamily {
		t.Fatalf("relationships after update = %#v", relationships)
	}
}

func TestRelationshipDisplayUsesLabelsOrTypeDirectionFallback(t *testing.T) {
	relationship := storage.Relationship{
		FromID:    1,
		ToID:      2,
		Type:      "leader_of",
		Qualifier: json.RawMessage(`{"to_label":"patron"}`),
	}
	label, meta := relationshipDisplayForEntity(1, relationship, schemapkg.RelationshipType{Name: "leader_of"})
	if label != "patron" || meta != "" {
		t.Fatalf("labeled relationship display = %q / %q, want patron / empty", label, meta)
	}

	relationship.Qualifier = nil
	label, meta = relationshipDisplayForEntity(2, relationship, schemapkg.RelationshipType{Name: "leader_of"})
	if label != "Leader Of" || meta != "Incoming" {
		t.Fatalf("incoming relationship fallback = %q / %q, want Leader Of / Incoming", label, meta)
	}

	relationship.Type = "family_of"
	label, meta = relationshipDisplayForEntity(1, relationship, schemapkg.RelationshipType{Name: "family_of", Symmetric: true})
	if label != "Family Of" || meta != "Mutual" {
		t.Fatalf("symmetric relationship fallback = %q / %q, want Family Of / Mutual", label, meta)
	}
}

func TestRelationshipEditFormPreservesIncomingRelationshipValues(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	session := createCampaignForTest(t, ctx, store)

	aldric := createEntityForTest(t, ctx, store, storage.EntityTypeNPC, "Lord Aldric Veshren", "alive")
	thirdDocument := createEntityForTest(t, ctx, store, storage.EntityTypeItem, "Third Document", "hidden")
	veshrenSignet := createEntityForTest(t, ctx, store, storage.EntityTypeItem, "Veshren Signet", "in_use")
	house := createEntityForTest(t, ctx, store, storage.EntityTypeFaction, "House Veshren", "active")
	crown := createEntityForTest(t, ctx, store, storage.EntityTypeFaction, "The Crown", "active")
	for _, input := range []storage.RelationshipInput{
		{FromID: thirdDocument.ID, ToID: aldric.ID, Type: "currently_held_by", Confidence: storage.ConfidenceEstablished, Visibility: storage.VisibilityDMOnly, CreatedInSessionID: session.ID},
		{FromID: veshrenSignet.ID, ToID: aldric.ID, Type: "currently_held_by", Confidence: storage.ConfidenceEstablished, Visibility: storage.VisibilityDMOnly, CreatedInSessionID: session.ID},
		{FromID: aldric.ID, ToID: house.ID, Type: "leader_of", Confidence: storage.ConfidenceEstablished, Visibility: storage.VisibilityDMOnly, CreatedInSessionID: session.ID},
		{FromID: aldric.ID, ToID: crown.ID, Type: "serves", Qualifier: json.RawMessage(`{"pressure":"allied_under_pressure"}`), Confidence: storage.ConfidenceEstablished, Visibility: storage.VisibilityDMOnly, CreatedInSessionID: session.ID},
	} {
		if _, err := store.CreateRelationship(ctx, input); err != nil {
			t.Fatalf("create relationship %q: %v", input.Type, err)
		}
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/entities/"+intString(aldric.ID)+"/edit", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("edit status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`data-relationship-current-type="npc"`,
		`name="relationship_count" value="5"`,
		`name="relationship_0_id"`,
		`id="relationship_0_direction" name="relationship_0_direction" data-relationship-direction><option value="out">This page -&gt; other</option><option value="in" selected>Other -&gt; this page</option>`,
		`id="relationship_0_type" name="relationship_0_type" data-relationship-type>`,
		`<option value="currently_held_by" data-relationship-from="item" data-relationship-to="npc|pc" selected>Currently Held By</option>`,
		`id="relationship_0_other_id" name="relationship_0_other_id" data-relationship-other>`,
		`<option value="` + intString(thirdDocument.ID) + `" data-entity-type="item" selected>Third Document</option>`,
		`id="relationship_2_direction" name="relationship_2_direction" data-relationship-direction><option value="out" selected>This page -&gt; other</option>`,
		`<option value="leader_of" data-relationship-from="npc" data-relationship-to="faction" selected>Leader Of</option>`,
		`<option value="` + intString(house.ID) + `" data-entity-type="faction" selected>House Veshren</option>`,
		`id="relationship_3_direction" name="relationship_3_direction" data-relationship-direction><option value="out" selected>This page -&gt; other</option>`,
		`<option value="serves" data-relationship-from="npc" data-relationship-to="npc|faction" selected>Serves</option>`,
		`<option value="` + intString(crown.ID) + `" data-entity-type="faction" selected>The Crown</option>`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("edit form missing preserved relationship value %q:\n%s", want, body)
		}
	}
}

func TestRelationshipFormRowsIncludeStoredValuesOutsideDefaultOptions(t *testing.T) {
	effective, err := schemapkg.LoadDefault()
	if err != nil {
		t.Fatalf("load schema: %v", err)
	}
	app := &App{schema: effective}
	current := storage.Entity{ID: 1, Type: storage.EntityTypeNPC, Name: "Current NPC"}
	archivedTarget := storage.Entity{ID: 2, Type: storage.EntityTypeItem, Name: "Archived Relic", ArchivedAt: &time.Time{}}
	relationships := []storage.Relationship{
		{
			ID:         10,
			FromID:     archivedTarget.ID,
			ToID:       current.ID,
			Type:       "legacy_link",
			Confidence: storage.Confidence("rumored"),
			Visibility: storage.Visibility("private"),
		},
	}
	data := app.relationshipFormData(current, relationships, []storage.Entity{current, archivedTarget})
	if data.ShowVisibility {
		t.Fatalf("default DM-only entity should hide relationship visibility controls")
	}
	row := data.Rows[0]

	for _, check := range []struct {
		name    string
		options []FormOption
		value   string
		label   string
	}{
		{name: "type", options: row.TypeOptions, value: "legacy_link", label: "Legacy Link"},
		{name: "entity", options: row.EntityOptions, value: intString(archivedTarget.ID), label: "Archived Relic (Archived)"},
		{name: "confidence", options: row.ConfidenceOptions, value: "rumored", label: "Rumored"},
		{name: "visibility", options: row.VisibilityOptions, value: "private", label: "Private"},
	} {
		if !formOptionsContain(check.options, check.value, check.label) {
			t.Fatalf("%s options missing (%q, %q): %#v", check.name, check.value, check.label, check.options)
		}
	}

	publicContent, err := marshalEntityContent(map[string]string{"identity": "Current NPC"}, map[string]any{"visibility": string(storage.VisibilityPublic)})
	if err != nil {
		t.Fatalf("marshal public entity content: %v", err)
	}
	current.Content = publicContent
	if !app.relationshipFormData(current, relationships, []storage.Entity{current, archivedTarget}).ShowVisibility {
		t.Fatalf("public entity should show relationship visibility controls")
	}
}

func formOptionsContain(options []FormOption, value string, label string) bool {
	for _, option := range options {
		if option.Value == value && option.Label == label {
			return true
		}
	}
	return false
}

func TestSearchPageRendersFTSResults(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	initialSession := createCampaignForTest(t, ctx, store)

	mira := createEntityForTestWithSections(t, ctx, store, storage.EntityTypeNPC, "Mira Tannen", "alive", map[string]string{
		"identity": "Apothecary in Bramwell who knows the docks.",
	})
	archivedNPC := createEntityForTestWithSections(t, ctx, store, storage.EntityTypeNPC, "Archived Apothecary", "alive", map[string]string{
		"identity": "Apothecary from a closed side plot.",
	})
	if err := store.ArchiveEntity(ctx, archivedNPC.ID, initialSession.ID); err != nil {
		t.Fatalf("archive search fixture: %v", err)
	}
	createEntityWithContentForTest(t, ctx, store, storage.EntityTypeSession, "Manual Search Note", "", []byte(`{
		"source": "manual",
		"description": "Apothecary draft note without a session number.",
		"number": null
	}`))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("wiki status = %d", rec.Code)
	}
	for _, want := range []string{
		`class="header-search"`,
		`action="/search"`,
		`placeholder="Search entities"`,
	} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("wiki header missing search markup %q:\n%s", want, rec.Body.String())
		}
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/search?q=apothecary", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("search status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`<h1>Search</h1>`,
		`value="apothecary"`,
		`data-focus-end`,
		`id="include_archived"`,
		`name="include_archived" value="1"`,
		`Include archived`,
		`href="/entities/` + intString(mira.ID) + `">Mira Tannen</a>`,
		`<span>/ Alive</span>`,
		`<mark>`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("search body missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "Manual Search Note") {
		t.Fatalf("search body should hide manual sessions:\n%s", body)
	}
	if strings.Contains(body, "Archived Apothecary") || strings.Contains(body, `checked`) {
		t.Fatalf("default search should hide archived results and leave toggle unchecked:\n%s", body)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/search?q=apothecary&include_archived=1", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("search with archived status = %d", rec.Code)
	}
	body = rec.Body.String()
	for _, want := range []string{
		`id="include_archived" type="checkbox" name="include_archived" value="1" checked`,
		`href="/entities/` + intString(archivedNPC.ID) + `">Archived Apothecary</a>`,
		`<span>/ Archived</span>`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("search with archived body missing %q:\n%s", want, body)
		}
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/search?q=zzznothing", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("empty search status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "No matching pages.") {
		t.Fatalf("empty search body missing no-results message:\n%s", rec.Body.String())
	}
}

func TestSettingsShowsAndRegeneratesPlayerLink(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)
	campaign, err := store.GetCampaign(ctx)
	if err != nil {
		t.Fatalf("get campaign: %v", err)
	}
	if campaign.ShareToken == "" {
		t.Fatal("campaign should have generated a share token")
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/settings", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("settings status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`http://example.com/share/` + campaign.ShareToken,
		`data-copy-button`,
		`Generate new link`,
		`<h2>Model Provider</h2>`,
		`name="llm_provider" required><option value="openai_compatible" selected>OpenAI-compatible API</option>`,
		`name="llm_base_url" value=""`,
		`name="llm_model" value=""`,
		`placeholder="Bearer token if required"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("settings body missing %q:\n%s", want, body)
		}
	}

	llmForm := url.Values{
		"llm_provider": {"openai_compatible"},
		"llm_base_url": {"http://localhost:11434/v1/"},
		"llm_api_key":  {"local-secret"},
		"llm_model":    {"qwen-local"},
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/settings/llm", strings.NewReader(llmForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/settings" {
		t.Fatalf("llm settings save status = %d location = %q", rec.Code, rec.Header().Get("Location"))
	}
	updatedLLM, err := store.GetCampaign(ctx)
	if err != nil {
		t.Fatalf("get campaign after llm settings: %v", err)
	}
	if !updatedLLM.LLM.Configured ||
		updatedLLM.LLM.Provider != storage.LLMProviderOpenAICompatible ||
		updatedLLM.LLM.BaseURL != "http://localhost:11434/v1" ||
		updatedLLM.LLM.APIKey != "local-secret" ||
		updatedLLM.LLM.Model != "qwen-local" {
		t.Fatalf("saved llm settings = %#v", updatedLLM.LLM)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/settings", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("settings after llm save status = %d", rec.Code)
	}
	body = rec.Body.String()
	for _, want := range []string{
		`name="llm_provider" required><option value="openai_compatible" selected>OpenAI-compatible API</option>`,
		`name="llm_base_url" value="http://localhost:11434/v1"`,
		`name="llm_model" value="qwen-local"`,
		`placeholder="Leave blank to keep saved key"`,
		`id="llm_clear_api_key" type="checkbox" name="llm_clear_api_key" value="1"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("settings after llm save missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "local-secret") {
		t.Fatalf("settings page leaked saved api key:\n%s", body)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/settings/share-link/regenerate", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/settings" {
		t.Fatalf("regenerate status = %d location = %q", rec.Code, rec.Header().Get("Location"))
	}
	updated, err := store.GetCampaign(ctx)
	if err != nil {
		t.Fatalf("get updated campaign: %v", err)
	}
	if updated.ShareToken == "" || updated.ShareToken == campaign.ShareToken {
		t.Fatalf("share token was not regenerated: before %q after %q", campaign.ShareToken, updated.ShareToken)
	}
}

func TestSettingsCreatesAndSwitchesCampaigns(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)
	first, err := store.GetCampaign(ctx)
	if err != nil {
		t.Fatalf("get first campaign: %v", err)
	}
	firstNPC := createEntityForTest(t, ctx, store, storage.EntityTypeNPC, "First Campaign NPC", "alive")

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/settings", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("settings status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"<h2>Campaigns</h2>",
		`action="/settings/campaigns/active"`,
		`href="/campaign/new">New campaign</a>`,
		`Switch campaign</button> <a class="button secondary" href="/campaign/new">New campaign</a>`,
		first.Name,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("settings body missing %q:\n%s", want, body)
		}
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/campaign/new", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("new campaign status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `<h1>Create Campaign</h1>`) {
		t.Fatalf("new campaign body missing create campaign heading:\n%s", rec.Body.String())
	}
	for _, want := range []string{
		`action="/campaign/new"`,
		`class="form document-form"`,
		`name="activate" value="0">Create</button>`,
		`name="activate" value="1">Create and switch</button>`,
		`<label class="button secondary image-field-picker" for="image">Choose file</label>`,
	} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("new campaign body missing %q:\n%s", want, rec.Body.String())
		}
	}
	if strings.Contains(rec.Body.String(), `name="pcs"`) {
		t.Fatalf("new campaign body still contains PCs field:\n%s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `/onboarding`) {
		t.Fatalf("new campaign body still references onboarding:\n%s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `>Cancel</a>`) {
		t.Fatalf("new campaign body should not include cancel:\n%s", rec.Body.String())
	}

	newCampaignForm := url.Values{
		"name":     {"Second Campaign"},
		"system":   {"Blades in the Dark"},
		"premise":  {"A different campaign."},
		"activate": {"0"},
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/campaign/new", strings.NewReader(newCampaignForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/settings" {
		t.Fatalf("create campaign status = %d location = %q", rec.Code, rec.Header().Get("Location"))
	}
	active, err := store.GetCampaign(ctx)
	if err != nil {
		t.Fatalf("get active campaign after create only: %v", err)
	}
	if active.ID != first.ID {
		t.Fatalf("active campaign id after create only = %q, want first %q", active.ID, first.ID)
	}
	campaigns, err := store.ListCampaigns(ctx)
	if err != nil {
		t.Fatalf("list campaigns: %v", err)
	}
	var second storage.Campaign
	for _, campaign := range campaigns {
		if campaign.Name == "Second Campaign" {
			second = campaign
		}
	}
	if second.ID == "" || second.ID == first.ID || second.ID == "1" {
		t.Fatalf("second campaign = %#v, first = %q", second, first.ID)
	}
	secondPCs, err := store.ListEntities(storage.WithCampaignID(ctx, second.ID), storage.EntityFilter{Type: storage.EntityTypePC})
	if err != nil {
		t.Fatalf("list second pcs: %v", err)
	}
	if len(secondPCs) != 0 {
		t.Fatalf("second pcs = %#v, want none", secondPCs)
	}

	switchingCampaignForm := url.Values{
		"name":     {"Third Campaign"},
		"system":   {"Mothership"},
		"premise":  {"A switched campaign."},
		"activate": {"1"},
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/campaign/new", strings.NewReader(switchingCampaignForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("create and switch status = %d location = %q", rec.Code, rec.Header().Get("Location"))
	}
	third, err := store.GetCampaign(ctx)
	if err != nil {
		t.Fatalf("get active third campaign: %v", err)
	}
	if third.ID == first.ID || third.ID == second.ID || third.ID == "" || third.ID == "1" {
		t.Fatalf("third campaign id = %q, first = %q, second = %q", third.ID, first.ID, second.ID)
	}
	if third.Name != "Third Campaign" {
		t.Fatalf("active third campaign = %#v", third)
	}
	thirdPCs, err := store.ListEntities(ctx, storage.EntityFilter{Type: storage.EntityTypePC})
	if err != nil {
		t.Fatalf("list third pcs: %v", err)
	}
	if len(thirdPCs) != 0 {
		t.Fatalf("third pcs = %#v, want none", thirdPCs)
	}
	if _, err := store.GetEntity(ctx, firstNPC.ID); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("get first npc while third active err = %v, want ErrNotFound", err)
	}

	switchForm := url.Values{"campaign_id": {first.ID}}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/settings/campaigns/active", strings.NewReader(switchForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("switch campaign status = %d location = %q", rec.Code, rec.Header().Get("Location"))
	}
	active, err = store.GetCampaign(ctx)
	if err != nil {
		t.Fatalf("get switched campaign: %v", err)
	}
	if active.ID != first.ID {
		t.Fatalf("active campaign id = %q, want first %q", active.ID, first.ID)
	}
	npcs, err := store.ListEntities(ctx, storage.EntityFilter{Type: storage.EntityTypeNPC})
	if err != nil {
		t.Fatalf("list first npcs: %v", err)
	}
	if len(npcs) != 1 || npcs[0].ID != firstNPC.ID {
		t.Fatalf("first npcs after switch = %#v, want first npc only", npcs)
	}
}

func TestPublicPlayerViewUsesVisibilityAndReadOnlyRoutes(t *testing.T) {
	ctx := context.Background()
	app, store, _ := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)
	campaign, err := store.UpdateCampaign(ctx, storage.CampaignUpdateInput{
		Name:    "Test Campaign",
		System:  "D&D 5e",
		Premise: "Known premise near [[Hidden Knife]].",
	})
	if err != nil {
		t.Fatalf("update campaign: %v", err)
	}

	publicContent, err := marshalEntityContent(map[string]string{
		"identity": "Public face near [[Hidden Knife]].",
		"dm_notes": "Secret weakness: silver.",
	}, map[string]any{
		"visibility": string(storage.VisibilityPublic),
	})
	if err != nil {
		t.Fatalf("marshal public content: %v", err)
	}
	publicNPC := createEntityWithContentForTest(t, ctx, store, storage.EntityTypeNPC, "Mira Tannen", "alive", publicContent)

	hiddenContent, err := marshalEntityContent(map[string]string{
		"identity": "Hidden assassin.",
	}, map[string]any{
		"visibility": string(storage.VisibilityDMOnly),
	})
	if err != nil {
		t.Fatalf("marshal hidden content: %v", err)
	}
	hiddenNPC := createEntityWithContentForTest(t, ctx, store, storage.EntityTypeNPC, "Hidden Knife", "alive", hiddenContent)

	publicSessionContent, err := marshalEntityContent(map[string]string{
		"identity":     "Arrival.",
		"player_recap": "The party met Mira.",
	}, map[string]any{
		"number":     1,
		"real_date":  "2026-05-20",
		"visibility": string(storage.VisibilityPublic),
	})
	if err != nil {
		t.Fatalf("marshal public session content: %v", err)
	}
	publicSession := createEntityWithContentForTest(t, ctx, store, storage.EntityTypeSession, "Arrival", storage.SessionStatusCompleted, publicSessionContent)

	hiddenSessionContent, err := marshalEntityContent(map[string]string{
		"identity":     "Hidden briefing.",
		"player_recap": "Hidden recap.",
	}, map[string]any{
		"number":     2,
		"real_date":  "2026-05-21",
		"visibility": string(storage.VisibilityDMOnly),
	})
	if err != nil {
		t.Fatalf("marshal hidden session content: %v", err)
	}
	createEntityWithContentForTest(t, ctx, store, storage.EntityTypeSession, "Hidden Briefing", storage.SessionStatusCompleted, hiddenSessionContent)

	base := "/share/" + campaign.ShareToken
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, base, nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("public home status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"Test Campaign", "D&amp;D 5e", "Known premise"} {
		if !strings.Contains(body, want) {
			t.Fatalf("public home missing %q:\n%s", want, body)
		}
	}
	for _, want := range []string{
		`<summary>Browse</summary>`,
		"<h2>Recent Sessions</h2>",
		`href="` + base + `/entities/` + intString(publicSession.ID) + `">Arrival</a>`,
		"Completed",
		"May 20, 2026",
		"<h2>Browse</h2>",
		`href="` + base + `/entities/npc">NPC</a>`,
		`href="` + base + `/entities/session">Session</a>`,
		`href="` + base + `/settings">Settings</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("public home missing %q:\n%s", want, body)
		}
	}
	for _, unwanted := range []string{
		"Sign out",
		"Edit Campaign",
		"Active Threads",
		">New</a>",
		"Hidden Briefing",
		`href="` + base + `/entities/pc"`,
		`href="` + base + `/entities/item"`,
	} {
		if strings.Contains(body, unwanted) {
			t.Fatalf("public home leaked %q:\n%s", unwanted, body)
		}
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, base+"/entities/npc", nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("public npc index status = %d", rec.Code)
	}
	body = rec.Body.String()
	if !strings.Contains(body, `href="`+base+`/entities/`+intString(publicNPC.ID)+`">Mira Tannen</a>`) {
		t.Fatalf("public index missing public npc:\n%s", body)
	}
	for _, unwanted := range []string{`href="` + base + `/entities/` + intString(hiddenNPC.ID) + `"`, ">New</a>", "Archived"} {
		if strings.Contains(body, unwanted) {
			t.Fatalf("public index leaked %q:\n%s", unwanted, body)
		}
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, base+"/entities/"+intString(publicNPC.ID), nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("public entity status = %d", rec.Code)
	}
	body = rec.Body.String()
	for _, want := range []string{"Mira Tannen", "Public face", "Hidden Knife"} {
		if !strings.Contains(body, want) {
			t.Fatalf("public entity missing %q:\n%s", want, body)
		}
	}
	for _, unwanted := range []string{
		"Secret weakness",
		"Actions",
		"/edit",
		`href="` + base + `/entities/` + intString(hiddenNPC.ID) + `"`,
	} {
		if strings.Contains(body, unwanted) {
			t.Fatalf("public entity leaked %q:\n%s", unwanted, body)
		}
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, base+"/entities/"+intString(hiddenNPC.ID), nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("hidden public entity status = %d, want 404", rec.Code)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, base+"/entities/"+intString(publicNPC.ID)+"/edit", nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("public edit route status = %d, want 404", rec.Code)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, base+"/search?q=weakness", nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("public private search status = %d", rec.Code)
	}
	body = rec.Body.String()
	if strings.Contains(body, "Mira Tannen") || strings.Contains(body, "include_archived") {
		t.Fatalf("public search should hide DM-only content and archive toggle:\n%s", body)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, base+"/search?q=public", nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("public search status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `href="`+base+`/entities/`+intString(publicNPC.ID)+`">Mira Tannen</a>`) {
		t.Fatalf("public search missing public result:\n%s", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, base+"/settings", nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("public settings status = %d", rec.Code)
	}
	body = rec.Body.String()
	for _, want := range []string{
		`<h1>Settings</h1>`,
		`<h2>Appearance</h2>`,
		`data-theme-choice="dark"`,
		`data-theme-choice="light"`,
		`href="` + base + `/settings">Settings</a>`,
		`href="` + base + `">Home</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("public settings missing %q:\n%s", want, body)
		}
	}
	for _, unwanted := range []string{
		"Player Link",
		"Model Provider",
		"llm_base_url",
		"Generate new link",
		"share_url",
		"Sign out",
		"/settings/share-link/regenerate",
	} {
		if strings.Contains(body, unwanted) {
			t.Fatalf("public settings leaked %q:\n%s", unwanted, body)
		}
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/share/not-the-token", nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("invalid public token status = %d, want 404", rec.Code)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/share/not-the-token/settings", nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("invalid public settings token status = %d, want 404", rec.Code)
	}
}

func TestPublicShareRoutesUseTokenCampaignWhenInactive(t *testing.T) {
	ctx := context.Background()
	app, store, _ := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)
	firstCampaign, err := store.GetCampaign(ctx)
	if err != nil {
		t.Fatalf("get first campaign: %v", err)
	}
	publicContent, err := marshalEntityContent(map[string]string{
		"identity": "Visible from the first campaign.",
	}, map[string]any{
		"visibility": string(storage.VisibilityPublic),
	})
	if err != nil {
		t.Fatalf("marshal public content: %v", err)
	}
	firstNPC := createEntityWithContentForTest(t, ctx, store, storage.EntityTypeNPC, "First Public NPC", "alive", publicContent)

	if _, err := store.CreateCampaign(ctx, storage.CampaignInput{Name: "Second Campaign", Activate: true}); err != nil {
		t.Fatalf("create second campaign: %v", err)
	}
	active, err := store.GetCampaign(ctx)
	if err != nil {
		t.Fatalf("get active campaign: %v", err)
	}
	if active.ID == firstCampaign.ID {
		t.Fatal("second campaign did not become active")
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/share/"+firstCampaign.ShareToken+"/entities/"+intString(firstNPC.ID), nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("inactive campaign public detail status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "First Public NPC") {
		t.Fatalf("inactive campaign public detail missing entity:\n%s", rec.Body.String())
	}
}

func TestPublicBacklinksRespectFieldAndSectionVisibility(t *testing.T) {
	ctx := context.Background()
	app, store, _ := newTestApp(t, ctx)
	initialSession := createCampaignForTest(t, ctx, store)
	campaign, err := store.GetCampaign(ctx)
	if err != nil {
		t.Fatalf("get campaign: %v", err)
	}

	targetContent, err := marshalEntityContent(map[string]string{
		"identity": "Public target.",
	}, map[string]any{
		"visibility": string(storage.VisibilityPublic),
	})
	if err != nil {
		t.Fatalf("marshal target content: %v", err)
	}
	target := createEntityWithContentForTest(t, ctx, store, storage.EntityTypeNPC, "Pell Tannen", "alive", targetContent)

	publicSectionContent, err := marshalEntityContent(map[string]string{
		"identity": "Visible lead to [[Pell Tannen]].",
	}, map[string]any{
		"visibility": string(storage.VisibilityPublic),
	})
	if err != nil {
		t.Fatalf("marshal public section content: %v", err)
	}
	publicSectionSource := createEntityWithContentForTest(t, ctx, store, storage.EntityTypeLocation, "Bramwell Manor", "intact", publicSectionContent)

	publicFieldContent, err := marshalEntityContent(map[string]string{
		"identity": "A public faction.",
	}, map[string]any{
		"leader":     "[[Pell Tannen]]",
		"visibility": string(storage.VisibilityPublic),
	})
	if err != nil {
		t.Fatalf("marshal public field content: %v", err)
	}
	publicFieldSource := createEntityWithContentForTest(t, ctx, store, storage.EntityTypeFaction, "Lantern Guild", "active", publicFieldContent)

	hiddenSectionContent, err := marshalEntityContent(map[string]string{
		"identity": "A public-facing place.",
		"dm_notes": "Secret tie to [[Pell Tannen]].",
	}, map[string]any{
		"visibility": string(storage.VisibilityPublic),
	})
	if err != nil {
		t.Fatalf("marshal hidden section content: %v", err)
	}
	hiddenSectionSource := createEntityWithContentForTest(t, ctx, store, storage.EntityTypeLocation, "Sealed Cellar", "hidden", hiddenSectionContent)

	hiddenFieldContent, err := marshalEntityContent(map[string]string{
		"identity": "Another public faction.",
	}, map[string]any{
		"leader":     "[[Pell Tannen]]",
		"visibility": string(storage.VisibilityPublic),
	}, visibilityOverrides{
		Fields: map[string]string{
			"leader": string(storage.VisibilityDMOnly),
		},
	})
	if err != nil {
		t.Fatalf("marshal hidden field content: %v", err)
	}
	hiddenFieldSource := createEntityWithContentForTest(t, ctx, store, storage.EntityTypeFaction, "Veiled Compact", "active", hiddenFieldContent)

	hiddenEntityContent, err := marshalEntityContent(map[string]string{
		"identity": "Hidden source to [[Pell Tannen]].",
	}, map[string]any{
		"visibility": string(storage.VisibilityDMOnly),
	})
	if err != nil {
		t.Fatalf("marshal hidden entity content: %v", err)
	}
	hiddenEntitySource := createEntityWithContentForTest(t, ctx, store, storage.EntityTypeNPC, "Masked Patron", "alive", hiddenEntityContent)

	base := "/share/" + campaign.ShareToken
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, base+"/entities/"+intString(target.ID), nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("public target status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`<h2>References</h2>`,
		`href="` + base + `/entities/` + intString(publicSectionSource.ID) + `">Bramwell Manor</a>`,
		`href="` + base + `/entities/` + intString(publicFieldSource.ID) + `">Lantern Guild</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("public backlinks missing %q:\n%s", want, body)
		}
	}
	for _, unwanted := range []string{hiddenSectionSource.Name, hiddenFieldSource.Name, hiddenEntitySource.Name} {
		if strings.Contains(body, unwanted) {
			t.Fatalf("public backlinks leaked hidden source %q:\n%s", unwanted, body)
		}
	}

	revealedFieldContent, err := marshalEntityContent(map[string]string{
		"identity": "Another public faction.",
	}, map[string]any{
		"leader":     "[[Pell Tannen]]",
		"visibility": string(storage.VisibilityPublic),
	}, visibilityOverrides{
		Fields: map[string]string{
			"leader": string(storage.VisibilityPublic),
		},
	})
	if err != nil {
		t.Fatalf("marshal revealed field content: %v", err)
	}
	if _, err := store.UpdateEntity(ctx, hiddenFieldSource.ID, storage.EntityUpdateInput{
		Name:                hiddenFieldSource.Name,
		Status:              hiddenFieldSource.Status,
		Content:             revealedFieldContent,
		ModifiedInSessionID: initialSession.ID,
	}); err != nil {
		t.Fatalf("update hidden field source: %v", err)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, base+"/entities/"+intString(target.ID), nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("public target after field reveal status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `href="`+base+`/entities/`+intString(hiddenFieldSource.ID)+`">Veiled Compact</a>`) {
		t.Fatalf("public backlinks did not reflect revealed field visibility:\n%s", rec.Body.String())
	}
}

func TestPublicPreviewJSONRespectsFieldAndSectionVisibility(t *testing.T) {
	ctx := context.Background()
	app, store, _ := newTestApp(t, ctx)
	initialSession := createCampaignForTest(t, ctx, store)
	campaign, err := store.GetCampaign(ctx)
	if err != nil {
		t.Fatalf("get campaign: %v", err)
	}

	manorContent, err := marshalEntityContent(map[string]string{
		"identity": "Public manor.",
	}, map[string]any{
		"visibility": string(storage.VisibilityPublic),
	})
	if err != nil {
		t.Fatalf("marshal manor content: %v", err)
	}
	manor := createEntityWithContentForTest(t, ctx, store, storage.EntityTypeLocation, "Bramwell Manor", "intact", manorContent)

	secretVaultContent, err := marshalEntityContent(map[string]string{
		"identity": "Public vault.",
	}, map[string]any{
		"visibility": string(storage.VisibilityPublic),
	})
	if err != nil {
		t.Fatalf("marshal secret vault content: %v", err)
	}
	secretVault := createEntityWithContentForTest(t, ctx, store, storage.EntityTypeLocation, "Secret Vault", "hidden", secretVaultContent)

	compactContent, err := marshalEntityContent(map[string]string{
		"identity": "Public compact.",
	}, map[string]any{
		"visibility": string(storage.VisibilityPublic),
	})
	if err != nil {
		t.Fatalf("marshal compact content: %v", err)
	}
	compact := createEntityWithContentForTest(t, ctx, store, storage.EntityTypeFaction, "Veiled Compact", "active", compactContent)

	sourceContent, err := marshalEntityContent(map[string]string{
		"identity": "Seen at [[Bramwell Manor]].",
		"dm_notes": "Secret route to [[Secret Vault]].",
	}, map[string]any{
		"current_allegiance": "[[Veiled Compact]]",
		"visibility":         string(storage.VisibilityPublic),
	})
	if err != nil {
		t.Fatalf("marshal source content: %v", err)
	}
	source := createEntityWithContentForTest(t, ctx, store, storage.EntityTypeNPC, "Mira Tannen", "alive", sourceContent)

	indexLocationContent, err := marshalEntityContent(map[string]string{
		"identity": "Public index location.",
	}, map[string]any{
		"visibility": string(storage.VisibilityPublic),
	})
	if err != nil {
		t.Fatalf("marshal index location content: %v", err)
	}
	indexLocation := createEntityWithContentForTest(t, ctx, store, storage.EntityTypeLocation, "Index Cellar", "intact", indexLocationContent)

	indexSourceContent, err := marshalEntityContent(map[string]string{
		"identity": "Visible on the index.",
	}, map[string]any{
		"visibility": string(storage.VisibilityPublic),
	}, visibilityOverrides{
		Fields: map[string]string{
			"current_location": string(storage.VisibilityDMOnly),
		},
	})
	if err != nil {
		t.Fatalf("marshal index source content: %v", err)
	}
	indexSource := createEntityWithContentForTest(t, ctx, store, storage.EntityTypeNPC, "Index Scout", "alive", indexSourceContent)
	if _, err := store.UpdateEntity(ctx, indexSource.ID, storage.EntityUpdateInput{
		Name:                indexSource.Name,
		Status:              indexSource.Status,
		CurrentLocationID:   &indexLocation.ID,
		Content:             indexSource.Content,
		ModifiedInSessionID: initialSession.ID,
	}); err != nil {
		t.Fatalf("update index source location: %v", err)
	}

	base := "/share/" + campaign.ShareToken
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, base+"/entities/"+intString(source.ID), nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("public source detail status = %d", rec.Code)
	}
	body := rec.Body.String()
	previews := extractPreviewDataForTest(t, body)
	if _, ok := previews[intString(manor.ID)]; !ok {
		t.Fatalf("public detail preview JSON missing visible linked entity %d: %#v", manor.ID, previews)
	}
	for _, hiddenID := range []int64{secretVault.ID, compact.ID} {
		if _, ok := previews[intString(hiddenID)]; ok {
			t.Fatalf("public detail preview JSON leaked hidden-content entity %d: %#v", hiddenID, previews)
		}
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, base+"/entities/npc", nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("public npc index status = %d", rec.Code)
	}
	previews = extractPreviewDataForTest(t, rec.Body.String())
	if _, ok := previews[intString(indexSource.ID)]; !ok {
		t.Fatalf("public index preview JSON missing row entity %d: %#v", indexSource.ID, previews)
	}
	if _, ok := previews[intString(indexLocation.ID)]; ok {
		t.Fatalf("public index preview JSON leaked hidden current location %d: %#v", indexLocation.ID, previews)
	}
}

func TestPublicIndexesHideColumnsWithNoPlayerVisibleValues(t *testing.T) {
	ctx := context.Background()
	app, store, _ := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)
	campaign, err := store.GetCampaign(ctx)
	if err != nil {
		t.Fatalf("get campaign: %v", err)
	}

	npcContent, err := marshalEntityContent(map[string]string{
		"identity": "Public face.",
	}, map[string]any{
		"visibility": string(storage.VisibilityPublic),
	}, visibilityOverrides{
		Fields: map[string]string{
			"status":           string(storage.VisibilityDMOnly),
			"current_location": string(storage.VisibilityDMOnly),
		},
	})
	if err != nil {
		t.Fatalf("marshal npc content: %v", err)
	}
	npc := createEntityWithContentForTest(t, ctx, store, storage.EntityTypeNPC, "Mira Tannen", "alive", npcContent)

	sessionContent, err := marshalEntityContent(map[string]string{
		"identity":     "Arrival.",
		"player_recap": "The party met Mira.",
	}, map[string]any{
		"number":     1,
		"real_date":  "2026-05-20",
		"visibility": string(storage.VisibilityPublic),
	}, visibilityOverrides{
		Fields: map[string]string{
			"status":    string(storage.VisibilityDMOnly),
			"real_date": string(storage.VisibilityDMOnly),
		},
	})
	if err != nil {
		t.Fatalf("marshal session content: %v", err)
	}
	session := createEntityWithContentForTest(t, ctx, store, storage.EntityTypeSession, "Arrival", storage.SessionStatusCompleted, sessionContent)

	base := "/share/" + campaign.ShareToken
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, base, nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("public home status = %d", rec.Code)
	}
	body := rec.Body.String()
	recentIndex := strings.Index(body, "<h2>Recent Sessions</h2>")
	browseIndex := strings.Index(body, "<h2>Browse</h2>")
	if recentIndex == -1 || browseIndex == -1 || browseIndex <= recentIndex {
		t.Fatalf("public home missing expected sections:\n%s", body)
	}
	recentSection := body[recentIndex:browseIndex]
	for _, want := range []string{"Arrival", "<th>Name</th>"} {
		if !strings.Contains(recentSection, want) {
			t.Fatalf("recent sessions missing %q:\n%s", want, recentSection)
		}
	}
	for _, unwanted := range []string{"<th>Status</th>", "<th>Date</th>", "Completed", "May 20, 2026"} {
		if strings.Contains(recentSection, unwanted) {
			t.Fatalf("recent sessions leaked hidden column/value %q:\n%s", unwanted, recentSection)
		}
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, base+"/entities/npc", nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("public npc index status = %d", rec.Code)
	}
	body = rec.Body.String()
	for _, want := range []string{"Mira Tannen", "<th>Name</th>"} {
		if !strings.Contains(body, want) {
			t.Fatalf("public npc index missing %q:\n%s", want, body)
		}
	}
	for _, unwanted := range []string{"<th>Status</th>", "<th>Current Location</th>", "Alive"} {
		if strings.Contains(body, unwanted) {
			t.Fatalf("public npc index leaked hidden column/value %q:\n%s", unwanted, body)
		}
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, base+"/entities/"+intString(session.ID), nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("public session detail status = %d", rec.Code)
	}
	body = rec.Body.String()
	for _, want := range []string{"Arrival", "The party met Mira."} {
		if !strings.Contains(body, want) {
			t.Fatalf("public session detail missing %q:\n%s", want, body)
		}
	}
	for _, unwanted := range []string{`<span class="session-state-badge`, "<dt>Status</dt>", "<dd>Completed</dd>"} {
		if strings.Contains(body, unwanted) {
			t.Fatalf("public session detail leaked hidden status %q:\n%s", unwanted, body)
		}
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, base+"/search?q=party", nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("public session search status = %d", rec.Code)
	}
	body = rec.Body.String()
	if !strings.Contains(body, `href="`+base+`/entities/`+intString(session.ID)+`">Arrival</a>`) {
		t.Fatalf("public search missing session result:\n%s", body)
	}
	if strings.Contains(body, `<span> / Completed</span>`) {
		t.Fatalf("public search leaked hidden session status:\n%s", body)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, base+"/search?q=public", nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("public npc search status = %d", rec.Code)
	}
	body = rec.Body.String()
	if !strings.Contains(body, `href="`+base+`/entities/`+intString(npc.ID)+`">Mira Tannen</a>`) {
		t.Fatalf("public search missing npc result:\n%s", body)
	}
	if strings.Contains(body, `<span> / Alive</span>`) {
		t.Fatalf("public search leaked hidden npc status:\n%s", body)
	}
}

func TestRenderSearchSnippetStripsWikilinkMarkup(t *testing.T) {
	got := renderSearchSnippet(`Found near [[House Veshren|the __THREADKEEP_SEARCH_HIGHLIGHT_START__house__THREADKEEP_SEARCH_HIGHLIGHT_END__]] and [[Veshren Manor]].`)
	for _, unwanted := range []string{"[[", "]]", "House Veshren|"} {
		if strings.Contains(got, unwanted) {
			t.Fatalf("snippet contains wikilink markup %q: %s", unwanted, got)
		}
	}
	for _, want := range []string{"the <mark>house</mark>", "Veshren Manor"} {
		if !strings.Contains(got, want) {
			t.Fatalf("snippet missing %q: %s", want, got)
		}
	}

	for _, snippet := range []string{
		`Lyra walked back into the story. [[Mira...`,
		`Found near House Veshren]] and the docks.`,
		`Found near [[House Veshren|the manor...`,
		`...House Veshren|the manor]] and the docks.`,
	} {
		got = renderSearchSnippet(snippet)
		for _, unwanted := range []string{"[[", "]]", "House Veshren|"} {
			if strings.Contains(got, unwanted) {
				t.Fatalf("partial snippet contains wikilink markup %q: %s", unwanted, got)
			}
		}
	}
}

func TestEntityDetailRendersFieldLinksAndFormattedDates(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)

	lyra := createEntityForTest(t, ctx, store, storage.EntityTypePC, "Lyra", "active")
	itemContent, err := marshalEntityContent(map[string]string{
		"identity": "A ledger.",
	}, map[string]any{
		"current_custodian": "[[Lyra]]",
		"significance":      "medium",
	})
	if err != nil {
		t.Fatalf("marshal item content: %v", err)
	}
	item := createEntityWithContentForTest(t, ctx, store, storage.EntityTypeItem, "Old Harbor Ledger", "in_use", itemContent)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/entities/"+intString(item.ID), nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("item detail status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"Current Custodian",
		`href="/entities/` + intString(lyra.ID) + `">Lyra</a>`,
		"Medium",
		`class="section fields-section"`,
		`<dl class="field-list">`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("item detail body missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, `field-table`) {
		t.Fatalf("item detail body still contains table-styled fields:\n%s", body)
	}
	if strings.Contains(body, `<h2>Fields</h2>`) {
		t.Fatalf("item detail body still contains fields heading:\n%s", body)
	}

	sessionContent, err := marshalEntityContent(map[string]string{
		"identity":          "Session 1.",
		"summary":           "The party arrived.",
		"player_recap":      "Previously, the party arrived.",
		"key_events":        "Arrival.",
		"participants":      "Lyra",
		"affected_entities": "Lyra",
	}, map[string]any{
		"number":        1,
		"real_date":     "2026-01-10T00:00:00Z",
		"in_world_date": "Early autumn",
	})
	if err != nil {
		t.Fatalf("marshal session content: %v", err)
	}
	session := createEntityWithContentForTest(t, ctx, store, storage.EntityTypeSession, "Arrival", "", sessionContent)

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/entities/"+intString(session.ID), nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("session detail status = %d", rec.Code)
	}
	body = rec.Body.String()
	if !strings.Contains(body, "January 10, 2026") {
		t.Fatalf("session detail body missing formatted date:\n%s", body)
	}
	if strings.Contains(body, "2026-01-10T00:00:00Z") {
		t.Fatalf("session detail body still contains raw RFC3339 date:\n%s", body)
	}
}

func TestHTMXWorkspaceShellAndStaticAsset(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("wiki status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`<script src="/static/htmx.min.js" defer></script>`,
		`<html lang="en" data-theme="dark">`,
		`hx-boost="true"`,
		`hx-target="#app-shell"`,
		`hx-select="#app-shell"`,
		`<div id="app-shell">`,
		`<main id="workspace">`,
		`threadkeep.theme`,
		`data-theme-choice`,
		`data-submitting`,
		`data-submitter-copy`,
		`data-submit-lock-disabled`,
		`htmx:responseError`,
		`<div class="header-primary">`,
		`<nav class="header-nav" aria-label="Primary">`,
		`<div class="header-actions">`,
		`class="header-search"`,
		`<details class="new-menu">`,
		`<summary>Browse</summary>`,
		`href="/">Home</a>`,
		`href="/settings">Settings</a>`,
		`href="/entities/lore_concept"`,
		`<h2>Browse</h2>`,
		`<nav class="browse-list"`,
		`<div class="browse-row">`,
		`href="/entities/npc">NPC</a>`,
		`<h2>Active Threads</h2>`,
		`.home-index-table td {`,
		`.home-index-table tbody td {`,
		`<h2>Recent Activity</h2>`,
		`:root[data-theme="dark"]`,
		`.table tr:last-child th, .table tr:last-child td { border-bottom: 0; }`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("wiki body missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, `<h2>Create</h2>`) {
		t.Fatalf("wiki body still contains create sidebar:\n%s", body)
	}
	if strings.Contains(body, `data-theme-toggle`) || strings.Contains(body, `<summary>New</summary>`) || strings.Contains(body, `href="/">Wiki</a>`) {
		t.Fatalf("wiki body still contains old header controls:\n%s", body)
	}
	if strings.Contains(body, `<h2>Entity Counts</h2>`) {
		t.Fatalf("wiki body still contains old entity counts heading:\n%s", body)
	}
	if strings.Contains(body, `class="stat-grid"`) || strings.Contains(body, `class="stat"`) {
		t.Fatalf("wiki body still contains count tiles:\n%s", body)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/static/htmx.min.js", nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("static htmx status = %d", rec.Code)
	}
	if !strings.Contains(rec.Header().Get("Content-Type"), "application/javascript") {
		t.Fatalf("static htmx content-type = %q", rec.Header().Get("Content-Type"))
	}
	if rec.Body.Len() == 0 {
		t.Fatal("static htmx body is empty")
	}
}

func TestSettingsPageRendersThemeControls(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/settings", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("settings status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`<h1>Settings</h1>`,
		`<h2>Appearance</h2>`,
		`data-theme-choice="dark"`,
		`data-theme-choice="light"`,
		`theme !== "dark" && theme !== "light"`,
		`theme = "dark"`,
		`.settings-page .page-head`,
		`.copy-row + .actions`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("settings body missing %q:\n%s", want, body)
		}
	}
}

func TestAuthHeaderVisibilityUsesSwappedShell(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/login", nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("login status = %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `<div id="app-shell">`) {
		t.Fatalf("login body missing app shell:\n%s", body)
	}
	if strings.Contains(body, "Sign out") {
		t.Fatalf("logged-out header exposed authenticated navigation:\n%s", body)
	}
	if strings.Contains(body, `data-theme-toggle`) || strings.Contains(body, `href="/settings"`) {
		t.Fatalf("logged-out header exposed removed or authenticated controls:\n%s", body)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(manager.LoginCookie())
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("wiki status = %d", rec.Code)
	}
	body = rec.Body.String()
	for _, want := range []string{`<div id="app-shell">`, `href="/"`, "Sign out"} {
		if !strings.Contains(body, want) {
			t.Fatalf("authenticated wiki body missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "data-theme-toggle") {
		t.Fatalf("authenticated header still contains removed theme toggle:\n%s", body)
	}
}

func TestLoginFlow(t *testing.T) {
	ctx := context.Background()
	app, store, _ := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("unauthenticated / status = %d", rec.Code)
	}
	if got := rec.Header().Get("Location"); got != "/login?next=%2F" {
		t.Fatalf("unauthenticated redirect = %q", got)
	}

	badForm := url.Values{
		"username": {"keeper"},
		"password": {"wrong"},
		"next":     {"/"},
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(badForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad login status = %d", rec.Code)
	}

	goodForm := url.Values{
		"username": {"keeper"},
		"password": {"secret"},
		"next":     {"/"},
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(goodForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("good login = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if len(rec.Result().Cookies()) == 0 {
		t.Fatal("good login did not set a cookie")
	}
}

func newTestApp(t *testing.T, ctx context.Context) (*http.ServeMux, storage.Backend, *authpkg.Manager) {
	t.Helper()
	effective, err := schemapkg.LoadDefault()
	if err != nil {
		t.Fatalf("load schema: %v", err)
	}
	dir := t.TempDir()
	store, err := storage.OpenSQLiteWithSchema(ctx, dir+"/threadkeep.db", effective)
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
	mux := http.NewServeMux()
	manager, err := authpkg.NewManager(config.AuthConfig{
		Username:        "keeper",
		Password:        "secret",
		CookieSecret:    "test-cookie-secret",
		CookieName:      "tk_test",
		SessionTTLHours: 24,
	})
	if err != nil {
		t.Fatalf("new auth manager: %v", err)
	}
	uploads := uploadstore.New(dir + "/uploads")
	New(store, effective, manager, uploads, storage.LLMSettings{
		Provider: storage.LLMProviderOpenAICompatible,
	}).RegisterRoutes(mux)
	return mux, store, manager
}

func createCampaignForTest(t *testing.T, ctx context.Context, store storage.Backend) storage.Entity {
	t.Helper()
	if _, err := store.CreateCampaign(ctx, storage.CampaignInput{
		Name:          "Test Campaign",
		System:        "D&D 5e",
		SchemaVersion: 1,
	}); err != nil {
		t.Fatalf("create campaign: %v", err)
	}
	sessions, err := store.ListEntities(ctx, storage.EntityFilter{Type: storage.EntityTypeSession, IncludeArchived: true})
	if err != nil {
		t.Fatalf("list initial sessions: %v", err)
	}
	for _, session := range sessions {
		if session.Name == "Campaign created" {
			return session
		}
	}
	t.Fatal("campaign created session was not found")
	return storage.Entity{}
}

func createEntityForTest(t *testing.T, ctx context.Context, store storage.Backend, entityType storage.EntityType, name string, status string) storage.Entity {
	t.Helper()
	return createEntityForTestWithSections(t, ctx, store, entityType, name, status, map[string]string{"identity": name})
}

func createEntityForTestWithSections(t *testing.T, ctx context.Context, store storage.Backend, entityType storage.EntityType, name string, status string, sections map[string]string) storage.Entity {
	t.Helper()
	content, err := marshalEntityContent(sections, nil)
	if err != nil {
		t.Fatalf("marshal entity content: %v", err)
	}
	return createEntityWithContentForTest(t, ctx, store, entityType, name, status, content)
}

func createEntityWithContentForTest(t *testing.T, ctx context.Context, store storage.Backend, entityType storage.EntityType, name string, status string, content []byte) storage.Entity {
	t.Helper()
	input := storage.EntityInput{
		Type:    entityType,
		Name:    name,
		Content: content,
	}
	if entityType != storage.EntityTypeSession {
		sessions, err := store.ListEntities(ctx, storage.EntityFilter{Type: storage.EntityTypeSession, IncludeArchived: true})
		if err != nil {
			t.Fatalf("list sessions: %v", err)
		}
		if len(sessions) == 0 {
			t.Fatal("no sessions available for provenance")
		}
		input.CreatedInSessionID = sessions[0].ID
		input.Status = &status
	} else if status != "" {
		input.Status = &status
	}
	created, err := store.CreateEntity(ctx, input)
	if err != nil {
		t.Fatalf("create %s %q: %v", entityType, name, err)
	}
	return created
}

func createSessionForTest(t *testing.T, ctx context.Context, store storage.Backend, name string, number int, realDate string) storage.Entity {
	t.Helper()
	content, err := marshalEntityContent(map[string]string{
		"identity":     name,
		"summary":      name,
		"player_recap": name,
	}, map[string]any{
		"number":    number,
		"real_date": realDate,
	})
	if err != nil {
		t.Fatalf("marshal session content: %v", err)
	}
	created, err := store.CreateEntity(ctx, storage.EntityInput{
		Type:    storage.EntityTypeSession,
		Name:    name,
		Status:  strPtr(storage.SessionStatusCompleted),
		Content: content,
	})
	if err != nil {
		t.Fatalf("create session %q: %v", name, err)
	}
	return created
}

func assertAppearsInOrder(t *testing.T, body string, values ...string) {
	t.Helper()
	last := -1
	for _, value := range values {
		index := strings.Index(body, value)
		if index == -1 {
			t.Fatalf("body missing %q:\n%s", value, body)
		}
		if index < last {
			t.Fatalf("%q appeared before previous marker in body:\n%s", value, body)
		}
		last = index
	}
}

func checkboxChecked(body string, name string) bool {
	start := strings.Index(body, `name="`+name+`"`)
	if start == -1 {
		return false
	}
	end := strings.Index(body[start:], ">")
	if end == -1 {
		return false
	}
	return strings.Contains(body[start:start+end], "checked")
}

func strPtr(value string) *string {
	return &value
}
