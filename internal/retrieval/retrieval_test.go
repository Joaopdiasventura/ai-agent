package retrieval

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"testing"

	"ai-agent/internal/domain"
	"ai-agent/internal/embedding"
	searchindex "ai-agent/internal/index"
	"ai-agent/internal/knowledge"
	"ai-agent/internal/ontology"
	"ai-agent/internal/query"
)

type testEnvironment struct {
	base      *knowledge.Knowledge
	analyzer  *query.Analyzer
	retriever *HybridRetriever
}

func createEnvironment(
	t *testing.T,
) testEnvironment {
	t.Helper()

	base, err :=
		knowledge.New()

	if err != nil {
		t.Fatal(err)
	}

	currentOntology, err :=
		ontology.New()

	if err != nil {
		t.Fatal(err)
	}

	currentIndex, err :=
		searchindex.New(
			base,
			currentOntology,
		)

	if err != nil {
		t.Fatal(err)
	}

	analyzer, err :=
		query.NewAnalyzer(
			base,
			currentOntology,
		)

	if err != nil {
		t.Fatal(err)
	}

	retriever, err :=
		NewHybridRetriever(
			base,
			currentIndex,
		)

	if err != nil {
		t.Fatal(err)
	}

	return testEnvironment{
		base:      base,
		analyzer:  analyzer,
		retriever: retriever,
	}
}

func TestHybridRetrieverBuilds(
	t *testing.T,
) {
	environment :=
		createEnvironment(t)

	currentQuery :=
		environment.analyzer.Analyze(
			"Me fale sobre o GGCompress",
		)

	result :=
		environment.retriever.Search(
			currentQuery,
			10,
		)

	if len(result.Rankings) != 5 {
		t.Fatalf(
			"expected 5 rankings, got %d",
			len(result.Rankings),
		)
	}
}

func TestVectorOnlyAndHybridFallback(t *testing.T) {
	environment := createEnvironment(t)
	currentQuery := environment.analyzer.Analyze("Me fale sobre o GGCompress")
	vectorOnly := environment.retriever.SearchMode(currentQuery, 10, ModeVector)
	if ranking, found := vectorOnly.Ranking(SourceVector); !found || len(ranking.Candidates) == 0 {
		t.Fatal("expected vector-only candidates")
	}

	failed := &toggleEmbedder{}
	retriever, err := NewHybridRetrieverWithEmbedder(environment.base, mustIndex(t, environment.base), failed)
	if err != nil {
		t.Fatal(err)
	}
	failed.fail = true
	result := retriever.Search(currentQuery, 10)
	if len(result.Rankings) != 5 {
		t.Fatalf("expected four deterministic sources and vector failure metadata, got %d", len(result.Rankings))
	}
	if _, found := result.Ranking(SourceLexical); !found {
		t.Fatal("expected lexical fallback")
	}
	if len(result.Fallbacks) != 1 || result.Fallbacks[0] != "vector_search_failed" {
		t.Fatalf("expected explicit vector fallback metadata, got %v", result.Fallbacks)
	}
}

func TestCosineUsesVectorDirectionAndRejectsInvalidVectors(t *testing.T) {
	score, err := cosine([]float64{1, 2, 3}, []float64{10, 20, 30})
	if err != nil || score < 0.999999 {
		t.Fatalf("same direction vectors should have cosine 1, got %f err=%v", score, err)
	}
	if _, err := cosine([]float64{1}, []float64{1, 2}); err == nil {
		t.Fatal("expected dimension mismatch")
	}
	if _, err := cosine([]float64{0, 0}, []float64{1, 2}); err == nil {
		t.Fatal("expected zero vector rejection")
	}
	if _, err := cosine([]float64{math.NaN()}, []float64{1}); err == nil {
		t.Fatal("expected non-finite vector rejection")
	}
}

func TestNormalizedVectorDotMatchesCosineAndSearchKeepsExternalScale(t *testing.T) {
	pairs := []struct {
		left  []float64
		right []float64
	}{
		{left: []float64{1, 2, 3}, right: []float64{10, 20, 30}},
		{left: []float64{4, -2, 7}, right: []float64{-1, 3, 2}},
		{left: []float64{0.25, -0.75}, right: []float64{9, 1}},
	}
	for _, pair := range pairs {
		want, err := cosine(pair.left, pair.right)
		if err != nil {
			t.Fatal(err)
		}
		left := append([]float64(nil), pair.left...)
		right := append([]float64(nil), pair.right...)
		if !normalizeVector(left) || !normalizeVector(right) {
			t.Fatal("expected finite non-zero vectors to normalize")
		}
		got := normalizedDot(left, right)
		if math.Abs(got-want) > 1e-15 {
			t.Errorf("normalized dot = %.16f, cosine = %.16f", got, want)
		}
	}

	base, err := knowledge.New()
	if err != nil {
		t.Fatal(err)
	}
	vector, err := NewVectorRetriever(base, scaledTestEmbedder{})
	if err != nil {
		t.Fatal(err)
	}
	for _, document := range vector.documents[domain.LanguageEnglish] {
		if math.Abs(document.vector[0]-0.6) > 1e-15 || math.Abs(document.vector[1]-0.8) > 1e-15 {
			t.Fatalf("stored document vector was not normalized: %v", document.vector)
		}
	}
	result, err := vector.SearchContext(context.Background(), domain.Query{Original: "query", Language: domain.LanguageEnglish}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Candidates) == 0 || math.Abs(result.Candidates[0].Score-0.6) > 1e-15 {
		t.Fatalf("search score = %#v, want cosine score 0.6", result.Candidates)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := vector.SearchContext(ctx, domain.Query{Original: "query", Language: domain.LanguageEnglish}, 5); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled vector search error = %v", err)
	}
}

func TestBoundedVectorTopKMatchesFullSortAndTieOrdering(t *testing.T) {
	candidates := []Candidate{
		{FactID: "fact-z", Score: 0.75, Source: SourceVector},
		{FactID: "fact-d", Score: 0.9, Source: SourceVector},
		{FactID: "fact-c", Score: 0.75, Source: SourceVector},
		{FactID: "fact-a", Score: 0.9, Source: SourceVector},
		{FactID: "fact-b", Score: 0.75, Source: SourceVector},
		{FactID: "fact-x", Score: 0.1, Source: SourceVector},
		{FactID: "fact-y", Score: 0.75, Source: SourceVector},
	}
	for _, limit := range []int{-2, 0, 1, 2, 3, len(candidates), len(candidates) + 4} {
		t.Run(fmt.Sprintf("limit_%d", limit), func(t *testing.T) {
			var bounded []Candidate
			for _, candidate := range candidates {
				bounded = retainTopCandidate(bounded, candidate, limit)
			}
			sortCandidates(bounded)
			want := limitCandidates(append([]Candidate(nil), candidates...), limit)
			if !reflect.DeepEqual(bounded, want) {
				t.Fatalf("bounded top-K = %#v, full sort = %#v", bounded, want)
			}
		})
	}
}

func TestVectorSearchLimitsEmptyAndInvalidInputs(t *testing.T) {
	base, err := knowledge.New()
	if err != nil {
		t.Fatal(err)
	}
	query := domain.Query{Original: "query", Language: domain.LanguageEnglish}
	vector, err := NewVectorRetriever(base, scaledTestEmbedder{})
	if err != nil {
		t.Fatal(err)
	}
	all := make([]Candidate, 0, len(vector.documents[domain.LanguageEnglish]))
	for _, document := range vector.documents[domain.LanguageEnglish] {
		all = append(all, Candidate{FactID: document.factID, Language: query.Language, Score: 0.6, Source: SourceVector})
	}
	for _, limit := range []int{-1, 0, 1, 4, len(all), len(all) + 2} {
		got, err := vector.SearchContext(context.Background(), query, limit)
		if err != nil {
			t.Fatalf("limit %d: %v", limit, err)
		}
		want := limitCandidates(append([]Candidate(nil), all...), limit)
		if !reflect.DeepEqual(got.Candidates, want) {
			t.Errorf("limit %d: got %#v, want %#v", limit, got.Candidates, want)
		}
	}

	empty, err := NewVectorRetriever(base, queryOverrideEmbedder{query: []float64{1, 0}, document: []float64{0, 1}})
	if err != nil {
		t.Fatal(err)
	}
	result, err := empty.SearchContext(context.Background(), query, 5)
	if err != nil || len(result.Candidates) != 0 {
		t.Fatalf("orthogonal search = %#v, err=%v; want empty result", result, err)
	}

	for _, test := range []struct {
		name     string
		queryVec []float64
	}{
		{name: "zero", queryVec: []float64{0, 0}},
		{name: "non_finite", queryVec: []float64{math.NaN(), 1}},
		{name: "dimension_mismatch", queryVec: []float64{1, 0, 0}},
	} {
		t.Run(test.name, func(t *testing.T) {
			invalid, err := NewVectorRetriever(base, queryOverrideEmbedder{query: test.queryVec, document: []float64{0, 1}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := invalid.SearchContext(context.Background(), query, 5); err == nil {
				t.Fatal("expected invalid query vector error")
			}
		})
	}
	for _, test := range []struct {
		name        string
		documentVec []float64
	}{
		{name: "zero_document", documentVec: []float64{0, 0}},
		{name: "non_finite_document", documentVec: []float64{math.NaN(), 1}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := NewVectorRetriever(base, queryOverrideEmbedder{
				query: []float64{1, 0}, document: test.documentVec,
			}); err == nil {
				t.Fatal("expected invalid document vector error")
			}
		})
	}

	large, err := NewVectorRetriever(base, queryOverrideEmbedder{
		query:    []float64{1, 0},
		document: []float64{math.MaxFloat64, math.MaxFloat64},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := large.SearchContext(context.Background(), query, 5); err == nil {
		t.Fatal("expected a non-finite document norm to fail search")
	}
}

func TestVectorIndexNormalizationDoesNotMutateEmbedderBuffer(t *testing.T) {
	base, err := knowledge.New()
	if err != nil {
		t.Fatal(err)
	}
	embedder := &sharedVectorEmbedder{vector: []float64{3, 4}}
	if _, err := NewVectorRetriever(base, embedder); err != nil {
		t.Fatal(err)
	}
	if embedder.vector[0] != 3 || embedder.vector[1] != 4 {
		t.Fatalf("index normalization mutated embedder-owned vector: %v", embedder.vector)
	}
}

type scaledTestEmbedder struct{}

func (scaledTestEmbedder) ModelVersion() string { return "test-scaled-v1" }
func (scaledTestEmbedder) Embed(ctx context.Context, text string) ([]float64, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if text == "query" {
		return []float64{1, 0}, nil
	}
	return []float64{3, 4}, nil
}

type sharedVectorEmbedder struct{ vector []float64 }

func (sharedVectorEmbedder) ModelVersion() string { return "test-shared-vector-v1" }
func (e *sharedVectorEmbedder) Embed(ctx context.Context, text string) ([]float64, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return e.vector, nil
}

type queryOverrideEmbedder struct {
	query    []float64
	document []float64
}

func (queryOverrideEmbedder) ModelVersion() string { return "test-query-override-v1" }
func (e queryOverrideEmbedder) Embed(ctx context.Context, text string) ([]float64, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if text == "query" {
		return e.query, nil
	}
	return e.document, nil
}

func TestVectorIndexBatchesStatementsAndExcludesSensitiveFacts(t *testing.T) {
	base, err := knowledge.New()
	if err != nil {
		t.Fatal(err)
	}
	embedder := &batchSpyEmbedder{}
	vector, err := NewVectorRetriever(base, embedder)
	if err != nil {
		t.Fatal(err)
	}
	if len(embedder.batches) != 2 {
		t.Fatalf("got %d language batches, want 2", len(embedder.batches))
	}
	expectedDocuments := 0
	for _, fact := range base.Facts() {
		if !fact.Sensitive {
			expectedDocuments++
		}
	}
	for _, batch := range embedder.batches {
		if len(batch) != expectedDocuments {
			t.Fatalf("indexed %d documents, want %d non-sensitive facts", len(batch), expectedDocuments)
		}
	}
	if vector.IndexVersion() != "profile-v1/test-batch-v1" {
		t.Fatalf("unexpected index version %s", vector.IndexVersion())
	}
}

func TestInvalidEmbeddingIndexFailsConstruction(t *testing.T) {
	environment := createEnvironment(t)
	embedder := &varyingDimensionEmbedder{}
	if _, err := NewVectorRetriever(environment.base, embedder); err == nil {
		t.Fatal("expected inconsistent embedding dimensions to fail index construction")
	}
	if _, err := NewHybridRetrieverWithEmbedder(environment.base, mustIndex(t, environment.base), &zeroVectorEmbedder{}); err == nil {
		t.Fatal("expected invalid vector index error to reach hybrid retriever caller")
	}
}

type varyingDimensionEmbedder struct{ calls int }

func (e *varyingDimensionEmbedder) ModelVersion() string { return "test-varying-dimension" }
func (e *varyingDimensionEmbedder) Embed(context.Context, string) ([]float64, error) {
	e.calls++
	if e.calls == 1 {
		return []float64{1, 0}, nil
	}
	return []float64{1}, nil
}

type zeroVectorEmbedder struct{}

func (zeroVectorEmbedder) ModelVersion() string { return "test-zero-vector" }
func (zeroVectorEmbedder) Embed(context.Context, string) ([]float64, error) {
	return []float64{0, 0}, nil
}

type batchSpyEmbedder struct{ batches [][]string }

func (e *batchSpyEmbedder) ModelVersion() string { return "test-batch-v1" }
func (e *batchSpyEmbedder) Embed(ctx context.Context, text string) ([]float64, error) {
	return embedding.HashEmbedder{Dimensions: 32}.Embed(ctx, text)
}
func (e *batchSpyEmbedder) EmbedBatch(ctx context.Context, texts []string) ([][]float64, error) {
	e.batches = append(e.batches, append([]string(nil), texts...))
	values := make([][]float64, len(texts))
	for i, text := range texts {
		vector, err := e.Embed(ctx, text)
		if err != nil {
			return nil, err
		}
		values[i] = vector
	}
	return values, nil
}

type toggleEmbedder struct{ fail bool }

func (e *toggleEmbedder) ModelVersion() string { return "test-v1" }
func (e *toggleEmbedder) Embed(ctx context.Context, text string) ([]float64, error) {
	if e.fail {
		return nil, errors.New("test embedding failure")
	}
	return embedding.HashEmbedder{Dimensions: 32}.Embed(ctx, text)
}

func mustIndex(t *testing.T, base *knowledge.Knowledge) *searchindex.Index {
	t.Helper()
	currentOntology, err := ontology.New()
	if err != nil {
		t.Fatal(err)
	}
	currentIndex, err := searchindex.New(base, currentOntology)
	if err != nil {
		t.Fatal(err)
	}
	return currentIndex
}

func TestLexicalRetrieverFindsGGCompress(
	t *testing.T,
) {
	environment :=
		createEnvironment(t)

	currentQuery :=
		environment.analyzer.Analyze(
			"Me fale sobre o GGCompress",
		)

	result :=
		environment.retriever.Search(
			currentQuery,
			10,
		)

	ranking, found :=
		result.Ranking(
			SourceLexical,
		)

	if !found {
		t.Fatal(
			"expected lexical ranking",
		)
	}

	if len(ranking.Candidates) == 0 {
		t.Fatal(
			"expected lexical candidates",
		)
	}

	foundGGCompress := false

	for _, candidate := range ranking.Candidates {
		fact, found :=
			environment.base.Fact(
				candidate.FactID,
			)

		if !found {
			continue
		}

		if fact.Subject ==
			knowledge.EntityGGCompress {
			foundGGCompress = true
			break
		}

		for _, contextID := range fact.Context {
			if contextID ==
				knowledge.EntityGGCompress {
				foundGGCompress = true
				break
			}
		}
	}

	if !foundGGCompress {
		t.Fatal(
			"expected ggcompress facts",
		)
	}
}

func TestEntityRetrieverFindsKafkaUsage(
	t *testing.T,
) {
	environment :=
		createEnvironment(t)

	currentQuery :=
		environment.analyzer.Analyze(
			"Where did João use Kafka?",
		)

	result :=
		environment.retriever.Search(
			currentQuery,
			10,
		)

	ranking, found :=
		result.Ranking(
			SourceEntity,
		)

	if !found {
		t.Fatal(
			"expected entity ranking",
		)
	}

	if !rankingContainsFact(
		ranking,
		"project-xtube-kafka",
	) {
		t.Fatalf(
			"expected x-tube kafka fact, got %v",
			ranking.Candidates,
		)
	}
}

func TestConceptRetrieverFindsConcurrency(
	t *testing.T,
) {
	environment :=
		createEnvironment(t)

	currentQuery :=
		environment.analyzer.Analyze(
			"Qual projeto demonstra concorrência?",
		)

	result :=
		environment.retriever.Search(
			currentQuery,
			20,
		)

	ranking, found :=
		result.Ranking(
			SourceConcept,
		)

	if !found {
		t.Fatal(
			"expected concept ranking",
		)
	}

	if !rankingContainsFact(
		ranking,
		"project-ggcompress-concurrency",
	) {
		t.Fatalf(
			"expected ggcompress concurrency fact, got %v",
			ranking.Candidates,
		)
	}
}

func TestConceptRetrieverFindsGoroutinesThroughConcurrency(
	t *testing.T,
) {
	environment :=
		createEnvironment(t)

	currentQuery :=
		environment.analyzer.Analyze(
			"Qual projeto demonstra concorrência?",
		)

	result :=
		environment.retriever.Search(
			currentQuery,
			20,
		)

	ranking, found :=
		result.Ranking(
			SourceConcept,
		)

	if !found {
		t.Fatal(
			"expected concept ranking",
		)
	}

	if !rankingContainsFact(
		ranking,
		"project-ggcompress-goroutines",
	) {
		t.Fatalf(
			"expected ggcompress goroutines fact, got %v",
			ranking.Candidates,
		)
	}
}

func TestFuzzyRetrieverFindsKubernetesTypo(
	t *testing.T,
) {
	environment :=
		createEnvironment(t)

	currentQuery :=
		environment.analyzer.Analyze(
			"Ele tem experiência com Kubernets?",
		)

	result :=
		environment.retriever.Search(
			currentQuery,
			20,
		)

	ranking, found :=
		result.Ranking(
			SourceFuzzy,
		)

	if !found {
		t.Fatal(
			"expected fuzzy ranking",
		)
	}

	if !rankingContainsFact(
		ranking,
		"project-auronix-kubernetes",
	) {
		t.Fatalf(
			"expected auronix kubernetes fact, got %v",
			ranking.Candidates,
		)
	}
}

func TestFuzzyRetrieverFindsConcurrencyTypo(
	t *testing.T,
) {
	environment :=
		createEnvironment(t)

	currentQuery :=
		environment.analyzer.Analyze(
			"Qual projeto demonstra concorencia?",
		)

	result :=
		environment.retriever.Search(
			currentQuery,
			20,
		)

	ranking, found :=
		result.Ranking(
			SourceFuzzy,
		)

	if !found {
		t.Fatal(
			"expected fuzzy ranking",
		)
	}

	if !rankingContainsFact(
		ranking,
		"project-ggcompress-concurrency",
	) {
		t.Fatalf(
			"expected ggcompress concurrency fact, got %v",
			ranking.Candidates,
		)
	}
}

func TestEnglishRetrieval(
	t *testing.T,
) {
	environment :=
		createEnvironment(t)

	currentQuery :=
		environment.analyzer.Analyze(
			"Which project demonstrates concurrency?",
		)

	if currentQuery.Language !=
		domain.LanguageEnglish {
		t.Fatalf(
			"expected english, got %s",
			currentQuery.Language,
		)
	}

	result :=
		environment.retriever.Search(
			currentQuery,
			20,
		)

	if result.Empty() {
		t.Fatal(
			"expected retrieval results",
		)
	}

	ranking, found :=
		result.Ranking(
			SourceConcept,
		)

	if !found {
		t.Fatal(
			"expected concept ranking",
		)
	}

	if !rankingContainsFact(
		ranking,
		"project-ggcompress-concurrency",
	) {
		t.Fatal(
			"expected ggcompress concurrency",
		)
	}
}

func TestBM25FindsThroughput(
	t *testing.T,
) {
	environment :=
		createEnvironment(t)

	currentQuery :=
		environment.analyzer.Analyze(
			"Qual projeto atingiu 1.23 GB/s?",
		)

	result :=
		environment.retriever.Search(
			currentQuery,
			20,
		)

	ranking, found :=
		result.Ranking(
			SourceLexical,
		)

	if !found {
		t.Fatal(
			"expected lexical ranking",
		)
	}

	if !rankingContainsFact(
		ranking,
		"project-ggcompress-throughput",
	) {
		t.Fatalf(
			"expected throughput fact, got %v",
			ranking.Candidates,
		)
	}
}

func TestGoCapabilityRetrieval(
	t *testing.T,
) {
	environment :=
		createEnvironment(t)

	currentQuery :=
		environment.analyzer.Analyze(
			"Ele sabe Go?",
		)

	result :=
		environment.retriever.Search(
			currentQuery,
			20,
		)

	entityRanking, found :=
		result.Ranking(
			SourceEntity,
		)

	if !found {
		t.Fatal(
			"expected entity ranking",
		)
	}

	if !rankingContainsFact(
		entityRanking,
		"skill-go",
	) {
		t.Fatalf(
			"expected go skill fact, got %v",
			entityRanking.Candidates,
		)
	}
}

func TestAuronixDistributedSystems(
	t *testing.T,
) {
	environment :=
		createEnvironment(t)

	currentQuery :=
		environment.analyzer.Analyze(
			"Qual projeto demonstra sistemas distribuídos?",
		)

	result :=
		environment.retriever.Search(
			currentQuery,
			20,
		)

	conceptRanking, found :=
		result.Ranking(
			SourceConcept,
		)

	if !found {
		t.Fatal(
			"expected concept ranking",
		)
	}

	if !rankingContainsFact(
		conceptRanking,
		"project-auronix-distributed",
	) {
		t.Fatalf(
			"expected auronix distributed fact, got %v",
			conceptRanking.Candidates,
		)
	}
}

func TestUnknownQueryReturnsNoUsefulResults(
	t *testing.T,
) {
	environment :=
		createEnvironment(t)

	currentQuery :=
		environment.analyzer.Analyze(
			"xyzabc123",
		)

	result :=
		environment.retriever.Search(
			currentQuery,
			20,
		)

	if !result.Empty() {
		t.Fatalf(
			"expected empty result, got %v",
			result.Rankings,
		)
	}
}

func TestRankingHasNoDuplicateFacts(
	t *testing.T,
) {
	environment :=
		createEnvironment(t)

	currentQuery :=
		environment.analyzer.Analyze(
			"Qual projeto demonstra performance e concorrência?",
		)

	result :=
		environment.retriever.Search(
			currentQuery,
			50,
		)

	for _, ranking := range result.Rankings {
		seen := make(
			map[domain.FactID]struct{},
		)

		for _, candidate := range ranking.Candidates {
			if _, exists :=
				seen[candidate.FactID]; exists {
				t.Fatalf(
					"duplicate fact %s in %s ranking",
					candidate.FactID,
					ranking.Source,
				)
			}

			seen[candidate.FactID] =
				struct{}{}
		}
	}
}

func TestRankingsAreSorted(
	t *testing.T,
) {
	environment :=
		createEnvironment(t)

	currentQuery :=
		environment.analyzer.Analyze(
			"Me fale sobre o GGCompress",
		)

	result :=
		environment.retriever.Search(
			currentQuery,
			50,
		)

	for _, ranking := range result.Rankings {
		for current := 1; current <
			len(ranking.Candidates); current++ {
			previous :=
				ranking.Candidates[current-1]

			value :=
				ranking.Candidates[current]

			if value.Score >
				previous.Score {
				t.Fatalf(
					"ranking %s is not sorted",
					ranking.Source,
				)
			}
		}
	}
}

func TestResultFactIDsAreUnique(
	t *testing.T,
) {
	environment :=
		createEnvironment(t)

	currentQuery :=
		environment.analyzer.Analyze(
			"Qual projeto demonstra concorrência?",
		)

	result :=
		environment.retriever.Search(
			currentQuery,
			20,
		)

	factIDs :=
		result.FactIDs()

	seen := make(
		map[domain.FactID]struct{},
	)

	for _, factID := range factIDs {
		if _, exists :=
			seen[factID]; exists {
			t.Fatalf(
				"duplicate fact id %s",
				factID,
			)
		}

		seen[factID] =
			struct{}{}
	}
}

func TestDefaultLimit(
	t *testing.T,
) {
	environment :=
		createEnvironment(t)

	currentQuery :=
		environment.analyzer.Analyze(
			"experiência",
		)

	result :=
		environment.retriever.Search(
			currentQuery,
			0,
		)

	for _, ranking := range result.Rankings {
		if len(ranking.Candidates) >
			DefaultLimit {
			t.Fatalf(
				"expected maximum %d candidates, got %d",
				DefaultLimit,
				len(ranking.Candidates),
			)
		}
	}
}

func rankingContainsFact(
	ranking Ranking,
	expected domain.FactID,
) bool {
	for _, candidate := range ranking.Candidates {
		if candidate.FactID ==
			expected {
			return true
		}
	}

	return false
}
