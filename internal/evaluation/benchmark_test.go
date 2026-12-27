package evaluation

import (
	"testing"

	"ai-agent/internal/agent"
	"ai-agent/internal/retrieval"
)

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
	if report.ExternalEmbedding {
		t.Fatal("local feature embedding should not be marked external")
	}
	for _, failure := range report.Failures {
		for _, kind := range failure.FailureTypes {
			switch kind {
			case "retrieval_miss_at_5", "gold_fact_not_cited", "abstained_despite_gold_evidence", "answered_without_gold_evidence", "invalid_or_missing_evidence", "language_mismatch":
			default:
				t.Fatalf("unexpected benchmark failure type %q", kind)
			}
		}
	}
	for _, mode := range report.Retrieval {
		if mode.Metrics.RecallAt5 < 0 || mode.Metrics.RecallAt5 > 1 || mode.Metrics.MRR < 0 || mode.Metrics.MRR > 1 {
			t.Fatalf("invalid retrieval metrics for %s: %#v", mode.Mode, mode.Metrics)
		}
	}
}
