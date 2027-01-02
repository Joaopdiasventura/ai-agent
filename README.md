# ai-agent

A bilingual Go Q&A agent for answering questions about João Paulo Dias from the versioned profile knowledge base. The deterministic pipeline remains the default baseline and fallback. Answers include structured claims with cited fact IDs plus selected evidence; citations are checked against evidence selected for each request. Unsupported or out-of-scope questions abstain.

## Try the demo

```bash
go run ./cmd/ai-agent
```

Ask `Ele sabe Go?`, then `Does the profile list GGCompress as a personal project or a job?`, then `Ele sabe Rust?`. The first two responses print supporting fact IDs, source statements, and structured experience kind when available; the last shows an abstention. These prompts avoid contact details.

## HTTP

```bash
go run ./cmd/ai-agent-http
curl -s http://localhost:8080/ask \
  -H 'Content-Type: application/json' \
  -d '{"content":"Does João know Go?"}'
```

The process initializes one service and reuses its indexes for requests. The API has a 2 KiB body limit, a 10 second handler timeout, a process-wide token bucket with a 60 request burst and 60 request/second refill, and consistent JSON errors. It exposes `POST /ask`; debug internals are not routed.

## Evaluation

Development examples and the held-out test examples are stored separately. Use development data when changing retrieval or thresholds. Run the test split for a final report, without tuning against it:

```bash
go run ./cmd/evaluate -split dev -out /tmp/ai-agent-dev-v3-check.json
# Optional development-only grouped reranker experiment; does not affect defaults
go run ./cmd/reranker -folds=4 -artifact=/tmp/ai-agent-reranker-v1.json > /tmp/ai-agent-reranker-report.json
# After development work is complete, run this held-out command once:
go run ./cmd/evaluate -split test -out /tmp/ai-agent-test-v3-check.json
```

The evaluation prints a readable summary and writes a machine-readable report with lexical-only, vector-only, and hybrid retrieval metrics, claim citation coverage, false answers, unnecessary abstentions, language, per-category and per-language results, fallback codes, failures, latency, and allocation data. Answerability is a corpus-label proxy, not a human semantic judgment. The report records embedding and index versions.

The separate [human-reviewed evaluation workflow](./docs/en/evaluation-testing.md#human-reviewed-quality-experiment) does not score draft questions; the current worksheet and annotation files live in `evaluation/human-review/`.

## Optional generation provider and privacy

Without provider configuration, the app uses deterministic generation and a local feature-hash vector baseline. To enable an OpenAI-compatible chat endpoint, set `AI_AGENT_LLM_API_KEY` and `AI_AGENT_LLM_MODEL`; `AI_AGENT_LLM_ENDPOINT` is optional and defaults to the standard chat-completions endpoint. To enable external embeddings, set `AI_AGENT_EMBEDDING_API_KEY` and `AI_AGENT_EMBEDDING_MODEL`; `AI_AGENT_EMBEDDING_ENDPOINT` is optional and defaults to the standard embeddings endpoint. Partial or malformed explicit configuration fails initialization with a safe actionable message. Credentials and raw questions/evidence are not logged. The generation provider receives only the question and evidence selected for that answer. Contact facts are marked sensitive, excluded from vector indexes, and excluded from provider evidence unless the detected intent is contact. Runtime generation errors and invalid citations fall back to deterministic generation; vector index or query errors keep the deterministic retrieval sources active and expose a fallback code. Diagnostics and evaluation metadata expose fallback codes.

The default vector baseline uses local token and bigram feature hashing, not a pretrained semantic embedding model. It makes no external calls and has no embedding API charge. It may miss semantic paraphrases; the evaluation compares it directly with lexical and hybrid retrieval. Configured embedding calls send non-sensitive profile statements at startup and question text during search to the chosen endpoint. Configured LLM calls send the question and selected evidence to the chosen endpoint. Both have provider latency and billing implications, so use endpoints whose data handling fits the profile content.

## Development

```bash
go test ./...
go test -race ./...
go vet ./...
```

See [English documentation](./docs/en/README.md) and [Documentação em Português](./docs/pt/README.md) for architecture, evaluation definitions, configuration, and limitations.

Reproducible component benchmarks, profiling commands, and synthetic scale measurements are documented in [Performance and Profiling](./docs/en/performance.md) and [Desempenho e Profiling](./docs/pt/performance.md).
