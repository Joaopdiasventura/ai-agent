package retrieval

import (
	"context"
	"errors"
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
}

type vectorDocument struct {
	factID domain.FactID
	vector []float64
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
		for i := range documents {
			documents[i].vector = vectors[i]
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
		return Ranking{Source: SourceVector}
	}
	return ranking
}

func (r *VectorRetriever) SearchContext(ctx context.Context, query domain.Query, limit int) (Ranking, error) {
	vector, err := r.embedder.Embed(ctx, query.Original)
	if err != nil {
		return Ranking{Source: SourceVector}, err
	}
	values := make([]Candidate, 0, len(r.documents[query.Language]))
	for _, document := range r.documents[query.Language] {
		if err := ctx.Err(); err != nil {
			return Ranking{Source: SourceVector}, err
		}
		score := cosine(vector, document.vector)
		if score <= 0 {
			continue
		}
		values = append(values, Candidate{FactID: document.factID, Language: query.Language, Score: score, Source: SourceVector})
	}
	return Ranking{Source: SourceVector, Candidates: limitCandidates(values, limit)}, nil
}

func cosine(a, b []float64) float64 {
	if len(a) != len(b) {
		return 0
	}
	var dot float64
	for i := range a {
		dot += a[i] * b[i]
	}
	return math.Max(0, dot)
}
