package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/threadkeep/threadkeep/internal/config"
	evalharness "github.com/threadkeep/threadkeep/internal/eval"
	"github.com/threadkeep/threadkeep/internal/llm"
)

func evalCommand(ctx context.Context, cfg config.Config, args []string) error {
	if len(args) == 0 || args[0] != "ingest" {
		return fmt.Errorf("usage: threadkeep eval ingest [--keep-db] [--output-dir <path>] [case-dir-or-case-yaml ...]")
	}
	return evalIngestCommand(ctx, cfg, args[1:])
}

func evalIngestCommand(ctx context.Context, cfg config.Config, args []string) error {
	parsed, err := parseEvalIngestArgs(args)
	if err != nil {
		return err
	}
	root, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get working directory: %w", err)
	}
	casePaths, err := evalharness.DiscoverIngestCases(root, parsed.Cases)
	if err != nil {
		return err
	}

	llmCfg, source, err := resolveSmokeLLMConfig(ctx, cfg)
	if err != nil {
		return err
	}
	if err := validateSmokeLLMConfig(llmCfg, source); err != nil {
		return err
	}
	model := firstNonEmpty(llmCfg.StructuredModel, llmCfg.ChatModel, llmCfg.Model)
	if strings.TrimSpace(model) == "" {
		return fmt.Errorf("llm model is not configured; save provider settings in Threadkeep or set llm.model in threadkeep.json")
	}
	provider, err := llm.NewOpenAICompatible(llmCfg)
	if err != nil {
		return err
	}

	fmt.Printf("using LLM settings from %s\n", source)
	fmt.Printf("model: %s\n", model)
	fmt.Printf("cases: %d\n\n", len(casePaths))

	var failedCases int
	var passedAssertions int
	var failedAssertions int
	for _, casePath := range casePaths {
		report, err := evalharness.RunIngestCase(ctx, casePath, evalharness.IngestRunOptions{
			RepoRoot:  root,
			Provider:  provider,
			Model:     model,
			KeepDB:    parsed.KeepDB,
			OutputDir: parsed.OutputDir,
		})
		if err != nil {
			failedCases++
			fmt.Printf("CASE %s\n", casePath)
			fmt.Printf("  ERROR: %v\n\n", err)
			continue
		}
		if report.Failed > 0 {
			failedCases++
		}
		passedAssertions += report.Passed
		failedAssertions += report.Failed
		printIngestCaseReport(report, parsed.KeepDB)
	}

	fmt.Printf("summary: %d passed assertions, %d failed assertions, %d failed cases\n", passedAssertions, failedAssertions, failedCases)
	if failedCases > 0 || failedAssertions > 0 {
		return fmt.Errorf("ingest eval failed")
	}
	return nil
}

type evalIngestArgs struct {
	KeepDB    bool
	OutputDir string
	Cases     []string
}

func parseEvalIngestArgs(args []string) (evalIngestArgs, error) {
	var parsed evalIngestArgs
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "--keep-db":
			parsed.KeepDB = true
		case "--output-dir":
			i++
			if i >= len(args) {
				return evalIngestArgs{}, fmt.Errorf("--output-dir requires a path")
			}
			parsed.OutputDir = strings.TrimSpace(args[i])
		case "-h", "--help":
			return evalIngestArgs{}, fmt.Errorf("usage: threadkeep eval ingest [--keep-db] [--output-dir <path>] [case-dir-or-case-yaml ...]")
		default:
			if strings.HasPrefix(arg, "--output-dir=") {
				parsed.OutputDir = strings.TrimSpace(strings.TrimPrefix(arg, "--output-dir="))
				continue
			}
			if strings.HasPrefix(arg, "-") {
				return evalIngestArgs{}, fmt.Errorf("unknown eval ingest flag %q", arg)
			}
			parsed.Cases = append(parsed.Cases, arg)
		}
	}
	return parsed, nil
}

func printIngestCaseReport(report evalharness.IngestCaseReport, keepDB bool) {
	status := "PASS"
	if report.Failed > 0 {
		status = "FAIL"
	}
	fmt.Printf("CASE %s: %s\n", report.Case.Name, status)
	if report.Case.Description != "" {
		fmt.Printf("  %s\n", report.Case.Description)
	}
	fmt.Printf("  fixture: %s\n", report.Case.Fixture)
	fmt.Printf("  model: %s\n", firstNonEmpty(report.Model, "unknown"))
	if report.Usage.TotalTokens > 0 || report.Usage.Requests > 0 {
		fmt.Printf("  usage: prompt=%d completion=%d total=%d requests=%d\n", report.Usage.PromptTokens, report.Usage.CompletionTokens, report.Usage.TotalTokens, report.Usage.Requests)
	}
	if keepDB {
		fmt.Printf("  db: %s\n", report.DBPath)
	}
	if report.ArtifactDir != "" {
		fmt.Printf("  artifacts: %s\n", report.ArtifactDir)
	}
	for _, assertion := range report.Assertions {
		marker := "PASS"
		if !assertion.Passed {
			marker = "FAIL"
		}
		if assertion.Details != "" {
			fmt.Printf("  [%s] %s: %s\n", marker, assertion.Label, assertion.Details)
		} else {
			fmt.Printf("  [%s] %s\n", marker, assertion.Label)
		}
	}
	fmt.Println()
}
