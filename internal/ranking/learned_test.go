package ranking

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ai-agent/internal/domain"
	"ai-agent/internal/retrieval"
)

func TestLearnedArtifactRoundTripAndDeterministicReranking(t *testing.T) {
	weights := make([]float64, len(LearnedFeatureNames()))
	weights[0] = 1
	fingerprint := strings.Repeat("a", 64)
	artifact, err := NewLearnedArtifact(weights, 0, fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "reranker.json")
	if err := WriteLearnedArtifact(path, artifact); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadLearnedArtifact(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(artifact, loaded) {
		t.Fatalf("artifact changed on round trip: %#v != %#v", artifact, loaded)
	}
	result := Result{Candidates: []Candidate{
		{FactID: "b", Score: 0.1},
		{FactID: "a", Score: 0.8},
	}}
	ranked, err := loaded.Rerank(result)
	if err != nil {
		t.Fatal(err)
	}
	if ranked.Candidates[0].FactID != "a" || ranked.Candidates[0].Rank != 1 || ranked.Candidates[1].Rank != 2 {
		t.Fatalf("unexpected deterministic rerank ordering: %#v", ranked.Candidates)
	}
}

func TestLearnedArtifactRejectsInvalidSchemaFeaturesParametersAndChecksum(t *testing.T) {
	valid, err := NewLearnedArtifact(make([]float64, len(LearnedFeatureNames())), 0, strings.Repeat("b", 64))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		change func(*LearnedArtifact)
	}{
		{"schema", func(a *LearnedArtifact) { a.SchemaVersion++ }},
		{"feature order", func(a *LearnedArtifact) { a.FeatureNames[0], a.FeatureNames[1] = a.FeatureNames[1], a.FeatureNames[0] }},
		{"feature dimensions", func(a *LearnedArtifact) { a.Weights = a.Weights[:len(a.Weights)-1] }},
		{"non-finite weight", func(a *LearnedArtifact) { a.Weights[0] = math.NaN() }},
		{"non-finite bias", func(a *LearnedArtifact) { a.Bias = math.Inf(1) }},
		{"checksum", func(a *LearnedArtifact) { a.Checksum = strings.Repeat("0", 64) }},
		{"fingerprint", func(a *LearnedArtifact) { a.TrainingFingerprint = "bad" }},
	}
	for _, current := range tests {
		t.Run(current.name, func(t *testing.T) {
			artifact := cloneArtifact(valid)
			current.change(&artifact)
			if err := artifact.Validate(); err == nil {
				t.Fatal("expected invalid artifact to be rejected")
			}
		})
	}

	badJSON := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(badJSON, []byte(`{"schema_version":1,"model_type":"linear_pairwise_logistic_v1"} trailing`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadLearnedArtifact(badJSON); err == nil {
		t.Fatal("expected malformed or trailing artifact data to be rejected")
	}
}

func TestPairwiseTrainingIsDeterministicAndRejectsBadPairs(t *testing.T) {
	positive := make([]float64, len(LearnedFeatureNames()))
	negative := make([]float64, len(LearnedFeatureNames()))
	positive[0] = 0.9
	negative[0] = 0.1
	pairs := []PairExample{{Positive: positive, Negative: negative}}
	fingerprint := strings.Repeat("c", 64)
	config := PairwiseConfig{Epochs: 12, LearningRate: 0.05, L2: 0.02}
	first, err := TrainPairwise(pairs, fingerprint, config)
	if err != nil {
		t.Fatal(err)
	}
	second, err := TrainPairwise(pairs, fingerprint, config)
	if err != nil {
		t.Fatal(err)
	}
	if first.Checksum != second.Checksum || !reflect.DeepEqual(first.Weights, second.Weights) {
		t.Fatal("training output was not deterministic")
	}
	if first.Weights[0] <= 0 {
		t.Fatalf("pairwise objective did not prefer its positive feature: %v", first.Weights[0])
	}
	if _, err := TrainPairwise([]PairExample{{Positive: positive[:1], Negative: negative[:1]}}, fingerprint, config); err == nil {
		t.Fatal("expected wrong pair dimensions to be rejected")
	}
	if _, err := TrainPairwise(nil, fingerprint, config); err == nil {
		t.Fatal("expected empty pair data to be rejected")
	}
}

func TestLearnedRerankerUsesBaselineAndFactIDForStableTies(t *testing.T) {
	artifact, err := NewLearnedArtifact(make([]float64, len(LearnedFeatureNames())), 0, strings.Repeat("d", 64))
	if err != nil {
		t.Fatal(err)
	}
	result := Result{Candidates: []Candidate{
		{FactID: domain.FactID("z"), Score: 0.5, FusionScore: 0.4, Sources: []retrieval.Source{retrieval.SourceLexical}},
		{FactID: domain.FactID("a"), Score: 0.5, FusionScore: 0.4, Sources: []retrieval.Source{retrieval.SourceVector}},
	}}
	first, err := artifact.Rerank(result)
	if err != nil {
		t.Fatal(err)
	}
	second, err := artifact.Rerank(result)
	if err != nil {
		t.Fatal(err)
	}
	if first.Candidates[0].FactID != "a" || first.Candidates[1].FactID != "z" || first.Candidates[0].FactID != second.Candidates[0].FactID {
		t.Fatalf("unexpected tie break: %#v", first.Candidates)
	}
}

func cloneArtifact(source LearnedArtifact) LearnedArtifact {
	copy := source
	copy.FeatureNames = append([]string(nil), source.FeatureNames...)
	copy.Weights = append([]float64(nil), source.Weights...)
	return copy
}
