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

The optional generation boundary receives only the question and selected, language-specific evidence. It returns structured claims with fact IDs. Selected evidence includes the profile's `experience_kind` classification when present, so answers can distinguish professional experience, personal projects, and academic records. The deterministic validator checks cited IDs, output language, term support, each citation's contribution, and that the answer is exactly the validated claims. Simple paraphrases are allowed; this is not a semantic entailment guarantee. Provider failures use deterministic generation and are visible through fallback codes. Sensitive contact facts are excluded unless the detected intent is contact. Structured request diagnostics include mode, provider identity/version, fallback, latency, and sanitized error code, without raw questions or evidence.

Generation provider configuration is read from `AI_AGENT_LLM_API_KEY`, `AI_AGENT_LLM_MODEL`, and optional `AI_AGENT_LLM_ENDPOINT`. External embeddings can be configured with `AI_AGENT_EMBEDDING_API_KEY`, `AI_AGENT_EMBEDDING_MODEL`, and optional `AI_AGENT_EMBEDDING_ENDPOINT`. If optional variables are all unset, deterministic generation and local feature hashing remain active. Partial or malformed explicit configuration stops initialization with a safe actionable error. A configured embedding endpoint receives non-sensitive profile statements at startup and query text at search time; contact facts are not embedded externally. If external index construction fails, the service explicitly rebuilds the vector index with local feature hashing and records `embedding_index_unavailable`; runtime vector errors leave lexical, entity, concept, and fuzzy retrieval available and are recorded too. A configured LLM endpoint receives the question and selected answer evidence. Provider/model, embedding/index versions, configured/used provider state, and fallback codes are included in evaluation metadata. External provider billing is not estimated by the local benchmark.

The confidence score remains a heuristic audit score, not a calibrated probability. No conversation history is stored.
