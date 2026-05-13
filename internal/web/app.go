package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	authpkg "github.com/threadkeep/threadkeep/internal/auth"
	schemapkg "github.com/threadkeep/threadkeep/internal/schema"
	"github.com/threadkeep/threadkeep/internal/storage"
	"github.com/threadkeep/threadkeep/internal/uploadstore"
)

type App struct {
	store   storage.Backend
	schema  schemapkg.Schema
	auth    *authpkg.Manager
	uploads *uploadstore.Store
}

func New(store storage.Backend, effective schemapkg.Schema, authManager *authpkg.Manager, uploads *uploadstore.Store) *App {
	return &App{store: store, schema: effective, auth: authManager, uploads: uploads}
}

func (a *App) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /static/htmx.min.js", a.handleHTMX)
	mux.HandleFunc("GET /login", a.handleLoginForm)
	mux.HandleFunc("POST /login", a.handleLogin)
	mux.HandleFunc("POST /logout", a.withAuth(a.handleLogout))
	mux.HandleFunc("GET /", a.withAuth(a.handleHome))
	mux.HandleFunc("POST /onboarding", a.withAuth(a.handleCreateCampaign))
	mux.HandleFunc("GET /wiki", a.withAuth(a.handleWiki))
	mux.HandleFunc("GET /search", a.withAuth(a.handleSearch))
	mux.HandleFunc("GET /settings", a.withAuth(a.handleSettings))
	mux.HandleFunc("GET /campaign/edit", a.withAuth(a.handleEditCampaign))
	mux.HandleFunc("POST /campaign", a.withAuth(a.handleUpdateCampaign))
	mux.HandleFunc("POST /campaign/image", a.withAuth(a.handleUploadCampaignImage))
	mux.HandleFunc("POST /campaign/image/delete", a.withAuth(a.handleRemoveCampaignImage))
	mux.HandleFunc("GET /entities/{type}/new", a.withAuth(a.handleNewEntity))
	mux.HandleFunc("POST /entities/{type}/new", a.withAuth(a.handleCreateEntity))
	mux.HandleFunc("GET /entities/{id}", a.withAuth(a.handleEntityDetail))
	mux.HandleFunc("GET /entities/{id}/edit", a.withAuth(a.handleEditEntity))
	mux.HandleFunc("POST /entities/{id}", a.withAuth(a.handleUpdateEntity))
	mux.HandleFunc("POST /entities/{id}/retire", a.withAuth(a.handleRetireEntity))
	mux.HandleFunc("POST /entities/{id}/restore", a.withAuth(a.handleRestoreEntity))
	mux.HandleFunc("POST /entities/{id}/image", a.withAuth(a.handleUploadEntityImage))
	mux.HandleFunc("POST /entities/{id}/image/delete", a.withAuth(a.handleRemoveEntityImage))
	mux.HandleFunc("GET /uploads/{filename}", a.withAuth(a.handleServeUpload))
}

func (a *App) handleLoginForm(w http.ResponseWriter, r *http.Request) {
	if a.auth != nil && a.auth.IsAuthenticated(r) {
		http.Redirect(w, r, safeNext(r.URL.Query().Get("next")), http.StatusSeeOther)
		return
	}
	a.render(w, r, LoginPage(LoginPageData{
		PageData: PageData{Title: "Sign In"},
		Next:     safeNext(r.URL.Query().Get("next")),
	}))
}

func (a *App) handleLogin(w http.ResponseWriter, r *http.Request) {
	if a.auth == nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	if err := r.ParseForm(); err != nil {
		a.badRequest(w, err)
		return
	}
	next := safeNext(r.FormValue("next"))
	username := strings.TrimSpace(r.FormValue("username"))
	if !a.auth.Authenticate(username, r.FormValue("password")) {
		a.renderStatus(w, r, http.StatusUnauthorized, LoginPage(LoginPageData{
			PageData: PageData{Title: "Sign In"},
			Next:     next,
			Username: username,
			Error:    "Invalid username or password.",
		}))
		return
	}
	http.SetCookie(w, a.auth.LoginCookie())
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (a *App) handleLogout(w http.ResponseWriter, r *http.Request) {
	if a.auth != nil {
		http.SetCookie(w, a.auth.LogoutCookie())
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (a *App) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a.auth == nil || a.auth.IsAuthenticated(r) {
			next(w, r)
			return
		}
		loginURL := "/login"
		if r.URL.RequestURI() != "" {
			loginURL += "?next=" + url.QueryEscape(r.URL.RequestURI())
		}
		http.Redirect(w, r, loginURL, http.StatusSeeOther)
	}
}

func (a *App) handleHome(w http.ResponseWriter, r *http.Request) {
	_, err := a.store.GetCampaign(r.Context())
	if err == nil {
		http.Redirect(w, r, "/wiki", http.StatusSeeOther)
		return
	}
	if !errors.Is(err, storage.ErrNotFound) {
		a.serverError(w, err)
		return
	}
	a.render(w, r, OnboardingPage(OnboardingPageData{
		PageData: PageData{Title: "Create Campaign"},
		Values: OnboardingValues{
			PCs: "Bjorn\nKaelin\nVoss\nLyra",
		},
	}))
}

func (a *App) handleCreateCampaign(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		a.badRequest(w, err)
		return
	}
	values := OnboardingValues{
		Name:    strings.TrimSpace(r.FormValue("name")),
		System:  strings.TrimSpace(r.FormValue("system")),
		Premise: strings.TrimSpace(r.FormValue("premise")),
		PCs:     strings.TrimSpace(r.FormValue("pcs")),
	}
	if values.Name == "" {
		a.render(w, r, OnboardingPage(OnboardingPageData{
			PageData: PageData{Title: "Create Campaign"},
			Values:   values,
			Error:    "Campaign name is required.",
		}))
		return
	}

	pcNames := parseLines(values.PCs)
	err := a.store.WithTx(r.Context(), func(tx storage.Tx) error {
		if _, err := tx.CreateCampaign(r.Context(), storage.CampaignInput{
			Name:          values.Name,
			System:        values.System,
			Premise:       values.Premise,
			SchemaVersion: a.schema.Version,
		}); err != nil {
			return err
		}
		session, err := initialCampaignSession(r.Context(), tx)
		if err != nil {
			return err
		}
		for _, pcName := range pcNames {
			if err := createInitialPC(r.Context(), tx, session.ID, pcName); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		a.render(w, r, OnboardingPage(OnboardingPageData{
			PageData: PageData{Title: "Create Campaign"},
			Values:   values,
			Error:    userFacingError(err),
		}))
		return
	}
	http.Redirect(w, r, "/wiki", http.StatusSeeOther)
}

func (a *App) handleWiki(w http.ResponseWriter, r *http.Request) {
	campaign, ok := a.requireCampaign(w, r)
	if !ok {
		return
	}
	entities, err := a.store.ListEntities(r.Context(), storage.EntityFilter{})
	if err != nil {
		a.serverError(w, err)
		return
	}
	latestActivity, err := a.latestEntityActivity(r.Context(), entities)
	if err != nil {
		a.serverError(w, err)
		return
	}
	images, err := a.loadEntityImageHashes(r.Context())
	if err != nil {
		a.serverError(w, err)
		return
	}
	activeThreads := activePlotThreads(entities, latestActivity, 7)
	threadColumns := a.indexColumnsFor(storage.EntityTypePlotThread)
	sessionColumns := a.indexColumnsFor(storage.EntityTypeSession)
	data := WikiPageData{
		PageData:             a.pageData(campaign.Name),
		Campaign:             campaign,
		PremiseHTML:          renderMarkdown(campaign.Premise, newLinkIndex(entities)),
		BannerURL:            displayImageURL(campaign.ImageHash),
		Counts:               a.entityCounts(entities),
		ActiveThreadColumns:  threadColumns,
		ActiveThreads:        a.indexRowsFor(storage.EntityTypePlotThread, threadColumns, activeThreads, entities, images),
		RecentSessionColumns: sessionColumns,
		RecentSessions:       a.indexRowsFor(storage.EntityTypeSession, sessionColumns, recentSessions(entities, 5), entities, images),
		RecentActivity:       recentActivityItems(entities, latestActivity, 5),
	}
	a.render(w, r, WikiPage(data))
}

func (a *App) handleSearch(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireCampaign(w, r); !ok {
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	results, err := a.store.SearchEntities(r.Context(), storage.SearchInput{Query: query})
	if err != nil {
		a.serverError(w, err)
		return
	}
	images, err := a.loadEntityImageHashes(r.Context())
	if err != nil {
		a.serverError(w, err)
		return
	}
	page := a.pageData("Search")
	page.SearchQuery = query
	a.render(w, r, SearchPage(SearchPageData{
		PageData: page,
		Query:    query,
		Searched: query != "",
		Results:  a.searchResultViews(results, images),
	}))
}

func (a *App) handleSettings(w http.ResponseWriter, r *http.Request) {
	a.render(w, r, SettingsPage(a.pageData("Settings")))
}

func (a *App) loadEntityImageHashes(ctx context.Context) (map[int64]string, error) {
	attachments, err := a.store.ListAttachments(ctx, storage.AttachmentFilter{Kind: storage.AttachmentKindPrimaryImage})
	if err != nil {
		return nil, err
	}
	out := make(map[int64]string, len(attachments))
	for _, attachment := range attachments {
		out[attachment.EntityID] = attachment.Hash
	}
	return out, nil
}

func (a *App) handleEditCampaign(w http.ResponseWriter, r *http.Request) {
	campaign, ok := a.requireCampaign(w, r)
	if !ok {
		return
	}
	a.render(w, r, CampaignFormPage(CampaignFormPageData{
		PageData: a.pageData("Edit Campaign"),
		Values: CampaignFormValues{
			Name:    campaign.Name,
			System:  campaign.System,
			Premise: campaign.Premise,
		},
		ImageURL: displayImageURL(campaign.ImageHash),
	}))
}

func (a *App) handleUpdateCampaign(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireCampaign(w, r); !ok {
		return
	}
	if err := parseEntityMultipartForm(r); err != nil {
		a.badRequest(w, err)
		return
	}
	values := CampaignFormValues{
		Name:    strings.TrimSpace(r.FormValue("name")),
		System:  strings.TrimSpace(r.FormValue("system")),
		Premise: strings.TrimSpace(r.FormValue("premise")),
	}
	renderFormError := func(message string, imageURL string) {
		a.render(w, r, CampaignFormPage(CampaignFormPageData{
			PageData: a.pageData("Edit Campaign"),
			Values:   values,
			ImageURL: imageURL,
			Error:    message,
		}))
	}
	if values.Name == "" {
		currentHash := ""
		if existing, err := a.store.GetCampaign(r.Context()); err == nil {
			currentHash = existing.ImageHash
		}
		renderFormError("Campaign name is required.", displayImageURL(currentHash))
		return
	}
	image, removeImage, err := readFormImage(r)
	if err != nil {
		currentHash := ""
		if existing, err := a.store.GetCampaign(r.Context()); err == nil {
			currentHash = existing.ImageHash
		}
		renderFormError(userFacingError(err), displayImageURL(currentHash))
		return
	}
	if image != nil && a.uploads != nil {
		if err := a.uploads.SaveImage(*image); err != nil {
			a.serverError(w, err)
			return
		}
	}
	if _, err := a.store.UpdateCampaign(r.Context(), storage.CampaignUpdateInput{
		Name:    values.Name,
		System:  values.System,
		Premise: values.Premise,
	}); err != nil {
		if image != nil {
			a.bestEffortRemove(image.Hash)
		}
		renderFormError(userFacingError(err), displayImageURL(""))
		return
	}
	var prevHash string
	switch {
	case image != nil:
		prevHash, err = a.store.SetCampaignImage(r.Context(), image.Hash)
		if err != nil {
			a.bestEffortRemove(image.Hash)
			a.serverError(w, err)
			return
		}
	case removeImage:
		prevHash, err = a.store.SetCampaignImage(r.Context(), "")
		if err != nil {
			a.serverError(w, err)
			return
		}
	}
	a.cleanupOrphanHash(r.Context(), prevHash)
	http.Redirect(w, r, "/wiki", http.StatusSeeOther)
}

func (a *App) handleNewEntity(w http.ResponseWriter, r *http.Request) {
	campaign, ok := a.requireCampaign(w, r)
	if !ok {
		return
	}
	entityType, ok := a.entityTypeFromPath(w, r)
	if !ok {
		return
	}
	data, err := a.entityFormData(r.Context(), campaign, entityType, nil, "/entities/"+string(entityType)+"/new", "Create "+a.entityTypeName(entityType))
	if err != nil {
		a.serverError(w, err)
		return
	}
	data.PageData = a.pageData("New " + a.entityTypeName(entityType))
	data.IsNew = true
	a.render(w, r, EntityFormPage(data))
}

func (a *App) handleCreateEntity(w http.ResponseWriter, r *http.Request) {
	campaign, ok := a.requireCampaign(w, r)
	if !ok {
		return
	}
	entityType, ok := a.entityTypeFromPath(w, r)
	if !ok {
		return
	}
	input, err := a.parseEntityForm(r, entityType, nil)
	if err != nil {
		a.renderEntityFormError(w, r, campaign, entityType, nil, "/entities/"+string(entityType)+"/new", "Create "+a.entityTypeName(entityType), "New "+a.entityTypeName(entityType), err)
		return
	}
	image, _, err := readFormImage(r)
	if err != nil {
		a.renderEntityFormError(w, r, campaign, entityType, nil, "/entities/"+string(entityType)+"/new", "Create "+a.entityTypeName(entityType), "New "+a.entityTypeName(entityType), err)
		return
	}
	content, err := marshalEntityContent(input.Sections, input.StructuredFields)
	if err != nil {
		a.serverError(w, err)
		return
	}
	if image != nil && a.uploads != nil {
		if err := a.uploads.SaveImage(*image); err != nil {
			a.serverError(w, err)
			return
		}
	}
	var created storage.Entity
	err = a.store.WithTx(r.Context(), func(tx storage.Tx) error {
		entityInput := storage.EntityInput{
			Type:              entityType,
			Name:              input.Name,
			NameKnown:         &input.NameKnown,
			Status:            input.Status,
			CurrentLocationID: input.CurrentLocationID,
			ParentID:          input.ParentID,
			Content:           content,
		}
		var imageSession storage.Entity
		if entityType != storage.EntityTypeSession {
			session, err := createManualSession(r.Context(), tx, "Created "+input.Name, "Created "+a.entityTypeName(entityType)+" "+input.Name)
			if err != nil {
				return err
			}
			entityInput.CreatedInSessionID = session.ID
			imageSession = session
		}
		entity, err := tx.CreateEntity(r.Context(), entityInput)
		if err != nil {
			return err
		}
		created = entity
		if image != nil {
			if imageSession.ID == 0 {
				imageSession = entity
			}
			if _, _, err := tx.AttachEntityImage(r.Context(), entity.ID, imageSession.ID, storage.AttachmentInput{
				Hash:        image.Hash,
				ContentType: image.ContentType,
				SizeBytes:   int64(len(image.DisplayBytes)),
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		if image != nil {
			a.bestEffortRemove(image.Hash)
		}
		a.renderEntityFormError(w, r, campaign, entityType, nil, "/entities/"+string(entityType)+"/new", "Create "+a.entityTypeName(entityType), "New "+a.entityTypeName(entityType), err)
		return
	}
	http.Redirect(w, r, "/entities/"+strconv.FormatInt(created.ID, 10), http.StatusSeeOther)
}

func (a *App) handleEntityDetail(w http.ResponseWriter, r *http.Request) {
	if _, err := strconv.ParseInt(r.PathValue("id"), 10, 64); err != nil {
		a.handleEntityTypeIndex(w, r)
		return
	}
	campaign, ok := a.requireCampaign(w, r)
	if !ok {
		return
	}
	entity, ok := a.loadEntityFromPath(w, r)
	if !ok {
		return
	}
	allEntities, err := a.store.ListEntities(r.Context(), storage.EntityFilter{IncludeArchived: true})
	if err != nil {
		a.serverError(w, err)
		return
	}
	backlinks, err := a.store.ListBacklinks(r.Context(), storage.BacklinkFilter{TargetEntityID: entity.ID})
	if err != nil {
		a.serverError(w, err)
		return
	}
	def := a.schema.EntityTypes[string(entity.Type)]
	data := EntityDetailPageData{
		PageData:         a.pageData(entity.Name),
		Campaign:         campaign,
		Entity:           entity,
		Type:             string(entity.Type),
		TypeName:         a.entityTypeName(entity.Type),
		Fields:           fieldViews(def, entity, allEntities),
		Sections:         sectionViews(def, entity, allEntities),
		BacklinkGroups:   a.backlinkGroups(backlinks),
		ImageURL:         displayImageURL(a.entityImageHash(r.Context(), entity.ID)),
		Archived:         entity.ArchivedAt != nil,
		CanEdit:          true,
		CanRetireRestore: entity.Type != storage.EntityTypeSession,
	}
	a.render(w, r, EntityDetailPage(data))
}

func (a *App) entityImageHash(ctx context.Context, entityID int64) string {
	attachment, err := a.store.GetEntityImage(ctx, entityID)
	if err != nil {
		return ""
	}
	return attachment.Hash
}

func (a *App) handleEntityTypeIndex(w http.ResponseWriter, r *http.Request) {
	campaign, ok := a.requireCampaign(w, r)
	if !ok {
		return
	}
	entityType, ok := a.entityTypeFromID(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	allEntities, err := a.store.ListEntities(r.Context(), storage.EntityFilter{IncludeArchived: true})
	if err != nil {
		a.serverError(w, err)
		return
	}
	images, err := a.loadEntityImageHashes(r.Context())
	if err != nil {
		a.serverError(w, err)
		return
	}
	entities := indexEntitiesByType(allEntities, entityType, false)
	retired := indexEntitiesByType(allEntities, entityType, true)
	label := a.entityTypeName(entityType)
	plural := pluralEntityTypeName(label)
	columns := a.indexColumnsFor(entityType)
	a.render(w, r, EntityIndexPage(EntityIndexPageData{
		PageData:   a.pageData(plural),
		Campaign:   campaign,
		TypeID:     string(entityType),
		TypeName:   label,
		PluralName: plural,
		CountLabel: entityCountLabel(len(entities), label, plural),
		Columns:    columns,
		Rows:       a.indexRowsFor(entityType, columns, entities, allEntities, images),
		Retired:    a.indexRowsFor(entityType, columns, retired, allEntities, images),
	}))
}

func (a *App) handleEditEntity(w http.ResponseWriter, r *http.Request) {
	campaign, ok := a.requireCampaign(w, r)
	if !ok {
		return
	}
	entity, ok := a.loadEntityFromPath(w, r)
	if !ok {
		return
	}
	data, err := a.entityFormData(r.Context(), campaign, entity.Type, &entity, "/entities/"+strconv.FormatInt(entity.ID, 10), "Save "+a.entityTypeName(entity.Type))
	if err != nil {
		a.serverError(w, err)
		return
	}
	data.PageData = a.pageData("Edit " + entity.Name)
	a.render(w, r, EntityFormPage(data))
}

func (a *App) handleUpdateEntity(w http.ResponseWriter, r *http.Request) {
	campaign, ok := a.requireCampaign(w, r)
	if !ok {
		return
	}
	entity, ok := a.loadEntityFromPath(w, r)
	if !ok {
		return
	}
	input, err := a.parseEntityForm(r, entity.Type, &entity)
	if err != nil {
		a.renderEntityFormError(w, r, campaign, entity.Type, &entity, "/entities/"+strconv.FormatInt(entity.ID, 10), "Save "+a.entityTypeName(entity.Type), "Edit "+entity.Name, err)
		return
	}
	image, removeImage, err := readFormImage(r)
	if err != nil {
		a.renderEntityFormError(w, r, campaign, entity.Type, &entity, "/entities/"+strconv.FormatInt(entity.ID, 10), "Save "+a.entityTypeName(entity.Type), "Edit "+entity.Name, err)
		return
	}
	content, err := marshalEntityContent(input.Sections, input.StructuredFields)
	if err != nil {
		a.serverError(w, err)
		return
	}
	if image != nil && a.uploads != nil {
		if err := a.uploads.SaveImage(*image); err != nil {
			a.serverError(w, err)
			return
		}
	}
	var prevHash string
	err = a.store.WithTx(r.Context(), func(tx storage.Tx) error {
		session, err := createManualSession(r.Context(), tx, "Edited "+input.Name, "Edited "+a.entityTypeName(entity.Type)+" "+input.Name)
		if err != nil {
			return err
		}
		if _, err := tx.UpdateEntity(r.Context(), entity.ID, storage.EntityUpdateInput{
			Name:                input.Name,
			NameKnown:           input.NameKnown,
			Status:              input.Status,
			CurrentLocationID:   input.CurrentLocationID,
			ParentID:            input.ParentID,
			Content:             content,
			ModifiedInSessionID: session.ID,
		}); err != nil {
			return err
		}
		switch {
		case image != nil:
			_, prev, err := tx.AttachEntityImage(r.Context(), entity.ID, session.ID, storage.AttachmentInput{
				Hash:        image.Hash,
				ContentType: image.ContentType,
				SizeBytes:   int64(len(image.DisplayBytes)),
			})
			if err != nil {
				return err
			}
			prevHash = prev
		case removeImage:
			prev, err := tx.RemoveEntityImage(r.Context(), entity.ID, session.ID)
			if err != nil && !errors.Is(err, storage.ErrNotFound) {
				return err
			}
			prevHash = prev
		}
		return nil
	})
	if err != nil {
		if image != nil {
			a.bestEffortRemove(image.Hash)
		}
		a.renderEntityFormError(w, r, campaign, entity.Type, &entity, "/entities/"+strconv.FormatInt(entity.ID, 10), "Save "+a.entityTypeName(entity.Type), "Edit "+entity.Name, err)
		return
	}
	a.cleanupOrphanHash(r.Context(), prevHash)
	http.Redirect(w, r, "/entities/"+strconv.FormatInt(entity.ID, 10), http.StatusSeeOther)
}

func (a *App) handleRetireEntity(w http.ResponseWriter, r *http.Request) {
	a.entityLifecycleAction(w, r, true)
}

func (a *App) handleRestoreEntity(w http.ResponseWriter, r *http.Request) {
	a.entityLifecycleAction(w, r, false)
}

func (a *App) entityLifecycleAction(w http.ResponseWriter, r *http.Request, retire bool) {
	if _, ok := a.requireCampaign(w, r); !ok {
		return
	}
	entity, ok := a.loadEntityFromPath(w, r)
	if !ok {
		return
	}
	if entity.Type == storage.EntityTypeSession {
		http.Error(w, "sessions cannot be retired", http.StatusBadRequest)
		return
	}
	action := "Restored "
	description := "Restored entity "
	if retire {
		action = "Retired "
		description = "Retired entity "
	}
	err := a.store.WithTx(r.Context(), func(tx storage.Tx) error {
		session, err := createManualSession(r.Context(), tx, action+entity.Name, description+entity.Name)
		if err != nil {
			return err
		}
		if retire {
			return tx.ArchiveEntity(r.Context(), entity.ID, session.ID)
		}
		return tx.RestoreEntity(r.Context(), entity.ID, session.ID)
	})
	if err != nil {
		a.serverError(w, err)
		return
	}
	http.Redirect(w, r, "/entities/"+strconv.FormatInt(entity.ID, 10), http.StatusSeeOther)
}

func (a *App) requireCampaign(w http.ResponseWriter, r *http.Request) (storage.Campaign, bool) {
	campaign, err := a.store.GetCampaign(r.Context())
	if err == nil {
		return campaign, true
	}
	if errors.Is(err, storage.ErrNotFound) {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return storage.Campaign{}, false
	}
	a.serverError(w, err)
	return storage.Campaign{}, false
}

func (a *App) loadEntityFromPath(w http.ResponseWriter, r *http.Request) (storage.Entity, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return storage.Entity{}, false
	}
	entity, err := a.store.GetEntity(r.Context(), id)
	if err == nil {
		return entity, true
	}
	if errors.Is(err, storage.ErrNotFound) {
		http.NotFound(w, r)
		return storage.Entity{}, false
	}
	a.serverError(w, err)
	return storage.Entity{}, false
}

func (a *App) entityTypeFromPath(w http.ResponseWriter, r *http.Request) (storage.EntityType, bool) {
	entityType, ok := a.entityTypeFromID(r.PathValue("type"))
	if !ok {
		http.NotFound(w, r)
		return "", false
	}
	return entityType, true
}

func (a *App) entityTypeFromID(id string) (storage.EntityType, bool) {
	entityType := storage.EntityType(strings.TrimSpace(id))
	if _, ok := a.schema.EntityTypes[string(entityType)]; !ok || entityType == "" {
		return "", false
	}
	return entityType, true
}

func (a *App) render(w http.ResponseWriter, r *http.Request, component templ.Component) {
	a.renderStatus(w, r, http.StatusOK, component)
}

func (a *App) renderStatus(w http.ResponseWriter, r *http.Request, status int, component templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := component.Render(r.Context(), w); err != nil {
		slog.Error("render page", "err", err)
	}
}

func (a *App) serverError(w http.ResponseWriter, err error) {
	slog.Error("request failed", "err", err)
	http.Error(w, "internal server error", http.StatusInternalServerError)
}

func (a *App) badRequest(w http.ResponseWriter, err error) {
	http.Error(w, err.Error(), http.StatusBadRequest)
}

func userFacingError(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func safeNext(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "/"
	}
	if !strings.HasPrefix(value, "/") || strings.HasPrefix(value, "//") {
		return "/"
	}
	if strings.HasPrefix(value, "/login") {
		return "/"
	}
	return value
}

func parseLines(value string) []string {
	lines := strings.Split(value, "\n")
	out := make([]string, 0, len(lines))
	seen := make(map[string]bool, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		key := comparableName(line)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, line)
	}
	return out
}

func initialCampaignSession(ctx context.Context, tx storage.Tx) (storage.Entity, error) {
	sessions, err := tx.ListEntities(ctx, storage.EntityFilter{Type: storage.EntityTypeSession, IncludeArchived: true})
	if err != nil {
		return storage.Entity{}, err
	}
	for _, session := range sessions {
		if session.Name == "Campaign created" {
			return session, nil
		}
	}
	return storage.Entity{}, fmt.Errorf("campaign created session was not found")
}

func createManualSession(ctx context.Context, tx storage.Tx, name string, description string) (storage.Entity, error) {
	content, err := json.Marshal(map[string]any{
		"source":      "manual",
		"description": description,
		"number":      nil,
	})
	if err != nil {
		return storage.Entity{}, err
	}
	return tx.CreateEntity(ctx, storage.EntityInput{
		Type:    storage.EntityTypeSession,
		Name:    name,
		Content: content,
	})
}

func createInitialPC(ctx context.Context, tx storage.Tx, sessionID int64, name string) error {
	status := "active"
	content, err := marshalEntityContent(map[string]string{
		"identity":        name,
		"knowledge_state": "No campaign facts recorded yet.",
	}, map[string]any{
		"player":        "",
		"class_or_role": "",
		"visibility":    "public",
	})
	if err != nil {
		return err
	}
	_, err = tx.CreateEntity(ctx, storage.EntityInput{
		Type:               storage.EntityTypePC,
		Name:               name,
		Status:             &status,
		Content:            content,
		CreatedInSessionID: sessionID,
	})
	return err
}
