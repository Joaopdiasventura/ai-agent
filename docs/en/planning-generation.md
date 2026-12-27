# Planning and Generation

[Index](./README.md) | [Português](../pt/planning-generation.md) | [Mathematics](./mathematics.md)

`internal/planning` converts reasoning conclusions into finite answer plans. If the conclusion is not supported, the planner emits `PlanStatusAbstain` and an abstention section. Supported conclusions become `PlanStatusReady` with sections such as lead, evidence, details, alternatives, and list.

Plan types mirror conclusion types: direct, overview, capability, experience, technology usage, comparison, and list. Plan items can represent facts, entities, support, comparison winners, alternatives, and technology usage.

`EvidenceSelector.Select` chooses compact, diverse evidence. Its base scoring term is:

$$
S_{\operatorname{baseSelect}}
=
0.62S
+
0.23D
+
0.15I
$$

The complete selection score adds the diversity adjustments implemented in `selectionScore`:

$$
S_{\operatorname{select}}
=
S_{\operatorname{baseSelect}}
+
B_{\operatorname{category}}
+
B_{\operatorname{predicate}}
-
P_{\operatorname{category}}
-
P_{\operatorname{predicate}}
$$

Where $B_{\operatorname{category}}=0.08$ for a new category, $B_{\operatorname{predicate}}=0.08$ for a new predicate, $P_{\operatorname{category}}=0.04$ once that category has already been selected at least twice, and $P_{\operatorname{predicate}}=0.06$ once that predicate has already been selected at least twice.

`internal/generation` verbalizes the plan. It does not retrieve, rank, or reason. `Materialize(plan, source)` loads only planned fact IDs and entity IDs, and validation ensures all planned material exists.

Generation has realizers for each plan type and supports Portuguese and English. Unknown output language falls back to English. `joinSentences` deduplicates full sentences; `joinNatural` deduplicates entity labels and joins with `e` or `and`.

`ConstrainedGenerator` is the provider-neutral wrapper around the deterministic generator. When configured, its provider receives only the question and planned evidence in the answer language. The structured contract contains an answer, language, and non-empty claims, each with supporting fact IDs. Validation requires every ID to be in the selected evidence, each cited fact to contribute distinct claim terms, claim terms to occur in the union of cited evidence, and the complete answer to equal the claim texts joined in order. It also checks the requested language. This deterministic lexical check accepts simple supported paraphrases; it is not semantic entailment and does not guarantee that all unsupported wording is caught. Invalid output, timeout, or provider failure uses the deterministic generator and records a safe fallback code.

Contact facts are marked sensitive. They are omitted from provider evidence unless the query intent is contact. A selected fact's structured `experience_kind` is included with its statement, allowing grounded project/work/academic classification. Provider calls are disabled when optional provider variables are all unset. Partial or malformed explicit configuration stops initialization with an actionable message; credentials and endpoint URLs are not included in errors or request logs. When configured, the selected evidence and question leave the local process. Request diagnostics record mode, provider identity/version, fallback code, duration, and sanitized error code without raw questions or evidence.

For abstention, generation produces an internal explanation for debug. Public `Answer` still returns no response because public gating happens in `agent.executionHasResponse`.
