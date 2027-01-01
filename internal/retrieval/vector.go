package retrieval

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"ai-agent/internal/domain"
	"ai-agent/internal/embedding"
	"ai-agent/internal/knowledge"
)

const vectorSearchTimeout = 1500 * time.Millisecond
const vectorIndexTimeout = 10 * time.Second

type VectorRetriever struct {
	embedder  embedding.Embedder
	documents map[domain.Language][]vectorDocument
	dimension int
}

type vectorDocument struct {
	factID     domain.FactID
	vector     []float64
	normalized bool
}

func NewVectorRetriever(base *knowledge.Knowledge, embedder embedding.Embedder) (*VectorRetriever, error) {
	if base == nil || embedder == nil {
		return nil, errors.New("knowledge and embedder are required")
	}
	r := &VectorRetriever{embedder: embedder, documents: make(map[domain.Language][]vectorDocument)}
	for _, lang := range []domain.Language{domain.LanguagePortuguese, domain.LanguageEnglish} {
		var documents []vectorDocument
		var texts []string
		for _, fact := range base.Facts() {
			if fact.Sensitive {
				continue
			}
			documents = append(documents, vectorDocument{factID: fact.ID})
			texts = append(texts, fact.Statement.For(lang))
		}
		ctx, cancel := context.WithTimeout(context.Background(), vectorIndexTimeout)
		var vectors [][]float64
		var err error
		if batch, ok := embedder.(embedding.BatchEmbedder); ok {
			vectors, err = batch.EmbedBatch(ctx, texts)
		} else {
			vectors = make([][]float64, len(texts))
			for i, text := range texts {
				vectors[i], err = embedder.Embed(ctx, text)
				if err != nil {
					break
				}
			}
		}
		cancel()
		if err != nil {
			return nil, err
		}
		if len(vectors) != len(documents) {
			return nil, errors.New("embedder returned the wrong number of vectors")
		}
		dimension, err := embedding.ValidateVectors(vectors, r.dimension)
		if err != nil {
			return nil, fmt.Errorf("validate %s profile embeddings: %w", lang, err)
		}
		if r.dimension == 0 {
			r.dimension = dimension
		}
		for i := range documents {
			documents[i].vector = append([]float64(nil), vectors[i]...)
			documents[i].normalized = normalizeVector(documents[i].vector)
		}
		r.documents[lang] = documents
	}
	return r, nil
}

func (r *VectorRetriever) ModelVersion() string { return r.embedder.ModelVersion() }
func (r *VectorRetriever) IndexVersion() string { return "profile-v1/" + r.ModelVersion() }
func (r *VectorRetriever) External() bool {
	external, ok := r.embedder.(interface{ External() bool })
	return ok && external.External()
}

func (r *VectorRetriever) Search(query domain.Query, limit int) Ranking {
	ctx, cancel := context.WithTimeout(context.Background(), vectorSearchTimeout)
	defer cancel()
	ranking, err := r.SearchContext(ctx, query, limit)
	if err != nil {
		return Ranking{Source: SourceVector, ErrorCode: "vector_search_failed"}
	}
	return ranking
}

func (r *VectorRetriever) SearchContext(ctx context.Context, query domain.Query, limit int) (Ranking, error) {
	vector, err := r.embedder.Embed(ctx, query.Original)
	if err != nil {
		return Ranking{Source: SourceVector}, err
	}
	if err := embedding.ValidateVector(vector, r.dimension); err != nil {
		return Ranking{Source: SourceVector}, fmt.Errorf("validate query embedding: %w", err)
	}
	queryVector := append([]float64(nil), vector...)
	if !normalizeVector(queryVector) {
		return Ranking{Source: SourceVector}, errors.New("cosine similarity received invalid vector values")
	}
	limit = max(limit, 0)
	documents := r.documents[query.Language]
	var values []Candidate
	if limit > 0 && len(documents) > 0 {
		values = make([]Candidate, 0, min(limit, len(documents)))
	}
	for _, document := range documents {
		if err := ctx.Err(); err != nil {
			return Ranking{Source: SourceVector}, err
		}
		if !document.normalized {
			if _, err := cosine(vector, document.vector); err != nil {
				return Ranking{Source: SourceVector}, err
			}
		}
		score := normalizedDot(queryVector, document.vector)
		if score <= 0 {
			continue
		}
		values = retainTopCandidate(values, Candidate{FactID: document.factID, Language: query.Language, Score: score, Source: SourceVector}, limit)
	}
	if len(values) == 0 {
		return Ranking{Source: SourceVector}, nil
	}
	sortCandidates(values)
	return Ranking{Source: SourceVector, Candidates: values}, nil
}

func retainTopCandidate(values []Candidate, candidate Candidate, limit int) []Candidate {
	if limit <= 0 {
		return values
	}
	if len(values) < limit {
		values = append(values, candidate)
		for child := len(values) - 1; child > 0; {
			parent := (child - 1) / 2
			if !candidateWorse(values[child], values[parent]) {
				break
			}
			values[child], values[parent] = values[parent], values[child]
			child = parent
		}
		return values
	}
	if !candidateBetter(candidate, values[0]) {
		return values
	}
	values[0] = candidate
	for parent := 0; ; {
		left := 2*parent + 1
		if left >= len(values) {
			break
		}
		worst := left
		right := left + 1
		if right < len(values) && candidateWorse(values[right], values[left]) {
			worst = right
		}
		if !candidateWorse(values[worst], values[parent]) {
			break
		}
		values[parent], values[worst] = values[worst], values[parent]
		parent = worst
	}
	return values
}

func candidateBetter(left, right Candidate) bool {
	if left.Score != right.Score {
		return left.Score > right.Score
	}
	return left.FactID < right.FactID
}

func candidateWorse(left, right Candidate) bool {
	return candidateBetter(right, left)
}

func normalizeVector(vector []float64) bool {
	var norm float64
	for _, value := range vector {
		norm = math.Hypot(norm, value)
	}
	if norm == 0 || math.IsNaN(norm) || math.IsInf(norm, 0) {
		return false
	}
	for i := range vector {
		vector[i] /= norm
	}
	return true
}

func normalizedDot(a, b []float64) float64 {
	var dot float64
	for i := range a {
		dot += a[i] * b[i]
	}
	return math.Max(-1, math.Min(1, dot))
}

func cosine(a, b []float64) (float64, error) {
	if len(a) != len(b) {
		return 0, fmt.Errorf("cosine vector dimensions differ: %d and %d", len(a), len(b))
	}
	var normA, normB float64
	for i := range a {
		normA = math.Hypot(normA, a[i])
		normB = math.Hypot(normB, b[i])
	}
	if normA == 0 || normB == 0 {
		return 0, fmt.Errorf("cosine similarity is undefined for a zero vector")
	}
	if math.IsNaN(normA) || math.IsNaN(normB) || math.IsInf(normA, 0) || math.IsInf(normB, 0) {
		return 0, fmt.Errorf("cosine similarity received invalid vector values")
	}
	var dot float64
	for i := range a {
		dot += (a[i] / normA) * (b[i] / normB)
	}
	return math.Max(-1, math.Min(1, dot)), nil
}
