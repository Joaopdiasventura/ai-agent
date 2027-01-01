package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"ai-agent/internal/domain"
	"ai-agent/internal/embedding"
	"ai-agent/internal/index"
	"ai-agent/internal/knowledge"
	"ai-agent/internal/ontology"
	"ai-agent/internal/retrieval"
)

type report struct {
	GoVersion  string         `json:"go_version"`
	GOOS       string         `json:"goos"`
	GOARCH     string         `json:"goarch"`
	GOMAXPROCS int            `json:"gomaxprocs"`
	Requests   int            `json:"requests_per_concurrency"`
	Corpora    []corpusReport `json:"corpora"`
}

type corpusReport struct {
	Facts              int                 `json:"facts"`
	ModelVersion       string              `json:"model_version"`
	IndexVersion       string              `json:"index_version"`
	Dimensions         int                 `json:"dimensions"`
	IndexedDocsPerLang int                 `json:"indexed_documents_per_language"`
	IndexBuild         buildMeasurement    `json:"index_build"`
	VectorBuild        buildMeasurement    `json:"vector_index_build"`
	SearchMeasurements []searchMeasurement `json:"search_measurements"`
}

type buildMeasurement struct {
	ElapsedNS      int64  `json:"elapsed_ns"`
	AllocatedBytes uint64 `json:"allocated_bytes"`
}

type searchMeasurement struct {
	Concurrency      int     `json:"concurrency"`
	Requests         int     `json:"requests"`
	ThroughputPerSec float64 `json:"throughput_per_sec"`
	P50NS            int64   `json:"p50_ns"`
	P95NS            int64   `json:"p95_ns"`
	P99NS            int64   `json:"p99_ns"`
	AllocatedBytes   uint64  `json:"allocated_bytes_including_harness"`
	AllocatedBytesOp uint64  `json:"allocated_bytes_per_request_including_harness"`
}

type syntheticProfile struct {
	Version  string                   `json:"version"`
	Sources  []knowledge.SourceRecord `json:"sources"`
	Entities []domain.Entity          `json:"entities"`
	Facts    []domain.Fact            `json:"facts"`
}

func main() {
	requests := flag.Int("requests", 200, "searches per concurrency level and corpus size")
	concurrencyArg := flag.String("concurrency", "1,4", "comma-separated concurrent workers")
	flag.Parse()
	if *requests <= 0 {
		fail(errors.New("requests must be positive"))
	}
	concurrency, err := parseConcurrency(*concurrencyArg)
	if err != nil {
		fail(err)
	}

	result := report{
		GoVersion:  runtime.Version(),
		GOOS:       runtime.GOOS,
		GOARCH:     runtime.GOARCH,
		GOMAXPROCS: runtime.GOMAXPROCS(0),
		Requests:   *requests,
		Corpora:    make([]corpusReport, 0, 2),
	}
	for _, factCount := range []int{1_000, 10_000} {
		current, err := measureCorpus(factCount, *requests, concurrency)
		if err != nil {
			fail(err)
		}
		result.Corpora = append(result.Corpora, current)
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(result); err != nil {
		fail(err)
	}
}

func measureCorpus(facts, requests int, concurrency []int) (corpusReport, error) {
	base, err := syntheticKnowledge(facts)
	if err != nil {
		return corpusReport{}, err
	}
	currentOntology, err := ontology.New()
	if err != nil {
		return corpusReport{}, err
	}

	before := totalAllocated()
	started := time.Now()
	currentIndex, err := index.New(base, currentOntology)
	indexElapsed := time.Since(started)
	indexAllocated := totalAllocated() - before
	if err != nil {
		return corpusReport{}, fmt.Errorf("build synthetic %d-fact lexical index: %w", facts, err)
	}

	embedder := embedding.HashEmbedder{Dimensions: 256}
	before = totalAllocated()
	started = time.Now()
	vector, err := retrieval.NewVectorRetriever(base, embedder)
	vectorElapsed := time.Since(started)
	vectorAllocated := totalAllocated() - before
	if err != nil {
		return corpusReport{}, fmt.Errorf("build synthetic %d-fact vector index: %w", facts, err)
	}

	queryVector := domain.Query{Original: "Which synthetic platform does João know?", Language: domain.LanguageEnglish}
	measurements := make([]searchMeasurement, 0, len(concurrency))
	for _, workers := range concurrency {
		measurement, err := measureSearch(vector, queryVector, requests, workers)
		if err != nil {
			return corpusReport{}, fmt.Errorf("search synthetic %d-fact vector index: %w", facts, err)
		}
		measurements = append(measurements, measurement)
	}

	return corpusReport{
		Facts:              facts,
		ModelVersion:       vector.ModelVersion(),
		IndexVersion:       vector.IndexVersion(),
		Dimensions:         embedder.Dimensions,
		IndexedDocsPerLang: currentIndex.DocumentCount(domain.LanguageEnglish),
		IndexBuild:         buildMeasurement{ElapsedNS: indexElapsed.Nanoseconds(), AllocatedBytes: indexAllocated},
		VectorBuild:        buildMeasurement{ElapsedNS: vectorElapsed.Nanoseconds(), AllocatedBytes: vectorAllocated},
		SearchMeasurements: measurements,
	}, nil
}

func measureSearch(vector *retrieval.VectorRetriever, query domain.Query, requests, concurrency int) (searchMeasurement, error) {
	durations := make([]int64, requests)
	jobs := make(chan int)
	errorsFound := make(chan error, concurrency)
	var group sync.WaitGroup
	group.Add(concurrency)
	for worker := 0; worker < concurrency; worker++ {
		go func() {
			defer group.Done()
			for sample := range jobs {
				started := time.Now()
				result := vector.Search(query, 20)
				durations[sample] = time.Since(started).Nanoseconds()
				if result.ErrorCode != "" {
					select {
					case errorsFound <- fmt.Errorf("vector search returned %s", result.ErrorCode):
					default:
					}
				}
			}
		}()
	}

	before := totalAllocated()
	started := time.Now()
	for sample := range requests {
		jobs <- sample
	}
	close(jobs)
	group.Wait()
	elapsed := time.Since(started)
	allocated := totalAllocated() - before
	close(errorsFound)
	for err := range errorsFound {
		if err != nil {
			return searchMeasurement{}, err
		}
	}

	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	return searchMeasurement{
		Concurrency:      concurrency,
		Requests:         requests,
		ThroughputPerSec: float64(requests) / elapsed.Seconds(),
		P50NS:            percentile(durations, 0.50),
		P95NS:            percentile(durations, 0.95),
		P99NS:            percentile(durations, 0.99),
		AllocatedBytes:   allocated,
		AllocatedBytesOp: allocated / uint64(requests),
	}, nil
}

func percentile(sortedValues []int64, percentile float64) int64 {
	if len(sortedValues) == 0 {
		return 0
	}
	index := int(math.Ceil(percentile*float64(len(sortedValues)))) - 1
	index = max(0, min(index, len(sortedValues)-1))
	return sortedValues[index]
}

func syntheticKnowledge(count int) (*knowledge.Knowledge, error) {
	profile := syntheticProfile{
		Version: "profile-v1",
		Sources: []knowledge.SourceRecord{{ID: "synthetic-source", Kind: "resume"}},
		Entities: []domain.Entity{{
			ID: "synthetic-person", Type: domain.EntityTypePerson,
			Name: domain.LocalizedText{PT: "João", EN: "João"},
		}},
		Facts: make([]domain.Fact, count),
	}
	for i := range profile.Facts {
		profile.Facts[i] = domain.Fact{
			ID:      domain.FactID(fmt.Sprintf("synthetic-fact-%06d", i)),
			Subject: "synthetic-person", Predicate: domain.RelationHasSkill,
			Object:     domain.TextObject(domain.LocalizedText{PT: "plataforma sintetica", EN: "synthetic platform"}),
			Category:   domain.FactCategorySkill,
			Statement:  domain.LocalizedText{PT: "João conhece plataforma sintetica", EN: "João knows a synthetic platform"},
			Importance: 0.5, Source: "synthetic-source",
		}
	}
	data, err := json.Marshal(profile)
	if err != nil {
		return nil, err
	}
	return knowledge.NewFromJSON(data)
}

func totalAllocated() uint64 {
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)
	return memory.TotalAlloc
}

func parseConcurrency(value string) ([]int, error) {
	parts := strings.Split(value, ",")
	result := make([]int, 0, len(parts))
	seen := make(map[int]struct{}, len(parts))
	for _, part := range parts {
		workers, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || workers <= 0 {
			return nil, fmt.Errorf("invalid concurrency value %q", part)
		}
		if _, found := seen[workers]; found {
			continue
		}
		seen[workers] = struct{}{}
		result = append(result, workers)
	}
	if len(result) == 0 {
		return nil, errors.New("at least one concurrency value is required")
	}
	return result, nil
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
