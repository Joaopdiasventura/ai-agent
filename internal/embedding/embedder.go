package embedding

import (
	"context"
	"fmt"
	"hash/fnv"
	"math"

	"ai-agent/internal/language"
)

// Embedder is the narrow boundary for local or remote embedding models. Each
// returned vector must be non-empty, finite, non-zero, and dimensionally
// consistent within a model version.
type Embedder interface {
	ModelVersion() string
	Embed(context.Context, string) ([]float64, error)
}

type BatchEmbedder interface {
	EmbedBatch(context.Context, []string) ([][]float64, error)
}

// HashEmbedder is a deterministic local token feature embedding. It makes no
// network calls and is intentionally a transparent baseline, not a semantic model.
type HashEmbedder struct{ Dimensions int }

func (h HashEmbedder) ModelVersion() string { return "feature-hash-token-v1" }

func (h HashEmbedder) Embed(ctx context.Context, text string) ([]float64, error) {
	dimensions := h.Dimensions
	if dimensions < 16 {
		dimensions = 256
	}
	vector := make([]float64, dimensions)
	tokens := language.Tokenize(text)
	for i, token := range tokens {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		addFeature(vector, token, 1)
		if i+1 < len(tokens) {
			addFeature(vector, token+" "+tokens[i+1], 0.5)
		}
	}
	var norm float64
	for _, value := range vector {
		norm += value * value
	}
	if norm == 0 {
		return nil, fmt.Errorf("embedding vector has zero magnitude")
	}
	norm = math.Sqrt(norm)
	for i := range vector {
		vector[i] /= norm
	}
	if err := ValidateVector(vector, dimensions); err != nil {
		return nil, err
	}
	return vector, nil
}

func (h HashEmbedder) EmbedBatch(ctx context.Context, texts []string) ([][]float64, error) {
	result := make([][]float64, len(texts))
	for i, text := range texts {
		vector, err := h.Embed(ctx, text)
		if err != nil {
			return nil, err
		}
		result[i] = vector
	}
	return result, nil
}

func addFeature(vector []float64, feature string, weight float64) {
	hash := fnv.New64a()
	_, _ = hash.Write([]byte(feature))
	value := hash.Sum64()
	index := int(value % uint64(len(vector)))
	sign := 1.0
	if value&(1<<63) != 0 {
		sign = -1
	}
	vector[index] += sign * weight
}
