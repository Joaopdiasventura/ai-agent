# Performance and Profiling

[Documentation index](./README.md) | [Português](../pt/performance.md)

## Reproducible commands

The benchmarks use deterministic questions and the local `feature-hash-token-v1` embedder. They do not call external generation or embedding providers. The setup is excluded from steady-state Go benchmarks unless the benchmark is explicitly measuring index construction.

```bash
# Query analysis, retrieval, ranking, full answering, and concurrent HTTP handling
go test ./internal/query ./internal/retrieval ./internal/ranking ./internal/agent ./server \
  -run '^$' \
  -bench 'Benchmark(QueryAnalysis|LexicalRetrieval|VectorRetrieval|HybridRetrieval|HybridRanking|ServiceAnswer|HTTPConcurrentRequests)$' \
  -benchmem -benchtime=3s -count=1

# Synthetic lexical-index construction and steady-state vector search
go test ./internal/retrieval -run '^$' \
  -bench '^BenchmarkSynthetic(IndexConstruction|VectorSearch)$' \
  -benchmem -benchtime=1x -count=1

# Machine-readable synthetic scaling run: 1k and 10k facts, 200 searches at concurrency 1 and 4
go run ./cmd/perf -requests=200 -concurrency=1,4 > /tmp/ai-agent-perf.json

# CPU and allocation profiles for query analysis
go test ./internal/query -run '^$' -bench '^BenchmarkQueryAnalysis$' \
  -benchmem -benchtime=3s \
  -cpuprofile=/tmp/ai-agent-query.cpu -memprofile=/tmp/ai-agent-query.mem \
  -o /tmp/ai-agent-query.test
go tool pprof -top /tmp/ai-agent-query.cpu
go tool pprof -top -alloc_space /tmp/ai-agent-query.mem

# CPU and allocation profiles for the full service answer path
go test ./internal/agent -run '^$' -bench '^BenchmarkServiceAnswer$' \
  -benchmem -benchtime=3s \
  -cpuprofile=/tmp/ai-agent-service.cpu -memprofile=/tmp/ai-agent-service.mem \
  -o /tmp/ai-agent-service.test
go tool pprof -top /tmp/ai-agent-service.cpu
go tool pprof -top -alloc_space /tmp/ai-agent-service.mem
```

`go test -benchmem` reports `ns/op`, `B/op`, and `allocs/op`; `ns/op` can be inverted for approximate operation throughput. The HTTP benchmark runs the actual service and HTTP middleware in process with a fixed, unthrottled token bucket so the configured production rate limit does not cap the benchmark. It is not a network or deployment load test.

The `cmd/perf` JSON reports index and vector-index build duration and allocations separately from steady-state search. Search throughput and p50/p95/p99 are measured by this local harness. Its allocation totals include the job channel and worker harness. Percentiles are from those timed in-process searches, not production traffic.

## Measured results

Measurements were taken on Go 1.27.3, Linux/amd64 under WSL2, AMD Ryzen 5 4600G, 12 logical CPUs (`GOMAXPROCS=12`), and 7.5 GiB total memory (5.0 GiB reported available). Provider variables were unset. Benchmarks used the local 256-dimensional feature-hash baseline. Results are process-local and can vary with CPU scheduling and background load.

The component benchmarks use the same fixed questions before and after. The old and current query/service runs used three-second benchmark windows. The vector baseline was rerun against the original vector implementation with the same three-second command; its current run uses the normalized index.

| Path | Before | After | Change |
| --- | ---: | ---: | ---: |
| Query analysis | 16.41 ms, 6,630,807 B, 94,062 allocs/op | 0.77 ms, 22,521 B, 442 allocs/op | 95% lower time, 99.7% fewer bytes |
| Vector retrieval | 0.903 ms, 38,307 B, 18 allocs/op | 0.086 ms, 40,352 B, 19 allocs/op | 90% lower time; one extra query-vector allocation |
| Full `Service.Answer` | 5.414 ms, 1,802,810 B, 22,491 allocs/op | 1.069 ms, 555,419 B, 3,067 allocs/op | 80% lower time, 69% fewer bytes |

Other current-checkout component results from the same three-second benchmark command:

| Path | Latency | Allocated bytes/op | Allocs/op |
| --- | ---: | ---: | ---: |
| Lexical retrieval | 0.265 ms | 210,504 | 540 |
| Hybrid retrieval | 0.484 ms | 308,809 | 857 |
| Hybrid ranking | 0.255 ms | 222,361 | 1,589 |
| Concurrent HTTP handler (`GOMAXPROCS=12`) | 0.394 ms/op | 566,921 | 3,120 |

The evaluation harness ran on the existing 24-case development split before and after. Hybrid retrieval remained at Recall@5 1.000, MRR 0.844, answerability proxy 1.000, grounding 1.000, abstention accuracy 1.000, and language accuracy 1.000. Its reported per-case latency/allocation changed from 13.896 ms / 4,913,474 B to 1.692 ms / 647,806 B. These evaluation numbers include `Debug` output and per-case runtime allocation accounting, so they are distinct from `Service.Answer` benchmark numbers. No questions or labels changed.

The held-out split was run once as a final regression check after development work was complete. Its quality metrics matched the existing 18-case report: hybrid Recall@5 0.923, MRR 0.746, answerability proxy 0.833, grounding 1.000, abstention accuracy 0.800, and language accuracy 1.000, with one false answer and no unnecessary abstentions. The current process run measured 1.899 ms / 641,784 B per case. No thresholds or code were adjusted from held-out results; the checked-in report was left unchanged.

The synthetic results below use 256-dimensional `feature-hash-token-v1` vectors, one synthetic record per fact, and 200 steady-state vector searches per concurrency level. Each profile statement is intentionally repeated. This is a performance workload, not an answer-quality test.

| Facts | Lexical index build | Vector index build | Concurrency | Throughput | p50 | p95 | p99 | Allocated bytes/search* |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1,000 | 22.2 ms / 8.34 MB | 22.3 ms / 9.97 MB | 1 | 3,214 searches/s | 0.263 ms | 0.372 ms | 0.726 ms | 138,896 |
| 1,000 | 22.2 ms / 8.34 MB | 22.3 ms / 9.97 MB | 4 | 9,272 searches/s | 0.259 ms | 1.187 ms | 1.599 ms | 138,958 |
| 10,000 | 709.8 ms / 100.43 MB | 187.5 ms / 102.32 MB | 1 | 300 searches/s | 3.097 ms | 3.887 ms | 5.350 ms | 1,293,969 |
| 10,000 | 709.8 ms / 100.43 MB | 187.5 ms / 102.32 MB | 4 | 818 searches/s | 4.107 ms | 8.712 ms | 15.919 ms | 1,293,973 |

\*Allocation is the process `TotalAlloc` delta divided by requests and includes the scale harness. The synthetic command measures vector retrieval only. `Service` is currently initialized from the checked-in profile, so full answering is measured on that profile rather than by injecting synthetic facts into a separate service architecture. The largest attempted synthetic corpus was 10,000 facts: its lexical-index build allocated about 100 MB and vector-index construction about 102 MB. A 100,000-fact build was not attempted because the existing indexes retain per-language documents and postings and the larger build would have materially higher peak memory on this environment.

## What changed and what remains

Profiles showed repeated fuzzy normalization, n-gram construction, and Levenshtein scratch allocation in query analysis. Concept aliases and entity aliases now keep prepared fuzzy data, Levenshtein uses stack scratch rows for short terms, and phrase matching no longer builds padded temporary strings. These preserve the existing fuzzy score and token-boundary checks.

The service profile also showed repeated document cosine norms. The vector index now stores normalized copies of validated document vectors, and search normalizes the query once before dot products. The index copies embedder-owned slices before normalization. Query dimensions and finite/non-zero validation, cancellation checks, model/index version strings, and cosine behavior for non-unit provider vectors remain covered by focused tests.

After these changes, the full-service profile showed candidate fusion, BM25 retrieval, and feature scoring among the remaining allocation sources. No pooling or broader ranking rewrite was made because the profile did not establish that a more complex change was warranted. The corpus is small, the HTTP benchmark is in-process, and none of these results are production latency percentiles.
