# Evaluation and Testing

[Index](./README.md) | [Português](../pt/evaluation-testing.md)

`internal/evaluation/data/dev.json` and `test.json` are separate data files with no shared case IDs. Development cases are for iteration. The held-out test file is for final measurement; do not change retrieval settings based on its results. Both include English and Portuguese, paraphrases, a typo, underspecified and unknown questions, abstention cases, and prompt-injection-like out-of-scope questions.

Run the reproducible benchmark and save both a readable terminal summary and JSON report:

```bash
go run ./cmd/evaluate -split dev -out /tmp/ai-agent-dev.json
go run ./cmd/evaluate -split test -out /tmp/ai-agent-test.json
```

Each split runs lexical-only, vector-only, and hybrid retrieval with the same examples. The hybrid mode includes lexical, entity, concept, fuzzy, and vector candidates. The current deterministic generator is measured with each retrieval mode. If LLM environment variables are configured, the command also runs the configured provider on the same hybrid cases and records the provider/model and prompt version. That comparison requires a real configured provider; fake providers cover the behavior in tests but do not count as model evaluation.

Metric definitions:

- `recall_at_5` is mean Recall@5 over answerable cases; `mrr` is mean reciprocal rank of the first expected fact.
- `answer_correctness` is a corpus proxy: expected answerability must match, and an answerable response must cite all expected gold fact IDs. It is not a human semantic judgment.
- `grounded_answers` is the share of returned answers that carry non-empty cited IDs with corresponding selected source statements. It checks evidence plumbing, not whether every claim has been independently judged by a person.
- `abstention_accuracy` is measured only on cases marked unanswerable. `answerable_cases`, `answered_cases`, and `abstention_cases` expose the denominators.
- `language_accuracy` compares the returned language with the case label.
- The `failures` list labels retrieval misses (`retrieval_miss_at_5`) separately from answer-stage misses such as `gold_fact_not_cited`, unsupported answers, invalid evidence, and language mismatches. Each row includes retrieved and cited fact IDs.
- Latency is wall time per case. Allocation is process `TotalAlloc` delta per case, not peak resident memory.

Development measurements selected hybrid as the default: lexical-only reached Recall@5 0.833 / MRR 0.567, vector-only 0.667 / 0.621, and hybrid 1.000 / 0.917. The current held-out baseline (10 cases, 8 answerable) produced:

| Retrieval | Recall@5 | MRR | Answer correctness proxy | Grounded answers | Abstention accuracy | Language | ms/case | MB allocated/case |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| Lexical | 1.000 | 0.844 | 0.900 | 1.000 | 1.000 | 1.000 | 8.08 | 4.51 |
| Vector | 0.625 | 0.580 | 1.000 | 1.000 | 1.000 | 1.000 | 7.71 | 4.48 |
| Hybrid | 1.000 | 0.754 | 1.000 | 1.000 | 1.000 | 1.000 | 8.39 | 4.84 |

The feature-hash vector mode did not improve held-out retrieval quality over lexical retrieval. It missed the expected fact in the top five on 3 of 8 answerable cases. Hybrid tied lexical Recall@5 but had lower MRR. One lexical-only project answer failed the gold-citation proxy. The report marks the LLM provider as unconfigured, so it contains no LLM-versus-deterministic measurement. These small corpus results are descriptive, not evidence of general performance. Checked-in snapshots are [development](../../evaluation/reports/dev-baseline.json) and [held-out](../../evaluation/reports/heldout-baseline.json); timing and allocation can vary by machine.

The repository tests cover schema validation and contradiction rejection, retrieval fusion and vector failure fallback, evidence validation and provider failures, abstention, and concurrent HTTP requests. Run:

```bash
go test ./...
go test -race ./...
```

The confidence score is an audit heuristic, not a calibrated probability. This project has not been fine-tuned or deployed in production, and no claim is made that hallucinations are eliminated.
