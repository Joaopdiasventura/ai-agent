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

`ConstrainedGenerator` is the provider-neutral wrapper around the deterministic generator. When configured, its provider receives only the question and planned evidence in the answer language. It must return JSON with an answer, language, and claims containing fact IDs. The validator requires each ID to be among the selected facts, each claim to be present in its cited evidence text, and the complete answer to equal the validated claims. Invalid JSON, unsupported wording, timeout, or provider failure uses the deterministic generator. This strict extractive check is intentionally conservative and may reject natural paraphrases.

Contact facts are marked sensitive. They are omitted from provider evidence unless the query intent is contact. Provider calls are disabled when credentials/model configuration is missing. When configured, the selected evidence and question leave the local process; neither is logged by this app.

For abstention, generation produces an internal explanation for debug. Public `Answer` still returns no response because public gating happens in `agent.executionHasResponse`.
