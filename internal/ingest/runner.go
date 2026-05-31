package ingest

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/threadkeep/threadkeep/internal/llm"
	"github.com/threadkeep/threadkeep/internal/storage"
)

type Runner struct {
	Store          storage.Backend
	Provider       llm.Provider
	Model          string
	SchemaPrompt   string
	CampaignName   string
	CampaignSystem string
}

type RunRequest struct {
	SessionID   int64
	SessionName string
	SessionText string
}

type RunResult struct {
	MentionExtraction MentionExtractionResponse
	Resolution        EntityResolutionResult
	Context           ContextAssemblyResult
	Proposals         DiffProposalResponse
	Continuity        ContinuityCheckResponse
	Recap             SessionRecapResponse
	Usage             storage.IngestUsage
	Model             string
	StoredRun         storage.IngestRun
}

func (r Runner) Run(ctx context.Context, req RunRequest) (RunResult, error) {
	pipeline, err := r.runPipeline(ctx, req, nil)
	if err != nil {
		return RunResult{}, err
	}
	storedRun, err := r.Store.CreateIngestRun(ctx, storage.IngestRunInput{
		SessionID:        req.SessionID,
		Status:           storage.IngestRunStatusInProgress,
		CurrentStage:     storage.IngestStageReadyForReview,
		RawInput:         strings.TrimSpace(req.SessionText),
		MentionOutput:    pipeline.mentionOutput,
		ResolutionOutput: pipeline.resolutionOutput,
		ContextOutput:    pipeline.contextOutput,
		ProposalOutput:   pipeline.proposalOutput,
		ContinuityOutput: pipeline.continuityOutput,
		RecapOutput:      pipeline.recapOutput,
		LLMModel:         pipeline.model,
		Usage:            pipeline.usage,
	})
	if err != nil {
		return RunResult{}, fmt.Errorf("store ingest run: %w", err)
	}
	return pipeline.result(storedRun), nil
}

func (r Runner) RunInto(ctx context.Context, runID int64, req RunRequest) (RunResult, error) {
	if runID == 0 {
		return RunResult{}, fmt.Errorf("ingest run id is required")
	}
	if r.Store == nil {
		return RunResult{}, fmt.Errorf("ingest runner requires storage")
	}
	run, err := r.Store.GetIngestRun(ctx, runID)
	if err != nil {
		return RunResult{}, fmt.Errorf("load ingest run: %w", err)
	}
	if run.SessionID != req.SessionID {
		return RunResult{}, fmt.Errorf("ingest run does not belong to session")
	}
	if run.Status != storage.IngestRunStatusInProgress {
		return RunResult{}, fmt.Errorf("ingest run has status %s", run.Status)
	}
	updateStage := func(stage string) error {
		_, err := r.Store.UpdateIngestRunStatus(ctx, runID, storage.IngestRunStatusInput{
			Status:       storage.IngestRunStatusInProgress,
			CurrentStage: stage,
		})
		if err != nil {
			return fmt.Errorf("update ingest stage %s: %w", stage, err)
		}
		return nil
	}
	pipeline, err := r.runPipeline(ctx, req, updateStage)
	if err != nil {
		return RunResult{}, err
	}
	storedRun, err := r.Store.UpdateIngestRunResult(ctx, runID, storage.IngestRunResultInput{
		Status:           storage.IngestRunStatusInProgress,
		CurrentStage:     storage.IngestStageReadyForReview,
		MentionOutput:    pipeline.mentionOutput,
		ResolutionOutput: pipeline.resolutionOutput,
		ContextOutput:    pipeline.contextOutput,
		ProposalOutput:   pipeline.proposalOutput,
		ContinuityOutput: pipeline.continuityOutput,
		RecapOutput:      pipeline.recapOutput,
		LLMModel:         pipeline.model,
		Usage:            pipeline.usage,
	})
	if err != nil {
		return RunResult{}, fmt.Errorf("store ingest run result: %w", err)
	}
	return pipeline.result(storedRun), nil
}

type pipelineResult struct {
	mentionExtraction MentionExtractionResponse
	resolution        EntityResolutionResult
	context           ContextAssemblyResult
	proposals         DiffProposalResponse
	continuity        ContinuityCheckResponse
	recap             SessionRecapResponse
	mentionOutput     json.RawMessage
	resolutionOutput  json.RawMessage
	contextOutput     json.RawMessage
	proposalOutput    json.RawMessage
	continuityOutput  json.RawMessage
	recapOutput       json.RawMessage
	usage             storage.IngestUsage
	model             string
}

func (p pipelineResult) result(storedRun storage.IngestRun) RunResult {
	return RunResult{
		MentionExtraction: p.mentionExtraction,
		Resolution:        p.resolution,
		Context:           p.context,
		Proposals:         p.proposals,
		Continuity:        p.continuity,
		Recap:             p.recap,
		Usage:             p.usage,
		Model:             p.model,
		StoredRun:         storedRun,
	}
}

func (r Runner) runPipeline(ctx context.Context, req RunRequest, updateStage func(string) error) (pipelineResult, error) {
	if r.Store == nil {
		return pipelineResult{}, fmt.Errorf("ingest runner requires storage")
	}
	if r.Provider == nil {
		return pipelineResult{}, fmt.Errorf("ingest runner requires an LLM provider")
	}
	if req.SessionID == 0 {
		return pipelineResult{}, fmt.Errorf("session id is required")
	}
	sessionText := strings.TrimSpace(req.SessionText)
	if sessionText == "" {
		return pipelineResult{}, fmt.Errorf("session notes are required")
	}
	if updateStage != nil {
		if err := updateStage(storage.IngestStageMentionExtraction); err != nil {
			return pipelineResult{}, err
		}
	}

	extractor := MentionExtractor{Provider: r.Provider, Model: strings.TrimSpace(r.Model)}
	extracted, err := extractor.Extract(ctx, MentionExtractionRequest{
		SchemaPrompt:   r.SchemaPrompt,
		CampaignName:   r.CampaignName,
		CampaignSystem: r.CampaignSystem,
		SessionName:    req.SessionName,
		SessionText:    sessionText,
	})
	if err != nil {
		return pipelineResult{}, fmt.Errorf("mention extraction: %w", err)
	}
	mentionOutput, err := MarshalMentionExtractionResult(extracted.Result)
	if err != nil {
		return pipelineResult{}, err
	}

	allEntities, err := r.Store.ListEntities(ctx, storage.EntityFilter{IncludeArchived: true})
	if err != nil {
		return pipelineResult{}, fmt.Errorf("list entities for resolution: %w", err)
	}
	resolution := ResolveMentions(extracted.Result, ResolutionCandidates(allEntities))
	resolutionOutput, err := MarshalEntityResolutionResult(resolution)
	if err != nil {
		return pipelineResult{}, err
	}

	if updateStage != nil {
		if err := updateStage(storage.IngestStageContextAssembly); err != nil {
			return pipelineResult{}, err
		}
	}
	contextResult, err := AssembleStorageContext(ctx, r.Store, resolution)
	if err != nil {
		return pipelineResult{}, err
	}
	contextOutput, err := MarshalContextAssemblyResult(contextResult)
	if err != nil {
		return pipelineResult{}, err
	}

	if updateStage != nil {
		if err := updateStage(storage.IngestStageDiffProposal); err != nil {
			return pipelineResult{}, err
		}
	}
	proposer := DiffProposer{Provider: r.Provider, Model: strings.TrimSpace(r.Model)}
	proposed, err := proposer.Propose(ctx, DiffProposalRequest{
		SchemaPrompt:   r.SchemaPrompt,
		CampaignName:   r.CampaignName,
		CampaignSystem: r.CampaignSystem,
		SessionName:    req.SessionName,
		SessionText:    sessionText,
		Context:        contextResult,
	})
	if err != nil {
		return pipelineResult{}, fmt.Errorf("draft proposal generation: %w", err)
	}
	proposalOutput, err := MarshalDiffProposalResult(proposed.Result)
	if err != nil {
		return pipelineResult{}, err
	}

	if updateStage != nil {
		if err := updateStage(storage.IngestStageContinuityCheck); err != nil {
			return pipelineResult{}, err
		}
	}
	checker := ContinuityChecker{Provider: r.Provider, Model: strings.TrimSpace(r.Model)}
	checked, err := checker.Check(ctx, ContinuityCheckRequest{
		SchemaPrompt:   r.SchemaPrompt,
		CampaignName:   r.CampaignName,
		CampaignSystem: r.CampaignSystem,
		SessionName:    req.SessionName,
		SessionText:    sessionText,
		Context:        contextResult,
		Proposals:      proposed.Result,
	})
	if err != nil {
		return pipelineResult{}, fmt.Errorf("continuity check: %w", err)
	}
	continuityOutput, err := MarshalContinuityCheckResult(checked.Result)
	if err != nil {
		return pipelineResult{}, err
	}

	if updateStage != nil {
		if err := updateStage(storage.IngestStageSessionRecap); err != nil {
			return pipelineResult{}, err
		}
	}
	recapper := SessionRecapGenerator{Provider: r.Provider, Model: strings.TrimSpace(r.Model)}
	recapped, err := recapper.Generate(ctx, SessionRecapRequest{
		SchemaPrompt:   r.SchemaPrompt,
		CampaignName:   r.CampaignName,
		CampaignSystem: r.CampaignSystem,
		SessionName:    req.SessionName,
		SessionText:    sessionText,
		Context:        contextResult,
		Proposals:      proposed.Result,
		Continuity:     checked.Result,
	})
	if err != nil {
		return pipelineResult{}, fmt.Errorf("session recap generation: %w", err)
	}
	recapOutput, err := MarshalSessionRecapResult(recapped.Result)
	if err != nil {
		return pipelineResult{}, err
	}

	usage := IngestUsage(extracted.Usage, proposed.Usage, checked.Usage, recapped.Usage)
	model := firstModelName(extracted.Model, proposed.Model, checked.Model, recapped.Model, r.Model)
	return pipelineResult{
		mentionExtraction: extracted,
		resolution:        resolution,
		context:           contextResult,
		proposals:         proposed,
		continuity:        checked,
		recap:             recapped,
		mentionOutput:     mentionOutput,
		resolutionOutput:  resolutionOutput,
		contextOutput:     contextOutput,
		proposalOutput:    proposalOutput,
		continuityOutput:  continuityOutput,
		recapOutput:       recapOutput,
		usage:             usage,
		model:             model,
	}, nil
}

func IngestUsage(usages ...llm.Usage) storage.IngestUsage {
	var total storage.IngestUsage
	for _, usage := range usages {
		total.PromptTokens += usage.PromptTokens
		total.CompletionTokens += usage.CompletionTokens
		total.TotalTokens += usage.TotalTokens
		total.Requests += usage.Requests
	}
	return total
}

func ResolutionCandidates(entities []storage.Entity) []EntityCandidate {
	candidates := make([]EntityCandidate, 0, len(entities))
	for _, entity := range entities {
		candidates = append(candidates, EntityCandidate{
			ID:       entity.ID,
			Type:     string(entity.Type),
			Name:     entity.Name,
			Archived: entity.ArchivedAt != nil,
		})
	}
	return candidates
}

func AssembleStorageContext(ctx context.Context, store storage.Backend, resolution EntityResolutionResult) (ContextAssemblyResult, error) {
	ids := ResolvedEntityIDs(resolution)
	snapshots := make([]EntitySnapshot, 0, len(ids))
	for _, id := range ids {
		entity, err := store.GetEntity(ctx, id)
		if err != nil {
			return ContextAssemblyResult{}, fmt.Errorf("load ingest context entity %d: %w", id, err)
		}
		snapshots = append(snapshots, EntitySnapshotFromStorage(entity))
	}
	return AssembleContext(resolution, snapshots), nil
}

func ResolvedEntityIDs(resolution EntityResolutionResult) []int64 {
	ids := make([]int64, 0, len(resolution.Mentions))
	seen := map[int64]struct{}{}
	for _, mention := range resolution.Mentions {
		if mention.Status != ResolutionStatusResolved || mention.Match == nil || mention.Match.ID == 0 {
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

func EntitySnapshotFromStorage(entity storage.Entity) EntitySnapshot {
	return EntitySnapshot{
		ID:                entity.ID,
		Type:              string(entity.Type),
		Name:              entity.Name,
		NameKnown:         entity.NameKnown,
		Status:            statusValue(entity.Status),
		CurrentLocationID: entity.CurrentLocationID,
		ParentID:          entity.ParentID,
		Content:           normalizedRawJSON(json.RawMessage(entity.Content)),
		Archived:          entity.ArchivedAt != nil,
	}
}

func statusValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func firstModelName(values ...string) string {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			return value
		}
	}
	return ""
}
