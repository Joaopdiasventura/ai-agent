package retrieval

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"testing"

	"ai-agent/internal/domain"
	"ai-agent/internal/embedding"
	"ai-agent/internal/index"
	"ai-agent/internal/knowledge"
	"ai-agent/internal/ontology"
	"ai-agent/internal/query"
)

func BenchmarkLexicalRetrieval(b *testing.B) {
	environment := benchmarkRetrievalEnvironment(b)
	currentQuery := environment.analyzer.Analyze("Where did João use Kafka?")
	b.ReportAllocs()

	for b.Loop() {
		_ = environment.retriever.lexical.Search(currentQuery, 80)
	}
}

func BenchmarkVectorRetrieval(b *testing.B) {
	environment := benchmarkRetrievalEnvironment(b)
	currentQuery := environment.analyzer.Analyze("Where did João use Kafka?")
	b.ReportAllocs()

	for b.Loop() {
		_ = environment.retriever.vector.Search(currentQuery, 80)
	}
}

func BenchmarkHybridRetrieval(b *testing.B) {
	environment := benchmarkRetrievalEnvironment(b)
	currentQuery := environment.analyzer.Analyze("Where did João use Kafka?")
	b.ReportAllocs()

	for b.Loop() {
		_ = environment.retriever.Search(currentQuery, 80)
	}
}

func BenchmarkSyntheticIndexConstruction(b *testing.B) {
	for _, facts := range []int{1_000, 10_000} {
		b.Run(strconv.Itoa(facts)+"_facts", func(b *testing.B) {
			base := syntheticKnowledge(b, facts)
			currentOntology, err := ontology.New()
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ReportMetric(float64(facts), "facts")
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := index.New(base, currentOntology); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkSyntheticVectorSearch(b *testing.B) {
	for _, facts := range []int{1_000, 10_000} {
		b.Run(strconv.Itoa(facts)+"_facts", func(b *testing.B) {
			base := syntheticKnowledge(b, facts)
			currentOntology, err := ontology.New()
			if err != nil {
				b.Fatal(err)
			}
			currentIndex, err := index.New(base, currentOntology)
			if err != nil {
				b.Fatal(err)
			}
			retriever, err := NewHybridRetrieverWithEmbedder(base, currentIndex, embedding.HashEmbedder{Dimensions: 256})
			if err != nil {
				b.Fatal(err)
			}
			analyzer, err := query.NewAnalyzer(base, currentOntology)
			if err != nil {
				b.Fatal(err)
			}
			currentQuery := analyzer.Analyze("Which synthetic platform does João know?")
			b.ReportAllocs()
			b.ReportMetric(float64(facts), "facts")
			b.ReportMetric(256, "dims")
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = retriever.vector.Search(currentQuery, 20)
			}
		})
	}
}

type syntheticProfile struct {
	Version  string                   `json:"version"`
	Sources  []knowledge.SourceRecord `json:"sources"`
	Entities []domain.Entity          `json:"entities"`
	Facts    []domain.Fact            `json:"facts"`
}

func syntheticKnowledge(b *testing.B, count int) *knowledge.Knowledge {
	b.Helper()
	profile := syntheticProfile{
		Version: "profile-v1",
		Sources: []knowledge.SourceRecord{{ID: "synthetic-source", Kind: "resume"}},
		Entities: []domain.Entity{{
			ID:   "synthetic-person",
			Type: domain.EntityTypePerson,
			Name: domain.LocalizedText{PT: "João", EN: "João"},
		}},
		Facts: make([]domain.Fact, count),
	}
	for i := range profile.Facts {
		id := fmt.Sprintf("synthetic-fact-%06d", i)
		profile.Facts[i] = domain.Fact{
			ID:        domain.FactID(id),
			Subject:   "synthetic-person",
			Predicate: domain.RelationHasSkill,
			Object: domain.TextObject(domain.LocalizedText{
				PT: "plataforma sintetica",
				EN: "synthetic platform",
			}),
			Category:   domain.FactCategorySkill,
			Statement:  domain.LocalizedText{PT: "João conhece plataforma sintetica", EN: "João knows a synthetic platform"},
			Importance: 0.5,
			Source:     "synthetic-source",
		}
	}
	data, err := json.Marshal(profile)
	if err != nil {
		b.Fatal(err)
	}
	base, err := knowledge.NewFromJSON(data)
	if err != nil {
		b.Fatal(err)
	}
	return base
}

func benchmarkRetrievalEnvironment(b *testing.B) testEnvironment {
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
	retriever, err := NewHybridRetrieverWithEmbedder(base, currentIndex, embedding.HashEmbedder{Dimensions: 256})
	if err != nil {
		b.Fatal(err)
	}
	return testEnvironment{base: base, analyzer: analyzer, retriever: retriever}
}

func BenchmarkEmbedSyntheticStatement(b *testing.B) {
	embedder := embedding.HashEmbedder{Dimensions: 256}
	text := "João conhece plataformas distribuídas e sistemas de mensageria"
	b.ReportAllocs()
	b.ReportMetric(256, "dims")

	for b.Loop() {
		if _, err := embedder.Embed(context.Background(), text); err != nil {
			b.Fatal(err)
		}
	}
}
