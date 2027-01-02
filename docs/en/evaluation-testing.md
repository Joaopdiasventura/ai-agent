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

### Human-reviewed quality experiment

The existing development and held-out JSON files do not record reviewer identity, approval time, adjudication, or claim-level judgments. Their labels are useful corpus-derived proxies, but they are not treated as human-reviewed ground truth. The checked-in `evaluation/human-review/reviewed-v1.json` is intentionally empty. `candidates-v1.json` contains 48 bilingual question drafts in 24 paired language groups; its proposed categories are hints for review, and every item has `review_status: draft`, `split: unassigned`, `answerability: unreviewed`, and null relevant fact IDs. None is scored. Use [the review worksheet](../../evaluation/human-review/worksheet-v1.md) and the checked-in JSON Schemas to approve cases without changing Go code.

Run the reviewed development comparison and write a new versioned report:

```bash
go run ./cmd/evaluate-reviewed -split dev
```

Once cases have approved answerability/gold facts, create a local packet with the exact model claims and selected evidence that reviewers need for claim judgments:

```bash
go run ./cmd/evaluate-reviewed -split dev \
  -out /tmp/ai-agent-human-review-run.json \
  -review-packet-out /tmp/ai-agent-human-claim-review-v1.json
```

That packet contains personal answer/evidence text. Keep it local and out of version control. Copy completed judgments into each case's `claim_reviews` array in `reviewed-v1.json`; the evaluator matches the exact claim text and cited fact IDs.

The command compares lexical, local feature-hash vector, and hybrid retrieval on the same approved cases and reports Recall@5, MRR, nDCG@5, answer/abstention correctness, false answers, unnecessary abstentions, gold-fact citation coverage, claim-citation coverage, citation-ID validity, and exact human claim judgments. It reports the grouped pairwise reranker out of fold on development cases and keeps the baseline as the default. The model remains experimental. Per-case outputs contain IDs, booleans, and claim fingerprints; raw answer text is not written into the report. Category and language summaries are emitted when approved cases support them. The JSON report records Go version, OS/architecture, `GOMAXPROCS`, and default embedding/generation configuration.

To train the optional artifact from reviewed development cases only, write it outside the repository:

```bash
go run ./cmd/evaluate-reviewed -split dev \
  -artifact /tmp/ai-agent-human-reranker-v1.json
```

After the system and thresholds are frozen, a final human-held-out check can train on approved development groups and evaluate approved held-out groups once:

```bash
go run ./cmd/evaluate-reviewed -split heldout \
  -out evaluation/reports/human-review-v1-heldout.json
```

The optional provider-backed embedding comparison is off by default. To authorize sending non-sensitive profile statements during index construction and reviewed question text during requests to an already configured embedding provider, add `--authorize-external-embedding`. The command reports “not run” if the flag or provider configuration is absent; credentials are never printed. The default comparison uses the local feature-hash baseline and makes no provider calls.

The success criterion is fixed before collecting reviewed results: the primary metric is human-reviewed claim entailment rate. Every produced claim and every recorded judgment in paired groups must match before the comparison can pass. A candidate must have a positive paired 95% group-bootstrap interval (2,000 deterministic resamples, seed 1), at least five groups with matched claim reviews for both variants, and no increase greater than 5 percentage points in false-answer rate or the combined contradicted/unsupported-claim rate. Reports include group wins, regressions, ties, and category/language breakdowns. A smaller sample is labeled inconclusive; the interval is descriptive and is not called statistically significant. Citation provenance is reported separately and does not establish semantic entailment.

The current generated report is [human-review-v1 development](../../evaluation/reports/human-review-v1-dev.json): **incomplete**, zero approved cases, 48 unreviewed drafts excluded from scoring, and no improvement demonstrated. No semantic provider was queried. This means the human-quality comparison and learned-reranker generalization experiment are still awaiting review; no change to default answer behavior or claim of quality improvement is justified.

For a current-checkout baseline check, the local deterministic `cmd/evaluate -split dev` run on 2027-01-01 matched the checked-in v3 report exactly: 24 cases / 18 answerable; lexical R@5/MRR/nDCG@5 `0.639/0.612/0.588`, local feature-hash vector `0.472/0.478/0.423`, and hybrid `1.000/0.844/0.877`. False answers were 0 for all three; vector had one unnecessary abstention and lexical/hybrid had 0. Environment: Go 1.27.3, Linux/amd64, `GOMAXPROCS=12` (Go default, no override), local 256-dimensional feature hashing, no generation or embedding provider. These remain corpus-label proxies and are not a human baseline-versus-candidate result.

### Future human-reviewed examples

The existing `dev.json` and `test.json` remain unchanged. Human judgments belong in the separate `human-review-v1` file. Do not copy a draft into it until a reviewer has checked answerability, all relevant profile fact IDs, and the judgments for each factual claim. Keep every paraphrase group in one split and one validation fold.

| Field | Type | Review rule |
| --- | --- | --- |
| `schema_version` | fixed string `human-review-v1` | Required version marker. |
| `case_id`, `group_id`, `question`, `language`, `category`, `split` | string values | Preserve exact wording; group paraphrases and keep the whole group in `dev` or `heldout`. |
| `answerability` | `answerable` or `abstain` | A human decides whether the profile supports an answer. |
| `relevant_fact_ids` | array of profile fact IDs | Include every fact needed for the reviewed answer; use an empty array for an unsupported question. |
| `claim_reviews` | array of objects with `system_variant`, `claim_text`, `fact_ids`, `judgment`, and `reviewer_id` | `judgment` is one of `entailed`, `partial`, `contradicted`, or `unsupported`, assigned against the cited evidence. |
| `review_status`, `reviewer_id`, `reviewed_at`, `adjudicated` | approval, reviewer, RFC3339 time, boolean | The loader scores only approved, adjudicated records with provenance fields. |

Keep human-reviewed records separate from the corpus-derived proxy reports until a real reviewed set exists. No semantic-review metric is currently reported.

### Development-only learned reranker

`cmd/reranker` builds pairwise examples only when a manually labeled relevant candidate and a non-relevant candidate coexist in the same development question's baseline candidate list. It uses four deterministic folds grouped by case ID, so candidates from one question cannot cross between training and validation. Each fold reports baseline and learned Recall@5, MRR, nDCG@5, and per-question wins, regressions, and ties. The final artifact is trained on all development cases only after the out-of-fold comparison. The artifact includes its schema, ordered features, finite weights, training-data fingerprint, and SHA-256 checksum. The normal service does not load it; the existing ranker remains the default and fallback.

`cmd/reranker` uses case IDs because its corpus files have no reviewed paraphrase-family labels. `cmd/evaluate-reviewed` instead uses `group_id` from approved records and rejects groups that cross development and held-out. Cross-validation on a small reviewed set remains exploratory and does not establish generalization.

A fresh corpus-label-only development reranker check used 24 cases, 24 case-ID groups, four folds, and 918 training pairs:

```bash
go run ./cmd/reranker -folds=4 \
  -artifact=/tmp/ai-agent-reranker-v1.json \
  > /tmp/ai-agent-reranker-report.json
```

Baseline out-of-fold Recall@5 / MRR / nDCG@5 was `1.000/0.844/0.877`; learned was `0.917/0.836/0.842`, with 2 wins, 3 regressions, and 13 ties by answerable case. These existing development labels have no verified human-review provenance, so this is not a human-quality comparison and does not meet the review-set success criterion. The learned reranker remains optional and is not in the default path.

The existing `evaluation/reports/heldout-baseline.json` is a historical snapshot from the earlier 10-case corpus. It is preserved and is not a measurement of the expanded 18-case candidate split. The v2 reports use new filenames so the historical baseline is not overwritten. The v2 `answerability_proxy` combined answer/abstention agreement with complete gold-fact citation; v3 separates these as answerability and `gold_fact_citation_coverage`. Results are descriptive for these small corpora and do not establish general performance.

On the expanded development split, the deterministic hybrid path measured Recall@5 1.000 / MRR 0.844, answerability proxy 1.000, grounding 1.000, abstention accuracy 1.000, and language accuracy 1.000 across 24 cases (18 answerable). Lexical-only measured 0.639 / 0.612; vector-only measured 0.472 / 0.478 and had one unnecessary abstention. The hybrid path had no false answers or unnecessary abstentions in this corpus. Per-category and per-language results, plus latency/allocation, are in [the v2 development report](../../evaluation/reports/dev-v2-final.json). These corpus-labeled values are not human semantic judgments.

The candidate test split was run once after implementation was frozen, with no tuning against its results. On 18 cases (13 answerable), lexical-only measured Recall@5 0.923 / MRR 0.773 / answerability proxy 0.778; vector-only measured 0.769 / 0.738 / 0.833; hybrid measured 0.923 / 0.746 / 0.833. Hybrid grounding and language were 1.000, abstention accuracy was 0.800, with one false answer and no unnecessary abstentions. Hybrid English measured Recall@5 1.000 / MRR 0.806 / proxy 1.000; Portuguese measured 0.857 / 0.695 / 0.667, with one false answer. Category results are recorded in [the final candidate test report](../../evaluation/reports/test-v2-final.json); the project, timeline, and unknown categories contain the hybrid proxy misses. Hybrid latency was 10.07 ms per case and allocation was 5,004,320 bytes per case on this run. The three hybrid case failures were: a GGCompress concurrency answer that omitted its gold fact, a Representa Online role-and-month question that missed the gold facts at rank 5, and an unsupported professional-Python question that received an answer without gold evidence. These results expose remaining answer-selection and abstention gaps. Any future tuning based on this measurement should use a newly authored untouched test split.

### Current v3 reports

After the claim-validation and benchmark changes were frozen, the development split was run again. A final review then tightened the missing-claim guard; the held-out report was regenerated after that guard so it matches the final code. The earlier held-out run was not used for tuning, and no threshold or behavior change was made from either held-out result. Questions, labels, and expected IDs were not changed. Machine-readable reports are [v3 development](../../evaluation/reports/dev-v3-final.json) and [v3 held-out](../../evaluation/reports/test-v3-final.json).

On development (24 cases, 18 answerable), lexical / vector feature-hash / hybrid Recall@5 was `0.639 / 0.472 / 1.000`, MRR was `0.612 / 0.478 / 0.844`, and nDCG@5 was `0.588 / 0.423 / 0.877`. Hybrid answerability proxy and gold-fact citation coverage were both `1.000`. All 18 returned claims had valid selected-evidence citations, citation validity was `1.000`, and unsupported answers were `0`. Hybrid English had 11 cases (8 answerable), Recall@5 `1.000`, MRR `0.838`; Portuguese had 13 cases (10 answerable), Recall@5 `1.000`, MRR `0.850`.

On the final held-out check (18 cases, 13 answerable), lexical / vector / hybrid Recall@5 was `0.923 / 0.769 / 0.923`, MRR `0.773 / 0.738 / 0.746`, and nDCG@5 `0.804 / 0.731 / 0.781`. Hybrid answerability proxy was `0.944`, gold-fact citation coverage `0.846`, claim citation coverage and citation validity were both `1.000`, and unsupported answers were `0`; there was one false answer and no unnecessary abstentions. These label and citation checks still do not measure semantic entailment. The held-out metrics were not used to tune the reranker or answer behavior.

The confidence value is a deterministic diagnostic heuristic, not calibrated probability; its numeric score does not set the answer/abstention threshold. This project has not been fine-tuned or deployed in production, and no claim is made that hallucinations are eliminated.
