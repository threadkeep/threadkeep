package web

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/threadkeep/threadkeep/internal/ingest"
	"github.com/threadkeep/threadkeep/internal/llm"
	schemapkg "github.com/threadkeep/threadkeep/internal/schema"
	"github.com/threadkeep/threadkeep/internal/storage"
)

type SessionReviewRunner interface {
	StartSessionReview(context.Context, SessionReviewRequest) (storage.IngestRun, error)
}

type SessionReviewRequest struct {
	Campaign storage.Campaign
	Session  storage.Entity
	RawNotes string
	Settings storage.LLMSettings
}

type localSessionReviewRunner struct {
	store       storage.Backend
	schema      schemapkg.Schema
	llmProvider func(storage.LLMSettings) (llm.Provider, error)
}

func (a *App) sessionReviewRunner() SessionReviewRunner {
	if a.reviewRunner != nil {
		return a.reviewRunner
	}
	return localSessionReviewRunner{
		store:       a.store,
		schema:      a.schema,
		llmProvider: a.llmProvider,
	}
}

func (r localSessionReviewRunner) StartSessionReview(ctx context.Context, req SessionReviewRequest) (storage.IngestRun, error) {
	if r.store == nil {
		return storage.IngestRun{}, fmt.Errorf("session review runner requires storage")
	}
	rawNotes := strings.TrimSpace(req.RawNotes)
	if req.Session.ID == 0 {
		return storage.IngestRun{}, fmt.Errorf("session id is required")
	}
	if rawNotes == "" {
		return storage.IngestRun{}, fmt.Errorf("session notes are required")
	}
	var run storage.IngestRun
	err := r.store.WithTx(ctx, func(tx storage.Tx) error {
		var err error
		run, err = tx.CreateIngestRun(ctx, storage.IngestRunInput{
			SessionID:    req.Session.ID,
			Status:       storage.IngestRunStatusInProgress,
			CurrentStage: storage.IngestStageMentionExtraction,
			RawInput:     rawNotes,
		})
		if err != nil {
			return err
		}
		return updateSessionStatusTx(ctx, tx, req.Session.ID, storage.SessionStatusProcessing)
	})
	if err != nil {
		return storage.IngestRun{}, err
	}
	go r.run(context.Background(), run.ID, req, rawNotes)
	return run, nil
}

func (r localSessionReviewRunner) run(ctx context.Context, runID int64, req SessionReviewRequest, rawNotes string) {
	ctx = storage.WithCampaignID(ctx, req.Campaign.ID)
	provider, err := r.llmProvider(req.Settings)
	if err != nil {
		r.failIngestRun(ctx, runID, err)
		return
	}
	runner := ingest.Runner{
		Store:          r.store,
		Provider:       provider,
		Model:          strings.TrimSpace(req.Settings.Model),
		SchemaPrompt:   r.schema.PromptFragment(),
		CampaignName:   req.Campaign.Name,
		CampaignSystem: req.Campaign.System,
	}
	if _, err := runner.RunInto(ctx, runID, ingest.RunRequest{
		SessionID:   req.Session.ID,
		SessionName: sessionLabel(req.Session),
		SessionText: rawNotes,
	}); err != nil {
		r.failIngestRun(ctx, runID, err)
		return
	}
	if err := r.store.WithTx(ctx, func(tx storage.Tx) error {
		return updateSessionStatusIfLatestRun(ctx, tx, req.Session.ID, runID, storage.SessionStatusReview)
	}); err != nil {
		slog.Error("mark session ready for review", "session_id", req.Session.ID, "run_id", runID, "error", err)
	}
}

func (r localSessionReviewRunner) failIngestRun(ctx context.Context, runID int64, cause error) {
	if cause == nil {
		return
	}
	if err := r.store.WithTx(ctx, func(tx storage.Tx) error {
		run, err := tx.UpdateIngestRunStatus(ctx, runID, storage.IngestRunStatusInput{
			Status:       storage.IngestRunStatusFailed,
			CurrentStage: "failed",
			ErrorMessage: userFacingError(cause),
		})
		if err != nil {
			return err
		}
		return updateSessionStatusIfLatestRun(ctx, tx, run.SessionID, runID, storage.SessionStatusReviewFailed)
	}); err != nil {
		slog.Error("mark ingest run failed", "run_id", runID, "error", err, "cause", cause)
		return
	}
	slog.Error("session review ingest failed", "run_id", runID, "error", cause)
}
