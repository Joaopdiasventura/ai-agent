package retrieval

import (
	"errors"
	"fmt"

	"ai-agent/internal/domain"
	"ai-agent/internal/embedding"
	searchindex "ai-agent/internal/index"
	"ai-agent/internal/knowledge"
)

const DefaultLimit = 20

type Retriever interface {
	Search(
		currentQuery domain.Query,
		limit int,
	) Ranking
}

type HybridRetriever struct {
	lexical *LexicalRetriever
	entity  *EntityRetriever
	concept *ConceptRetriever
	fuzzy   *FuzzyRetriever
	vector  *VectorRetriever
}

type Mode string

const (
	ModeHybrid  Mode = "hybrid"
	ModeLexical Mode = "lexical"
	ModeVector  Mode = "vector"
)

func NewHybridRetriever(
	base *knowledge.Knowledge,
	currentIndex *searchindex.Index,
) (*HybridRetriever, error) {
	return NewHybridRetrieverWithEmbedder(base, currentIndex, embedding.HashEmbedder{Dimensions: 256})
}

func NewHybridRetrieverWithEmbedder(
	base *knowledge.Knowledge,
	currentIndex *searchindex.Index,
	embedder embedding.Embedder,
) (*HybridRetriever, error) {
	if base == nil {
		return nil, errors.New(
			"knowledge base is required",
		)
	}

	if currentIndex == nil {
		return nil, errors.New(
			"index is required",
		)
	}

	entityRetriever, err :=
		NewEntityRetriever(
			base,
			currentIndex,
		)

	if err != nil {
		return nil, err
	}

	conceptRetriever, err :=
		NewConceptRetriever(
			base,
			currentIndex,
		)

	if err != nil {
		return nil, err
	}

	var vector *VectorRetriever
	if embedder != nil {
		vector, err = NewVectorRetriever(base, embedder)
		if err != nil {
			return nil, fmt.Errorf("initialize vector retrieval: %w", err)
		}
	}
	return &HybridRetriever{
		lexical: NewLexicalRetriever(
			currentIndex,
		),
		entity:  entityRetriever,
		concept: conceptRetriever,
		fuzzy: NewFuzzyRetriever(
			currentIndex,
		),
		vector: vector,
	}, nil
}

func (r *HybridRetriever) Search(
	currentQuery domain.Query,
	limit int,
) Result {
	return r.SearchMode(currentQuery, limit, ModeHybrid)
}

func (r *HybridRetriever) Vector() *VectorRetriever { return r.vector }

func (r *HybridRetriever) SearchMode(currentQuery domain.Query, limit int, mode Mode) Result {
	if limit <= 0 {
		limit = DefaultLimit
	}
	if mode == ModeLexical {
		return Result{Query: currentQuery, Rankings: []Ranking{r.lexical.Search(currentQuery, limit)}}
	}
	if mode == ModeVector {
		if r.vector == nil {
			return Result{Query: currentQuery, Rankings: []Ranking{{Source: SourceVector, ErrorCode: "vector_unavailable"}}, Fallbacks: []string{"vector_unavailable"}}
		}
		vector := r.vector.Search(currentQuery, limit)
		result := Result{Query: currentQuery, Rankings: []Ranking{vector}}
		if vector.ErrorCode != "" {
			result.Fallbacks = []string{vector.ErrorCode}
		}
		return result
	}

	rankings := []Ranking{
		r.lexical.Search(currentQuery, limit),
		r.entity.Search(currentQuery, limit),
		r.concept.Search(currentQuery, limit),
		r.fuzzy.Search(currentQuery, limit),
	}
	if r.vector != nil {
		vector := r.vector.Search(currentQuery, limit)
		fallbacks := []string{}
		if len(vector.Candidates) > 0 || vector.ErrorCode != "" {
			rankings = append(rankings, vector)
		}
		if vector.ErrorCode != "" {
			fallbacks = append(fallbacks, vector.ErrorCode)
		}
		return Result{Query: currentQuery, Rankings: rankings, Fallbacks: fallbacks}
	}
	return Result{
		Query:    currentQuery,
		Rankings: rankings,
	}
}
