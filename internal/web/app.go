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
	"github.com/threadkeep/threadkeep/internal/config"
	"github.com/threadkeep/threadkeep/internal/ingest"
	"github.com/threadkeep/threadkeep/internal/llm"
	schemapkg "github.com/threadkeep/threadkeep/internal/schema"
	"github.com/threadkeep/threadkeep/internal/storage"
	"github.com/threadkeep/threadkeep/internal/uploadstore"
)

type App struct {
	store        storage.Backend
	schema       schemapkg.Schema
	auth         *authpkg.Manager
	uploads      *uploadstore.Store
	llmDefaults  storage.LLMSettings
	llmProvider  func(storage.LLMSettings) (llm.Provider, error)
	reviewRunner SessionReviewRunner
}

func New(store storage.Backend, effective schemapkg.Schema, authManager *authpkg.Manager, uploads *uploadstore.Store, llmDefaults storage.LLMSettings) *App {
	return &App{
		store:       store,
		schema:      effective,
		auth:        authManager,
		uploads:     uploads,
		llmDefaults: llmDefaults,
		llmProvider: newConfiguredLLMProvider,
	}
}

func (a *App) SetSessionReviewRunner(runner SessionReviewRunner) {
	a.reviewRunner = runner
}

func newConfiguredLLMProvider(settings storage.LLMSettings) (llm.Provider, error) {
	provider := providerOrDefault(settings.Provider)
	if provider != storage.LLMProviderOpenAICompatible {
		return nil, fmt.Errorf("Provider is not supported yet.")
	}
	cfg := config.LLMConfig{
		Provider:        provider,
		BaseURL:         settings.BaseURL,
		APIKey:          settings.APIKey,
		Model:           settings.Model,
		ChatModel:       settings.Model,
		StructuredModel: settings.Model,
	}
	return llm.NewOpenAICompatible(cfg)
}

func (a *App) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /static/htmx.min.js", a.handleHTMX)
	mux.HandleFunc("GET /login", a.handleLoginForm)
	mux.HandleFunc("POST /login", a.handleLogin)
	mux.HandleFunc("GET /share/{token}", a.handlePublicWiki)
	mux.HandleFunc("GET /share/{token}/search", a.handlePublicSearch)
	mux.HandleFunc("GET /share/{token}/settings", a.handlePublicSettings)
	mux.HandleFunc("GET /share/{token}/entities/{id}/edit", a.handlePublicNotFound)
	mux.HandleFunc("GET /share/{token}/entities/{id}/notes", a.handlePublicNotFound)
	mux.HandleFunc("GET /share/{token}/entities/{type}/new", a.handlePublicNotFound)
	mux.HandleFunc("GET /share/{token}/entities/{id}", a.handlePublicEntityDetail)
	mux.HandleFunc("GET /share/{token}/uploads/{filename}", a.handlePublicServeUpload)
	mux.HandleFunc("POST /logout", a.withAuth(a.handleLogout))
	mux.HandleFunc("GET /{$}", a.withAuth(a.handleHome))
	mux.HandleFunc("GET /search", a.withAuth(a.handleSearch))
	mux.HandleFunc("GET /settings", a.withAuth(a.handleSettings))
	mux.HandleFunc("POST /settings/campaigns/active", a.withAuth(a.handleSwitchCampaign))
	mux.HandleFunc("POST /settings/llm", a.withAuth(a.handleUpdateLLMSettings))
	mux.HandleFunc("POST /settings/share-link/regenerate", a.withAuth(a.handleRegenerateShareLink))
	mux.HandleFunc("GET /campaign/new", a.withAuth(a.handleNewCampaign))
	mux.HandleFunc("POST /campaign/new", a.withAuth(a.handleCreateCampaign))
	mux.HandleFunc("GET /campaign/edit", a.withAuth(a.handleEditCampaign))
	mux.HandleFunc("POST /campaign", a.withAuth(a.handleUpdateCampaign))
	mux.HandleFunc("POST /campaign/image", a.withAuth(a.handleUploadCampaignImage))
	mux.HandleFunc("POST /campaign/image/delete", a.withAuth(a.handleRemoveCampaignImage))
	mux.HandleFunc("GET /entities/{type}/new", a.withAuth(a.handleNewEntity))
	mux.HandleFunc("POST /entities/{type}/new", a.withAuth(a.handleCreateEntity))
	mux.HandleFunc("GET /entities/{id}", a.withAuth(a.handleEntityDetail))
	mux.HandleFunc("GET /entities/{id}/status-badge", a.withAuth(a.handleSessionStatusBadge))
	mux.HandleFunc("GET /entities/{id}/edit", a.withAuth(a.handleEditEntity))
	mux.HandleFunc("GET /entities/{id}/notes", a.withAuth(a.handleSessionNotes))
	mux.HandleFunc("GET /entities/{id}/review", a.withAuth(a.handleSessionReview))
	mux.HandleFunc("POST /entities/{id}", a.withAuth(a.handleUpdateEntity))
	mux.HandleFunc("POST /entities/{id}/raw-notes", a.withAuth(a.handleUpdateSessionRawNotes))
	mux.HandleFunc("POST /entities/{id}/extract-mentions", a.withAuth(a.handleExtractSessionMentions))
	mux.HandleFunc("POST /entities/{id}/review/runs", a.withAuth(a.handleStartSessionReview))
	mux.HandleFunc("POST /entities/{id}/review/runs/{runID}/apply-pending", a.withAuth(a.handleApplyPendingReviewItems))
	mux.HandleFunc("POST /entities/{id}/review/runs/{runID}/complete", a.withAuth(a.handleCompleteSessionReview))
	mux.HandleFunc("POST /entities/{id}/review/runs/{runID}/recap/apply", a.withAuth(a.handleApplyReviewRecap))
	mux.HandleFunc("POST /entities/{id}/review/runs/{runID}/recap/discard", a.withAuth(a.handleDiscardReviewRecap))
	mux.HandleFunc("POST /entities/{id}/review/runs/{runID}/recap/undo-discard", a.withAuth(a.handleUndoDiscardReviewRecap))
	mux.HandleFunc("POST /entities/{id}/review/runs/{runID}/proposals/{proposalID}/apply", a.withAuth(a.handleApplyReviewProposal))
	mux.HandleFunc("POST /entities/{id}/review/runs/{runID}/proposals/{proposalID}/discard", a.withAuth(a.handleDiscardReviewProposal))
	mux.HandleFunc("POST /entities/{id}/review/runs/{runID}/proposals/{proposalID}/undo-discard", a.withAuth(a.handleUndoDiscardReviewProposal))
	mux.HandleFunc("POST /entities/{id}/review/runs/{runID}/apply", a.withAuth(a.handleApplyIngestRun))
	mux.HandleFunc("POST /entities/{id}/ingest-runs/{runID}/apply", a.withAuth(a.handleApplyIngestRun))
	mux.HandleFunc("POST /entities/{id}/set-active", a.withAuth(a.handleSetActiveSession))
	mux.HandleFunc("POST /entities/{id}/archive", a.withAuth(a.handleArchiveEntity))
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
		a.renderWiki(w, r)
		return
	}
	if !errors.Is(err, storage.ErrNotFound) {
		a.serverError(w, err)
		return
	}
	http.Redirect(w, r, "/campaign/new", http.StatusSeeOther)
}

func (a *App) handleNewCampaign(w http.ResponseWriter, r *http.Request) {
	a.renderNewCampaignForm(w, r, CampaignFormValues{}, "")
}

func (a *App) handleCreateCampaign(w http.ResponseWriter, r *http.Request) {
	if err := parseEntityMultipartForm(r); err != nil {
		a.badRequest(w, err)
		return
	}
	values := CampaignFormValues{
		Name:    strings.TrimSpace(r.FormValue("name")),
		System:  strings.TrimSpace(r.FormValue("system")),
		Premise: strings.TrimSpace(r.FormValue("premise")),
	}
	if values.Name == "" {
		a.renderNewCampaignForm(w, r, values, "Campaign name is required.")
		return
	}
	image, _, err := readFormImage(r)
	if err != nil {
		a.renderNewCampaignForm(w, r, values, userFacingError(err))
		return
	}

	campaigns, err := a.store.ListCampaigns(r.Context())
	if err != nil {
		a.serverError(w, err)
		return
	}
	hasExistingCampaign := len(campaigns) > 0
	activate := !hasExistingCampaign || r.FormValue("activate") == "1"
	if image != nil && a.uploads != nil {
		if err := a.uploads.SaveImage(*image); err != nil {
			a.serverError(w, err)
			return
		}
	}
	err = a.store.WithTx(r.Context(), func(tx storage.Tx) error {
		campaign, err := tx.CreateCampaign(r.Context(), storage.CampaignInput{
			Name:          values.Name,
			System:        values.System,
			Premise:       values.Premise,
			SchemaVersion: a.schema.Version,
			Activate:      activate,
		})
		if err != nil {
			return err
		}
		if image != nil {
			if _, err := tx.SetCampaignImage(storage.WithCampaignID(r.Context(), campaign.ID), image.Hash); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		if image != nil {
			a.bestEffortRemove(image.Hash)
		}
		a.renderNewCampaignForm(w, r, values, userFacingError(err))
		return
	}
	if !activate {
		http.Redirect(w, r, "/settings", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *App) renderNewCampaignForm(w http.ResponseWriter, r *http.Request, values CampaignFormValues, message string) {
	campaigns, err := a.store.ListCampaigns(r.Context())
	if err != nil {
		a.serverError(w, err)
		return
	}
	hasExistingCampaign := len(campaigns) > 0
	data := CampaignFormPageData{
		PageData:            a.pageData(r.Context(), "Create Campaign"),
		Title:               "Create Campaign",
		Action:              "/campaign/new",
		Values:              values,
		IsNew:               true,
		HasExistingCampaign: hasExistingCampaign,
		Error:               message,
	}
	a.render(w, r, CampaignFormPage(data))
}

func (a *App) campaignEditFormData(ctx context.Context, values CampaignFormValues, imageURL string, message string) CampaignFormPageData {
	return CampaignFormPageData{
		PageData:    a.pageData(ctx, "Edit Campaign"),
		Title:       "Edit Campaign",
		Action:      "/campaign",
		SubmitLabel: "Save Campaign",
		CancelURL:   "/",
		CancelLabel: "Cancel",
		Values:      values,
		ImageURL:    imageURL,
		Error:       message,
	}
}

func (a *App) renderWiki(w http.ResponseWriter, r *http.Request) {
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
	recentActivity := recentActivityItems(entities, latestActivity, 5)
	page := a.pageData(r.Context(), campaign.Name)
	activeThreadRows := a.indexRowsFor(storage.EntityTypePlotThread, threadColumns, activeThreads, entities, images, page)
	recentSessionRows := a.indexRowsFor(storage.EntityTypeSession, sessionColumns, recentSessions(entities, 5), entities, images, page)
	page.PreviewJSON = a.wikilinkPreviewJSONForEntities(r.Context(), mergePreviewEntities(
		previewEntitiesForText(campaign.Premise, entities),
		previewEntitiesForIndexRows(activeThreadRows, entities),
		previewEntitiesForIndexRows(recentSessionRows, entities),
		previewEntitiesForActivityItems(recentActivity),
	))
	data := WikiPageData{
		PageData:             page,
		Campaign:             campaign,
		PremiseHTML:          renderMarkdown(campaign.Premise, newLinkIndexForPage(entities, page)),
		BannerURL:            page.ImageURL(campaign.ImageHash),
		Counts:               a.entityCounts(entities),
		ActiveThreadColumns:  threadColumns,
		ActiveThreads:        activeThreadRows,
		RecentSessionColumns: sessionColumns,
		RecentSessions:       recentSessionRows,
		RecentActivity:       recentActivity,
	}
	a.render(w, r, WikiPage(data))
}

func (a *App) handleSearch(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireCampaign(w, r); !ok {
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	includeArchived := r.URL.Query().Get("include_archived") == "1"
	results, err := a.store.SearchEntities(r.Context(), storage.SearchInput{
		Query:           query,
		IncludeArchived: includeArchived,
	})
	if err != nil {
		a.serverError(w, err)
		return
	}
	images, err := a.loadEntityImageHashes(r.Context())
	if err != nil {
		a.serverError(w, err)
		return
	}
	page := a.pageData(r.Context(), "Search")
	page.SearchQuery = query
	a.render(w, r, SearchPage(SearchPageData{
		PageData:        page,
		Query:           query,
		IncludeArchived: includeArchived,
		Searched:        query != "",
		Results:         a.searchResultViews(results, images, page),
	}))
}

func (a *App) handleSettings(w http.ResponseWriter, r *http.Request) {
	campaign, ok := a.requireCampaign(w, r)
	if !ok {
		return
	}
	campaign, err := a.ensureCampaignShareToken(r.Context(), campaign)
	if err != nil {
		a.serverError(w, err)
		return
	}
	campaigns, err := a.campaignOptions(r.Context(), campaign.ID)
	if err != nil {
		a.serverError(w, err)
		return
	}
	a.render(w, r, SettingsPage(SettingsPageData{
		PageData:         a.pageData(r.Context(), "Settings"),
		Campaigns:        campaigns,
		ActiveCampaignID: campaign.ID,
		ShareURL:         absoluteShareURL(r, campaign.ShareToken),
		LLM:              llmSettingsForm(a.effectiveLLMSettings(campaign)),
	}))
}

func (a *App) handleSwitchCampaign(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		a.badRequest(w, err)
		return
	}
	if _, err := a.store.SetActiveCampaign(r.Context(), strings.TrimSpace(r.FormValue("campaign_id"))); err != nil {
		a.renderSettingsError(w, r, userFacingError(err))
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *App) renderSettingsError(w http.ResponseWriter, r *http.Request, switchCampaignError string) {
	campaign, ok := a.requireCampaign(w, r)
	if !ok {
		return
	}
	campaign, err := a.ensureCampaignShareToken(r.Context(), campaign)
	if err != nil {
		a.serverError(w, err)
		return
	}
	campaigns, err := a.campaignOptions(r.Context(), campaign.ID)
	if err != nil {
		a.serverError(w, err)
		return
	}
	a.render(w, r, SettingsPage(SettingsPageData{
		PageData:            a.pageData(r.Context(), "Settings"),
		Campaigns:           campaigns,
		ActiveCampaignID:    campaign.ID,
		SwitchCampaignError: switchCampaignError,
		ShareURL:            absoluteShareURL(r, campaign.ShareToken),
		LLM:                 llmSettingsForm(a.effectiveLLMSettings(campaign)),
	}))
}

func (a *App) campaignOptions(ctx context.Context, activeID string) ([]CampaignOption, error) {
	campaigns, err := a.store.ListCampaigns(ctx)
	if err != nil {
		return nil, err
	}
	options := make([]CampaignOption, 0, len(campaigns))
	for _, campaign := range campaigns {
		options = append(options, CampaignOption{
			ID:     campaign.ID,
			Name:   campaign.Name,
			System: campaign.System,
			Active: campaign.ID == activeID,
		})
	}
	return options, nil
}

func (a *App) handleUpdateLLMSettings(w http.ResponseWriter, r *http.Request) {
	campaign, ok := a.requireCampaign(w, r)
	if !ok {
		return
	}
	campaign, err := a.ensureCampaignShareToken(r.Context(), campaign)
	if err != nil {
		a.serverError(w, err)
		return
	}
	if err := r.ParseForm(); err != nil {
		a.badRequest(w, err)
		return
	}
	current := a.effectiveLLMSettings(campaign)
	values := storage.LLMSettingsInput{
		Provider: strings.TrimSpace(r.FormValue("llm_provider")),
		BaseURL:  normalizeLLMBaseURL(r.FormValue("llm_base_url")),
		Model:    strings.TrimSpace(r.FormValue("llm_model")),
		APIKey:   current.APIKey,
	}
	if r.FormValue("llm_clear_api_key") == "1" {
		values.APIKey = ""
	} else if apiKey := strings.TrimSpace(r.FormValue("llm_api_key")); apiKey != "" {
		values.APIKey = apiKey
	}
	renderError := func(message string) {
		a.render(w, r, SettingsPage(SettingsPageData{
			PageData: a.pageData(r.Context(), "Settings"),
			ShareURL: absoluteShareURL(r, campaign.ShareToken),
			LLM: llmSettingsForm(storage.LLMSettings{
				Configured: true,
				Provider:   values.Provider,
				BaseURL:    values.BaseURL,
				APIKey:     current.APIKey,
				Model:      values.Model,
			}),
			LLMError: message,
		}))
	}
	if err := validateLLMSettings(values); err != nil {
		renderError(err.Error())
		return
	}
	if _, err := a.store.UpdateCampaignLLMSettings(r.Context(), values); err != nil {
		renderError(userFacingError(err))
		return
	}
	http.Redirect(w, r, "/settings", http.StatusSeeOther)
}

func (a *App) effectiveLLMSettings(campaign storage.Campaign) storage.LLMSettings {
	if campaign.LLM.Configured {
		return campaign.LLM
	}
	return a.llmDefaults
}

func llmSettingsForm(settings storage.LLMSettings) LLMSettingsForm {
	return LLMSettingsForm{
		Provider:  providerOrDefault(settings.Provider),
		BaseURL:   settings.BaseURL,
		Model:     settings.Model,
		HasAPIKey: settings.APIKey != "",
	}
}

func validateLLMSettings(settings storage.LLMSettingsInput) error {
	if providerOrDefault(settings.Provider) != storage.LLMProviderOpenAICompatible {
		return fmt.Errorf("Provider is not supported yet.")
	}
	if settings.BaseURL == "" {
		return fmt.Errorf("LLM base URL is required.")
	}
	parsed, err := url.Parse(settings.BaseURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return fmt.Errorf("LLM base URL must include a scheme and host.")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("LLM base URL must start with http:// or https://.")
	}
	if strings.TrimSpace(settings.Model) == "" {
		return fmt.Errorf("Model is required.")
	}
	return nil
}

func validateLLMReady(settings storage.LLMSettings) error {
	return validateLLMSettings(storage.LLMSettingsInput{
		Provider: settings.Provider,
		BaseURL:  normalizeLLMBaseURL(settings.BaseURL),
		Model:    settings.Model,
	})
}

func providerOrDefault(provider string) string {
	if provider == "" {
		return storage.LLMProviderOpenAICompatible
	}
	return provider
}

func normalizeLLMBaseURL(raw string) string {
	return strings.TrimRight(strings.TrimSpace(raw), "/")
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
	a.render(w, r, CampaignFormPage(a.campaignEditFormData(
		r.Context(),
		CampaignFormValues{
			Name:    campaign.Name,
			System:  campaign.System,
			Premise: campaign.Premise,
		},
		displayImageURL(campaign.ImageHash),
		"",
	)))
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
		a.render(w, r, CampaignFormPage(a.campaignEditFormData(r.Context(), values, imageURL, message)))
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
	http.Redirect(w, r, "/", http.StatusSeeOther)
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
	data.PageData = a.pageData(r.Context(), "New "+a.entityTypeName(entityType))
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
	if entityType == storage.EntityTypeSession {
		sessions, err := a.store.ListEntities(r.Context(), storage.EntityFilter{Type: storage.EntityTypeSession, IncludeArchived: true})
		if err != nil {
			a.serverError(w, err)
			return
		}
		input.StructuredFields["number"] = nextSessionNumber(sessions)
	}
	content, err := marshalEntityContent(input.Sections, input.StructuredFields, input.VisibilityOverrides)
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
		entity, err := tx.CreateEntity(r.Context(), entityInput)
		if err != nil {
			return err
		}
		created = entity
		if entityType == storage.EntityTypeSession && r.FormValue("activate") == "1" {
			if _, err := tx.SetActiveSession(r.Context(), entity.ID); err != nil {
				return err
			}
		}
		if image != nil {
			if _, _, err := tx.AttachEntityImage(r.Context(), entity.ID, 0, storage.AttachmentInput{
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
	relationships, err := a.store.ListRelationships(r.Context(), storage.RelationshipFilter{EntityID: entity.ID})
	if err != nil {
		a.serverError(w, err)
		return
	}
	def := a.schema.EntityTypes[string(entity.Type)]
	isActiveSession := entity.Type == storage.EntityTypeSession && campaign.ActiveSessionID == entity.ID
	page := a.pageData(r.Context(), entity.Name)
	sections := a.sectionViews(def, entity, allEntities, page)
	session := a.sessionDetailView(entity, campaign, allEntities, page)
	if session.IsSession {
		sections = filterSessionSections(sections)
	}
	reviewNotice, err := a.sessionReviewNotice(r.Context(), entity, session)
	if err != nil {
		a.serverError(w, err)
		return
	}
	page.PreviewJSON = a.wikilinkPreviewJSONForEntities(r.Context(), mergePreviewEntities(
		previewEntitiesForEntity(entity, allEntities),
		relationshipOtherEntities(entity.ID, relationships, allEntities),
	))
	data := EntityDetailPageData{
		PageData:        page,
		Campaign:        campaign,
		Entity:          entity,
		Type:            string(entity.Type),
		TypeName:        a.entityTypeName(entity.Type),
		Fields:          a.fieldViews(def, entity, allEntities, page),
		Relationships:   a.relationshipSectionView(entity, relationships, allEntities, page),
		Sections:        sections,
		BacklinkGroups:  a.backlinkGroups(backlinks, page),
		ImageURL:        page.ImageURL(a.entityImageHash(r.Context(), entity.ID)),
		Archived:        entity.ArchivedAt != nil,
		Session:         session,
		Actions:         a.entityActionsView(entity, campaign, allEntities, page),
		ReviewNotice:    reviewNotice,
		IsActiveSession: isActiveSession,
		ShowBacklinks:   true,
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

func (a *App) sessionReviewNotice(ctx context.Context, entity storage.Entity, session SessionDetailView) (*SessionReviewNotice, error) {
	if !session.IsSession {
		return nil, nil
	}
	reviewURL := fmt.Sprintf("/entities/%d/review", entity.ID)
	notesURL := fmt.Sprintf("/entities/%d/notes", entity.ID)
	if session.IsReview {
		return &SessionReviewNotice{
			Title:     "Ready for review",
			Message:   "This session has generated review items waiting for your approval.",
			Class:     "review-ready-banner",
			ReviewURL: reviewURL,
		}, nil
	}
	if !session.IsReviewFailed {
		return nil, nil
	}
	runs, err := a.store.ListIngestRuns(ctx, storage.IngestRunFilter{SessionID: entity.ID, Limit: 1})
	if err != nil {
		return nil, err
	}
	detail := ""
	if len(runs) > 0 {
		detail = strings.TrimSpace(runs[0].ErrorMessage)
	}
	return &SessionReviewNotice{
		Title:      "Review failed",
		Message:    "The latest review attempt did not complete. Open the review page to inspect the run, or edit the notes and retry.",
		Detail:     detail,
		Class:      "review-failure-banner",
		ReviewURL:  reviewURL,
		NotesURL:   notesURL,
		RetryLabel: "Edit notes",
	}, nil
}

func (a *App) handleSessionStatusBadge(w http.ResponseWriter, r *http.Request) {
	campaign, ok := a.requireCampaign(w, r)
	if !ok {
		return
	}
	entity, ok := a.loadEntityFromPath(w, r)
	if !ok {
		return
	}
	if entity.Type != storage.EntityTypeSession {
		http.Error(w, "only sessions have status badges", http.StatusBadRequest)
		return
	}
	session := a.sessionDetailView(entity, campaign, nil, PageData{})
	a.render(w, r, SessionStatusBadge(entity.ID, session.BadgeText, session.BadgeClass, session.IsProcessing))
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
	archived := indexEntitiesByType(allEntities, entityType, true)
	label := a.entityTypeName(entityType)
	plural := pluralEntityTypeName(label)
	columns := a.indexColumnsFor(entityType)
	page := a.pageData(r.Context(), plural)
	rows := a.indexRowsFor(entityType, columns, entities, allEntities, images, page)
	archivedRows := a.indexRowsFor(entityType, columns, archived, allEntities, images, page)
	page.PreviewJSON = a.wikilinkPreviewJSONForEntities(r.Context(), mergePreviewEntities(
		previewEntitiesForIndexRows(rows, allEntities),
		previewEntitiesForIndexRows(archivedRows, allEntities),
	))
	a.render(w, r, EntityIndexPage(EntityIndexPageData{
		PageData:   page,
		Campaign:   campaign,
		TypeID:     string(entityType),
		TypeName:   label,
		PluralName: plural,
		CountLabel: entityCountLabel(len(entities), label, plural),
		Columns:    columns,
		Rows:       rows,
		Archived:   archivedRows,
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
	data, err := a.entityFormData(r.Context(), campaign, entity.Type, &entity, "/entities/"+strconv.FormatInt(entity.ID, 10), "Save")
	if err != nil {
		a.serverError(w, err)
		return
	}
	data.PageData = a.pageData(r.Context(), "Edit "+entity.Name)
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
		a.renderEntityFormError(w, r, campaign, entity.Type, &entity, "/entities/"+strconv.FormatInt(entity.ID, 10), "Save", "Edit "+entity.Name, err)
		return
	}
	allEntities, err := a.store.ListEntities(r.Context(), storage.EntityFilter{IncludeArchived: true})
	if err != nil {
		a.serverError(w, err)
		return
	}
	relationshipInputs, err := a.parseRelationshipForm(r, entity, allEntities)
	if err != nil {
		a.renderEntityFormError(w, r, campaign, entity.Type, &entity, "/entities/"+strconv.FormatInt(entity.ID, 10), "Save", "Edit "+entity.Name, err)
		return
	}
	image, removeImage, err := readFormImage(r)
	if err != nil {
		a.renderEntityFormError(w, r, campaign, entity.Type, &entity, "/entities/"+strconv.FormatInt(entity.ID, 10), "Save", "Edit "+entity.Name, err)
		return
	}
	content, err := marshalEntityContent(input.Sections, input.StructuredFields, input.VisibilityOverrides)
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
		if _, err := tx.UpdateEntity(r.Context(), entity.ID, storage.EntityUpdateInput{
			Name:              input.Name,
			NameKnown:         input.NameKnown,
			Status:            input.Status,
			CurrentLocationID: input.CurrentLocationID,
			ParentID:          input.ParentID,
			Content:           content,
		}); err != nil {
			return err
		}
		if err := applyRelationshipFormInputs(r.Context(), tx, relationshipInputs); err != nil {
			return err
		}
		switch {
		case image != nil:
			_, prev, err := tx.AttachEntityImage(r.Context(), entity.ID, 0, storage.AttachmentInput{
				Hash:        image.Hash,
				ContentType: image.ContentType,
				SizeBytes:   int64(len(image.DisplayBytes)),
			})
			if err != nil {
				return err
			}
			prevHash = prev
		case removeImage:
			prev, err := tx.RemoveEntityImage(r.Context(), entity.ID, 0)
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
		a.renderEntityFormError(w, r, campaign, entity.Type, &entity, "/entities/"+strconv.FormatInt(entity.ID, 10), "Save", "Edit "+entity.Name, err)
		return
	}
	a.cleanupOrphanHash(r.Context(), prevHash)
	http.Redirect(w, r, "/entities/"+strconv.FormatInt(entity.ID, 10), http.StatusSeeOther)
}

func (a *App) handleSessionNotes(w http.ResponseWriter, r *http.Request) {
	campaign, ok := a.requireCampaign(w, r)
	if !ok {
		return
	}
	entity, ok := a.loadEntityFromPath(w, r)
	if !ok {
		return
	}
	if entity.Type != storage.EntityTypeSession {
		http.Error(w, "only sessions have notes", http.StatusBadRequest)
		return
	}
	a.renderSessionNotesPage(w, r, campaign, entity, "")
}

func (a *App) renderSessionNotesPage(w http.ResponseWriter, r *http.Request, campaign storage.Campaign, entity storage.Entity, message string) {
	allEntities, err := a.store.ListEntities(r.Context(), storage.EntityFilter{IncludeArchived: true})
	if err != nil {
		a.serverError(w, err)
		return
	}
	page := a.pageData(r.Context(), "Session Notes")
	session := a.sessionDetailView(entity, campaign, allEntities, page)
	page.PreviewJSON = a.wikilinkPreviewJSONForEntities(r.Context(), previewEntitiesForText(session.RawNotes, allEntities))
	a.render(w, r, SessionNotesPage(SessionNotesPageData{
		PageData: page,
		Campaign: campaign,
		Entity:   entity,
		Session:  session,
		Actions:  a.entityActionsView(entity, campaign, allEntities, page),
		Error:    message,
	}))
}

func (a *App) handleSessionReview(w http.ResponseWriter, r *http.Request) {
	campaign, ok := a.requireCampaign(w, r)
	if !ok {
		return
	}
	entity, ok := a.loadEntityFromPath(w, r)
	if !ok {
		return
	}
	if entity.Type != storage.EntityTypeSession {
		http.Error(w, "only sessions have review pages", http.StatusBadRequest)
		return
	}
	a.renderSessionReviewPage(w, r, campaign, entity, "")
}

func (a *App) renderSessionReviewPage(w http.ResponseWriter, r *http.Request, campaign storage.Campaign, entity storage.Entity, message string) {
	allEntities, err := a.store.ListEntities(r.Context(), storage.EntityFilter{IncludeArchived: true})
	if err != nil {
		a.serverError(w, err)
		return
	}
	latestExtraction, err := a.latestMentionExtractionView(r.Context(), entity)
	if err != nil {
		a.serverError(w, err)
		return
	}
	page := a.pageData(r.Context(), "Session Review")
	session := a.sessionDetailView(entity, campaign, allEntities, page)
	page.PreviewJSON = a.wikilinkPreviewJSONForEntities(r.Context(), previewEntitiesForText(session.RawNotes, allEntities))
	canStart := session.CanStartReview && session.HasRawNotes
	startLabel := "Start review"
	if latestExtraction != nil && latestExtraction.Status == string(storage.IngestRunStatusFailed) {
		startLabel = "Retry review"
	} else if latestExtraction != nil {
		canStart = false
	}
	a.render(w, r, SessionReviewPage(SessionReviewPageData{
		PageData:                page,
		Campaign:                campaign,
		Entity:                  entity,
		Session:                 session,
		Actions:                 a.entityActionsView(entity, campaign, allEntities, page),
		Error:                   message,
		StartAction:             fmt.Sprintf("/entities/%d/review/runs", entity.ID),
		StartLabel:              startLabel,
		CanStart:                canStart,
		AutoRefresh:             session.IsProcessing && latestExtraction != nil,
		LatestMentionExtraction: latestExtraction,
	}))
}

func (a *App) handleStartSessionReview(w http.ResponseWriter, r *http.Request) {
	campaign, ok := a.requireCampaign(w, r)
	if !ok {
		return
	}
	entity, ok := a.loadEntityFromPath(w, r)
	if !ok {
		return
	}
	if entity.Type != storage.EntityTypeSession {
		http.Error(w, "only sessions can be reviewed", http.StatusBadRequest)
		return
	}
	if entity.ArchivedAt != nil {
		http.Error(w, "archived sessions cannot be ingested", http.StatusBadRequest)
		return
	}
	if !sessionStatusAllowsReviewStart(normalizedSessionStatus(entity.Status)) {
		http.Error(w, "session cannot start review in its current status", http.StatusBadRequest)
		return
	}
	if err := r.ParseForm(); err != nil {
		a.badRequest(w, err)
		return
	}
	rawNotes := strings.TrimSpace(r.FormValue("raw_notes"))
	hasPostedNotes := r.Form.Has("raw_notes")
	if rawNotes == "" && !hasPostedNotes {
		rawNotes = a.sessionDetailView(entity, campaign, nil, a.pageData(r.Context(), "")).RawNotes
	}
	if rawNotes == "" {
		a.renderSessionReviewPage(w, r, campaign, entity, "Session notes are required before review.")
		return
	}
	if hasPostedNotes {
		content, err := updateEntityContentSection(entity.Content, "raw_notes", rawNotes)
		if err != nil {
			a.serverError(w, err)
			return
		}
		updated, err := a.store.UpdateEntity(r.Context(), entity.ID, storage.EntityUpdateInput{
			Name:              entity.Name,
			NameKnown:         entity.NameKnown,
			Status:            entity.Status,
			CurrentLocationID: entity.CurrentLocationID,
			ParentID:          entity.ParentID,
			Content:           content,
		})
		if err != nil {
			a.renderSessionReviewPage(w, r, campaign, entity, userFacingError(err))
			return
		}
		entity = updated
	}
	settings := a.effectiveLLMSettings(campaign)
	if err := validateLLMReady(settings); err != nil {
		a.renderSessionReviewPage(w, r, campaign, entity, err.Error())
		return
	}
	if _, err := a.sessionReviewRunner().StartSessionReview(r.Context(), SessionReviewRequest{
		Campaign: campaign,
		Session:  entity,
		RawNotes: rawNotes,
		Settings: settings,
	}); err != nil {
		a.renderSessionReviewPage(w, r, campaign, entity, "Review failed to start: "+userFacingError(err))
		return
	}
	http.Redirect(w, r, "/entities/"+strconv.FormatInt(entity.ID, 10), http.StatusSeeOther)
}

func (a *App) latestMentionExtractionView(ctx context.Context, session storage.Entity) (*MentionExtractionView, error) {
	runs, err := a.store.ListIngestRuns(ctx, storage.IngestRunFilter{SessionID: session.ID, Limit: 1})
	if err != nil {
		return nil, err
	}
	if len(runs) == 0 {
		return nil, nil
	}
	run := runs[0]
	proposalResult, err := ingest.UnmarshalDiffProposalResult(run.ProposalOutput)
	if err != nil {
		return nil, err
	}
	proposalResult = ingest.NormalizeDiffProposalResultForSession(proposalResult, sessionLabel(session), run.RawInput)
	continuityResult, err := ingest.UnmarshalContinuityCheckResult(run.ContinuityOutput)
	if err != nil {
		return nil, err
	}
	recapResult, err := ingest.UnmarshalSessionRecapResult(run.RecapOutput)
	if err != nil {
		return nil, err
	}
	reviewState, err := unmarshalIngestReviewState(run.ReviewState)
	if err != nil {
		return nil, err
	}
	reviewReady := ingestRunReadyForReview(run)
	isRunning := run.Status == storage.IngestRunStatusInProgress && !reviewReady
	recapView := sessionRecapView(recapResult, reviewState, run)
	warningsByProposal, continuityView := continuityCheckViews(continuityResult, proposalResult)
	hasPendingReviewItems := reviewReady && reviewStateHasPending(reviewState, proposalResult, recapView != nil)
	pendingReviewItemCount := 0
	if reviewReady {
		pendingReviewItemCount = reviewStatePendingCount(reviewState, proposalResult, recapView != nil)
	}
	return &MentionExtractionView{
		RunID:                  run.ID,
		CreatedAt:              run.CreatedAt.Local().Format("Jan 2, 2006 3:04 PM"),
		Status:                 string(run.Status),
		StatusLabel:            ingestRunStatusLabel(run),
		StageLabel:             ingestRunStageLabel(run.CurrentStage),
		Model:                  run.LLMModel,
		Usage:                  ingestUsageLabel(run.Usage),
		ErrorMessage:           run.ErrorMessage,
		IsRunning:              isRunning,
		CanApply:               hasPendingReviewItems,
		ApplyAction:            fmt.Sprintf("/entities/%d/review/runs/%d/apply-pending", run.SessionID, run.ID),
		CompleteAction:         fmt.Sprintf("/entities/%d/review/runs/%d/complete", run.SessionID, run.ID),
		PendingReviewItemCount: pendingReviewItemCount,
		Recap:                  recapView,
		Proposals:              diffProposalView(proposalResult, reviewState, run, warningsByProposal),
		Continuity:             continuityView,
	}, nil
}

func ingestRunReadyForReview(run storage.IngestRun) bool {
	if run.Status != storage.IngestRunStatusInProgress {
		return false
	}
	if run.CurrentStage == storage.IngestStageReadyForReview {
		return true
	}
	return run.CurrentStage == storage.IngestStageContinuityCheck && hasJSONPayload(run.ContinuityOutput)
}

func hasJSONPayload(data []byte) bool {
	value := strings.TrimSpace(string(data))
	return value != "" && value != "{}" && value != "null"
}

func ingestRunStatusLabel(run storage.IngestRun) string {
	switch run.Status {
	case storage.IngestRunStatusCompleted:
		return "Applied"
	case storage.IngestRunStatusCanceled:
		return "Canceled"
	case storage.IngestRunStatusFailed:
		return "Failed"
	default:
		if ingestRunReadyForReview(run) {
			return "Ready for review"
		}
		return "Preparing review"
	}
}

func sessionRecapView(result ingest.SessionRecapResult, state ingestReviewState, run storage.IngestRun) *SessionRecapView {
	result = ingest.NormalizeSessionRecapResult(result)
	if !ingest.SessionRecapHasContent(result) {
		return nil
	}
	status := state.recapStatus()
	return &SessionRecapView{
		Summary:       result.Summary,
		PlayerRecap:   result.PlayerRecap,
		State:         status,
		StateLabel:    reviewStateLabel(status),
		StateClass:    reviewStateClass(status),
		IsPending:     status == reviewItemPending,
		IsApplied:     status == reviewItemApplied,
		IsDiscarded:   status == reviewItemDiscarded,
		ApplyAction:   fmt.Sprintf("/entities/%d/review/runs/%d/recap/apply", run.SessionID, run.ID),
		DiscardAction: fmt.Sprintf("/entities/%d/review/runs/%d/recap/discard", run.SessionID, run.ID),
		UndoAction:    fmt.Sprintf("/entities/%d/review/runs/%d/recap/undo-discard", run.SessionID, run.ID),
	}
}

func ingestRunStageLabel(stage string) string {
	switch stage {
	case storage.IngestStageMentionExtraction:
		return "Extracting mentions"
	case storage.IngestStageContextAssembly:
		return "Assembling context"
	case storage.IngestStageDiffProposal:
		return "Drafting proposals"
	case storage.IngestStageContinuityCheck:
		return "Checking continuity"
	case storage.IngestStageSessionRecap:
		return "Writing recap"
	case storage.IngestStageReadyForReview:
		return "Ready for review"
	case storage.IngestStageApplied:
		return "Applied"
	case storage.IngestStageReviewed:
		return "Reviewed"
	case "failed":
		return "Failed"
	default:
		return strings.TrimSpace(stage)
	}
}

func continuityCheckViews(result ingest.ContinuityCheckResult, proposals ingest.DiffProposalResult) (map[string][]ContinuityWarningView, *ContinuityCheckView) {
	proposalIDs := make(map[string]struct{}, len(proposals.Proposals))
	for _, proposal := range proposals.Proposals {
		proposalIDs[proposal.ID] = struct{}{}
	}
	byProposal := map[string][]ContinuityWarningView{}
	unlinked := make([]ContinuityWarningView, 0)
	for _, warning := range continuityWarnings(result) {
		view := continuityWarningView(warning)
		linked := false
		seen := map[string]struct{}{}
		for _, proposalID := range warning.RelatedProposals {
			proposalID = strings.TrimSpace(proposalID)
			if proposalID == "" {
				continue
			}
			if _, ok := seen[proposalID]; ok {
				continue
			}
			seen[proposalID] = struct{}{}
			if _, ok := proposalIDs[proposalID]; !ok {
				continue
			}
			byProposal[proposalID] = append(byProposal[proposalID], view)
			linked = true
		}
		if !linked {
			unlinked = append(unlinked, view)
		}
	}
	if len(byProposal) == 0 {
		byProposal = nil
	}
	return byProposal, continuityCheckViewFromItems(unlinked)
}

func continuityWarnings(result ingest.ContinuityCheckResult) []ingest.ContinuityWarning {
	warnings := make([]ingest.ContinuityWarning, 0, len(result.Contradictions)+len(result.MissingDependencies)+len(result.Warnings))
	for _, warning := range result.Contradictions {
		warnings = append(warnings, warning)
	}
	for _, warning := range result.MissingDependencies {
		warnings = append(warnings, warning)
	}
	for _, warning := range result.Warnings {
		warnings = append(warnings, warning)
	}
	return warnings
}

func continuityCheckViewFromItems(items []ContinuityWarningView) *ContinuityCheckView {
	if len(items) == 0 {
		return nil
	}
	return &ContinuityCheckView{
		SummaryLabel: continuitySummaryLabel(items),
		Items:        items,
	}
}

func continuityWarningView(warning ingest.ContinuityWarning) ContinuityWarningView {
	severity := warning.Severity
	if severity == "" {
		severity = "info"
	}
	return ContinuityWarningView{
		ID:               warning.ID,
		Severity:         severity,
		SeverityLabel:    strings.ToUpper(severity),
		SeverityClass:    "continuity-warning continuity-" + severity,
		Type:             warning.Type,
		Message:          warning.Message,
		RelatedEntities:  strings.Join(warning.RelatedEntities, ", "),
		RelatedProposals: strings.Join(warning.RelatedProposals, ", "),
	}
}

func continuitySummaryLabel(items []ContinuityWarningView) string {
	counts := map[string]int{}
	for _, item := range items {
		counts[item.Severity]++
	}
	parts := make([]string, 0, 3)
	for _, severity := range []string{"error", "warn", "info"} {
		if counts[severity] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", counts[severity], severity))
		}
	}
	return strings.Join(parts, " / ")
}

func diffProposalView(result ingest.DiffProposalResult, state ingestReviewState, run storage.IngestRun, warningsByProposal map[string][]ContinuityWarningView) *DiffProposalView {
	if len(result.Proposals) == 0 && len(result.Skipped) == 0 {
		return nil
	}
	view := &DiffProposalView{
		SummaryLabel: fmt.Sprintf("%d draft proposals", len(result.Proposals)),
		Proposals:    make([]DiffProposalCardView, 0, len(result.Proposals)),
		Skipped:      make([]SkippedDiffTargetView, 0, len(result.Skipped)),
	}
	for _, proposal := range result.Proposals {
		proposalIndex := len(view.Proposals)
		status := state.proposalStatus(proposal.ID)
		card := DiffProposalCardView{
			ID:            proposal.ID,
			Kind:          proposal.Kind,
			KindLabel:     proposalKindLabel(proposal.Kind),
			KindClass:     proposalKindClass(proposal.Kind),
			CardClass:     proposalCardClass(proposal.Kind, status),
			State:         status,
			StateLabel:    reviewStateLabel(status),
			StateClass:    reviewStateClass(status),
			IsPending:     status == reviewItemPending,
			IsApplied:     status == reviewItemApplied,
			IsDiscarded:   status == reviewItemDiscarded,
			ApplyAction:   fmt.Sprintf("/entities/%d/review/runs/%d/proposals/%s/apply", run.SessionID, run.ID, url.PathEscape(proposal.ID)),
			DiscardAction: fmt.Sprintf("/entities/%d/review/runs/%d/proposals/%s/discard", run.SessionID, run.ID, url.PathEscape(proposal.ID)),
			UndoAction:    fmt.Sprintf("/entities/%d/review/runs/%d/proposals/%s/undo-discard", run.SessionID, run.ID, url.PathEscape(proposal.ID)),
			EntityID:      proposal.EntityID,
			EntityType:    proposal.EntityType,
			EntityName:    proposal.EntityName,
			Summary:       proposal.Summary,
			Warnings:      warningsByProposal[proposal.ID],
			Changes:       make([]DiffProposalChangeView, 0, len(proposal.Changes)),
		}
		for changeIndex, change := range proposal.Changes {
			card.Changes = append(card.Changes, DiffProposalChangeView{
				Section:   change.Section,
				Operation: change.Operation,
				Field:     change.Field,
				Label:     proposalChangeLabel(change),
				Before:    change.Before,
				After:     change.After,
				Rationale: change.Rationale,
				InputName: proposalChangeAfterInputName(proposalIndex, changeIndex),
				EditLabel: "Edit " + proposalChangeLabel(change),
				Rows:      textareaRows(change.After),
			})
		}
		view.Proposals = append(view.Proposals, card)
	}
	for _, skipped := range result.Skipped {
		view.Skipped = append(view.Skipped, SkippedDiffTargetView{
			Text:   skipped.Text,
			Reason: skipped.Reason,
		})
	}
	return view
}

func proposalCardClass(kind string, status string) string {
	classes := []string{"diff-proposal-card"}
	switch strings.TrimSpace(kind) {
	case "create_entity":
		classes = append(classes, "diff-proposal-card-create")
	case "update_entity":
		classes = append(classes, "diff-proposal-card-update")
	}
	switch normalizeReviewItemStatus(status) {
	case reviewItemApplied:
		classes = append(classes, "review-item-applied")
	case reviewItemDiscarded:
		classes = append(classes, "review-item-discarded")
	default:
		classes = append(classes, "review-item-pending")
	}
	return strings.Join(classes, " ")
}

func proposalKindClass(kind string) string {
	switch strings.TrimSpace(kind) {
	case "create_entity":
		return "proposal-kind proposal-kind-create"
	case "update_entity":
		return "proposal-kind proposal-kind-update"
	default:
		return "proposal-kind"
	}
}

func proposalKindLabel(kind string) string {
	switch strings.TrimSpace(kind) {
	case "create_entity":
		return "Create"
	case "update_entity":
		return "Update"
	default:
		return displayLabel(kind)
	}
}

func proposalChangeLabel(change ingest.DiffProposalChange) string {
	operation := displayLabel(change.Operation)
	target := proposalChangeTargetLabel(change)
	if target == "" {
		return operation
	}
	if operation == "" {
		return target
	}
	return operation + " / " + target
}

func proposalChangeTargetLabel(change ingest.DiffProposalChange) string {
	var parts []string
	if change.Section != "" {
		parts = append(parts, displayLabel(change.Section))
	}
	if change.Field != "" && change.Field != change.Section {
		parts = append(parts, displayLabel(change.Field))
	}
	if len(parts) == 0 {
		return "Content"
	}
	return strings.Join(parts, " / ")
}

func proposalChangeAfterInputName(proposalIndex int, changeIndex int) string {
	return fmt.Sprintf("proposal_change_after_%d_%d", proposalIndex, changeIndex)
}

func applyProposalFormEditsForID(form url.Values, proposals ingest.DiffProposalResult, proposalID string) ingest.DiffProposalResult {
	for proposalIndex := range proposals.Proposals {
		if proposals.Proposals[proposalIndex].ID != proposalID {
			continue
		}
		for changeIndex := range proposals.Proposals[proposalIndex].Changes {
			name := proposalChangeAfterInputName(proposalIndex, changeIndex)
			values, ok := form[name]
			if !ok || len(values) == 0 {
				continue
			}
			proposals.Proposals[proposalIndex].Changes[changeIndex].After = strings.TrimSpace(values[0])
		}
		return proposals
	}
	return proposals
}

func applyPendingProposalFormEdits(form url.Values, proposals ingest.DiffProposalResult, state ingestReviewState) ingest.DiffProposalResult {
	for proposalIndex := range proposals.Proposals {
		if state.proposalStatus(proposals.Proposals[proposalIndex].ID) != reviewItemPending {
			continue
		}
		for changeIndex := range proposals.Proposals[proposalIndex].Changes {
			name := proposalChangeAfterInputName(proposalIndex, changeIndex)
			values, ok := form[name]
			if !ok || len(values) == 0 {
				continue
			}
			proposals.Proposals[proposalIndex].Changes[changeIndex].After = strings.TrimSpace(values[0])
		}
	}
	return proposals
}

const (
	reviewItemPending   = "pending"
	reviewItemApplied   = "applied"
	reviewItemDiscarded = "discarded"
)

type ingestReviewState struct {
	Recap     string            `json:"recap,omitempty"`
	Proposals map[string]string `json:"proposals,omitempty"`
}

func unmarshalIngestReviewState(data json.RawMessage) (ingestReviewState, error) {
	if len(data) == 0 {
		return ingestReviewState{}, nil
	}
	var state ingestReviewState
	if err := json.Unmarshal(data, &state); err != nil {
		return ingestReviewState{}, fmt.Errorf("decode ingest review state: %w", err)
	}
	state.Recap = persistedReviewItemStatus(state.Recap)
	for id, status := range state.Proposals {
		status = persistedReviewItemStatus(status)
		if id == "" || status == "" {
			delete(state.Proposals, id)
			continue
		}
		state.Proposals[id] = status
	}
	if len(state.Proposals) == 0 {
		state.Proposals = nil
	}
	return state, nil
}

func marshalIngestReviewState(state ingestReviewState) (json.RawMessage, error) {
	state.Recap = persistedReviewItemStatus(state.Recap)
	for id, status := range state.Proposals {
		status = persistedReviewItemStatus(status)
		if id == "" || status == "" {
			delete(state.Proposals, id)
			continue
		}
		state.Proposals[id] = status
	}
	if len(state.Proposals) == 0 {
		state.Proposals = nil
	}
	data, err := json.Marshal(state)
	if err != nil {
		return nil, fmt.Errorf("marshal ingest review state: %w", err)
	}
	return data, nil
}

func (s ingestReviewState) recapStatus() string {
	return normalizeReviewItemStatus(s.Recap)
}

func (s ingestReviewState) proposalStatus(id string) string {
	if s.Proposals == nil {
		return reviewItemPending
	}
	return normalizeReviewItemStatus(s.Proposals[id])
}

func (s *ingestReviewState) setRecapStatus(status string) {
	s.Recap = persistedReviewItemStatus(status)
}

func (s *ingestReviewState) setProposalStatus(id string, status string) {
	id = strings.TrimSpace(id)
	if id == "" {
		return
	}
	status = persistedReviewItemStatus(status)
	if status == "" {
		delete(s.Proposals, id)
		if len(s.Proposals) == 0 {
			s.Proposals = nil
		}
		return
	}
	if s.Proposals == nil {
		s.Proposals = map[string]string{}
	}
	s.Proposals[id] = status
}

func normalizeReviewItemStatus(status string) string {
	switch strings.TrimSpace(status) {
	case reviewItemApplied:
		return reviewItemApplied
	case reviewItemDiscarded:
		return reviewItemDiscarded
	default:
		return reviewItemPending
	}
}

func persistedReviewItemStatus(status string) string {
	switch strings.TrimSpace(status) {
	case reviewItemApplied:
		return reviewItemApplied
	case reviewItemDiscarded:
		return reviewItemDiscarded
	default:
		return ""
	}
}

func reviewStateLabel(status string) string {
	switch normalizeReviewItemStatus(status) {
	case reviewItemApplied:
		return "Applied"
	case reviewItemDiscarded:
		return "Discarded"
	default:
		return "Pending"
	}
}

func reviewStateClass(status string) string {
	switch normalizeReviewItemStatus(status) {
	case reviewItemApplied:
		return "review-state review-state-applied"
	case reviewItemDiscarded:
		return "review-state review-state-discarded"
	default:
		return "review-state review-state-pending"
	}
}

func reviewStateHasPending(state ingestReviewState, proposals ingest.DiffProposalResult, hasRecap bool) bool {
	return reviewStatePendingCount(state, proposals, hasRecap) > 0
}

func reviewStatePendingCount(state ingestReviewState, proposals ingest.DiffProposalResult, hasRecap bool) int {
	count := 0
	if hasRecap && state.recapStatus() == reviewItemPending {
		count++
	}
	for _, proposal := range proposals.Proposals {
		if state.proposalStatus(proposal.ID) == reviewItemPending {
			count++
		}
	}
	return count
}

func reviewStateHasApplied(state ingestReviewState, proposals ingest.DiffProposalResult, hasRecap bool) bool {
	if hasRecap && state.recapStatus() == reviewItemApplied {
		return true
	}
	for _, proposal := range proposals.Proposals {
		if state.proposalStatus(proposal.ID) == reviewItemApplied {
			return true
		}
	}
	return false
}

func proposalExists(proposals ingest.DiffProposalResult, proposalID string) bool {
	for _, proposal := range proposals.Proposals {
		if proposal.ID == proposalID {
			return true
		}
	}
	return false
}

func pendingProposalIDs(proposals ingest.DiffProposalResult, state ingestReviewState) []string {
	ids := make([]string, 0, len(proposals.Proposals))
	for _, proposal := range proposals.Proposals {
		if state.proposalStatus(proposal.ID) == reviewItemPending {
			ids = append(ids, proposal.ID)
		}
	}
	return ids
}

func ingestUsageLabel(usage storage.IngestUsage) string {
	if usage.TotalTokens == 0 && usage.Requests == 0 {
		return ""
	}
	if usage.Requests <= 1 {
		return fmt.Sprintf("%d tokens", usage.TotalTokens)
	}
	return fmt.Sprintf("%d tokens across %d requests", usage.TotalTokens, usage.Requests)
}

func (a *App) handleUpdateSessionRawNotes(w http.ResponseWriter, r *http.Request) {
	entity, ok := a.loadEntityFromPath(w, r)
	if !ok {
		return
	}
	if entity.Type != storage.EntityTypeSession {
		http.Error(w, "only sessions have raw notes", http.StatusBadRequest)
		return
	}
	if entity.ArchivedAt != nil {
		http.Error(w, "archived sessions cannot be updated", http.StatusBadRequest)
		return
	}
	if !sessionStatusAllowsNotesEdit(normalizedSessionStatus(entity.Status)) {
		http.Error(w, "session notes are read-only in this status", http.StatusBadRequest)
		return
	}
	if err := r.ParseForm(); err != nil {
		a.badRequest(w, err)
		return
	}
	if r.FormValue("intent") == "extract_mentions" || r.FormValue("intent") == "start_review" {
		a.handleExtractSessionMentions(w, r)
		return
	}
	content, err := updateEntityContentSection(entity.Content, "raw_notes", strings.TrimSpace(r.FormValue("raw_notes")))
	if err != nil {
		a.serverError(w, err)
		return
	}
	if _, err := a.store.UpdateEntity(r.Context(), entity.ID, storage.EntityUpdateInput{
		Name:              entity.Name,
		NameKnown:         entity.NameKnown,
		Status:            entity.Status,
		CurrentLocationID: entity.CurrentLocationID,
		ParentID:          entity.ParentID,
		Content:           content,
	}); err != nil {
		a.serverError(w, err)
		return
	}
	http.Redirect(w, r, "/entities/"+strconv.FormatInt(entity.ID, 10), http.StatusSeeOther)
}

func (a *App) handleExtractSessionMentions(w http.ResponseWriter, r *http.Request) {
	a.handleStartSessionReview(w, r)
}

func (a *App) handleApplyIngestRun(w http.ResponseWriter, r *http.Request) {
	a.handleApplyPendingReviewItems(w, r)
}

func (a *App) handleApplyPendingReviewItems(w http.ResponseWriter, r *http.Request) {
	a.handleReviewItemMutation(w, r, reviewMutationTarget{kind: reviewTargetAll}, reviewActionApply)
}

func (a *App) handleCompleteSessionReview(w http.ResponseWriter, r *http.Request) {
	campaign, ok := a.requireCampaign(w, r)
	if !ok {
		return
	}
	entity, ok := a.loadEntityFromPath(w, r)
	if !ok {
		return
	}
	if entity.Type != storage.EntityTypeSession {
		http.Error(w, "only session reviews can complete sessions", http.StatusBadRequest)
		return
	}
	if entity.ArchivedAt != nil {
		http.Error(w, "archived sessions cannot be completed", http.StatusBadRequest)
		return
	}
	runID, err := strconv.ParseInt(r.PathValue("runID"), 10, 64)
	if err != nil || runID == 0 {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		a.badRequest(w, err)
		return
	}
	err = a.store.WithTx(r.Context(), func(tx storage.Tx) error {
		return a.completeSessionReview(r.Context(), tx, entity.ID, runID, r.Form)
	})
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		a.renderSessionReviewPage(w, r, campaign, entity, "Complete failed: "+userFacingError(err))
		return
	}
	http.Redirect(w, r, "/entities/"+strconv.FormatInt(entity.ID, 10), http.StatusSeeOther)
}

func (a *App) completeSessionReview(ctx context.Context, tx storage.Tx, sessionID int64, runID int64, form url.Values) error {
	session, err := tx.GetEntity(ctx, sessionID)
	if err != nil {
		return err
	}
	run, err := tx.GetIngestRun(ctx, runID)
	if err != nil {
		return err
	}
	if run.SessionID != sessionID {
		return storage.ErrNotFound
	}
	if err := ensureLatestIngestRun(ctx, tx, sessionID, runID); err != nil {
		return err
	}
	if run.Status == storage.IngestRunStatusFailed || run.Status == storage.IngestRunStatusCanceled {
		return fmt.Errorf("review has %s", run.Status)
	}
	proposals, err := ingest.UnmarshalDiffProposalResult(run.ProposalOutput)
	if err != nil {
		return err
	}
	proposals = ingest.NormalizeDiffProposalResultForSession(proposals, sessionLabel(session), run.RawInput)
	recap, err := ingest.UnmarshalSessionRecapResult(run.RecapOutput)
	if err != nil {
		return err
	}
	recap = ingest.NormalizeSessionRecapResult(recap)
	hasRecap := ingest.SessionRecapHasContent(recap)
	state, err := unmarshalIngestReviewState(run.ReviewState)
	if err != nil {
		return err
	}
	pendingCount := reviewStatePendingCount(state, proposals, hasRecap)
	if pendingCount > 0 {
		if run.Status != storage.IngestRunStatusInProgress {
			return fmt.Errorf("ingest run has already been %s", run.Status)
		}
		if !ingestRunReadyForReview(run) {
			return fmt.Errorf("ingest run is still preparing")
		}
		switch form.Get("pending_action") {
		case "apply_all":
			if err := a.updateIngestReview(ctx, tx, session, runID, form, reviewMutationTarget{kind: reviewTargetAll}, reviewActionApply); err != nil {
				return err
			}
		case "discard_all":
			if err := a.updateIngestReview(ctx, tx, session, runID, form, reviewMutationTarget{kind: reviewTargetAll}, reviewActionDiscard); err != nil {
				return err
			}
		default:
			return fmt.Errorf("review has pending items")
		}
	} else if run.Status == storage.IngestRunStatusInProgress {
		if !ingestRunReadyForReview(run) {
			return fmt.Errorf("ingest run is still preparing")
		}
		if err := updateIngestRunReviewResult(ctx, tx, run, proposals, state, hasRecap); err != nil {
			return err
		}
	}
	return completeSessionTx(ctx, tx, sessionID)
}

func (a *App) handleApplyReviewRecap(w http.ResponseWriter, r *http.Request) {
	a.handleReviewItemMutation(w, r, reviewMutationTarget{kind: reviewTargetRecap}, reviewActionApply)
}

func (a *App) handleDiscardReviewRecap(w http.ResponseWriter, r *http.Request) {
	a.handleReviewItemMutation(w, r, reviewMutationTarget{kind: reviewTargetRecap}, reviewActionDiscard)
}

func (a *App) handleUndoDiscardReviewRecap(w http.ResponseWriter, r *http.Request) {
	a.handleReviewItemMutation(w, r, reviewMutationTarget{kind: reviewTargetRecap}, reviewActionUndoDiscard)
}

func (a *App) handleApplyReviewProposal(w http.ResponseWriter, r *http.Request) {
	proposalID := strings.TrimSpace(r.PathValue("proposalID"))
	if proposalID == "" {
		http.NotFound(w, r)
		return
	}
	a.handleReviewItemMutation(w, r, reviewMutationTarget{kind: reviewTargetProposal, proposalID: proposalID}, reviewActionApply)
}

func (a *App) handleDiscardReviewProposal(w http.ResponseWriter, r *http.Request) {
	proposalID := strings.TrimSpace(r.PathValue("proposalID"))
	if proposalID == "" {
		http.NotFound(w, r)
		return
	}
	a.handleReviewItemMutation(w, r, reviewMutationTarget{kind: reviewTargetProposal, proposalID: proposalID}, reviewActionDiscard)
}

func (a *App) handleUndoDiscardReviewProposal(w http.ResponseWriter, r *http.Request) {
	proposalID := strings.TrimSpace(r.PathValue("proposalID"))
	if proposalID == "" {
		http.NotFound(w, r)
		return
	}
	a.handleReviewItemMutation(w, r, reviewMutationTarget{kind: reviewTargetProposal, proposalID: proposalID}, reviewActionUndoDiscard)
}

type reviewMutationAction string

const (
	reviewActionApply       reviewMutationAction = "apply"
	reviewActionDiscard     reviewMutationAction = "discard"
	reviewActionUndoDiscard reviewMutationAction = "undo_discard"
)

type reviewMutationTarget struct {
	kind       string
	proposalID string
}

const (
	reviewTargetAll      = "all"
	reviewTargetRecap    = "recap"
	reviewTargetProposal = "proposal"
)

func (a *App) handleReviewItemMutation(w http.ResponseWriter, r *http.Request, target reviewMutationTarget, action reviewMutationAction) {
	campaign, ok := a.requireCampaign(w, r)
	if !ok {
		return
	}
	entity, ok := a.loadEntityFromPath(w, r)
	if !ok {
		return
	}
	if entity.Type != storage.EntityTypeSession {
		http.Error(w, "only session ingests can be applied", http.StatusBadRequest)
		return
	}
	if entity.ArchivedAt != nil {
		http.Error(w, "archived sessions cannot apply ingest proposals", http.StatusBadRequest)
		return
	}
	runID, err := strconv.ParseInt(r.PathValue("runID"), 10, 64)
	if err != nil || runID == 0 {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		a.badRequest(w, err)
		return
	}

	err = a.store.WithTx(r.Context(), func(tx storage.Tx) error {
		return a.updateIngestReview(r.Context(), tx, entity, runID, r.Form, target, action)
	})
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		a.renderSessionReviewPage(w, r, campaign, entity, "Review update failed: "+userFacingError(err))
		return
	}
	http.Redirect(w, r, "/entities/"+strconv.FormatInt(entity.ID, 10)+"/review", http.StatusSeeOther)
}

func (a *App) updateIngestReview(ctx context.Context, tx storage.Tx, entity storage.Entity, runID int64, form url.Values, target reviewMutationTarget, action reviewMutationAction) error {
	run, err := tx.GetIngestRun(ctx, runID)
	if err != nil {
		return err
	}
	if run.SessionID != entity.ID {
		return storage.ErrNotFound
	}
	if err := ensureLatestIngestRun(ctx, tx, entity.ID, runID); err != nil {
		return err
	}
	if run.Status != storage.IngestRunStatusInProgress {
		return fmt.Errorf("ingest run has already been %s", run.Status)
	}
	if !ingestRunReadyForReview(run) {
		return fmt.Errorf("ingest run is still preparing")
	}
	proposals, err := ingest.UnmarshalDiffProposalResult(run.ProposalOutput)
	if err != nil {
		return err
	}
	proposals = ingest.NormalizeDiffProposalResultForSession(proposals, sessionLabel(entity), run.RawInput)
	recap, err := ingest.UnmarshalSessionRecapResult(run.RecapOutput)
	if err != nil {
		return err
	}
	recap = ingest.NormalizeSessionRecapResult(recap)
	hasRecap := ingest.SessionRecapHasContent(recap)
	state, err := unmarshalIngestReviewState(run.ReviewState)
	if err != nil {
		return err
	}

	switch target.kind {
	case reviewTargetAll:
		switch action {
		case reviewActionApply:
			ids := pendingProposalIDs(proposals, state)
			proposals = applyPendingProposalFormEdits(form, proposals, state)
			if len(ids) > 0 {
				if _, err := ingest.ApplyProposals(ctx, tx, a.schema, ingest.ApplyRequest{
					SessionID:           entity.ID,
					Proposals:           proposals,
					SelectedProposalIDs: ids,
				}); err != nil {
					return err
				}
				for _, id := range ids {
					state.setProposalStatus(id, reviewItemApplied)
				}
			}
			if hasRecap && state.recapStatus() == reviewItemPending {
				if _, err := ingest.ApplySessionRecap(ctx, tx, ingest.ApplyRecapRequest{
					SessionID: entity.ID,
					Recap:     recap,
				}); err != nil {
					return err
				}
				state.setRecapStatus(reviewItemApplied)
			}
		case reviewActionDiscard:
			for _, proposal := range proposals.Proposals {
				if state.proposalStatus(proposal.ID) == reviewItemPending {
					state.setProposalStatus(proposal.ID, reviewItemDiscarded)
				}
			}
			if hasRecap && state.recapStatus() == reviewItemPending {
				state.setRecapStatus(reviewItemDiscarded)
			}
		default:
			return fmt.Errorf("unsupported review action")
		}
	case reviewTargetRecap:
		if !hasRecap {
			return storage.ErrNotFound
		}
		if err := applyReviewRecapMutation(ctx, tx, entity.ID, recap, &state, action); err != nil {
			return err
		}
	case reviewTargetProposal:
		if !proposalExists(proposals, target.proposalID) {
			return storage.ErrNotFound
		}
		var err error
		proposals, err = a.applyReviewProposalMutation(ctx, tx, entity.ID, form, proposals, &state, target.proposalID, action)
		if err != nil {
			return err
		}
	default:
		return fmt.Errorf("unsupported review target")
	}

	if err := updateIngestRunReviewResult(ctx, tx, run, proposals, state, hasRecap); err != nil {
		return err
	}
	return updateSessionStatusTx(ctx, tx, entity.ID, storage.SessionStatusReview)
}

func updateIngestRunReviewResult(ctx context.Context, tx storage.Tx, run storage.IngestRun, proposals ingest.DiffProposalResult, state ingestReviewState, hasRecap bool) error {
	proposalOutput, err := ingest.MarshalDiffProposalResult(proposals)
	if err != nil {
		return err
	}
	reviewState, err := marshalIngestReviewState(state)
	if err != nil {
		return err
	}
	status := storage.IngestRunStatusInProgress
	stage := storage.IngestStageReadyForReview
	if !reviewStateHasPending(state, proposals, hasRecap) {
		status = storage.IngestRunStatusCompleted
		stage = storage.IngestStageReviewed
		if reviewStateHasApplied(state, proposals, hasRecap) {
			stage = storage.IngestStageApplied
		}
	}
	_, err = tx.UpdateIngestRunResult(ctx, run.ID, storage.IngestRunResultInput{
		Status:           status,
		CurrentStage:     stage,
		MentionOutput:    run.MentionOutput,
		ResolutionOutput: run.ResolutionOutput,
		ContextOutput:    run.ContextOutput,
		ProposalOutput:   proposalOutput,
		ContinuityOutput: run.ContinuityOutput,
		RecapOutput:      run.RecapOutput,
		ReviewState:      reviewState,
		LLMModel:         run.LLMModel,
		Usage:            run.Usage,
		ErrorMessage:     run.ErrorMessage,
	})
	return err
}

func applyReviewRecapMutation(ctx context.Context, tx storage.Tx, sessionID int64, recap ingest.SessionRecapResult, state *ingestReviewState, action reviewMutationAction) error {
	status := state.recapStatus()
	switch action {
	case reviewActionApply:
		if status == reviewItemApplied {
			return fmt.Errorf("session log has already been applied")
		}
		if status == reviewItemDiscarded {
			return fmt.Errorf("discarded session log must be restored before applying")
		}
		if _, err := ingest.ApplySessionRecap(ctx, tx, ingest.ApplyRecapRequest{
			SessionID: sessionID,
			Recap:     recap,
		}); err != nil {
			return err
		}
		state.setRecapStatus(reviewItemApplied)
	case reviewActionDiscard:
		if status == reviewItemApplied {
			return fmt.Errorf("applied session log cannot be discarded")
		}
		state.setRecapStatus(reviewItemDiscarded)
	case reviewActionUndoDiscard:
		if status != reviewItemDiscarded {
			return fmt.Errorf("only discarded session logs can be restored")
		}
		state.setRecapStatus(reviewItemPending)
	default:
		return fmt.Errorf("unsupported review action")
	}
	return nil
}

func (a *App) applyReviewProposalMutation(ctx context.Context, tx storage.Tx, sessionID int64, form url.Values, proposals ingest.DiffProposalResult, state *ingestReviewState, proposalID string, action reviewMutationAction) (ingest.DiffProposalResult, error) {
	status := state.proposalStatus(proposalID)
	switch action {
	case reviewActionApply:
		if status == reviewItemApplied {
			return proposals, fmt.Errorf("proposal has already been applied")
		}
		if status == reviewItemDiscarded {
			return proposals, fmt.Errorf("discarded proposal must be restored before applying")
		}
		proposals = applyProposalFormEditsForID(form, proposals, proposalID)
		if _, err := ingest.ApplyProposals(ctx, tx, a.schema, ingest.ApplyRequest{
			SessionID:           sessionID,
			Proposals:           proposals,
			SelectedProposalIDs: []string{proposalID},
		}); err != nil {
			return proposals, err
		}
		state.setProposalStatus(proposalID, reviewItemApplied)
	case reviewActionDiscard:
		if status == reviewItemApplied {
			return proposals, fmt.Errorf("applied proposal cannot be discarded")
		}
		state.setProposalStatus(proposalID, reviewItemDiscarded)
	case reviewActionUndoDiscard:
		if status != reviewItemDiscarded {
			return proposals, fmt.Errorf("only discarded proposals can be restored")
		}
		state.setProposalStatus(proposalID, reviewItemPending)
	default:
		return proposals, fmt.Errorf("unsupported review action")
	}
	return proposals, nil
}

func resolutionCandidates(entities []storage.Entity) []ingest.EntityCandidate {
	candidates := make([]ingest.EntityCandidate, 0, len(entities))
	for _, entity := range entities {
		candidates = append(candidates, ingest.EntityCandidate{
			ID:       entity.ID,
			Type:     string(entity.Type),
			Name:     entity.Name,
			Archived: entity.ArchivedAt != nil,
		})
	}
	return candidates
}

func (a *App) assembleIngestContext(ctx context.Context, resolution ingest.EntityResolutionResult) (ingest.ContextAssemblyResult, error) {
	ids := resolvedEntityIDs(resolution)
	snapshots := make([]ingest.EntitySnapshot, 0, len(ids))
	for _, id := range ids {
		entity, err := a.store.GetEntity(ctx, id)
		if err != nil {
			return ingest.ContextAssemblyResult{}, fmt.Errorf("load ingest context entity %d: %w", id, err)
		}
		snapshots = append(snapshots, entitySnapshot(entity))
	}
	return ingest.AssembleContext(resolution, snapshots), nil
}

func resolvedEntityIDs(resolution ingest.EntityResolutionResult) []int64 {
	ids := make([]int64, 0, len(resolution.Mentions))
	seen := map[int64]struct{}{}
	for _, mention := range resolution.Mentions {
		if mention.Status != ingest.ResolutionStatusResolved || mention.Match == nil || mention.Match.ID == 0 {
			continue
		}
		if _, ok := seen[mention.Match.ID]; ok {
			continue
		}
		seen[mention.Match.ID] = struct{}{}
		ids = append(ids, mention.Match.ID)
	}
	return ids
}

func entitySnapshot(entity storage.Entity) ingest.EntitySnapshot {
	return ingest.EntitySnapshot{
		ID:                entity.ID,
		Type:              string(entity.Type),
		Name:              entity.Name,
		NameKnown:         entity.NameKnown,
		Status:            statusString(entity.Status),
		CurrentLocationID: entity.CurrentLocationID,
		ParentID:          entity.ParentID,
		Content:           entity.Content,
		Archived:          entity.ArchivedAt != nil,
	}
}

func (a *App) handleArchiveEntity(w http.ResponseWriter, r *http.Request) {
	a.entityLifecycleAction(w, r, true)
}

func (a *App) handleRestoreEntity(w http.ResponseWriter, r *http.Request) {
	a.entityLifecycleAction(w, r, false)
}

func (a *App) handleSetActiveSession(w http.ResponseWriter, r *http.Request) {
	entity, ok := a.loadEntityFromPath(w, r)
	if !ok {
		return
	}
	if entity.Type != storage.EntityTypeSession {
		http.Error(w, "only sessions can be active", http.StatusBadRequest)
		return
	}
	if _, err := a.store.SetActiveSession(r.Context(), entity.ID); err != nil {
		a.serverError(w, err)
		return
	}
	http.Redirect(w, r, "/entities/"+strconv.FormatInt(entity.ID, 10), http.StatusSeeOther)
}

func ensureLatestIngestRun(ctx context.Context, tx storage.Tx, sessionID int64, runID int64) error {
	runs, err := tx.ListIngestRuns(ctx, storage.IngestRunFilter{SessionID: sessionID, Limit: 1})
	if err != nil {
		return err
	}
	if len(runs) == 0 || runs[0].ID != runID {
		return storage.ErrNotFound
	}
	return nil
}

func updateSessionStatusIfLatestRun(ctx context.Context, tx storage.Tx, sessionID int64, runID int64, status string) error {
	if err := ensureLatestIngestRun(ctx, tx, sessionID, runID); err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return nil
		}
		return err
	}
	return updateSessionStatusTx(ctx, tx, sessionID, status)
}

func updateSessionStatusTx(ctx context.Context, tx storage.Tx, sessionID int64, status string) error {
	session, err := tx.GetEntity(ctx, sessionID)
	if err != nil {
		return err
	}
	if session.Type != storage.EntityTypeSession {
		return fmt.Errorf("entity %d is not a session", sessionID)
	}
	if session.ArchivedAt != nil {
		return fmt.Errorf("archived sessions cannot change status")
	}
	_, err = tx.UpdateEntity(ctx, session.ID, storage.EntityUpdateInput{
		Name:              session.Name,
		NameKnown:         session.NameKnown,
		Status:            &status,
		CurrentLocationID: session.CurrentLocationID,
		ParentID:          session.ParentID,
		Content:           session.Content,
	})
	return err
}

func completeSessionTx(ctx context.Context, tx storage.Tx, sessionID int64) error {
	return updateSessionStatusTx(ctx, tx, sessionID, storage.SessionStatusCompleted)
}

func (a *App) entityLifecycleAction(w http.ResponseWriter, r *http.Request, archive bool) {
	if _, ok := a.requireCampaign(w, r); !ok {
		return
	}
	entity, ok := a.loadEntityFromPath(w, r)
	if !ok {
		return
	}
	err := a.store.WithTx(r.Context(), func(tx storage.Tx) error {
		if archive {
			return tx.ArchiveEntity(r.Context(), entity.ID, 0)
		}
		return tx.RestoreEntity(r.Context(), entity.ID, 0)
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
