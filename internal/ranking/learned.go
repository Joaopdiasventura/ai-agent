package ranking

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"reflect"
	"sort"

	"ai-agent/internal/retrieval"
)

const (
	LearnedSchemaVersion = 1
	LearnedModelType     = "linear_pairwise_logistic_v1"
)

var learnedFeatures = []string{
	"baseline_score", "fusion_score", "feature_score",
	"lexical_present", "vector_present", "entity_present", "concept_present", "fuzzy_present",
	"source_count", "lexical_rank_reciprocal", "vector_rank_reciprocal", "entity_rank_reciprocal",
	"concept_rank_reciprocal", "fuzzy_rank_reciprocal",
	"importance", "intent", "target", "temporal", "role_relevance", "skill_relevance",
	"overview_summary", "entity_coverage", "concept_coverage", "source_diversity",
}

type learnedPayload struct {
	SchemaVersion       int       `json:"schema_version"`
	ModelType           string    `json:"model_type"`
	FeatureNames        []string  `json:"feature_names"`
	Weights             []float64 `json:"weights"`
	Bias                float64   `json:"bias"`
	TrainingFingerprint string    `json:"training_data_fingerprint"`
}

type LearnedArtifact struct {
	learnedPayload
	Checksum string `json:"checksum"`
}

type PairExample struct {
	Positive []float64
	Negative []float64
}

type PairwiseConfig struct {
	Epochs       int
	LearningRate float64
	L2           float64
}

func DefaultPairwiseConfig() PairwiseConfig {
	return PairwiseConfig{Epochs: 500, LearningRate: 0.05, L2: 0.02}
}

func LearnedFeatureNames() []string { return append([]string(nil), learnedFeatures...) }

func CandidateFeatures(candidate Candidate) []float64 {
	values := []float64{
		candidate.Score, candidate.FusionScore, candidate.FeatureScore,
		boolFloat(candidate.HasSource(retrieval.SourceLexical)),
		boolFloat(candidate.HasSource(retrieval.SourceVector)),
		boolFloat(candidate.HasSource(retrieval.SourceEntity)),
		boolFloat(candidate.HasSource(retrieval.SourceConcept)),
		boolFloat(candidate.HasSource(retrieval.SourceFuzzy)),
		float64(len(candidate.Sources)),
		rankReciprocal(candidate, retrieval.SourceLexical), rankReciprocal(candidate, retrieval.SourceVector),
		rankReciprocal(candidate, retrieval.SourceEntity), rankReciprocal(candidate, retrieval.SourceConcept), rankReciprocal(candidate, retrieval.SourceFuzzy),
	}
	for _, name := range []SignalName{SignalImportance, SignalIntent, SignalTarget, SignalTemporal, SignalRoleRelevance, SignalSkillRelevance, SignalOverviewSummary, SignalEntityCoverage, SignalConceptCoverage, SignalSourceDiversity} {
		signal, ok := candidate.Signal(name)
		if !ok {
			values = append(values, 0)
		} else {
			values = append(values, signal.Score)
		}
	}
	return values
}

func rankReciprocal(candidate Candidate, source retrieval.Source) float64 {
	if rank := candidate.SourceRanks[source]; rank > 0 {
		return 1 / float64(rank)
	}
	return 0
}

func boolFloat(value bool) float64 {
	if value {
		return 1
	}
	return 0
}

func TrainPairwise(pairs []PairExample, fingerprint string, config PairwiseConfig) (LearnedArtifact, error) {
	if len(pairs) == 0 {
		return LearnedArtifact{}, errors.New("pairwise training requires at least one within-question positive-negative pair")
	}
	if config.Epochs <= 0 || !finite(config.LearningRate) || config.LearningRate <= 0 || !finite(config.L2) || config.L2 < 0 {
		return LearnedArtifact{}, errors.New("invalid pairwise training configuration")
	}
	if !validFingerprint(fingerprint) {
		return LearnedArtifact{}, errors.New("training data fingerprint must be a SHA-256 hex digest")
	}
	width := len(learnedFeatures)
	for _, pair := range pairs {
		if len(pair.Positive) != width || len(pair.Negative) != width {
			return LearnedArtifact{}, errors.New("training pair feature dimensions do not match the model")
		}
		for _, vector := range [][]float64{pair.Positive, pair.Negative} {
			for _, value := range vector {
				if !finite(value) {
					return LearnedArtifact{}, errors.New("training features must be finite")
				}
			}
		}
	}
	weights := make([]float64, width)
	gradient := make([]float64, width)
	for epoch := 0; epoch < config.Epochs; epoch++ {
		clear(gradient)
		for _, pair := range pairs {
			margin := 0.0
			for i := range weights {
				margin += weights[i] * (pair.Positive[i] - pair.Negative[i])
			}
			coefficient := -sigmoid(-margin)
			for i := range weights {
				gradient[i] += coefficient * (pair.Positive[i] - pair.Negative[i])
			}
		}
		invPairs := 1 / float64(len(pairs))
		for i := range weights {
			gradient[i] = gradient[i]*invPairs + config.L2*weights[i]
			weights[i] -= config.LearningRate * gradient[i]
		}
	}
	return NewLearnedArtifact(weights, 0, fingerprint)
}

func sigmoid(value float64) float64 {
	if value >= 0 {
		e := math.Exp(-value)
		return 1 / (1 + e)
	}
	e := math.Exp(value)
	return e / (1 + e)
}

func NewLearnedArtifact(weights []float64, bias float64, fingerprint string) (LearnedArtifact, error) {
	artifact := LearnedArtifact{learnedPayload: learnedPayload{
		SchemaVersion: LearnedSchemaVersion, ModelType: LearnedModelType,
		FeatureNames: LearnedFeatureNames(), Weights: append([]float64(nil), weights...), Bias: bias,
		TrainingFingerprint: fingerprint,
	}}
	if err := artifact.validatePayload(); err != nil {
		return LearnedArtifact{}, err
	}
	checksum, err := artifactChecksum(artifact.learnedPayload)
	if err != nil {
		return LearnedArtifact{}, err
	}
	artifact.Checksum = checksum
	return artifact, nil
}

func (a LearnedArtifact) Validate() error {
	if err := a.validatePayload(); err != nil {
		return err
	}
	if !validFingerprint(a.Checksum) {
		return errors.New("reranker checksum is invalid")
	}
	want, err := artifactChecksum(a.learnedPayload)
	if err != nil {
		return err
	}
	if a.Checksum != want {
		return errors.New("reranker checksum mismatch")
	}
	return nil
}

func (a LearnedArtifact) validatePayload() error {
	if a.SchemaVersion != LearnedSchemaVersion || a.ModelType != LearnedModelType {
		return errors.New("unsupported reranker artifact schema or model type")
	}
	if !reflect.DeepEqual(a.FeatureNames, learnedFeatures) || len(a.Weights) != len(learnedFeatures) {
		return errors.New("reranker feature names or dimensions do not match this implementation")
	}
	if !finite(a.Bias) || !validFingerprint(a.TrainingFingerprint) {
		return errors.New("reranker parameters or training fingerprint are invalid")
	}
	for _, weight := range a.Weights {
		if !finite(weight) {
			return errors.New("reranker weights must be finite")
		}
	}
	return nil
}

func (a LearnedArtifact) Score(candidate Candidate) float64 {
	features := CandidateFeatures(candidate)
	score := a.Bias
	for i := range features {
		score += a.Weights[i] * features[i]
	}
	return score
}

func (a LearnedArtifact) Rerank(result Result) (Result, error) {
	if err := a.Validate(); err != nil {
		return Result{}, err
	}
	values := append([]Candidate(nil), result.Candidates...)
	scores := make(map[string]float64, len(values))
	for _, candidate := range values {
		scores[string(candidate.FactID)] = a.Score(candidate)
	}
	sort.SliceStable(values, func(i, j int) bool {
		left, right := scores[string(values[i].FactID)], scores[string(values[j].FactID)]
		if left != right {
			return left > right
		}
		if values[i].Score != values[j].Score {
			return values[i].Score > values[j].Score
		}
		if values[i].FusionScore != values[j].FusionScore {
			return values[i].FusionScore > values[j].FusionScore
		}
		return values[i].FactID < values[j].FactID
	})
	for i := range values {
		values[i].Rank = i + 1
	}
	result.Candidates = values
	return result, nil
}

func WriteLearnedArtifact(path string, artifact LearnedArtifact) error {
	if err := artifact.Validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(artifact, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return err
	}
	return nil
}

func LoadLearnedArtifact(path string) (LearnedArtifact, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return LearnedArtifact{}, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var artifact LearnedArtifact
	if err := decoder.Decode(&artifact); err != nil {
		return LearnedArtifact{}, fmt.Errorf("decode reranker artifact: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return LearnedArtifact{}, errors.New("reranker artifact contains trailing JSON")
	}
	if err := artifact.Validate(); err != nil {
		return LearnedArtifact{}, err
	}
	return artifact, nil
}

func artifactChecksum(payload learnedPayload) (string, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func validFingerprint(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}

func finite(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }
