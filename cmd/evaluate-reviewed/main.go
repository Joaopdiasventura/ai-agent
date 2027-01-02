package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"ai-agent/internal/agent"
	"ai-agent/internal/embedding"
	"ai-agent/internal/evaluation"
	"ai-agent/internal/ranking"
	"ai-agent/internal/retrieval"
)

func main() {
	split := flag.String("split", "dev", "reviewed split: dev or heldout")
	reviewedPath := flag.String("reviewed", "evaluation/human-review/reviewed-v1.json", "approved human-reviewed records")
	draftsPath := flag.String("drafts", "evaluation/human-review/candidates-v1.json", "unreviewed candidate questions, counted but never scored")
	outputPath := flag.String("out", "", "JSON output path (defaults to a versioned report under evaluation/reports)")
	folds := flag.Int("folds", 4, "grouped development folds for the learned reranker")
	artifactPath := flag.String("artifact", "", "optional path for the development-trained reranker artifact")
	reviewPacketPath := flag.String("review-packet-out", "", "optional local path for exact claim/evidence packets awaiting human review")
	authorizeEmbedding := flag.Bool("authorize-external-embedding", false, "authorize sending profile statements and reviewed questions to the configured embedding provider")
	flag.Parse()
	if flag.NArg() != 0 {
		fail(errors.New("evaluate-reviewed accepts flags only"))
	}
	if *split != "dev" && *split != "heldout" {
		fail(errors.New("split must be dev or heldout"))
	}
	if *folds < 2 {
		fail(errors.New("folds must be at least two"))
	}
	if *outputPath == "" {
		*outputPath = nextReportPath("evaluation/reports/human-review-v1-" + *split + ".json")
	}

	reviewSet, err := evaluation.LoadHumanReviewSet(*reviewedPath)
	if err != nil {
		fail(err)
	}
	drafts, err := evaluation.LoadCandidateDrafts(*draftsPath)
	if err != nil {
		fail(err)
	}
	cases := evaluation.FilterHumanReviewedCases(reviewSet.Cases, *split)
	reviewFingerprint, err := evaluation.TrainingFingerprint(cases)
	if err != nil {
		fail(err)
	}
	report := evaluation.HumanEvaluationReport{
		SchemaVersion: evaluation.HumanReviewSchemaVersion,
		Status:        "incomplete", Split: *split, ReviewSetVersion: reviewSet.SchemaVersion, ReviewSetFingerprint: reviewFingerprint,
		Environment: evaluation.HumanEvaluationEnvironment{
			GoVersion: runtime.Version(), OS: runtime.GOOS, Architecture: runtime.GOARCH,
			GOMAXPROCS: runtime.GOMAXPROCS(0), DefaultEmbedding: "local-feature-hash-v1",
			EmbeddingDimensions: 256, GenerationMode: "deterministic-no-provider",
			ExternalEmbeddingAuthorized: *authorizeEmbedding,
		},
		ReviewedCases: len(cases), ReviewedGroups: groupCount(cases), UnreviewedDrafts: len(drafts.Cases),
		PrimaryMetric:           "human claim entailment rate (entailed / reviewed claims)",
		Guardrail:               "false-answer and contradicted-or-unsupported-claim rates must not increase by more than 5 percentage points",
		RerankerStatus:          "not run: requires at least two reviewed development groups with usable retrieval pairs",
		SemanticEmbeddingStatus: "not run: explicit authorization and provider configuration are both required",
		Notes: []string{
			"Unreviewed candidate drafts are not scored and contain no answerability or relevant-fact labels.",
			"Existing corpus-derived evaluation labels have no verified human-review provenance and are not substituted for this set.",
			"Citation membership and lexical support are provenance checks, not semantic entailment judgments.",
			"A quality improvement is not demonstrated until paired grouped evaluation meets the primary metric and guardrails.",
		},
	}
	if len(cases) == 0 {
		report.Reason = "no approved human-reviewed cases exist for this split"
		writeReport(*outputPath, report)
		fmt.Printf("status=%s split=%s reviewed_cases=0 unreviewed_drafts=%d report=%s\n", report.Status, *split, len(drafts.Cases), *outputPath)
		return
	}

	localService, err := agent.NewWithComponents(nil, embedding.HashEmbedder{Dimensions: 256})
	if err != nil {
		fail(err)
	}
	benchCases := evaluation.BenchmarkCasesFromHuman(cases)
	baseline, err := evaluation.RunBenchmark(*split, benchCases, localService, nil, false)
	if err != nil {
		fail(err)
	}
	report.Baseline = &baseline
	outputs := make([]evaluation.ReviewedSystemOutput, 0, len(cases)*4)
	for _, variant := range []struct {
		name string
		mode retrieval.Mode
	}{{"lexical", retrieval.ModeLexical}, {"vector", retrieval.ModeVector}, {"hybrid", retrieval.ModeHybrid}} {
		current, err := evaluation.HumanSystemOutputs(cases, localService, variant.name, variant.mode)
		if err != nil {
			fail(err)
		}
		outputs = append(outputs, current...)
	}

	devCases, err := evaluation.FilterAndBenchmarkCases(reviewSet.Cases, "dev")
	if err != nil {
		fail(err)
	}
	var learned ranking.LearnedArtifact
	var learnedReady bool
	if len(devCases) >= 2 {
		devBenchmarkCases := evaluation.BenchmarkCasesFromHuman(devCases)
		experiment, artifact, experimentErr := evaluation.RunRerankerExperiment(devBenchmarkCases, localService, *folds)
		if experimentErr != nil {
			report.RerankerStatus = "incomplete: " + experimentErr.Error()
		} else {
			report.Reranker = &experiment
			learned = artifact
			learnedReady = true
			report.RerankerStatus = "evaluated with grouped development folds; remains experimental"
			if *artifactPath != "" {
				if err := os.MkdirAll(filepath.Dir(*artifactPath), 0o700); err != nil {
					fail(err)
				}
				if _, err := os.Stat(*artifactPath); err == nil {
					fail(fmt.Errorf("artifact path already exists; choose a new versioned path"))
				} else if !errors.Is(err, os.ErrNotExist) {
					fail(err)
				}
				if err := ranking.WriteLearnedArtifact(*artifactPath, artifact); err != nil {
					fail(err)
				}
			}
			if *split == "dev" {
				outputs = append(outputs, evaluation.HumanSystemOutputsFromReranker(cases, experiment.OutOfFoldCases, "hybrid_learned")...)
			}
		}
	} else {
		report.RerankerStatus = "not run: fewer than two approved development cases"
	}
	if *split == "heldout" && learnedReady {
		learnedOutputs, err := evaluation.HumanSystemOutputsWithLearned(cases, localService, learned, "hybrid_learned")
		if err != nil {
			fail(err)
		}
		outputs = append(outputs, learnedOutputs...)
	}

	for _, variant := range []string{"lexical", "vector", "hybrid", "hybrid_learned"} {
		report.HumanClaims = append(report.HumanClaims, evaluation.ScoreHumanClaims(cases, outputs, variant))
	}
	if *split == "dev" || learnedReady {
		report.AnswerMetrics = evaluation.SummarizeHumanAnswers(cases, outputs)
	}
	if *split == "dev" && learnedReady {
		report.Comparisons = append(report.Comparisons, evaluation.CompareHumanSystems(cases, outputs, "hybrid", "hybrid_learned", 2000))
	}
	report.CaseOutputs = evaluation.MergeHumanSystemOutputs(outputs)
	report.ByCategory = evaluation.SummarizeHumanGroups(cases, outputs, true)
	report.ByLanguage = evaluation.SummarizeHumanGroups(cases, outputs, false)
	if *reviewPacketPath != "" {
		writeJSON(*reviewPacketPath, struct {
			SchemaVersion string                         `json:"schema_version"`
			Note          string                         `json:"note"`
			Claims        []evaluation.ClaimReviewPacket `json:"claims"`
		}{SchemaVersion: "human-claim-review-packet-v1", Note: "Contains exact generated claims and selected evidence for human judgment; keep local and do not commit personal answer content.", Claims: evaluation.ReviewPackets(outputs)})
	}
	if len(cases) > 0 {
		report.Status = "complete"
		report.Reason = "reviewed cases were evaluated; improvement status is reported separately"
	}
	if *authorizeEmbedding {
		embedder, configErr := embedding.ConfiguredEmbedderFromEnv()
		if configErr != nil {
			report.SemanticEmbeddingStatus = "not run: provider configuration is incomplete or invalid"
		} else if embedder == nil {
			report.SemanticEmbeddingStatus = "not run: no embedding provider is configured"
		} else {
			semanticService, serviceErr := agent.NewWithComponents(nil, embedder)
			if serviceErr != nil {
				report.SemanticEmbeddingStatus = "not run: provider-backed index initialization failed"
			} else if !semanticService.EmbeddingExternal() {
				report.SemanticEmbeddingStatus = "not run: provider-backed index fell back to local feature hashing"
			} else {
				semantic, runErr := evaluation.RunBenchmark(*split, benchCases, semanticService, nil, false)
				if runErr != nil {
					report.SemanticEmbeddingStatus = "failed: provider evaluation did not complete"
				} else {
					report.SemanticEmbeddingStatus = "ran with explicit external-data authorization"
					report.SemanticEmbedding = &semantic
					model, _ := semanticService.VectorMetadata()
					report.SemanticEmbeddingModel = model
					vectorOutputs, err := evaluation.HumanSystemOutputs(cases, semanticService, "semantic_vector", retrieval.ModeVector)
					if err != nil {
						fail(err)
					}
					hybridOutputs, err := evaluation.HumanSystemOutputs(cases, semanticService, "semantic_hybrid", retrieval.ModeHybrid)
					if err != nil {
						fail(err)
					}
					outputs = append(outputs, vectorOutputs...)
					outputs = append(outputs, hybridOutputs...)
					report.HumanClaims = append(report.HumanClaims,
						evaluation.ScoreHumanClaims(cases, vectorOutputs, "semantic_vector"),
						evaluation.ScoreHumanClaims(cases, hybridOutputs, "semantic_hybrid"))
					report.AnswerMetrics = append(report.AnswerMetrics,
						evaluation.SummarizeHumanAnswers(cases, vectorOutputs)[0],
						evaluation.SummarizeHumanAnswers(cases, hybridOutputs)[0])
				}
			}
		}
	} else {
		report.SemanticEmbeddingStatus = "not run: --authorize-external-embedding was not supplied"
	}
	writeReport(*outputPath, report)
	fmt.Printf("status=%s split=%s reviewed_cases=%d groups=%d unreviewed_drafts=%d report=%s\n", report.Status, *split, len(cases), report.ReviewedGroups, len(drafts.Cases), *outputPath)
}

func groupCount(cases []evaluation.HumanReviewedCase) int {
	groups := make(map[string]struct{}, len(cases))
	for _, current := range cases {
		groups[current.GroupID] = struct{}{}
	}
	return len(groups)
}

func writeReport(path string, report evaluation.HumanEvaluationReport) {
	writeJSON(path, report)
}

func writeJSON(path string, value any) {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		fail(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		fail(err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		fail(err)
	}
	if _, err := file.Write(append(data, '\n')); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		fail(err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		fail(err)
	}
}

func nextReportPath(base string) string {
	if _, err := os.Stat(base); err == nil {
		// Preserve earlier reports; select a new machine-readable run filename.
	} else if errors.Is(err, os.ErrNotExist) {
		return base
	} else {
		fail(err)
	}
	stem := strings.TrimSuffix(base, ".json")
	for version := 2; ; version++ {
		candidate := fmt.Sprintf("%s-run-%d.json", stem, version)
		if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate
		} else if err != nil {
			fail(err)
		}
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, strings.TrimSpace(err.Error()))
	os.Exit(1)
}
