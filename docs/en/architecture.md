# Architecture

[Index](./README.md) | [Português](../pt/architecture.md)

`agent.New()` loads and validates the embedded `internal/knowledge/data/profile.json` file, then builds immutable ontology, lexical, structural, and vector indexes once. HTTP creates one service per process, and each request uses that initialized service. CLI and HTTP both call `agent.Service.Answer`.

```mermaid
flowchart TD
  DATA[Versioned profile JSON] --> K[Schema validation]
  K --> I[Lexical and vector indexes]
  Q[Question] --> A[Language, intent, entity, scope]
  A --> R[Lexical + entity + concept + vector retrieval]
  I --> R
  R --> F[RRF and feature reranking]
  F --> S[Evidence sufficiency and scope]
  S --> P[Plan and selected facts]
  P --> DET[Deterministic generator]
  P --> L[Optional provider-neutral LLM]
  L --> V[Structured claims and evidence ID validation]
  V -->|valid| O[Answer with citations]
  V -->|failure| DET
  DET --> O
  S -->|insufficient| X[Abstain]
```

The hashed vector implementation is local, deterministic, and versioned as `feature-hash-token-v1`. It uses token and bigram features; it is not a pretrained semantic model. It is fused with the existing retrieval sources, and a vector error leaves the deterministic sources available. `profile-v1/feature-hash-token-v1` identifies the current index configuration.

The optional generation boundary receives only the question and selected, language-specific evidence. It returns JSON claims with fact IDs. Every claim must cite selected evidence and match text present in that evidence; otherwise the service uses deterministic generation. The implementation does not claim that this removes all hallucinations. Sensitive contact facts are excluded from provider evidence unless the detected intent is contact. No raw evidence or question text is logged by the app.

Generation provider configuration is read from `AI_AGENT_LLM_API_KEY`, `AI_AGENT_LLM_MODEL`, and optional `AI_AGENT_LLM_ENDPOINT`. External embeddings can be configured with `AI_AGENT_EMBEDDING_API_KEY`, `AI_AGENT_EMBEDDING_MODEL`, and optional `AI_AGENT_EMBEDDING_ENDPOINT`. Without complete configuration, deterministic generation and local feature hashing remain active. A configured embedding endpoint receives non-sensitive profile statements at startup and query text at search time; contact facts are not embedded externally. A configured LLM endpoint receives the question and selected answer evidence. Provider/model, embedding/index versions, prompt version, and generation settings are included in evaluation metadata. External provider billing is not estimated by the local benchmark.

The confidence score remains a heuristic audit score, not a calibrated probability. No conversation history is stored.
