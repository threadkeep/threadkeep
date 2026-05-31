package evalharness

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/threadkeep/threadkeep/internal/ingest"
	"github.com/threadkeep/threadkeep/internal/llm"
	schemapkg "github.com/threadkeep/threadkeep/internal/schema"
	"github.com/threadkeep/threadkeep/internal/seed"
	"github.com/threadkeep/threadkeep/internal/storage"
	"github.com/threadkeep/threadkeep/internal/uploadstore"
	"gopkg.in/yaml.v3"
)

type IngestCase struct {
	Name        string           `yaml:"name"`
	Description string           `yaml:"description"`
	Fixture     string           `yaml:"fixture"`
	SessionName string           `yaml:"session_name"`
	Input       string           `yaml:"input"`
	Assertions  IngestAssertions `yaml:"assertions"`
}

type IngestAssertions struct {
	Mentions   MentionAssertions    `yaml:"mentions"`
	Resolution ResolutionAssertions `yaml:"resolution"`
	Proposals  ProposalAssertions   `yaml:"proposals"`
	Continuity ContinuityAssertions `yaml:"continuity"`
}

type MentionAssertions struct {
	Include []MentionAssertion `yaml:"include"`
	Exclude []MentionAssertion `yaml:"exclude"`
}

type MentionAssertion struct {
	Text      string `yaml:"text"`
	RoughType string `yaml:"rough_type"`
}

type ResolutionAssertions struct {
	Resolved  []ResolvedAssertion `yaml:"resolved"`
	Ambiguous []TextAssertion     `yaml:"ambiguous"`
	New       []TextAssertion     `yaml:"new"`
}

type ResolvedAssertion struct {
	Text   string `yaml:"text"`
	Entity string `yaml:"entity"`
}

type TextAssertion struct {
	Text string `yaml:"text"`
}

type ProposalAssertions struct {
	Require           []ProposalAssertion `yaml:"require"`
	Forbid            []ProposalAssertion `yaml:"forbid"`
	MaxCreateEntities *int                `yaml:"max_create_entities"`
}

type ProposalAssertion struct {
	Kind               string `yaml:"kind"`
	EntityType         string `yaml:"entity_type"`
	EntityName         string `yaml:"entity_name"`
	EntityNameContains string `yaml:"entity_name_contains"`
	ChangeContains     string `yaml:"change_contains"`
}

type ContinuityAssertions struct {
	Require  []ContinuityAssertion `yaml:"require"`
	Forbid   []ContinuityAssertion `yaml:"forbid"`
	MaxTotal *int                  `yaml:"max_total"`
}

type ContinuityAssertion struct {
	Type     string `yaml:"type"`
	Severity string `yaml:"severity"`
}

type IngestRunOptions struct {
	RepoRoot  string
	Provider  llm.Provider
	Model     string
	KeepDB    bool
	OutputDir string
}

type IngestCaseReport struct {
	CaseDir     string
	Case        IngestCase
	Model       string
	Usage       storage.IngestUsage
	DBPath      string
	TempDir     string
	ArtifactDir string
	Passed      int
	Failed      int
	Assertions  []AssertionReport
}

type AssertionReport struct {
	Passed  bool
	Label   string
	Details string
}

func DiscoverIngestCases(root string, args []string) ([]string, error) {
	if len(args) > 0 {
		paths := make([]string, 0, len(args))
		for _, arg := range args {
			path, err := caseYAMLPath(root, arg)
			if err != nil {
				return nil, err
			}
			paths = append(paths, path)
		}
		return paths, nil
	}

	dir := filepath.Join(root, "eval", "ingest", "cases")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read eval cases: %w", err)
	}
	var paths []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(dir, entry.Name(), "case.yaml")
		if _, err := os.Stat(path); err == nil {
			paths = append(paths, path)
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("stat %s: %w", path, err)
		}
	}
	sort.Strings(paths)
	if len(paths) == 0 {
		return nil, fmt.Errorf("no ingest eval cases found under %s", dir)
	}
	return paths, nil
}

func LoadIngestCase(path string) (IngestCase, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return IngestCase{}, fmt.Errorf("read case %s: %w", path, err)
	}
	var c IngestCase
	if err := yaml.Unmarshal(data, &c); err != nil {
		return IngestCase{}, fmt.Errorf("parse case %s: %w", path, err)
	}
	if strings.TrimSpace(c.Name) == "" {
		return IngestCase{}, fmt.Errorf("%s: name is required", path)
	}
	if strings.TrimSpace(c.Fixture) == "" {
		return IngestCase{}, fmt.Errorf("%s: fixture is required", path)
	}
	if strings.TrimSpace(c.SessionName) == "" {
		return IngestCase{}, fmt.Errorf("%s: session_name is required", path)
	}
	if strings.TrimSpace(c.Input) == "" {
		return IngestCase{}, fmt.Errorf("%s: input is required", path)
	}
	if c.Assertions.Proposals.MaxCreateEntities != nil && *c.Assertions.Proposals.MaxCreateEntities < 0 {
		return IngestCase{}, fmt.Errorf("%s: assertions.proposals.max_create_entities cannot be negative", path)
	}
	if c.Assertions.Continuity.MaxTotal != nil && *c.Assertions.Continuity.MaxTotal < 0 {
		return IngestCase{}, fmt.Errorf("%s: assertions.continuity.max_total cannot be negative", path)
	}
	return c, nil
}

func RunIngestCase(ctx context.Context, casePath string, opts IngestRunOptions) (IngestCaseReport, error) {
	if opts.Provider == nil {
		return IngestCaseReport{}, fmt.Errorf("llm provider is required")
	}
	root := strings.TrimSpace(opts.RepoRoot)
	if root == "" {
		root = "."
	}
	c, err := LoadIngestCase(casePath)
	if err != nil {
		return IngestCaseReport{}, err
	}
	caseDir := filepath.Dir(casePath)
	notesPath := resolvePath(caseDir, c.Input)
	notes, err := os.ReadFile(notesPath)
	if err != nil {
		return IngestCaseReport{}, fmt.Errorf("%s: read input %s: %w", c.Name, notesPath, err)
	}
	fixturePath := resolvePath(root, c.Fixture)
	loadedSchema, err := schemapkg.LoadCampaign(fixturePath)
	if err != nil {
		return IngestCaseReport{}, fmt.Errorf("%s: load fixture schema: %w", c.Name, err)
	}

	tempDir, err := os.MkdirTemp("", "threadkeep-ingest-eval-*")
	if err != nil {
		return IngestCaseReport{}, fmt.Errorf("%s: create temp dir: %w", c.Name, err)
	}
	cleanup := !opts.KeepDB
	defer func() {
		if cleanup {
			_ = os.RemoveAll(tempDir)
		}
	}()

	dbPath := filepath.Join(tempDir, "campaign.db")
	sqliteStore, err := storage.OpenSQLiteWithSchema(ctx, dbPath, loadedSchema.Schema)
	if err != nil {
		return IngestCaseReport{}, fmt.Errorf("%s: open eval db: %w", c.Name, err)
	}
	var store storage.Backend = sqliteStore
	defer store.Close()
	if err := store.Migrate(ctx); err != nil {
		return IngestCaseReport{}, fmt.Errorf("%s: migrate eval db: %w", c.Name, err)
	}
	uploads := uploadstore.New(filepath.Join(tempDir, "uploads"))
	if _, err := seed.Seed(ctx, store, loadedSchema.Schema, fixturePath, seed.Options{Uploads: uploads}); err != nil {
		return IngestCaseReport{}, fmt.Errorf("%s: seed fixture: %w", c.Name, err)
	}
	campaign, err := store.GetCampaign(ctx)
	if err != nil {
		return IngestCaseReport{}, fmt.Errorf("%s: load campaign: %w", c.Name, err)
	}
	session, err := createEvalSession(ctx, store, campaign, c, string(notes))
	if err != nil {
		return IngestCaseReport{}, fmt.Errorf("%s: create eval session: %w", c.Name, err)
	}

	runner := ingest.Runner{
		Store:          store,
		Provider:       opts.Provider,
		Model:          opts.Model,
		SchemaPrompt:   loadedSchema.Schema.PromptFragment(),
		CampaignName:   campaign.Name,
		CampaignSystem: campaign.System,
	}
	result, err := runner.Run(ctx, ingest.RunRequest{
		SessionID:   session.ID,
		SessionName: c.SessionName,
		SessionText: string(notes),
	})
	if err != nil {
		return IngestCaseReport{}, fmt.Errorf("%s: run ingest: %w", c.Name, err)
	}

	report := IngestCaseReport{
		CaseDir: caseDir,
		Case:    c,
		Model:   result.Model,
		Usage:   result.Usage,
		DBPath:  dbPath,
		TempDir: tempDir,
	}
	report.Assertions = scoreAssertions(c.Assertions, result)
	for _, assertion := range report.Assertions {
		if assertion.Passed {
			report.Passed++
		} else {
			report.Failed++
		}
	}
	if strings.TrimSpace(opts.OutputDir) != "" {
		artifactDir, err := writeIngestArtifacts(root, opts.OutputDir, casePath, c, notes, result, report)
		if err != nil {
			return IngestCaseReport{}, err
		}
		report.ArtifactDir = artifactDir
	}
	if opts.KeepDB {
		cleanup = false
	}
	return report, nil
}

func createEvalSession(ctx context.Context, store storage.Backend, campaign storage.Campaign, c IngestCase, notes string) (storage.Entity, error) {
	content, err := json.Marshal(map[string]any{
		"sections": map[string]string{
			"identity":  c.SessionName,
			"raw_notes": strings.TrimSpace(notes),
		},
		"structured_fields": map[string]any{},
	})
	if err != nil {
		return storage.Entity{}, err
	}
	status := storage.SessionStatusDraft
	return store.CreateEntity(ctx, storage.EntityInput{
		Type:               storage.EntityTypeSession,
		Name:               c.SessionName,
		Status:             &status,
		Content:            content,
		CreatedInSessionID: campaign.ActiveSessionID,
	})
}

func scoreAssertions(assertions IngestAssertions, result ingest.RunResult) []AssertionReport {
	var reports []AssertionReport
	for _, want := range assertions.Mentions.Include {
		reports = append(reports, assertionReport(
			findMention(result.MentionExtraction.Result.Mentions, want),
			"mention include "+want.Text,
			"missing expected mention",
		))
	}
	for _, want := range assertions.Mentions.Exclude {
		reports = append(reports, assertionReport(
			!findMentionByText(result.MentionExtraction.Result.Mentions, want.Text),
			"mention exclude "+want.Text,
			"found excluded mention",
		))
	}
	for _, want := range assertions.Resolution.Resolved {
		reports = append(reports, assertionReport(
			findResolved(result.Resolution.Mentions, want),
			"resolution resolved "+want.Text+" -> "+want.Entity,
			"missing expected resolved match",
		))
	}
	for _, want := range assertions.Resolution.Ambiguous {
		reports = append(reports, assertionReport(
			findResolutionStatus(result.Resolution.Mentions, want.Text, ingest.ResolutionStatusAmbiguous),
			"resolution ambiguous "+want.Text,
			"missing expected ambiguity",
		))
	}
	for _, want := range assertions.Resolution.New {
		reports = append(reports, assertionReport(
			findResolutionStatus(result.Resolution.Mentions, want.Text, ingest.ResolutionStatusNew),
			"resolution new "+want.Text,
			"missing expected new classification",
		))
	}
	for _, want := range assertions.Proposals.Require {
		reports = append(reports, assertionReport(
			findProposal(result.Proposals.Result.Proposals, want),
			"proposal require "+proposalAssertionLabel(want),
			"missing expected proposal",
		))
	}
	for _, want := range assertions.Proposals.Forbid {
		reports = append(reports, assertionReport(
			!findProposal(result.Proposals.Result.Proposals, want),
			"proposal forbid "+proposalAssertionLabel(want),
			"found forbidden proposal",
		))
	}
	if assertions.Proposals.MaxCreateEntities != nil {
		got := countProposalsByKind(result.Proposals.Result.Proposals, "create_entity")
		max := *assertions.Proposals.MaxCreateEntities
		reports = append(reports, assertionReport(
			got <= max,
			fmt.Sprintf("proposal create_entity count <= %d", max),
			fmt.Sprintf("found %d create_entity proposals", got),
		))
	}
	warnings := allContinuityWarnings(result.Continuity.Result)
	for _, want := range assertions.Continuity.Require {
		reports = append(reports, assertionReport(
			findContinuity(warnings, want),
			"continuity require "+continuityAssertionLabel(want),
			"missing expected continuity warning",
		))
	}
	for _, want := range assertions.Continuity.Forbid {
		reports = append(reports, assertionReport(
			!findContinuity(warnings, want),
			"continuity forbid "+continuityAssertionLabel(want),
			"found forbidden continuity warning",
		))
	}
	if assertions.Continuity.MaxTotal != nil {
		got := len(warnings)
		max := *assertions.Continuity.MaxTotal
		reports = append(reports, assertionReport(
			got <= max,
			fmt.Sprintf("continuity warning count <= %d", max),
			fmt.Sprintf("found %d continuity warnings", got),
		))
	}
	return reports
}

func assertionReport(passed bool, label string, failedDetails string) AssertionReport {
	if passed {
		return AssertionReport{Passed: true, Label: label}
	}
	return AssertionReport{Label: label, Details: failedDetails}
}

func findMention(mentions []ingest.Mention, want MentionAssertion) bool {
	for _, mention := range mentions {
		if !sameText(mention.Text, want.Text) {
			continue
		}
		if strings.TrimSpace(want.RoughType) != "" && !roughTypesCompatible(mention.RoughType, want.RoughType) {
			continue
		}
		return true
	}
	return false
}

func findMentionByText(mentions []ingest.Mention, text string) bool {
	needle := comparable(text)
	for _, mention := range mentions {
		if strings.Contains(comparable(mention.Text), needle) {
			return true
		}
	}
	return false
}

func findResolved(resolutions []ingest.MentionResolution, want ResolvedAssertion) bool {
	for _, resolution := range resolutions {
		if !sameText(resolution.Text, want.Text) || resolution.Status != ingest.ResolutionStatusResolved || resolution.Match == nil {
			continue
		}
		if sameText(resolution.Match.Name, want.Entity) {
			return true
		}
	}
	return false
}

func findResolutionStatus(resolutions []ingest.MentionResolution, text string, status string) bool {
	for _, resolution := range resolutions {
		if sameText(resolution.Text, text) && resolution.Status == status {
			return true
		}
	}
	return false
}

func findProposal(proposals []ingest.DiffProposal, want ProposalAssertion) bool {
	for _, proposal := range proposals {
		if !matchesOptional(proposal.Kind, want.Kind, false) {
			continue
		}
		if !matchesOptional(proposal.EntityType, want.EntityType, false) {
			continue
		}
		if !matchesOptional(proposal.EntityName, want.EntityName, false) {
			continue
		}
		if !matchesOptional(proposal.EntityName, want.EntityNameContains, true) {
			continue
		}
		if strings.TrimSpace(want.ChangeContains) != "" && !proposalContains(proposal, want.ChangeContains) {
			continue
		}
		return true
	}
	return false
}

func countProposalsByKind(proposals []ingest.DiffProposal, kind string) int {
	count := 0
	for _, proposal := range proposals {
		if sameText(proposal.Kind, kind) {
			count++
		}
	}
	return count
}

func proposalContains(proposal ingest.DiffProposal, text string) bool {
	needle := comparable(text)
	if strings.Contains(comparable(proposal.Summary), needle) {
		return true
	}
	for _, change := range proposal.Changes {
		haystack := strings.Join([]string{change.Section, change.Operation, change.Field, change.Before, change.After, change.Rationale}, " ")
		if strings.Contains(comparable(haystack), needle) {
			return true
		}
	}
	return false
}

func findContinuity(warnings []ingest.ContinuityWarning, want ContinuityAssertion) bool {
	for _, warning := range warnings {
		if !matchesOptional(warning.Type, want.Type, false) {
			continue
		}
		if !matchesOptional(warning.Severity, want.Severity, false) {
			continue
		}
		return true
	}
	return false
}

func allContinuityWarnings(result ingest.ContinuityCheckResult) []ingest.ContinuityWarning {
	warnings := make([]ingest.ContinuityWarning, 0, len(result.Contradictions)+len(result.MissingDependencies)+len(result.Warnings))
	warnings = append(warnings, result.Contradictions...)
	warnings = append(warnings, result.MissingDependencies...)
	warnings = append(warnings, result.Warnings...)
	return warnings
}

func matchesOptional(value string, want string, contains bool) bool {
	want = strings.TrimSpace(want)
	if want == "" {
		return true
	}
	if contains {
		return strings.Contains(comparable(value), comparable(want))
	}
	return sameText(value, want)
}

func proposalAssertionLabel(want ProposalAssertion) string {
	parts := []string{want.Kind, want.EntityType, want.EntityName, want.EntityNameContains, want.ChangeContains}
	return strings.Join(nonEmpty(parts), " / ")
}

func continuityAssertionLabel(want ContinuityAssertion) string {
	return strings.Join(nonEmpty([]string{want.Type, want.Severity}), " / ")
}

func nonEmpty(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			out = append(out, value)
		}
	}
	return out
}

func sameText(a string, b string) bool {
	left := comparable(a)
	right := comparable(b)
	if left == right {
		return true
	}
	return stripLeadingArticle(left) == stripLeadingArticle(right)
}

func comparable(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(value)), " "))
}

func stripLeadingArticle(value string) string {
	return strings.TrimPrefix(value, "the ")
}

func roughTypesCompatible(got string, want string) bool {
	gotTypes := roughTypeSet(got)
	wantTypes := roughTypeSet(want)
	for value := range wantTypes {
		if _, ok := gotTypes[value]; ok {
			return true
		}
	}
	return false
}

func roughTypeSet(value string) map[string]struct{} {
	out := map[string]struct{}{}
	for _, part := range strings.FieldsFunc(value, func(r rune) bool {
		return r == '|' || r == ',' || r == '/' || r == ';'
	}) {
		part = strings.TrimSpace(strings.ToLower(part))
		part = strings.TrimSuffix(part, "?")
		if part == "" {
			continue
		}
		out[part] = struct{}{}
	}
	return out
}

func caseYAMLPath(root string, arg string) (string, error) {
	path := resolvePath(root, arg)
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("stat case %s: %w", path, err)
	}
	if info.IsDir() {
		path = filepath.Join(path, "case.yaml")
		if _, err := os.Stat(path); err != nil {
			return "", fmt.Errorf("stat case %s: %w", path, err)
		}
		return path, nil
	}
	return path, nil
}

func resolvePath(base string, path string) string {
	path = strings.TrimSpace(path)
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Clean(filepath.Join(base, path))
}

type ingestArtifactReport struct {
	Case       IngestCase          `json:"case"`
	Model      string              `json:"model"`
	Usage      storage.IngestUsage `json:"usage"`
	Passed     int                 `json:"passed"`
	Failed     int                 `json:"failed"`
	Assertions []AssertionReport   `json:"assertions"`
}

func writeIngestArtifacts(root string, outputDir string, casePath string, c IngestCase, notes []byte, result ingest.RunResult, report IngestCaseReport) (string, error) {
	outputRoot := resolvePath(root, outputDir)
	artifactDir := filepath.Join(outputRoot, caseArtifactName(casePath, c))
	if err := os.MkdirAll(artifactDir, 0o755); err != nil {
		return "", fmt.Errorf("%s: create artifact dir: %w", c.Name, err)
	}
	if err := os.WriteFile(filepath.Join(artifactDir, "notes.md"), notes, 0o644); err != nil {
		return "", fmt.Errorf("%s: write notes artifact: %w", c.Name, err)
	}
	if err := writePrettyJSON(filepath.Join(artifactDir, "report.json"), ingestArtifactReport{
		Case:       c,
		Model:      report.Model,
		Usage:      report.Usage,
		Passed:     report.Passed,
		Failed:     report.Failed,
		Assertions: report.Assertions,
	}); err != nil {
		return "", err
	}
	if err := writePrettyJSON(filepath.Join(artifactDir, "mentions.json"), result.MentionExtraction.Result); err != nil {
		return "", err
	}
	if err := writeRawJSONArtifact(filepath.Join(artifactDir, "mentions.raw.json"), result.MentionExtraction.Raw); err != nil {
		return "", err
	}
	if err := writePrettyJSON(filepath.Join(artifactDir, "resolution.json"), result.Resolution); err != nil {
		return "", err
	}
	if err := writePrettyJSON(filepath.Join(artifactDir, "context.json"), result.Context); err != nil {
		return "", err
	}
	if err := writePrettyJSON(filepath.Join(artifactDir, "proposals.json"), result.Proposals.Result); err != nil {
		return "", err
	}
	if err := writeRawJSONArtifact(filepath.Join(artifactDir, "proposals.raw.json"), result.Proposals.Raw); err != nil {
		return "", err
	}
	if err := writePrettyJSON(filepath.Join(artifactDir, "continuity.json"), result.Continuity.Result); err != nil {
		return "", err
	}
	if err := writeRawJSONArtifact(filepath.Join(artifactDir, "continuity.raw.json"), result.Continuity.Raw); err != nil {
		return "", err
	}
	if err := writePrettyJSON(filepath.Join(artifactDir, "recap.json"), result.Recap.Result); err != nil {
		return "", err
	}
	if err := writeRawJSONArtifact(filepath.Join(artifactDir, "recap.raw.json"), result.Recap.Raw); err != nil {
		return "", err
	}
	return artifactDir, nil
}

func writePrettyJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal artifact %s: %w", path, err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write artifact %s: %w", path, err)
	}
	return nil
}

func writeRawJSONArtifact(path string, raw json.RawMessage) error {
	if len(raw) == 0 {
		return nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		if err := os.WriteFile(path, append([]byte(raw), '\n'), 0o644); err != nil {
			return fmt.Errorf("write artifact %s: %w", path, err)
		}
		return nil
	}
	return writePrettyJSON(path, value)
}

func caseArtifactName(casePath string, c IngestCase) string {
	name := filepath.Base(filepath.Dir(casePath))
	if name == "." || name == string(filepath.Separator) || strings.TrimSpace(name) == "" {
		name = c.Name
	}
	return sanitizeArtifactName(name)
}

func sanitizeArtifactName(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var b strings.Builder
	lastDash := false
	for _, r := range value {
		ok := r >= 'a' && r <= 'z' || r >= '0' && r <= '9'
		if ok {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "case"
	}
	return out
}
