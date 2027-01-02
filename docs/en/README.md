# AI Agent Documentation

[Português](../pt/README.md) | [Project README](../../README.md)

`ai-agent` is a bilingual Go Q&A agent whose only user-facing purpose is to answer questions about João Paulo Dias using verified profile facts. It does not provide general-purpose answers or external search.

## Map

- [Architecture](./architecture.md)
- [Domain and Knowledge](./domain-knowledge.md)
- [Language and Query](./language-query.md)
- [Ontology](./ontology.md)
- [Indexing and Retrieval](./index-retrieval.md)
- [Ranking](./ranking.md)
- [Reasoning](./reasoning.md)
- [Planning and Generation](./planning-generation.md)
- [Confidence](./confidence.md)
- [Agent, CLI, and HTTP](./interfaces.md)
- [Evaluation and Testing](./evaluation-testing.md)
- [Performance and Profiling](./performance.md)
- [Mathematics](./mathematics.md)
- [Mathematics and Invariants](./mathematics-invariants.md)

```mermaid
flowchart LR
  Q[Question] --> QA[Scope and query analysis]
  QA --> R[Lexical, entity, concept, vector retrieval]
  R --> F[Candidate fusion and ranking]
  F --> E[Evidence sufficiency]
  E --> G[Deterministic or constrained generation]
  G --> V[Evidence ID validation]
  V --> A[Grounded answer or abstention]
```

## Quick start

```bash
go run ./cmd/ai-agent
go run ./cmd/ai-agent-http
go run ./cmd/evaluate -split dev -out evaluation/reports/dev-v3-final.json
go run ./cmd/reranker -folds=4 -artifact=/tmp/ai-agent-reranker-v1.json > /tmp/ai-agent-reranker-report.json
go test ./...
go test -race ./...
go vet ./...
```

Run the held-out split once after implementation and development tuning are frozen: `go run ./cmd/evaluate -split test -out evaluation/reports/test-v3-final.json`.

Ask `Ele sabe Go?`, then `Does the profile list GGCompress as a personal project or a job?`, then `Ele sabe Rust?`. The first two show cited fact IDs, source statements, and kind metadata where present; the last demonstrates abstention. HTTP returns the same evidence through `POST /ask`.

