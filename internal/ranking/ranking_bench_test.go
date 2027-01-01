package ranking

import (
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
