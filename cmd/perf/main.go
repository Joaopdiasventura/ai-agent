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
	"ai-agent/internal/ontology"
	"ai-agent/internal/perfdata"
	"ai-agent/internal/retrieval"
)

type report struct {
	GoVersion      string         `json:"go_version"`
	GOOS           string         `json:"goos"`
	GOARCH         string         `json:"goarch"`
	GOMAXPROCS     int            `json:"gomaxprocs"`
	WarmupRequests int            `json:"warmup_requests_per_concurrency"`
	TimedRequests  int            `json:"timed_requests_per_concurrency"`
	Corpora        []corpusReport `json:"corpora"`
}

type corpusReport struct {
	Facts              int                 `json:"facts"`
	RelevantFacts      int                 `json:"easy_query_relevant_facts"`
	HardRelevantFacts  int                 `json:"hard_query_relevant_facts"`
	IrrelevantFacts    int                 `json:"query_irrelevant_facts"`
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
	QueryCase        string  `json:"query_case"`
	RelevantFacts    int     `json:"query_relevant_facts"`
	Concurrency      int     `json:"concurrency"`
	WarmupRequests   int     `json:"warmup_requests"`
	TimedRequests    int     `json:"timed_requests"`
	ThroughputPerSec float64 `json:"throughput_per_sec"`
	P50NS            int64   `json:"p50_ns"`
	P50SampleCount   int     `json:"p50_sample_count"`
	P95NS            int64   `json:"p95_ns"`
	P95SampleCount   int     `json:"p95_sample_count"`
	P99NS            int64   `json:"p99_ns"`
	P99SampleCount   int     `json:"p99_sample_count"`
	AllocatedBytes   uint64  `json:"allocated_bytes_including_harness"`
	AllocatedBytesOp uint64  `json:"allocated_bytes_per_request_including_harness"`
}

func main() {
	requests := flag.Int("requests", 1_000, "timed searches per concurrency level and corpus size")
	warmup := flag.Int("warmup", 100, "untimed warm-up searches per concurrency level and corpus size")
	concurrencyArg := flag.String("concurrency", "1,4", "comma-separated concurrent workers")
	flag.Parse()
	if *requests <= 0 {
		fail(errors.New("requests must be positive"))
	}
	if *warmup < 0 {
		fail(errors.New("warmup must be zero or positive"))
	}
	concurrency, err := parseConcurrency(*concurrencyArg)
	if err != nil {
		fail(err)
	}

	result := report{
		GoVersion:      runtime.Version(),
		GOOS:           runtime.GOOS,
		GOARCH:         runtime.GOARCH,
		GOMAXPROCS:     runtime.GOMAXPROCS(0),
		WarmupRequests: *warmup,
		TimedRequests:  *requests,
		Corpora:        make([]corpusReport, 0, 2),
	}
	for _, factCount := range []int{1_000, 10_000} {
		current, err := measureCorpus(factCount, *warmup, *requests, concurrency)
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

func measureCorpus(facts, warmup, requests int, concurrency []int) (corpusReport, error) {
	base, err := perfdata.SyntheticKnowledge(facts)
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

	queryCases := perfdata.SyntheticQueries(facts)
	measurements := make([]searchMeasurement, 0, len(concurrency)*len(queryCases))
	for _, queryCase := range queryCases {
		for _, workers := range concurrency {
			measurement, err := measureSearch(vector, queryCase, warmup, requests, workers)
			if err != nil {
				return corpusReport{}, fmt.Errorf("search synthetic %d-fact vector index (%s query): %w", facts, queryCase.Name, err)
			}
			measurements = append(measurements, measurement)
		}
	}

	return corpusReport{
		Facts:              facts,
		RelevantFacts:      (facts + 9) / 10,
		HardRelevantFacts:  (facts + 8) / 10,
		IrrelevantFacts:    facts - (facts+9)/10,
		ModelVersion:       vector.ModelVersion(),
		IndexVersion:       vector.IndexVersion(),
		Dimensions:         embedder.Dimensions,
		IndexedDocsPerLang: currentIndex.DocumentCount(domain.LanguageEnglish),
		IndexBuild:         buildMeasurement{ElapsedNS: indexElapsed.Nanoseconds(), AllocatedBytes: indexAllocated},
		VectorBuild:        buildMeasurement{ElapsedNS: vectorElapsed.Nanoseconds(), AllocatedBytes: vectorAllocated},
		SearchMeasurements: measurements,
	}, nil
}

type searchJob struct{ sample int }

type searchResult struct {
	sample    int
	duration  int64
	errorCode string
}

func measureSearch(vector *retrieval.VectorRetriever, queryCase perfdata.QueryCase, warmup, requests, concurrency int) (searchMeasurement, error) {
	durations := make([]int64, requests)
	jobs := make(chan searchJob)
	results := make(chan searchResult, concurrency)
	var group sync.WaitGroup
	group.Add(concurrency)
	for worker := 0; worker < concurrency; worker++ {
		go func() {
			defer group.Done()
			for job := range jobs {
				started := time.Now()
				result := vector.Search(queryCase.Query, 20)
				results <- searchResult{sample: job.sample, duration: time.Since(started).Nanoseconds(), errorCode: result.ErrorCode}
			}
		}()
	}
	defer func() {
		close(jobs)
		group.Wait()
	}()

	runPhase := func(count int, record []int64) (time.Duration, uint64, error) {
		before := totalAllocated()
		started := time.Now()
		next, inFlight := 0, 0
		var firstError error
		for next < count || inFlight > 0 {
			for next < count && inFlight < concurrency {
				jobs <- searchJob{sample: next}
				next++
				inFlight++
			}
			result := <-results
			inFlight--
			if record != nil {
				record[result.sample] = result.duration
			}
			if result.errorCode != "" && firstError == nil {
				firstError = fmt.Errorf("vector search returned %s", result.errorCode)
			}
		}
		elapsed := time.Since(started)
		allocated := totalAllocated() - before
		return elapsed, allocated, firstError
	}

	if _, _, err := runPhase(warmup, nil); err != nil {
		return searchMeasurement{}, err
	}

	elapsed, allocated, err := runPhase(requests, durations)
	if err != nil {
		return searchMeasurement{}, err
	}

	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	return searchMeasurement{
		QueryCase:        queryCase.Name,
		RelevantFacts:    queryCase.RelevantFacts,
		Concurrency:      concurrency,
		WarmupRequests:   warmup,
		TimedRequests:    requests,
		ThroughputPerSec: float64(requests) / elapsed.Seconds(),
		P50NS:            percentile(durations, 0.50),
		P50SampleCount:   len(durations),
		P95NS:            percentile(durations, 0.95),
		P95SampleCount:   len(durations),
		P99NS:            percentile(durations, 0.99),
		P99SampleCount:   len(durations),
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
