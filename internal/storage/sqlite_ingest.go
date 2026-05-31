package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

func (s *SQLite) CreateIngestRun(ctx context.Context, input IngestRunInput) (IngestRun, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return IngestRun{}, fmt.Errorf("begin create ingest run: %w", err)
	}
	defer tx.Rollback()

	run, err := createIngestRunTx(ctx, tx, input)
	if err != nil {
		return IngestRun{}, err
	}
	if err := tx.Commit(); err != nil {
		return IngestRun{}, fmt.Errorf("commit create ingest run: %w", err)
	}
	return run, nil
}

func (s *SQLite) GetIngestRun(ctx context.Context, id int64) (IngestRun, error) {
	return getIngestRunTx(ctx, s.db, id)
}

func (s *SQLite) ListIngestRuns(ctx context.Context, filter IngestRunFilter) ([]IngestRun, error) {
	return listIngestRunsTx(ctx, s.db, filter)
}

func (s *SQLite) UpdateIngestRunStatus(ctx context.Context, id int64, input IngestRunStatusInput) (IngestRun, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return IngestRun{}, fmt.Errorf("begin update ingest run status: %w", err)
	}
	defer tx.Rollback()

	run, err := updateIngestRunStatusTx(ctx, tx, id, input)
	if err != nil {
		return IngestRun{}, err
	}
	if err := tx.Commit(); err != nil {
		return IngestRun{}, fmt.Errorf("commit update ingest run status: %w", err)
	}
	return run, nil
}

func (s *SQLite) UpdateIngestRunResult(ctx context.Context, id int64, input IngestRunResultInput) (IngestRun, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return IngestRun{}, fmt.Errorf("begin update ingest run result: %w", err)
	}
	defer tx.Rollback()

	run, err := updateIngestRunResultTx(ctx, tx, id, input)
	if err != nil {
		return IngestRun{}, err
	}
	if err := tx.Commit(); err != nil {
		return IngestRun{}, fmt.Errorf("commit update ingest run result: %w", err)
	}
	return run, nil
}

func createIngestRunTx(ctx context.Context, tx *sql.Tx, input IngestRunInput) (IngestRun, error) {
	campaignID, err := campaignIDForContext(ctx, tx)
	if err != nil {
		return IngestRun{}, err
	}
	if input.SessionID == 0 {
		return IngestRun{}, fmt.Errorf("session id is required")
	}
	if err := ensureSession(ctx, tx, input.SessionID); err != nil {
		return IngestRun{}, fmt.Errorf("session id: %w", err)
	}
	status := input.Status
	if status == "" {
		status = IngestRunStatusInProgress
	}
	if err := validateIngestRunStatus(status); err != nil {
		return IngestRun{}, err
	}
	stage := strings.TrimSpace(input.CurrentStage)
	if stage == "" {
		stage = IngestStageMentionExtraction
	}
	mentionOutput, err := normalizedJSON(input.MentionOutput)
	if err != nil {
		return IngestRun{}, fmt.Errorf("mention output: %w", err)
	}
	resolutionOutput, err := normalizedJSON(input.ResolutionOutput)
	if err != nil {
		return IngestRun{}, fmt.Errorf("resolution output: %w", err)
	}
	contextOutput, err := normalizedJSON(input.ContextOutput)
	if err != nil {
		return IngestRun{}, fmt.Errorf("context output: %w", err)
	}
	proposalOutput, err := normalizedJSON(input.ProposalOutput)
	if err != nil {
		return IngestRun{}, fmt.Errorf("proposal output: %w", err)
	}
	continuityOutput, err := normalizedJSON(input.ContinuityOutput)
	if err != nil {
		return IngestRun{}, fmt.Errorf("continuity output: %w", err)
	}
	recapOutput, err := normalizedJSON(input.RecapOutput)
	if err != nil {
		return IngestRun{}, fmt.Errorf("recap output: %w", err)
	}
	reviewState, err := normalizedJSON(input.ReviewState)
	if err != nil {
		return IngestRun{}, fmt.Errorf("review state: %w", err)
	}

	now := nowString()
	result, err := tx.ExecContext(ctx, `
		INSERT INTO ingest_runs (
			campaign_id, session_id, status, current_stage, raw_input, mention_output, resolution_output, context_output, proposal_output, continuity_output, recap_output, review_state,
			llm_model, usage_prompt_tokens, usage_completion_tokens, usage_total_tokens,
			usage_requests, error_message, created_at, updated_at
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);
	`,
		campaignID,
		input.SessionID,
		string(status),
		stage,
		input.RawInput,
		string(mentionOutput),
		string(resolutionOutput),
		string(contextOutput),
		string(proposalOutput),
		string(continuityOutput),
		string(recapOutput),
		string(reviewState),
		input.LLMModel,
		input.Usage.PromptTokens,
		input.Usage.CompletionTokens,
		input.Usage.TotalTokens,
		input.Usage.Requests,
		input.ErrorMessage,
		now,
		now,
	)
	if err != nil {
		return IngestRun{}, fmt.Errorf("insert ingest run: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return IngestRun{}, fmt.Errorf("read ingest run id: %w", err)
	}
	return getIngestRunTx(ctx, tx, id)
}

func updateIngestRunStatusTx(ctx context.Context, q queryer, id int64, input IngestRunStatusInput) (IngestRun, error) {
	campaignID, err := campaignIDForContext(ctx, q)
	if err != nil {
		return IngestRun{}, err
	}
	if id == 0 {
		return IngestRun{}, fmt.Errorf("ingest run id is required")
	}
	if input.Status == "" {
		return IngestRun{}, fmt.Errorf("ingest run status is required")
	}
	if err := validateIngestRunStatus(input.Status); err != nil {
		return IngestRun{}, err
	}
	stage := strings.TrimSpace(input.CurrentStage)
	if stage == "" {
		stage = string(input.Status)
	}
	result, err := q.ExecContext(ctx, `
		UPDATE ingest_runs
		SET status = ?, current_stage = ?, error_message = ?, updated_at = ?
		WHERE id = ? AND campaign_id = ?;
	`, string(input.Status), stage, strings.TrimSpace(input.ErrorMessage), nowString(), id, campaignID)
	if err != nil {
		return IngestRun{}, fmt.Errorf("update ingest run %d status: %w", id, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return IngestRun{}, fmt.Errorf("read updated ingest run count: %w", err)
	}
	if affected == 0 {
		return IngestRun{}, ErrNotFound
	}
	return getIngestRunTx(ctx, q, id)
}

func updateIngestRunResultTx(ctx context.Context, q queryer, id int64, input IngestRunResultInput) (IngestRun, error) {
	campaignID, err := campaignIDForContext(ctx, q)
	if err != nil {
		return IngestRun{}, err
	}
	if id == 0 {
		return IngestRun{}, fmt.Errorf("ingest run id is required")
	}
	status := input.Status
	if status == "" {
		status = IngestRunStatusInProgress
	}
	if err := validateIngestRunStatus(status); err != nil {
		return IngestRun{}, err
	}
	stage := strings.TrimSpace(input.CurrentStage)
	if stage == "" {
		stage = IngestStageReadyForReview
	}
	mentionOutput, err := normalizedJSON(input.MentionOutput)
	if err != nil {
		return IngestRun{}, fmt.Errorf("mention output: %w", err)
	}
	resolutionOutput, err := normalizedJSON(input.ResolutionOutput)
	if err != nil {
		return IngestRun{}, fmt.Errorf("resolution output: %w", err)
	}
	contextOutput, err := normalizedJSON(input.ContextOutput)
	if err != nil {
		return IngestRun{}, fmt.Errorf("context output: %w", err)
	}
	proposalOutput, err := normalizedJSON(input.ProposalOutput)
	if err != nil {
		return IngestRun{}, fmt.Errorf("proposal output: %w", err)
	}
	continuityOutput, err := normalizedJSON(input.ContinuityOutput)
	if err != nil {
		return IngestRun{}, fmt.Errorf("continuity output: %w", err)
	}
	recapOutput, err := normalizedJSON(input.RecapOutput)
	if err != nil {
		return IngestRun{}, fmt.Errorf("recap output: %w", err)
	}
	reviewState, err := normalizedJSON(input.ReviewState)
	if err != nil {
		return IngestRun{}, fmt.Errorf("review state: %w", err)
	}

	result, err := q.ExecContext(ctx, `
		UPDATE ingest_runs
		SET status = ?, current_stage = ?, mention_output = ?, resolution_output = ?, context_output = ?,
			proposal_output = ?, continuity_output = ?, recap_output = ?, review_state = ?, llm_model = ?,
			usage_prompt_tokens = ?, usage_completion_tokens = ?, usage_total_tokens = ?,
			usage_requests = ?, error_message = ?, updated_at = ?
		WHERE id = ? AND campaign_id = ?;
	`,
		string(status),
		stage,
		string(mentionOutput),
		string(resolutionOutput),
		string(contextOutput),
		string(proposalOutput),
		string(continuityOutput),
		string(recapOutput),
		string(reviewState),
		strings.TrimSpace(input.LLMModel),
		input.Usage.PromptTokens,
		input.Usage.CompletionTokens,
		input.Usage.TotalTokens,
		input.Usage.Requests,
		strings.TrimSpace(input.ErrorMessage),
		nowString(),
		id,
		campaignID,
	)
	if err != nil {
		return IngestRun{}, fmt.Errorf("update ingest run %d result: %w", id, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return IngestRun{}, fmt.Errorf("read updated ingest run result count: %w", err)
	}
	if affected == 0 {
		return IngestRun{}, ErrNotFound
	}
	return getIngestRunTx(ctx, q, id)
}

func listIngestRunsTx(ctx context.Context, q queryer, filter IngestRunFilter) ([]IngestRun, error) {
	campaignID, err := campaignIDForContext(ctx, q)
	if err != nil {
		return nil, err
	}
	clauses := []string{`campaign_id = ?`}
	args := []any{campaignID}
	if filter.SessionID != 0 {
		clauses = append(clauses, `session_id = ?`)
		args = append(args, filter.SessionID)
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	args = append(args, limit)

	rows, err := q.QueryContext(ctx, ingestRunSelectSQL+`
		WHERE `+strings.Join(clauses, ` AND `)+`
		ORDER BY created_at DESC, id DESC
		LIMIT ?;
	`, args...)
	if err != nil {
		return nil, fmt.Errorf("list ingest runs: %w", err)
	}
	defer rows.Close()

	var runs []IngestRun
	for rows.Next() {
		run, err := scanIngestRun(rows)
		if err != nil {
			return nil, fmt.Errorf("scan ingest run: %w", err)
		}
		runs = append(runs, run)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate ingest runs: %w", err)
	}
	return runs, nil
}

func getIngestRunTx(ctx context.Context, q queryer, id int64) (IngestRun, error) {
	campaignID, err := campaignIDForContext(ctx, q)
	if err != nil {
		return IngestRun{}, err
	}
	run, err := scanIngestRun(q.QueryRowContext(ctx, ingestRunSelectSQL+` WHERE id = ? AND campaign_id = ?;`, id, campaignID))
	if err != nil {
		return IngestRun{}, rowNotFound(fmt.Errorf("get ingest run %d: %w", id, err))
	}
	return run, nil
}

const ingestRunSelectSQL = `
SELECT
	id, session_id, status, current_stage, raw_input, mention_output, resolution_output, context_output, proposal_output, continuity_output, recap_output, review_state, llm_model,
	usage_prompt_tokens, usage_completion_tokens, usage_total_tokens, usage_requests,
	error_message, created_at, updated_at
FROM ingest_runs`

func scanIngestRun(row scanner) (IngestRun, error) {
	var run IngestRun
	var status string
	var mentionOutput string
	var resolutionOutput string
	var contextOutput string
	var proposalOutput string
	var continuityOutput string
	var recapOutput string
	var reviewState string
	var createdAt string
	var updatedAt string
	if err := row.Scan(
		&run.ID,
		&run.SessionID,
		&status,
		&run.CurrentStage,
		&run.RawInput,
		&mentionOutput,
		&resolutionOutput,
		&contextOutput,
		&proposalOutput,
		&continuityOutput,
		&recapOutput,
		&reviewState,
		&run.LLMModel,
		&run.Usage.PromptTokens,
		&run.Usage.CompletionTokens,
		&run.Usage.TotalTokens,
		&run.Usage.Requests,
		&run.ErrorMessage,
		&createdAt,
		&updatedAt,
	); err != nil {
		return IngestRun{}, err
	}
	if err := validateIngestRunStatus(IngestRunStatus(status)); err != nil {
		return IngestRun{}, err
	}
	if !json.Valid([]byte(mentionOutput)) {
		return IngestRun{}, fmt.Errorf("stored mention output is invalid JSON")
	}
	if !json.Valid([]byte(resolutionOutput)) {
		return IngestRun{}, fmt.Errorf("stored resolution output is invalid JSON")
	}
	if !json.Valid([]byte(contextOutput)) {
		return IngestRun{}, fmt.Errorf("stored context output is invalid JSON")
	}
	if !json.Valid([]byte(proposalOutput)) {
		return IngestRun{}, fmt.Errorf("stored proposal output is invalid JSON")
	}
	if !json.Valid([]byte(continuityOutput)) {
		return IngestRun{}, fmt.Errorf("stored continuity output is invalid JSON")
	}
	if !json.Valid([]byte(recapOutput)) {
		return IngestRun{}, fmt.Errorf("stored recap output is invalid JSON")
	}
	if !json.Valid([]byte(reviewState)) {
		return IngestRun{}, fmt.Errorf("stored review state is invalid JSON")
	}
	run.Status = IngestRunStatus(status)
	run.MentionOutput = json.RawMessage(mentionOutput)
	run.ResolutionOutput = json.RawMessage(resolutionOutput)
	run.ContextOutput = json.RawMessage(contextOutput)
	run.ProposalOutput = json.RawMessage(proposalOutput)
	run.ContinuityOutput = json.RawMessage(continuityOutput)
	run.RecapOutput = json.RawMessage(recapOutput)
	run.ReviewState = json.RawMessage(reviewState)
	parsedCreatedAt, err := parseTime(createdAt)
	if err != nil {
		return IngestRun{}, fmt.Errorf("parse ingest run created_at: %w", err)
	}
	parsedUpdatedAt, err := parseTime(updatedAt)
	if err != nil {
		return IngestRun{}, fmt.Errorf("parse ingest run updated_at: %w", err)
	}
	run.CreatedAt = parsedCreatedAt
	run.UpdatedAt = parsedUpdatedAt
	return run, nil
}

func validateIngestRunStatus(status IngestRunStatus) error {
	switch status {
	case IngestRunStatusInProgress, IngestRunStatusCompleted, IngestRunStatusCanceled, IngestRunStatusFailed:
		return nil
	default:
		return fmt.Errorf("invalid ingest run status %q", status)
	}
}
