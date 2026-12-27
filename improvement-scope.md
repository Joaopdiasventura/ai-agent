# AI Agent Improvement Scope

## Project
 
**Primary language:** Go  
**Product purpose:** A personal AI agent that answers questions about João Paulo Dias using verified profile information.

## Objective

Evolve the current deterministic question-answering system into a portfolio-quality applied AI project. Keep its purpose narrow: answer questions about the owner, explain which evidence supports each factual claim, and abstain when the available profile data does not support an answer.

The project should demonstrate practical skills in information retrieval, embeddings, retrieval-augmented generation (RAG), evaluation, grounding, and production-oriented Go engineering. It should not become a general-purpose assistant.

## Current Baseline

The repository already has a deterministic Go pipeline with query and language analysis, a domain ontology, lexical/entity/concept/fuzzy retrieval, ranking, reasoning, answer planning and generation, confidence scoring, and an evaluation corpus. It supports Portuguese and English and intentionally has no LLM or embedding dependency today.

Keep this implementation as a measurable baseline. Preserve the deterministic path so new AI components can be evaluated against it and so the agent can retain a predictable fallback.

## Product Boundaries

### In scope

- Answer questions about the owner's professional experience, education, skills, projects, and other explicitly approved profile facts.
- Support Portuguese and English.
- Retrieve relevant facts from a versioned personal knowledge base.
- Produce concise, natural-language answers grounded in retrieved facts.
- Cite the fact IDs or source records that support factual claims.
- Abstain when the knowledge base lacks sufficient evidence or the question is outside the personal-profile domain.
- Offer a CLI and a small HTTP interface for the same answering capability.

### Out of scope

- General web search or general-purpose question answering.
- Tool execution, autonomous actions, task planning, or multi-agent workflows.
- Persistent conversation memory or unrelated personal-assistant features.
- Fine-tuning a foundation model unless a separately measured need emerges.
- Unsupported claims about the owner's experience, seniority, results, or skills.

## Target Architecture

```text
Question
  -> language, intent, entity, and scope analysis
  -> lexical + ontology/entity + vector retrieval
  -> candidate fusion and reranking
  -> evidence sufficiency and scope checks
  -> bounded LLM answer generation
  -> claim-to-evidence validation
  -> grounded answer or abstention
```

The existing deterministic components remain responsible for query analysis, retrieval baselines, evidence selection, and scope enforcement. Embedding and LLM integrations must sit behind small Go interfaces so providers and models can be changed without spreading vendor-specific code through the domain pipeline.

## Change Plan

### Phase 1 — Establish a trustworthy evaluation baseline

**Changes**

- Split evaluation examples into development and held-out test sets. Do not tune thresholds against the held-out set.
- Expand the corpus with independently written paraphrases, short and underspecified questions, spelling errors, Portuguese and English variants, unknown facts, and out-of-scope questions.
- Add retrieval metrics: Recall@k and MRR, with results broken down by intent and language.
- Add answer metrics: factual correctness, evidence support, answerability/abstention quality, and response language.
- Produce a machine-readable report and a human-readable summary that include failures and per-category results.
- Document that the existing confidence score is a heuristic audit score, not a calibrated probability.

**Acceptance criteria**

- Evaluation runs reproducibly from a documented command.
- Development and held-out test data are separate and their purpose is documented.
- Reports identify both retrieval failures and generation/grounding failures.
- Metrics are reported by language and question category rather than only as one aggregate accuracy value.

### Phase 2 — Move personal facts into a validated knowledge source

**Changes**

- Move profile facts out of Go source files into versioned, structured data files.
- Define and validate a schema for entities, facts, relations, language variants, source/provenance, and optional validity periods.
- Represent whether a fact comes from professional experience, a personal project, or academic work where that distinction matters.
- Add explicit handling for sensitive fields and avoid placing unnecessary personal data in prompts or logs.
- Fail clearly during startup when facts have invalid IDs, missing references, malformed fields, or contradictory metadata.

**Acceptance criteria**

- Profile updates do not require editing retrieval or reasoning code.
- Each answerable fact has a stable ID and traceable source record.
- The agent does not infer a missing personal fact from adjacent facts.
- Invalid knowledge data is rejected with an actionable validation error.

### Phase 3 — Add and measure vector retrieval

**Changes**

- Add an embedding interface and a vector retrieval implementation.
- Keep the existing lexical, entity, and concept retrievers available as baselines.
- Fuse vector candidates with existing retrieval results and rerank them using the current ranking/evidence features or a separately measured reranker.
- Version the embedding model and record its configuration with evaluation results.
- Compare lexical-only, vector-only, and hybrid retrieval on the same held-out dataset.
- Measure retrieval quality, latency, resource use, and any external model cost before choosing defaults.

**Acceptance criteria**

- The benchmark shows where vector retrieval improves or reduces retrieval quality.
- The default retrieval strategy is selected from measured results, not assumed to be better because it uses embeddings.
- Embedding failures have bounded timeouts and a defined fallback to the deterministic retrievers.
- Model and index versions are reproducible and documented.

### Phase 4 — Add evidence-constrained LLM generation

**Changes**

- Add a generation interface behind a provider-neutral Go contract.
- Send the model only the question and the selected evidence needed to answer it.
- Require structured output containing the answer and the IDs of supporting facts.
- Instruct the model to abstain when evidence is insufficient and prohibit outside knowledge from being presented as a fact about the owner.
- Validate cited IDs against the selected evidence and reject unsupported factual claims before returning a response.
- Preserve deterministic generation as a fallback and as a benchmark comparison.
- Record model, version, prompt/template version, and generation settings in evaluation metadata.

**Acceptance criteria**

- Every returned factual claim maps to one or more valid evidence IDs.
- Questions with missing or unrelated evidence produce an abstention.
- The answer is in the detected/requested language and remains within the personal-profile scope.
- Provider timeouts, malformed outputs, and provider errors produce controlled responses without leaking raw prompt or profile data.
- The held-out evaluation compares deterministic and LLM generation using the same retrieved evidence.

### Phase 5 — Harden serving and provide a reviewable demo

**Changes**

- Reuse the initialized agent service and its indexes instead of rebuilding them for every HTTP request.
- Add request-size limits, request timeouts, rate limiting, and consistent error responses.
- Keep the CLI and HTTP API on the same application service contract.
- Provide a small demo that shows the question, answer, and supporting evidence IDs, including at least one abstention example.
- Document setup, architecture, model/provider configuration, evaluation commands, known limitations, and privacy behavior.
- Fix existing documentation formatting issues, including the malformed newline in `docs/pt/README.md`.

**Acceptance criteria**

- HTTP requests reuse initialized immutable indexes within a running process.
- The service handles concurrent requests safely and exposes no debug internals by default.
- The demo makes grounding and abstention visible without exposing unnecessary personal information.
- A reviewer can run the project and evaluation using the documented steps.

## Cross-Cutting Requirements

- Keep package boundaries explicit and favor interfaces at external model boundaries.
- Use deterministic tests for parsing, schema validation, retrieval fusion, evidence validation, and API behavior.
- Add evaluation cases for prompt-injection-like text inside a question, while ensuring the system treats it only as a question and never expands its capabilities.
- Do not claim that the system eliminates hallucinations. Report measured unsupported-answer and abstention results instead.
- Keep logs free of raw profile evidence unless explicitly enabled for local development.
- Document whether query text or selected profile facts leave the host for embedding or generation. Make the deployment/privacy trade-off explicit.

## Suggested Delivery Order

1. Evaluation split and reporting.
2. Structured, validated personal knowledge.
3. Vector retrieval and retrieval comparison.
4. Evidence-constrained LLM generation and claim validation.
5. HTTP lifecycle, demo, documentation, and final benchmark.

This order creates a baseline before introducing model behavior and makes every later improvement reviewable.

## Resume Evidence

Only after implementation and measurement, a defensible resume description could be:

> Built a bilingual personal Q&A agent in Go using hybrid retrieval and retrieval-augmented generation. Implemented evidence-linked answers, abstention for unsupported questions, and an evaluation pipeline for retrieval quality, grounding, and answer behavior.

Add numerical results only after publishing reproducible measurements from the held-out evaluation set. Do not claim fine-tuning, production adoption, or complete hallucination prevention unless separately demonstrated.
