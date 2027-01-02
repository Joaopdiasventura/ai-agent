package ranking

import (
	"strings"
	"testing"

	"ai-agent/internal/embedding"
	"ai-agent/internal/index"
	"ai-agent/internal/knowledge"
	"ai-agent/internal/ontology"
	"ai-agent/internal/query"
	"ai-agent/internal/retrieval"
)

func BenchmarkHybridRanking(b *testing.B) {
	base, err := knowledge.New()
	if err != nil {
		b.Fatal(err)
	}
	currentOntology, err := ontology.New()
	if err != nil {
		b.Fatal(err)
	}
	currentIndex, err := index.New(base, currentOntology)
	if err != nil {
		b.Fatal(err)
	}
	analyzer, err := query.NewAnalyzer(base, currentOntology)
	if err != nil {
		b.Fatal(err)
	}
	retriever, err := retrieval.NewHybridRetrieverWithEmbedder(base, currentIndex, embedding.HashEmbedder{Dimensions: 256})
	if err != nil {
		b.Fatal(err)
	}
	ranker, err := New(base)
	if err != nil {
		b.Fatal(err)
	}
	currentQuery := analyzer.Analyze("Where did João use Kafka?")
	retrievalResult := retriever.Search(currentQuery, 80)
	b.ReportAllocs()

	for b.Loop() {
		_ = ranker.Rank(retrievalResult, 40)
	}
}

func BenchmarkLearnedReranking(b *testing.B) {
	environment := benchmarkRankingEnvironment(b)
	currentQuery := environment.analyzer.Analyze("Where did João use Kafka?")
	retrievalResult := environment.retriever.Search(currentQuery, 80)
	candidates := environment.ranker.Rank(retrievalResult, 40)
	weights := make([]float64, len(LearnedFeatureNames()))
	artifact, err := NewLearnedArtifact(weights, 0, strings.Repeat("0", 64))
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := artifact.Rerank(candidates); err != nil {
			b.Fatal(err)
		}
	}
}

func benchmarkRankingEnvironment(b *testing.B) testEnvironment {
	b.Helper()
	base, err := knowledge.New()
	if err != nil {
		b.Fatal(err)
	}
	currentOntology, err := ontology.New()
	if err != nil {
		b.Fatal(err)
	}
	currentIndex, err := index.New(base, currentOntology)
	if err != nil {
		b.Fatal(err)
	}
	analyzer, err := query.NewAnalyzer(base, currentOntology)
	if err != nil {
		b.Fatal(err)
	}
	retriever, err := retrieval.NewHybridRetrieverWithEmbedder(base, currentIndex, embedding.HashEmbedder{Dimensions: 256})
	if err != nil {
		b.Fatal(err)
	}
	ranker, err := New(base)
	if err != nil {
		b.Fatal(err)
	}
	return testEnvironment{base: base, analyzer: analyzer, retriever: retriever, ranker: ranker}
}
