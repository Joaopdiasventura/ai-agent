# Performance and Profiling

[Documentation index](./README.md) | [Português](../pt/performance.md)

## Reproducible commands

The benchmarks use deterministic questions and the local `feature-hash-token-v1` embedder. They do not call external generation or embedding providers. The setup is excluded from steady-state Go benchmarks unless the benchmark is explicitly measuring index construction.

```bash
# Query analysis, retrieval, ranking, full answering, and concurrent HTTP handling
go test ./internal/query ./internal/retrieval ./internal/ranking ./internal/agent ./server \
  -run '^$' \
  -bench 'Benchmark(QueryAnalysis|LexicalRetrieval|VectorRetrieval|HybridRetrieval|HybridRanking|LearnedReranking|ServiceAnswer|HTTPConcurrentRequests)$' \
  -benchmem -benchtime=3s -count=1

# Synthetic lexical-index construction and easy/hard steady-state vector search
go test ./internal/retrieval -run '^$' \
  -bench '^BenchmarkSynthetic(IndexConstruction|VectorSearch)$' \
  -benchmem -benchtime=1x -count=1

# Machine-readable synthetic scaling run: 1k and 10k varied facts
# 100 warm-up searches and 1,000 timed searches per corpus/concurrency level
go run ./cmd/perf -requests=1000 -warmup=100 -concurrency=1,4 > /tmp/ai-agent-perf.json

# Existing development quality evaluation; writes its report outside the repository
go run ./cmd/evaluate -split dev -out /tmp/ai-agent-dev.json

# Grouped pairwise reranker experiment on dev only; artifact defaults to /tmp
go run ./cmd/reranker -folds=4 -artifact=/tmp/ai-agent-reranker-v1.json > /tmp/ai-agent-reranker-report.json

# Conservative production observation: fixed target, 120 requests maximum,
# concurrency 1, at most 1 request/second; confirmation is required
go run ./cmd/http-bench --confirm-production > /tmp/ai-agent-http-bench.json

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

# CPU and allocation profiles for the 10k synthetic vector-search benchmark
go test ./internal/retrieval -run '^$' \
  -bench '^BenchmarkSyntheticVectorSearch/10000_facts$' \
  -benchmem -benchtime=1s \
  -cpuprofile=/tmp/ai-agent-vector.cpu -memprofile=/tmp/ai-agent-vector.mem \
  -o /tmp/ai-agent-vector.test
go tool pprof -top /tmp/ai-agent-vector.cpu
go tool pprof -top -alloc_space /tmp/ai-agent-vector.mem
```

`go test -benchmem` reports `ns/op`, `B/op`, and `allocs/op`; `ns/op` can be inverted for approximate operation throughput. The concurrent HTTP benchmark runs the actual service and middleware in process with a fixed, unthrottled token bucket. It is not a network or deployment load test.

The `cmd/perf` JSON reports lexical-index and vector-index build duration and allocations separately from steady-state retrieval. It warms each worker/corpus configuration before timing. Every percentile includes its sample count. Per-request latency measures `VectorRetriever.Search` inside the worker and excludes queue wait; throughput includes the timed phase's dispatch/collection overhead. Allocation totals include the job channel, workers, result channel, and timing harness; use `go test -benchmem` for per-operation allocations.

The synthetic `cmd/perf` corpus has 1k and 10k distinct statements, two disjoint query-relevant groups, and varied distractor topics. It reports easy phrase-overlap and harder paraphrase queries separately. These measurements describe retrieval speed only. The Go benchmark automatically warms the benchmark loop and remains the primary source for per-operation `B/op` and `allocs/op`; the `cmd/perf` allocation field is a `TotalAlloc` delta during concurrent dispatch and collection, divided by timed requests. Worker and channel setup occurs before that delta, but dispatch/collection and runtime activity during the timed phase remain included.

The vector index stores all document vectors and checks every document on every search. With vector width `D`, corpus size `N`, and result limit `K`, the scan is `O(ND)` and bounded top-K retention is at most `O(N log K)` work with `O(K)` per-search candidate storage. Retrieval is not sublinear. Index storage and construction remain `O(ND)` and are measured separately.

`cmd/http-bench` is a separate client-observed production smoke benchmark. Its only CLI target is `https://ai.joaopdias.dev.br/ask`; `--confirm-production` is required. Defaults are 120 total requests, concurrency 1, and 1 request/second. Hard caps are 120 requests, concurrency 2, and 5 requests/second. Each request has a 12-second timeout. It sends the existing JSON `content` field, discards the response body, does not retry, and stops after repeated 429, 5xx, or transport failures. Progress and JSON contain no answer text or evidence. The reported round trips include network, TLS, server, and provider time; this low-rate observation is not a capacity or stress test.

## Measured results

Measurements were taken on Go 1.27.3, Linux/amd64 under WSL2, AMD Ryzen 5 4600G, 12 logical CPUs (`GOMAXPROCS=12`), and 7.5 GiB total memory (4.6 GiB reported available). Provider variables were unset. Benchmarks used the local 256-dimensional feature-hash baseline. Results are process-local and can vary with CPU scheduling and background load.

The component table preserves earlier recorded baselines and reports current-checkout results. The direct comparison for this bounded top-K change, using matching commands and fixtures, is shown separately below.

| Path | Before | After | Change |
| --- | ---: | ---: | ---: |
| Query analysis | 16.41 ms, 6,630,807 B, 94,062 allocs/op | 0.77 ms, 22,521 B, 442 allocs/op | 95% lower time, 99.7% fewer bytes |
| Vector retrieval | 0.903 ms, 38,307 B, 18 allocs/op | 0.076 ms, 15,776 B, 18 allocs/op | 92% lower time, 59% fewer bytes |
| Full `Service.Answer` | 5.414 ms, 1,802,810 B, 22,491 allocs/op | 1.055 ms, 530,836 B, 3,066 allocs/op | 81% lower time, 71% fewer bytes |

Other current-checkout component results from the same three-second benchmark command:

| Path | Latency | Allocated bytes/op | Allocs/op |
| --- | ---: | ---: | ---: |
| Lexical retrieval | 0.274 ms | 210,505 | 540 |
| Hybrid retrieval | 0.463 ms | 284,234 | 856 |
| Hybrid ranking | 0.256 ms | 222,362 | 1,589 |
| Concurrent HTTP handler (`GOMAXPROCS=12`) | 0.426 ms/op | 541,715 | 3,117 |

For the bounded top-K change, the existing 24-case development split was run against the committed vector implementation and again after the change. Hybrid quality was identical: Recall@5 1.000, MRR 0.844, answerability proxy 1.000, grounding 1.000, abstention accuracy 1.000, language accuracy 1.000, zero false answers, and zero unnecessary abstentions. This process-local run measured 3.413 ms / 648,101 B per case before and 1.830 ms / 625,002 B after. These measurements are noisy and include evaluation/debug accounting; the quality metrics and focused equivalence tests are the behavior check. The evaluation datasets were unchanged.

The checked-in held-out report remains unchanged and contains 18 cases. It is reference data only; it was not rerun or used to tune this change.

The direct before/after runs below used the same command, host, varied synthetic fixture, 100 warm-up searches, and 1,000 timed searches per concurrency/corpus. The shared fixture in `internal/perfdata` is used by both `cmd/perf` and the Go retrieval benchmarks. The local 256-dimensional `feature-hash-token-v1` embedder uses index version `profile-v1/feature-hash-token-v1`. Each corpus contains 10% Kafka message-processing facts relevant to the fixed query and 90% varied distractor topics, with unique statement suffixes. These synthetic facts exist only in benchmark fixtures; this is a retrieval performance workload, not an answer-quality test. All percentiles below have 1,000 samples.

| Facts | Concurrency | Throughput before → after | p50 before → after | p95 before → after | p99 before → after | B/search before → after* |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1,000 | 1 | 1,350.8 → 3,164.0/s | 0.665 → 0.276 ms | 0.895 → 0.365 ms | 1.996 → 0.491 ms | 138,992 → 7,920 |
| 1,000 | 4 | 5,321.2 → 14,262.0/s | 0.605 → 0.238 ms | 1.201 → 0.298 ms | 2.876 → 0.471 ms | 138,994 → 7,926 |
| 10,000 | 1 | 115.0 → 343.7/s | 8.208 → 2.825 ms | 10.360 → 3.108 ms | 13.863 → 3.306 ms | 1,294,064 → 7,920 |
| 10,000 | 4 | 325.9 → 1,310.0/s | 11.726 → 2.904 ms | 15.215 → 3.551 ms | 28.412 → 3.860 ms | 1,294,064 → 7,920 |

\*Allocation is the process `TotalAlloc` delta divided by timed requests and includes the job/result channels, workers, and timing harness. The standard Go benchmark remains the primary per-operation allocator measurement. `cmd/perf` measures vector retrieval; `Service` remains based on the checked-in profile rather than synthetic records.

The unprofiled `go test -benchmem` synthetic benchmark gave these results with `-benchtime=2s`:

| Facts | Before top-K | After top-K |
| ---: | ---: | ---: |
| 1,000 | 0.671 ms, 138,992 B, 21 allocs/op | 0.254 ms, 7,920 B, 20 allocs/op |
| 10,000 | 11.289 ms, 1,294,064 B, 21 allocs/op | 2.820 ms, 7,920 B, 20 allocs/op |

The small checked-in-profile `BenchmarkVectorRetrieval` measured 82.7 µs / 40,352 B / 19 allocs before and 73.9 µs / 15,776 B / 18 allocs in the final two-second repeat. An earlier post-change repeat measured 86.2 µs. The latency varies on this small profile, so no stable speedup is claimed; allocation is 61% lower. The synthetic workload shows the large-candidate case where the bounded heap materially reduces allocations and search time.

Separate index-build measurements from the local JSON runs were: 1k facts, lexical 43.2 ms / 14.69 MB before and 43.1 ms / 14.69 MB in the final repeat, vector 26.7 ms / 11.46 MB before and 27.3 ms / 11.46 MB in the final repeat; 10k facts, lexical 876.6 ms / 165.30 MB before and 992.7 ms / 165.31 MB in the final repeat, vector 214.0 ms / 117.41 MB before and 256.0 ms / 117.41 MB in the final repeat. These single-run construction times are noisy and show no consistent improvement; top-K only changes steady-state candidate retention.

For the 10k standard benchmark, CPU and allocation profiles were also collected before and after with `-benchtime=1s`. Before the change, `VectorRetriever.SearchContext` accounted for 272.09 MB (19.9%) of sampled `alloc_space`; it did not appear in the post-change top allocation list. The profiled benchmark itself measured 14.153 ms / 1,294,064 B before and 2.693 ms / 7,920 B after; profiled timings include profiler overhead and should not be compared with the unprofiled table. The post-change CPU profile showed normalized dot products as the largest vector-search CPU cost. 100,000 facts were not attempted: the measured 10k builds already allocated roughly 165 MB for the lexical index and 117 MB for the vector index.

The production smoke command was run on the environment above at its defaults against `https://ai.joaopdias.dev.br/ask`, starting at `2027-01-01T23:01:31.085483056Z`. Two requests were sent about one second apart, both returned HTTP 429, and the benchmark stopped on the repeated rate limit. The machine-readable report recorded 0 successes, 2 failures, 2 rate-limited responses, 2 non-2xx responses, no timeouts, and `{"429":2}` in the status distribution. Client-observed p50 was 19.391 ms and p95/p99 were 403.455 ms (2 samples each); throughput was 1.961 completed requests/s over the short run. This is a two-sample rate-limit observation, not a latency estimate for successful API answers.

### Current-checkout measurements for claim validation and reranking

The same component benchmark command was run before and after the claim-structure change in this checkout on the environment above, with `-benchtime=3s -count=1`. The local feature-hash configuration was unchanged. These are single-run measurements; speed differences are noisy and do not show an optimization to those paths. Claim exposure adds a small measured amount to full service allocations.

| Path | Before | After | Allocation change |
| --- | ---: | ---: | ---: |
| Query analysis | 0.923 ms, 22,524 B, 442 allocs/op | 0.799 ms, 22,523 B, 442 allocs/op | -1 B, same alloc count |
| Lexical retrieval | 0.343 ms, 210,505 B, 540 allocs/op | 0.262 ms, 210,505 B, 540 allocs/op | unchanged |
| Vector retrieval | 0.095 ms, 15,776 B, 18 allocs/op | 0.076 ms, 15,776 B, 18 allocs/op | unchanged |
| Hybrid retrieval | 0.552 ms, 284,234 B, 856 allocs/op | 0.463 ms, 284,233 B, 856 allocs/op | -1 B |
| Hybrid ranking | 0.328 ms, 222,363 B, 1,589 allocs/op | 0.263 ms, 222,362 B, 1,589 allocs/op | -1 B |
| `Service.Answer` | 1.392 ms, 530,853 B, 3,066 allocs/op | 1.166 ms, 530,917 B, 3,069 allocs/op | +64 B, +3 allocs |
| Concurrent in-process HTTP | 0.598 ms, 541,653 B, 3,117 allocs/op | 0.391 ms, 542,789 B, 3,122 allocs/op | +1,136 B, +5 allocs |
| Optional learned rerank of current candidate list | not present | 0.029 ms, 24,875 B, 96 allocs/op | measured separately |

Development evaluation was also run before and after on the same 24 cases with no providers configured. Retrieval was unchanged: lexical Recall@5/MRR `0.639/0.612`, feature-hash vector `0.472/0.478`, and hybrid `1.000/0.844`; hybrid answerability proxy and gold-fact citation coverage both stayed `1.000`. After claim validation, hybrid claim citation coverage and citation validity were `1.000`, with 0 unsupported answers. Evaluation latency/allocation were 3.103 ms / 624,975 B per case before and 1.872 ms / 625,486 B in the final development report; this accounting is noisy and not a performance claim.

The four-fold reranker experiment trained on development cases only and evaluated out-of-fold over all 24 cases (18 answerable); the final development artifact used 918 within-question positive/negative candidate pairs. Baseline out-of-fold Recall@5/MRR/nDCG@5 were `1.000/0.844/0.877`; learned values were `0.917/0.836/0.842`. On answerable questions the learned ranking had 2 wins, 3 regressions, and 13 ties by reciprocal rank. The model is not enabled by default. Candidate features did not yield a repeatable development improvement, and this small split cannot support a generalization claim.

The current `cmd/perf` run used 100 warm-up and 1,000 timed requests per query/corpus/concurrency, with 256-dimensional `feature-hash-token-v1` vectors. Each percentile below uses 1,000 samples. The easy and hard groups each contain 10% of the corpus for their own query; the remaining documents are varied distractors.

| Facts | Query | Concurrency | Throughput | p50 | p95 | p99 | B/request, harness-inclusive |
| ---: | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 1,000 | easy | 1 | 2,763.7/s | 0.313 ms | 0.463 ms | 0.569 ms | 7,920 |
| 1,000 | easy | 4 | 12,126.8/s | 0.272 ms | 0.395 ms | 0.529 ms | 7,920 |
| 1,000 | hard | 1 | 3,533.5/s | 0.242 ms | 0.327 ms | 0.444 ms | 8,373 |
| 1,000 | hard | 4 | 13,460.4/s | 0.242 ms | 0.343 ms | 0.501 ms | 8,368 |
| 10,000 | easy | 1 | 363.0/s | 2.685 ms | 2.795 ms | 3.067 ms | 7,920 |
| 10,000 | easy | 4 | 1,445.3/s | 2.596 ms | 3.144 ms | 3.441 ms | 7,920 |
| 10,000 | hard | 1 | 352.2/s | 2.682 ms | 3.226 ms | 3.884 ms | 8,368 |
| 10,000 | hard | 4 | 1,313.5/s | 2.881 ms | 3.502 ms | 4.037 ms | 8,368 |

Index construction was measured separately in the same one-run command: 1k facts, lexical 41.5 ms / 15.1 MB and vector 27.0 ms / 11.5 MB; 10k facts, lexical 896.7 ms / 168.9 MB and vector 269.9 ms / 117.4 MB. These are one-run build measurements and are sensitive to machine load.

The after-profiled full-answer benchmark measured 1.063 ms / 530,857 B / 3,068 allocs per operation. `pprof -alloc_space` attributed the largest sampled allocations to `RRFFusion.Fuse` (17.6%), `mergeCandidateMaximum` (15.7%), `BM25F.Search` (14.1%), feature accumulation (10.6%), and `Ranker.Rank` (39.8% cumulative). `normalizedDot` and Levenshtein each accounted for about 3% of sampled CPU. These profiles do not justify pooling or a broader rewrite; ranking and lexical candidate materialization remain the clearest allocation targets for future measurements.

Example report excerpt:

```json
{
  "target_url": "https://ai.joaopdias.dev.br/ask",
  "started_at_utc": "2027-01-01T23:01:31.085483056Z",
  "go_version": "go1.27.3",
  "goos": "linux",
  "goarch": "amd64",
  "gomaxprocs": 12,
  "configured_request_count": 120,
  "request_count": 2,
  "concurrency": 1,
  "configured_rate_per_second": 1,
  "successful_requests": 0,
  "failed_requests": 2,
  "rate_limited_requests": 2,
  "non_2xx_responses": 2,
  "timed_out_requests": 0,
  "http_status_distribution": {"429": 2},
  "throughput_requests_per_second": 1.961,
  "p50_ns": 19390923,
  "p95_ns": 403454672,
  "p99_ns": 403454672,
  "p50_sample_count": 2,
  "p95_sample_count": 2,
  "p99_sample_count": 2,
  "stopped_early": true,
  "stop_reason": "repeated_http_429"
}
```

## What changed and what remains

Profiles showed repeated fuzzy normalization, n-gram construction, and Levenshtein scratch allocation in query analysis. Concept aliases and entity aliases now keep prepared fuzzy data, Levenshtein uses stack scratch rows for short terms, and phrase matching no longer builds padded temporary strings. These preserve the existing fuzzy score and token-boundary checks.

The service profile also showed repeated document cosine norms. The vector index now stores normalized copies of validated document vectors, and search normalizes the query once before dot products. The index copies embedder-owned slices before normalization. Query dimensions and finite/non-zero validation, cancellation checks, model/index version strings, and cosine behavior for non-unit provider vectors remain covered by focused tests.

After these changes, the full-service profile showed candidate fusion, BM25 retrieval, and feature scoring among the remaining allocation sources. No pooling or broader ranking rewrite was made because the profile did not establish that a more complex change was warranted. The corpus is small, the HTTP benchmark is in-process, and none of these results are production latency percentiles.
