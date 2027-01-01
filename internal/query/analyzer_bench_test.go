package query

import (
	"testing"

	"ai-agent/internal/knowledge"
	"ai-agent/internal/ontology"
)

func BenchmarkQueryAnalysis(b *testing.B) {
	base, err := knowledge.New()
	if err != nil {
		b.Fatal(err)
	}
	currentOntology, err := ontology.New()
	if err != nil {
		b.Fatal(err)
	}
	analyzer, err := NewAnalyzer(base, currentOntology)
	if err != nil {
		b.Fatal(err)
	}
	question := "Qual projeto melhor demonstra sistemas distribuídos?"
	b.ReportAllocs()

	for b.Loop() {
		_ = analyzer.Analyze(question)
	}
}
