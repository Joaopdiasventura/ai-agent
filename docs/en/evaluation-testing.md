# Evaluation and Testing

[Index](./README.md) | [Português](../pt/evaluation-testing.md)

`internal/evaluation/data/dev.json` and `test.json` are separate, non-overlapping splits. The expanded candidate corpus has 24 development cases and 18 held-out cases, in Portuguese and English. It covers paraphrases, a typo, compound and underspecified wording, unknown profile attributes, out-of-scope requests, employer/role and timeline questions, technology usage, and professional, personal-project, and academic distinctions. The loader checks unique case IDs, supported language and category labels, answerability versus gold IDs, and that every gold fact exists in the versioned profile.

Use development data while tuning. Run the held-out split once after implementation and development work is frozen:

```bash
go test ./...
go test -race ./...
go vet ./...
go run ./cmd/evaluate -split dev -out evaluation/reports/dev-v2-final.json
# Run once, only after the development changes are complete:
go run ./cmd/evaluate -split test -out evaluation/reports/test-v2-final.json
```

Each split compares lexical-only, vector-only, and hybrid retrieval on the same cases. Hybrid combines lexical, entity, concept, fuzzy, and vector candidates. The deterministic generator runs with each retrieval mode. If provider variables are configured, the benchmark also measures that provider on hybrid cases and records whether it actually generated an answer or fell back. Fake providers test behavior without credentials and are not model evaluation.

Metric definitions:

- `recall_at_5` and `mrr` measure retrieval over answerable cases. MRR uses the first gold fact's rank.
- `answerability_proxy` is a corpus proxy: returned-answer state must match the label, and an answerable response must cite all gold fact IDs. It is not a human semantic judgment.
- `false_answers` counts responses on unanswerable cases. `unnecessary_abstentions` counts abstentions on answerable cases. `abstention_accuracy` is measured on unanswerable cases.
- `grounded_answers` checks that each returned evidence ID has a selected source statement. It checks evidence plumbing, not human semantic entailment.
- `language_accuracy` compares returned language with the case label. Reports group retrieval and answer metrics by category and language.
- Per-case metadata includes retrieved and cited IDs, provider and retrieval fallback codes, and failure labels such as `retrieval_miss_at_5`, `gold_fact_not_cited`, and `language_mismatch`.
- Latency is wall time per case. Allocation is process `TotalAlloc` delta per case, not peak resident memory. Both include the service path measured by the current process and vary by machine.

The existing `evaluation/reports/heldout-baseline.json` is a historical snapshot from the earlier 10-case corpus. It is preserved and is not a measurement of the expanded 18-case candidate split. The v2 reports use new filenames so the historical baseline is not overwritten. Results are descriptive for these small corpora and do not establish general performance.

On the expanded development split, the deterministic hybrid path measured Recall@5 1.000 / MRR 0.844, answerability proxy 1.000, grounding 1.000, abstention accuracy 1.000, and language accuracy 1.000 across 24 cases (18 answerable). Lexical-only measured 0.639 / 0.612; vector-only measured 0.472 / 0.478 and had one unnecessary abstention. The hybrid path had no false answers or unnecessary abstentions in this corpus. Per-category and per-language results, plus latency/allocation, are in [the v2 development report](../../evaluation/reports/dev-v2-final.json). These corpus-labeled values are not human semantic judgments.

The candidate test split was run once after implementation was frozen, with no tuning against its results. On 18 cases (13 answerable), lexical-only measured Recall@5 0.923 / MRR 0.773 / answerability proxy 0.778; vector-only measured 0.769 / 0.738 / 0.833; hybrid measured 0.923 / 0.746 / 0.833. Hybrid grounding and language were 1.000, abstention accuracy was 0.800, with one false answer and no unnecessary abstentions. Hybrid English measured Recall@5 1.000 / MRR 0.806 / proxy 1.000; Portuguese measured 0.857 / 0.695 / 0.667, with one false answer. Category results are recorded in [the final candidate test report](../../evaluation/reports/test-v2-final.json); the project, timeline, and unknown categories contain the hybrid proxy misses. Hybrid latency was 10.07 ms per case and allocation was 5,004,320 bytes per case on this run. The three hybrid case failures were: a GGCompress concurrency answer that omitted its gold fact, a Representa Online role-and-month question that missed the gold facts at rank 5, and an unsupported professional-Python question that received an answer without gold evidence. These results expose remaining answer-selection and abstention gaps. Any future tuning based on this measurement should use a newly authored untouched test split.

The confidence value is a deterministic diagnostic heuristic, not calibrated probability; its numeric score does not set the answer/abstention threshold. This project has not been fine-tuned or deployed in production, and no claim is made that hallucinations are eliminated.
