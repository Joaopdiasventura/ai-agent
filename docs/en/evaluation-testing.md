# Evaluation and Testing

[Index](./README.md) | [Português](../pt/evaluation-testing.md)

`internal/evaluation/data/dev.json` and `test.json` are separate, non-overlapping splits. The expanded candidate corpus has 24 development cases and 18 held-out cases, in Portuguese and English. It covers paraphrases, a typo, compound and underspecified wording, unknown profile attributes, out-of-scope requests, employer/role and timeline questions, technology usage, and professional, personal-project, and academic distinctions. The loader checks unique case IDs, supported language and category labels, answerability versus gold IDs, and that every gold fact exists in the versioned profile.

Use development data while tuning. Run the held-out split once after implementation and development work is frozen:

```bash
go test ./...
go test -race ./...
go vet ./...
go run ./cmd/evaluate -split dev -out /tmp/ai-agent-dev.json
# Optional pairwise reranker experiment. The command loads dev.json only and
# writes its model artifact outside the repository by default.
go run ./cmd/reranker -folds=4 -artifact=/tmp/ai-agent-reranker-v1.json > /tmp/ai-agent-reranker-report.json
# Run once, only after the development changes are complete:
go run ./cmd/evaluate -split test -out /tmp/ai-agent-heldout-final.json
```

Each split compares lexical-only, vector-only, and hybrid retrieval on the same cases. Hybrid combines lexical, entity, concept, fuzzy, and vector candidates. The deterministic generator runs with each retrieval mode. If provider variables are configured, the benchmark also measures that provider on hybrid cases and records whether it actually generated an answer or fell back. Fake providers test behavior without credentials and are not model evaluation.

Metric definitions:

- `recall_at_5` and `mrr` measure retrieval over answerable cases. MRR uses the first gold fact's rank.
- `ndcg_at_5` discounts relevant facts lower in the ranked list. `gold_fact_citation_coverage` measures the fraction of manually labeled relevant fact IDs returned in answer citations for answerable cases.
- `answerability_proxy` compares only the returned answered/abstained decision with the existing label. `false_answers` and `unnecessary_abstentions` expose the two error directions separately. These are corpus-label proxies, not human semantic answer-quality judgments.
- `abstention_accuracy` is measured only on unanswerable cases.
- `claim_citation_coverage` is the fraction of structured factual claims with at least one valid citation. `citation_validity` is the fraction of citation references that identify known facts present in both the selected plan and returned evidence. `unsupported_answers` counts answers with missing claims or a failed provenance check. `grounded_answers` requires claim citation coverage and selected evidence plumbing. None of these establishes semantic entailment.
- `rejected_provider_outputs` counts provider outputs rejected by structural, language, or lexical evidence checks before the deterministic fallback. It is not a count of hallucinations.
- `language_accuracy` compares returned language with the case label. Reports group retrieval and answer metrics by category and language.
- Per-case metadata includes retrieved and cited IDs, provider and retrieval fallback codes, and failure labels such as `retrieval_miss_at_5`, `gold_fact_not_cited`, and `language_mismatch`.
- Latency is wall time per case. Allocation is process `TotalAlloc` delta per case, not peak resident memory. Both include the service path measured by the current process and vary by machine.

The current generator returns structured `{text, fact_ids}` claims. Provider claims are checked for language, claim-to-evidence lexical support, selected-ID membership, and answer/claim consistency. The deterministic generator represents its concise answer as one composite claim with the IDs used to realize it. This verifier checks provenance and conservative lexical support; it does not prove entailment or resolve semantic contradiction.

### Future human-reviewed examples

The existing `dev.json` and `test.json` remain unchanged. Future human judgments belong in a separate, manually reviewed file using the following `human-review-v1` object shape. Do not add an entry until a reviewer has checked the answerability label, all relevant profile fact IDs, and each claim judgment. The fields describe the format only; this document adds no examples.

| Field | Type | Review rule |
| --- | --- | --- |
| `schema_version` | fixed string `human-review-v1` | Required version marker. |
| `case_id`, `question`, `language`, `category` | string values | Preserve the exact reviewed question and record its language/category. |
| `answerability` | `answerable` or `abstain` | A human decides whether the profile supports an answer. |
| `relevant_fact_ids` | array of profile fact IDs | Include every fact needed for the reviewed answer; use an empty array for an unsupported question. |
| `claim_reviews` | array of objects with `claim_text`, `evidence_fact_ids`, and `judgment` | `judgment` is one of `entailed`, `partial`, `contradicted`, or `unsupported`, assigned by a reviewer. |
| `reviewer_id`, `adjudicated` | string and boolean | Identify the reviewer and whether disagreements were resolved. |

Keep human-reviewed records separate from the corpus-derived proxy reports until a real reviewed set exists. No semantic-review metric is currently reported.

### Development-only learned reranker

`cmd/reranker` builds pairwise examples only when a manually labeled relevant candidate and a non-relevant candidate coexist in the same development question's baseline candidate list. It uses four deterministic folds grouped by case ID, so candidates from one question cannot cross between training and validation. Each fold reports baseline and learned Recall@5, MRR, nDCG@5, and per-question wins, regressions, and ties. The final artifact is trained on all development cases only after the out-of-fold comparison. The artifact includes its schema, ordered features, finite weights, training-data fingerprint, and SHA-256 checksum. The normal service does not load it; the existing ranker remains the default and fallback.

Case IDs are the available grouping labels. There are no manually reviewed paraphrase-family IDs, so semantically related questions could still land in different folds. Cross-validation on 24 development cases is exploratory and does not establish generalization.

The existing `evaluation/reports/heldout-baseline.json` is a historical snapshot from the earlier 10-case corpus. It is preserved and is not a measurement of the expanded 18-case candidate split. The v2 reports use new filenames so the historical baseline is not overwritten. The v2 `answerability_proxy` combined answer/abstention agreement with complete gold-fact citation; v3 separates these as answerability and `gold_fact_citation_coverage`. Results are descriptive for these small corpora and do not establish general performance.

On the expanded development split, the deterministic hybrid path measured Recall@5 1.000 / MRR 0.844, answerability proxy 1.000, grounding 1.000, abstention accuracy 1.000, and language accuracy 1.000 across 24 cases (18 answerable). Lexical-only measured 0.639 / 0.612; vector-only measured 0.472 / 0.478 and had one unnecessary abstention. The hybrid path had no false answers or unnecessary abstentions in this corpus. Per-category and per-language results, plus latency/allocation, are in [the v2 development report](../../evaluation/reports/dev-v2-final.json). These corpus-labeled values are not human semantic judgments.

The candidate test split was run once after implementation was frozen, with no tuning against its results. On 18 cases (13 answerable), lexical-only measured Recall@5 0.923 / MRR 0.773 / answerability proxy 0.778; vector-only measured 0.769 / 0.738 / 0.833; hybrid measured 0.923 / 0.746 / 0.833. Hybrid grounding and language were 1.000, abstention accuracy was 0.800, with one false answer and no unnecessary abstentions. Hybrid English measured Recall@5 1.000 / MRR 0.806 / proxy 1.000; Portuguese measured 0.857 / 0.695 / 0.667, with one false answer. Category results are recorded in [the final candidate test report](../../evaluation/reports/test-v2-final.json); the project, timeline, and unknown categories contain the hybrid proxy misses. Hybrid latency was 10.07 ms per case and allocation was 5,004,320 bytes per case on this run. The three hybrid case failures were: a GGCompress concurrency answer that omitted its gold fact, a Representa Online role-and-month question that missed the gold facts at rank 5, and an unsupported professional-Python question that received an answer without gold evidence. These results expose remaining answer-selection and abstention gaps. Any future tuning based on this measurement should use a newly authored untouched test split.

### Current v3 reports

After the claim-validation and benchmark changes were frozen, the development split was run again. A final review then tightened the missing-claim guard; the held-out report was regenerated after that guard so it matches the final code. The earlier held-out run was not used for tuning, and no threshold or behavior change was made from either held-out result. Questions, labels, and expected IDs were not changed. Machine-readable reports are [v3 development](../../evaluation/reports/dev-v3-final.json) and [v3 held-out](../../evaluation/reports/test-v3-final.json).

On development (24 cases, 18 answerable), lexical / vector feature-hash / hybrid Recall@5 was `0.639 / 0.472 / 1.000`, MRR was `0.612 / 0.478 / 0.844`, and nDCG@5 was `0.588 / 0.423 / 0.877`. Hybrid answerability proxy and gold-fact citation coverage were both `1.000`. All 18 returned claims had valid selected-evidence citations, citation validity was `1.000`, and unsupported answers were `0`. Hybrid English had 11 cases (8 answerable), Recall@5 `1.000`, MRR `0.838`; Portuguese had 13 cases (10 answerable), Recall@5 `1.000`, MRR `0.850`.

On the final held-out check (18 cases, 13 answerable), lexical / vector / hybrid Recall@5 was `0.923 / 0.769 / 0.923`, MRR `0.773 / 0.738 / 0.746`, and nDCG@5 `0.804 / 0.731 / 0.781`. Hybrid answerability proxy was `0.944`, gold-fact citation coverage `0.846`, claim citation coverage and citation validity were both `1.000`, and unsupported answers were `0`; there was one false answer and no unnecessary abstentions. These label and citation checks still do not measure semantic entailment. The held-out metrics were not used to tune the reranker or answer behavior.

The confidence value is a deterministic diagnostic heuristic, not calibrated probability; its numeric score does not set the answer/abstention threshold. This project has not been fine-tuned or deployed in production, and no claim is made that hallucinations are eliminated.
