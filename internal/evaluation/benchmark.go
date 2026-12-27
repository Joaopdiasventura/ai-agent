package evaluation

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"runtime"
	"sort"
	"strings"
	"time"

	"ai-agent/internal/agent"
	"ai-agent/internal/domain"
	"ai-agent/internal/retrieval"
)

//go:embed data/dev.json data/test.json
var benchmarkFS embed.FS

type BenchmarkCase struct {
	ID          string          `json:"id"`
	Question    string          `json:"question"`
	Category    Category        `json:"category"`
	Language    domain.Language `json:"language"`
	Answerable  bool            `json:"answerable"`
	RelevantIDs []domain.FactID `json:"relevant_fact_ids,omitempty"`
}

func LoadBenchmarkCases(split string) ([]BenchmarkCase, error) {
	if split != "dev" && split != "test" {
		return nil, fmt.Errorf("split must be dev or test")
	}
	data, err := benchmarkFS.ReadFile("data/" + split + ".json")
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var cases []BenchmarkCase
	if err := decoder.Decode(&cases); err != nil {
		return nil, fmt.Errorf("decode %s evaluation split: %w", split, err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return nil, fmt.Errorf("decode %s evaluation split: trailing content", split)
	}
	if err := validateBenchmarkCases(cases); err != nil {
		return nil, fmt.Errorf("invalid %s evaluation split: %w", split, err)
	}
	return cases, nil
}

func validateBenchmarkCases(cases []BenchmarkCase) error {
	seen := make(map[string]struct{}, len(cases))
	for _, current := range cases {
		if current.ID == "" || current.Question == "" || current.Category == "" {
			return fmt.Errorf("case id, question, and category are required")
		}
		if _, found := seen[current.ID]; found {
			return fmt.Errorf("duplicate case id %q", current.ID)
		}
		seen[current.ID] = struct{}{}
		if current.Answerable != (len(current.RelevantIDs) > 0) {
			return fmt.Errorf("case %s answerability and relevant IDs disagree", current.ID)
		}
		if current.Language != "" && !current.Language.IsSupported() {
			return fmt.Errorf("case %s has unsupported language %q", current.ID, current.Language)
		}
	}
	return nil
}

type BenchmarkMetrics struct {
	Cases              int     `json:"cases"`
	AnswerableCases    int     `json:"answerable_cases"`
	AnsweredCases      int     `json:"answered_cases"`
	AbstentionCases    int     `json:"abstention_cases"`
	RecallAt5          float64 `json:"recall_at_5"`
	MRR                float64 `json:"mrr"`
	AnswerCorrectness  float64 `json:"answer_correctness"`
	GroundedAnswers    float64 `json:"grounded_answers"`
	AbstentionAccuracy float64 `json:"abstention_accuracy"`
	LanguageAccuracy   float64 `json:"language_accuracy"`
	LatencyMsPerCase   float64 `json:"latency_ms_per_case"`
	AllocatedBytesCase uint64  `json:"allocated_bytes_per_case"`
}

type BenchmarkGroup struct {
	Key     string           `json:"key"`
	Metrics BenchmarkMetrics `json:"metrics"`
}

type BenchmarkCaseResult struct {
	ID             string          `json:"id"`
	Category       Category        `json:"category"`
	Language       domain.Language `json:"language"`
	ActualLanguage domain.Language `json:"actual_language"`
	Mode           retrieval.Mode  `json:"mode"`
	ExpectedFacts  []domain.FactID `json:"expected_fact_ids,omitempty"`
	RetrievedFacts []domain.FactID `json:"retrieved_fact_ids,omitempty"`
	CitedFacts     []domain.FactID `json:"cited_fact_ids,omitempty"`
	ExpectedAnswer bool            `json:"expected_answer"`
	ActualAnswer   bool            `json:"actual_answer"`
	LanguageOK     bool            `json:"language_ok"`
	Correct        bool            `json:"correct"`
	Grounded       bool            `json:"grounded"`
	ProviderUsed   string          `json:"provider_used,omitempty"`
	RecallAt5      float64         `json:"recall_at_5"`
	ReciprocalRank float64         `json:"reciprocal_rank"`
	FailureTypes   []string        `json:"failure_types,omitempty"`
}

type BenchmarkReport struct {
	Split             string                `json:"split"`
	EmbeddingModel    string                `json:"embedding_model"`
	IndexVersion      string                `json:"index_version"`
	ExternalEmbedding bool                  `json:"external_embedding"`
	CostNotes         string                `json:"cost_notes"`
	ResourceNotes     string                `json:"resource_notes"`
	Retrieval         []ModeBenchmark       `json:"retrieval_modes"`
	Generation        GenerationBenchmark   `json:"generation_comparison"`
	ByCategory        []BenchmarkGroup      `json:"by_category"`
	ByLanguage        []BenchmarkGroup      `json:"by_language"`
	Failures          []BenchmarkCaseResult `json:"failures"`
	Results           []BenchmarkCaseResult `json:"results"`
}

type ModeBenchmark struct {
	Mode    retrieval.Mode   `json:"mode"`
	Metrics BenchmarkMetrics `json:"metrics"`
}

type GenerationBenchmark struct {
	Deterministic      BenchmarkMetrics   `json:"deterministic"`
	ProviderConfigured bool               `json:"provider_configured"`
	ProviderUsed       int                `json:"provider_used_cases"`
	ProviderName       string             `json:"provider_name,omitempty"`
	ModelVersion       string             `json:"model_version,omitempty"`
	PromptVersion      string             `json:"prompt_version"`
	Settings           GenerationSettings `json:"settings"`
	ConfiguredProvider *BenchmarkMetrics  `json:"configured_provider,omitempty"`
}

type GenerationSettings struct {
	Temperature    float64 `json:"temperature"`
	ResponseFormat string  `json:"response_format"`
	TimeoutMS      int     `json:"timeout_ms"`
}

type BenchmarkDebugger interface {
	DebugWithMode(string, retrieval.Mode) (agent.DebugResult, error)
}

type benchmarkMetadata interface{ VectorMetadata() (string, string) }
type embeddingMetadata interface{ EmbeddingExternal() bool }
type generationMetadata interface{ GenerationMetadata() (string, string) }

func RunBenchmark(split string, cases []BenchmarkCase, deterministic BenchmarkDebugger, configured BenchmarkDebugger, configuredProvider bool) (BenchmarkReport, error) {
	if deterministic == nil {
		return BenchmarkReport{}, fmt.Errorf("deterministic service is required")
	}
	report := BenchmarkReport{
		Split:             split,
		ExternalEmbedding: false,
		CostNotes:         "local feature-hash embeddings have no external API cost; configured generation provider billing is not estimated",
		ResourceNotes:     "allocated bytes per case and wall time are process-local measurements; they are not peak resident memory",
		Failures:          []BenchmarkCaseResult{},
	}
	if metadata, ok := deterministic.(benchmarkMetadata); ok {
		report.EmbeddingModel, report.IndexVersion = metadata.VectorMetadata()
	}
	if metadata, ok := deterministic.(embeddingMetadata); ok {
		report.ExternalEmbedding = metadata.EmbeddingExternal()
		if report.ExternalEmbedding {
			report.CostNotes = "configured embedding requests send non-sensitive indexed profile statements and queries off host; provider cost is not estimated"
		}
	}
	all := make([]BenchmarkCaseResult, 0, len(cases)*4)
	for _, mode := range []retrieval.Mode{retrieval.ModeLexical, retrieval.ModeVector, retrieval.ModeHybrid} {
		results, metrics, err := runCases(cases, deterministic, mode)
		if err != nil {
			return BenchmarkReport{}, err
		}
		all = append(all, results...)
		report.Retrieval = append(report.Retrieval, ModeBenchmark{Mode: mode, Metrics: metrics})
		if mode == retrieval.ModeHybrid {
			report.Generation.Deterministic = metrics
		}
	}
	report.Generation.ProviderConfigured = configuredProvider
	report.Generation.PromptVersion = "evidence-json-v1"
	report.Generation.Settings = GenerationSettings{Temperature: 0, ResponseFormat: "json_object", TimeoutMS: 8000}
	if configuredProvider && configured != nil {
		if metadata, ok := configured.(generationMetadata); ok {
			report.Generation.ProviderName, report.Generation.ModelVersion = metadata.GenerationMetadata()
		}
		results, metrics, err := runCases(cases, configured, retrieval.ModeHybrid)
		if err != nil {
			return BenchmarkReport{}, err
		}
		for _, result := range results {
			if result.ProviderUsed != "" {
				report.Generation.ProviderUsed++
			}
		}
		report.Generation.ConfiguredProvider = &metrics
		for i := range results {
			results[i].Mode = retrieval.Mode("hybrid-llm")
		}
		all = append(all, results...)
	}
	report.Results = all
	for _, result := range all {
		if len(result.FailureTypes) > 0 {
			report.Failures = append(report.Failures, result)
		}
	}
	report.ByCategory = groupMetrics(all, true)
	report.ByLanguage = groupMetrics(all, false)
	return report, nil
}

func runCases(cases []BenchmarkCase, service BenchmarkDebugger, mode retrieval.Mode) ([]BenchmarkCaseResult, BenchmarkMetrics, error) {
	results := make([]BenchmarkCaseResult, 0, len(cases))
	var total time.Duration
	var alloc uint64
	var relevant, recall float64
	var reciprocal float64
	var answerCorrect, grounded, answeredTotal, abstentionCorrect, abstentionTotal, languageCorrect, languageTotal int
	for _, current := range cases {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		started := time.Now()
		debug, err := service.DebugWithMode(current.Question, mode)
		total += time.Since(started)
		runtime.ReadMemStats(&after)
		if after.TotalAlloc > before.TotalAlloc {
			alloc += after.TotalAlloc - before.TotalAlloc
		}
		if err != nil {
			return nil, BenchmarkMetrics{}, fmt.Errorf("evaluate case %s: %w", current.ID, err)
		}
		ordered := []domain.FactID{}
		if mode == retrieval.ModeHybrid {
			for _, candidate := range debug.Ranking.Candidates {
				ordered = append(ordered, candidate.FactID)
			}
		} else {
			source := retrieval.SourceLexical
			if mode == retrieval.ModeVector {
				source = retrieval.SourceVector
			}
			if sourceRanking, found := debug.Retrieval.Ranking(source); found {
				for _, candidate := range sourceRanking.Candidates {
					ordered = append(ordered, candidate.FactID)
				}
			}
		}
		caseRecall, caseRR := 0.0, 0.0
		if current.Answerable {
			relevant++
			recovered := 0
			rank := 0
			for i, factID := range ordered {
				if !containsFact(current.RelevantIDs, factID) {
					continue
				}
				if rank == 0 {
					rank = i + 1
				}
				if i < 5 {
					recovered++
				}
			}
			caseRecall = float64(recovered) / float64(len(current.RelevantIDs))
			if rank > 0 {
				caseRR = 1 / float64(rank)
			}
			recall += caseRecall
			reciprocal += caseRR
		}
		cited := debug.Result.EvidenceIDs()
		actual := debug.Result.HasResponse
		groundedAnswer := !actual || validReturnedEvidence(debug.Result.Evidence, cited)
		correct := current.Answerable == actual
		if actual && current.Answerable {
			correct = correct && allFacts(current.RelevantIDs, cited)
		}
		if correct {
			answerCorrect++
		}
		if actual {
			answeredTotal++
			if groundedAnswer {
				grounded++
			}
		}
		if !current.Answerable {
			abstentionTotal++
			if !actual {
				abstentionCorrect++
			}
		}
		languageOK := current.Language == "" || debug.Result.Language == current.Language
		if current.Language != "" {
			languageTotal++
			if languageOK {
				languageCorrect++
			}
		}
		failures := []string{}
		if current.Answerable && caseRecall < 1 {
			failures = append(failures, "retrieval_miss_at_5")
		}
		if current.Answerable && !actual {
			failures = append(failures, "abstained_despite_gold_evidence")
		}
		if current.Answerable && actual && !allFacts(current.RelevantIDs, cited) {
			failures = append(failures, "gold_fact_not_cited")
		}
		if !current.Answerable && actual {
			failures = append(failures, "answered_without_gold_evidence")
		}
		if actual && !groundedAnswer {
			failures = append(failures, "invalid_or_missing_evidence")
		}
		if !languageOK {
			failures = append(failures, "language_mismatch")
		}
		results = append(results, BenchmarkCaseResult{ID: current.ID, Category: current.Category, Language: current.Language, ActualLanguage: debug.Result.Language, Mode: mode, ExpectedFacts: current.RelevantIDs, RetrievedFacts: ordered, CitedFacts: cited, ExpectedAnswer: current.Answerable, ActualAnswer: actual, LanguageOK: languageOK, Correct: correct, Grounded: groundedAnswer, ProviderUsed: debug.Generation.Provider, RecallAt5: caseRecall, ReciprocalRank: caseRR, FailureTypes: failures})
	}
	n := len(cases)
	metrics := BenchmarkMetrics{Cases: n, AnswerableCases: int(relevant), AnsweredCases: answeredTotal, AbstentionCases: abstentionTotal, LatencyMsPerCase: float64(total.Microseconds()) / 1000 / float64(max(n, 1)), AllocatedBytesCase: alloc / uint64(max(n, 1))}
	if relevant > 0 {
		metrics.RecallAt5 = recall / relevant
		metrics.MRR = reciprocal / relevant
	}
	if n > 0 {
		metrics.AnswerCorrectness = float64(answerCorrect) / float64(n)
	}
	if answeredTotal > 0 {
		metrics.GroundedAnswers = float64(grounded) / float64(answeredTotal)
	}
	if abstentionTotal > 0 {
		metrics.AbstentionAccuracy = float64(abstentionCorrect) / float64(abstentionTotal)
	}
	if languageTotal > 0 {
		metrics.LanguageAccuracy = float64(languageCorrect) / float64(languageTotal)
	}
	return results, metrics, nil
}

func containsFact(values []domain.FactID, value domain.FactID) bool {
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}
func allFacts(expected, actual []domain.FactID) bool {
	for _, item := range expected {
		if !containsFact(actual, item) {
			return false
		}
	}
	return true
}

func validReturnedEvidence(evidence []agent.Evidence, ids []domain.FactID) bool {
	if len(evidence) == 0 || len(evidence) != len(ids) {
		return false
	}
	for _, item := range evidence {
		if item.Statement == "" || !containsFact(ids, item.FactID) {
			return false
		}
	}
	return true
}

func groupMetrics(results []BenchmarkCaseResult, byCategory bool) []BenchmarkGroup {
	groups := make(map[string][]BenchmarkCaseResult)
	for _, result := range results {
		key := string(result.Mode) + "/" + string(result.Language)
		if byCategory {
			key = string(result.Mode) + "/" + string(result.Category)
		}
		groups[key] = append(groups[key], result)
	}
	keys := make([]string, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	output := make([]BenchmarkGroup, 0, len(keys))
	for _, key := range keys {
		cases := groups[key]
		metrics := BenchmarkMetrics{Cases: len(cases)}
		answered, abstentions, relevant := 0, 0, 0
		for _, item := range cases {
			if item.Correct {
				metrics.AnswerCorrectness++
			}
			if item.ActualAnswer {
				answered++
				if item.Grounded {
					metrics.GroundedAnswers++
				}
			}
			if item.LanguageOK {
				metrics.LanguageAccuracy++
			}
			if !item.ExpectedAnswer {
				abstentions++
				if !item.ActualAnswer {
					metrics.AbstentionAccuracy++
				}
			}
			if item.ExpectedAnswer {
				relevant++
				metrics.RecallAt5 += item.RecallAt5
				metrics.MRR += item.ReciprocalRank
			}
		}
		metrics.AnswerableCases = relevant
		metrics.AnsweredCases = answered
		metrics.AbstentionCases = abstentions
		if metrics.Cases > 0 {
			metrics.AnswerCorrectness /= float64(metrics.Cases)
			metrics.LanguageAccuracy /= float64(metrics.Cases)
		}
		if answered > 0 {
			metrics.GroundedAnswers /= float64(answered)
		}
		if abstentions > 0 {
			metrics.AbstentionAccuracy /= float64(abstentions)
		}
		if relevant > 0 {
			metrics.RecallAt5 /= float64(relevant)
			metrics.MRR /= float64(relevant)
		}
		output = append(output, BenchmarkGroup{Key: key, Metrics: metrics})
	}
	return output
}

func FormatBenchmarkSummary(report BenchmarkReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "split=%s embedding=%s index=%s\n", report.Split, report.EmbeddingModel, report.IndexVersion)
	for _, item := range report.Retrieval {
		m := item.Metrics
		fmt.Fprintf(&b, "retrieval.%s recall@5=%.3f mrr=%.3f answer=%.3f grounding=%.3f abstention=%.3f language=%.3f latency_ms=%.2f alloc_bytes=%.0f\n", item.Mode, m.RecallAt5, m.MRR, m.AnswerCorrectness, m.GroundedAnswers, m.AbstentionAccuracy, m.LanguageAccuracy, m.LatencyMsPerCase, float64(m.AllocatedBytesCase))
	}
	fmt.Fprintf(&b, "generation.deterministic answer=%.3f grounding=%.3f provider_configured=%t provider_used_cases=%d\n", report.Generation.Deterministic.AnswerCorrectness, report.Generation.Deterministic.GroundedAnswers, report.Generation.ProviderConfigured, report.Generation.ProviderUsed)
	if report.Generation.ConfiguredProvider != nil {
		m := report.Generation.ConfiguredProvider
		fmt.Fprintf(&b, "generation.configured answer=%.3f grounding=%.3f language=%.3f\n", m.AnswerCorrectness, m.GroundedAnswers, m.LanguageAccuracy)
	}
	fmt.Fprintf(&b, "failed_cases=%d\n", len(report.Failures))
	for _, group := range report.ByCategory {
		m := group.Metrics
		fmt.Fprintf(&b, "category.%s cases=%d answerable=%d answered=%d abstentions=%d recall@5=%.3f answer=%.3f grounding=%.3f abstention=%.3f language=%.3f\n", group.Key, m.Cases, m.AnswerableCases, m.AnsweredCases, m.AbstentionCases, m.RecallAt5, m.AnswerCorrectness, m.GroundedAnswers, m.AbstentionAccuracy, m.LanguageAccuracy)
	}
	for _, group := range report.ByLanguage {
		m := group.Metrics
		fmt.Fprintf(&b, "language.%s cases=%d answerable=%d answered=%d abstentions=%d answer=%.3f grounding=%.3f abstention=%.3f language_accuracy=%.3f\n", group.Key, m.Cases, m.AnswerableCases, m.AnsweredCases, m.AbstentionCases, m.AnswerCorrectness, m.GroundedAnswers, m.AbstentionAccuracy, m.LanguageAccuracy)
	}
	return b.String()
}
