package evaluation

import (
	"context"
	"errors"
	"testing"

	"ai-agent/internal/agent"
	"ai-agent/internal/domain"
	"ai-agent/internal/generation"
	"ai-agent/internal/knowledge"
	"ai-agent/internal/retrieval"
)

type failingBenchmarkProvider struct{}

func (failingBenchmarkProvider) Name() string    { return "test-provider" }
func (failingBenchmarkProvider) Version() string { return "fake-v1" }
func (failingBenchmarkProvider) Generate(context.Context, generation.ProviderRequest) (generation.StructuredOutput, error) {
	return generation.StructuredOutput{}, errors.New("fake provider failure")
}

type failingBenchmarkEmbedder struct{}

func (failingBenchmarkEmbedder) ModelVersion() string { return "failed-remote-v1" }
func (failingBenchmarkEmbedder) External() bool       { return true }
func (failingBenchmarkEmbedder) Embed(context.Context, string) ([]float64, error) {
	return nil, errors.New("fake embedding failure")
}

func TestBenchmarkRecordsEmbeddingInitializationFallback(t *testing.T) {
	cases := []BenchmarkCase{{ID: "go", Question: "Does João know Go?", Category: CategoryCapability, Language: domain.LanguageEnglish, Answerable: true, RelevantIDs: []domain.FactID{"skill-go"}}}
	service, err := agent.NewWithComponents(nil, failingBenchmarkEmbedder{})
	if err != nil {
		t.Fatal(err)
	}
	report, err := RunBenchmark("dev-test", cases, service, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if report.ExternalEmbedding || report.EmbeddingFallback != "embedding_index_unavailable" {
		t.Fatalf("fallback metadata misreported the active embedder: %#v", report)
	}
}

func TestBenchmarkRecordsConfiguredProviderFallbacks(t *testing.T) {
	cases := []BenchmarkCase{{ID: "go", Question: "Does João know Go?", Category: CategoryCapability, Language: domain.LanguageEnglish, Answerable: true, RelevantIDs: []domain.FactID{"skill-go"}}}
	deterministic, err := agent.NewWithProvider(nil)
	if err != nil {
		t.Fatal(err)
	}
	configured, err := agent.NewWithProvider(failingBenchmarkProvider{})
	if err != nil {
		t.Fatal(err)
	}
	report, err := RunBenchmark("dev-test", cases, deterministic, configured, true)
	if err != nil {
		t.Fatal(err)
	}
	if !report.Generation.ProviderConfigured || report.Generation.ProviderUsed != 0 || report.Generation.ProviderFallbacks != 1 {
		t.Fatalf("configured provider fallback was hidden: %#v", report.Generation)
	}
	if report.Generation.ConfiguredProvider == nil || report.Generation.ConfiguredProvider.GenerationFallbackCases != 1 {
		t.Fatalf("per-case generation fallback metadata missing: %#v", report.Generation.ConfiguredProvider)
	}
}

func TestBenchmarkValidationRejectsUnknownGoldFactsAndCategories(t *testing.T) {
	base, err := knowledge.New()
	if err != nil {
		t.Fatal(err)
	}
	valid := BenchmarkCase{ID: "valid", Question: "Does João know Go?", Category: CategoryCapability, Language: domain.LanguageEnglish, Answerable: true, RelevantIDs: []domain.FactID{"skill-go"}}
	if err := validateBenchmarkCases([]BenchmarkCase{valid}, base); err != nil {
		t.Fatalf("valid case rejected: %v", err)
	}
	unknownFact := valid
	unknownFact.RelevantIDs = []domain.FactID{"missing-fact"}
	if err := validateBenchmarkCases([]BenchmarkCase{unknownFact}, base); err == nil {
		t.Fatal("expected unknown gold fact to be rejected")
	}
	unknownCategory := valid
	unknownCategory.Category = "invented"
	if err := validateBenchmarkCases([]BenchmarkCase{unknownCategory}, base); err == nil {
		t.Fatal("expected unknown evaluation category to be rejected")
	}
	unanswerableWithFacts := valid
	unanswerableWithFacts.Answerable = false
	if err := validateBenchmarkCases([]BenchmarkCase{unanswerableWithFacts}, base); err == nil {
		t.Fatal("expected contradictory answerability label to be rejected")
	}
}

func TestDevelopmentAndHeldOutSplitsAreSeparate(t *testing.T) {
	development, err := LoadBenchmarkCases("dev")
	if err != nil {
		t.Fatal(err)
	}
	heldout, err := LoadBenchmarkCases("test")
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]struct{}, len(development))
	for _, current := range development {
		seen[current.ID] = struct{}{}
	}
	for _, current := range heldout {
		if _, found := seen[current.ID]; found {
			t.Fatalf("case %s appears in both splits", current.ID)
		}
	}
	if len(development) == 0 || len(heldout) == 0 {
		t.Fatal("expected non-empty development and held-out data")
	}
}

func TestBenchmarkReportsAllRetrievalModesAndCategories(t *testing.T) {
	cases, err := LoadBenchmarkCases("dev")
	if err != nil {
		t.Fatal(err)
	}
	service, err := agent.NewWithProvider(nil)
	if err != nil {
		t.Fatal(err)
	}
	report, err := RunBenchmark("dev", cases, service, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Retrieval) != 3 {
		t.Fatalf("got %d retrieval modes", len(report.Retrieval))
	}
	for _, mode := range []retrieval.Mode{retrieval.ModeLexical, retrieval.ModeVector, retrieval.ModeHybrid} {
		found := false
		for _, result := range report.Retrieval {
			if result.Mode == mode {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing %s mode", mode)
		}
	}
	if report.EmbeddingModel == "" || report.IndexVersion == "" {
		t.Fatal("expected embedding and index versions")
	}
	if len(report.ByCategory) == 0 || len(report.ByLanguage) == 0 {
		t.Fatal("expected per-category and per-language metrics")
	}
	if len(report.MetricNotes) < 4 {
		t.Fatal("expected explicit proxy-versus-semantic metric notes")
	}
	if report.ExternalEmbedding {
		t.Fatal("local feature embedding should not be marked external")
	}
	for _, failure := range report.Failures {
		for _, kind := range failure.FailureTypes {
			switch kind {
			case "retrieval_miss_at_5", "gold_fact_not_cited", "abstained_despite_gold_evidence", "answered_without_gold_evidence", "invalid_or_missing_evidence", "unsupported_claim_citation", "language_mismatch":
			default:
				t.Fatalf("unexpected benchmark failure type %q", kind)
			}
		}
	}
	for _, result := range report.Results {
		for _, factID := range result.RetrievedFacts {
			if factID == "profile-email" || factID == "profile-phone" {
				t.Fatalf("non-contact benchmark result exposed sensitive fact ID %s", factID)
			}
		}
	}
	for _, mode := range report.Retrieval {
		if mode.Metrics.RecallAt5 < 0 || mode.Metrics.RecallAt5 > 1 || mode.Metrics.MRR < 0 || mode.Metrics.MRR > 1 || mode.Metrics.NDCGAt5 < 0 || mode.Metrics.NDCGAt5 > 1 {
			t.Fatalf("invalid retrieval metrics for %s: %#v", mode.Mode, mode.Metrics)
		}
		if mode.Metrics.CitationValidity != 1 || mode.Metrics.ClaimCitationCoverage != 1 || mode.Metrics.UnsupportedAnswers != 0 {
			t.Fatalf("claim citation metrics misreported for %s: %#v", mode.Mode, mode.Metrics)
		}
	}
}

func TestGroupedRerankerKeepsDevelopmentQuestionsWithinSingleFolds(t *testing.T) {
	cases, err := LoadBenchmarkCases("dev")
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) < 2 {
		t.Fatal("development fixture unexpectedly has fewer than two cases")
	}
	cases[0].GroupID = "test-paraphrase-family"
	cases[1].GroupID = "test-paraphrase-family"
	service, err := agent.NewWithProvider(nil)
	if err != nil {
		t.Fatal(err)
	}
	report, artifact, err := RunRerankerExperiment(cases, service, 4)
	if err != nil {
		t.Fatal(err)
	}
	if report.QuestionCount != len(cases) || report.GroupCount != len(cases)-1 || report.FoldCount != 4 || len(report.Folds) != 4 {
		t.Fatalf("unexpected grouped evaluation shape: %#v", report)
	}
	if report.Baseline.Cases != len(cases) || report.Learned.Cases != len(cases) || report.Baseline.Answerable != report.Learned.Answerable {
		t.Fatalf("baseline and learned paths did not use the same cases: %#v", report)
	}
	seenValidation := make(map[string]struct{}, len(cases))
	for _, fold := range report.Folds {
		training := make(map[string]struct{}, len(fold.TrainingCaseIDs))
		for _, id := range fold.TrainingCaseIDs {
			training[id] = struct{}{}
		}
		for _, id := range fold.ValidationCaseIDs {
			if _, leaked := training[id]; leaked {
				t.Fatalf("question %s leaked from training into fold %d validation", id, fold.Fold)
			}
			if _, duplicate := seenValidation[id]; duplicate {
				t.Fatalf("question %s was validated in multiple folds", id)
			}
			seenValidation[id] = struct{}{}
		}
		trainGroups := make(map[string]struct{}, len(fold.TrainingGroupIDs))
		for _, id := range fold.TrainingGroupIDs {
			trainGroups[id] = struct{}{}
		}
		for _, id := range fold.ValidationGroupIDs {
			if _, leaked := trainGroups[id]; leaked {
				t.Fatalf("paraphrase group %s leaked from training into fold %d validation", id, fold.Fold)
			}
		}
		if fold.TrainingPairs == 0 {
			t.Fatalf("fold %d has no within-question pairwise training data", fold.Fold)
		}
	}
	if len(seenValidation) != len(cases) {
		t.Fatalf("validation covered %d of %d dev questions", len(seenValidation), len(cases))
	}
	if err := artifact.Validate(); err != nil {
		t.Fatalf("development artifact failed validation: %v", err)
	}
}
