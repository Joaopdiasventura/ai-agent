# ai-agent

A bilingual Go Q&A agent for answering questions about João Paulo Dias from the versioned profile knowledge base. The deterministic pipeline remains the default baseline and fallback. Answers include the fact IDs, source IDs, and selected statements used as evidence; unsupported or out-of-scope questions abstain.

## Try the demo

```bash
go run ./cmd/ai-agent
```

Ask `Ele sabe Go?`, then `Ele sabe Rust?`. The first response prints its supporting fact IDs and source statements; the second shows an abstention. These prompts avoid contact details.

## HTTP

```bash
go run ./cmd/ai-agent-http
curl -s http://localhost:8080/ask \
  -H 'Content-Type: application/json' \
  -d '{"content":"Does João know Go?"}'
```

The process initializes one service and reuses its indexes for requests. The API has a 2 KiB body limit, a 10 second handler timeout, a 60 request/second process-wide limit, and consistent JSON errors. It exposes `POST /ask`; debug internals are not routed.

## Evaluation

Development examples and the held-out test examples are stored separately. Use development data when changing retrieval or thresholds. Run the test split for a final report, without tuning against it:

```bash
go run ./cmd/evaluate -split dev -out /tmp/ai-agent-dev.json
go run ./cmd/evaluate -split test -out /tmp/ai-agent-test.json
```

The command prints a readable summary and writes a machine-readable report with lexical-only, vector-only, and hybrid retrieval metrics, answer and grounding checks, abstention, language, per-category and per-language results, failures, latency, and allocation data. Answer correctness is a benchmark proxy based on expected answerability and cited gold fact IDs; it is not a human semantic judgment. The report records embedding and index versions.

## Optional generation provider and privacy

Without provider configuration, the app uses deterministic generation and a local feature-hash vector baseline. To enable an OpenAI-compatible chat endpoint, set `AI_AGENT_LLM_API_KEY` and `AI_AGENT_LLM_MODEL`; `AI_AGENT_LLM_ENDPOINT` is optional and defaults to the standard chat-completions endpoint. To enable external embeddings, set `AI_AGENT_EMBEDDING_API_KEY` and `AI_AGENT_EMBEDDING_MODEL`; `AI_AGENT_EMBEDDING_ENDPOINT` is optional and defaults to the standard embeddings endpoint. Credentials are read from the environment and are never logged. The generation provider receives only the question and evidence selected for that answer. Contact facts are marked sensitive, excluded from vector indexes, and excluded from provider evidence unless the detected intent is contact. Provider errors, timeouts, and invalid citations fall back to deterministic generation/retrieval.

The default vector baseline uses local token and bigram feature hashing, not a pretrained semantic embedding model. It makes no external calls and has no embedding API charge. It may miss semantic paraphrases; the evaluation compares it directly with lexical and hybrid retrieval. Configured embedding calls send non-sensitive profile statements at startup and question text during search to the chosen endpoint. Configured LLM calls send the question and selected evidence to the chosen endpoint. Both have provider latency and billing implications, so use endpoints whose data handling fits the profile content.

## Development

```bash
go test ./...
go test -race ./...
```

See [English documentation](./docs/en/README.md) and [Documentação em Português](./docs/pt/README.md) for architecture, evaluation definitions, configuration, and limitations.
