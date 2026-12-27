# Indexing and Retrieval

[Index](./README.md) | [Português](../pt/index-retrieval.md) | [Mathematics](./mathematics.md)

`internal/index` builds one Portuguese and one English document per fact. Documents have weighted fields: `statement`, `subject`, `object`, `concept`, `context`, `predicate`, and `category`. The index stores postings, document frequencies, vocabulary, n-gram term maps, average document lengths, average field lengths, and structural indexes by subject, entity, concept, category, and context.

`retrieval.HybridRetriever.Search` runs lexical, entity, concept, fuzzy, and vector retrievers independently. Returning separate rankings preserves source evidence for fusion and evaluation. The vector index embeds the Portuguese and English statements once during service initialization. `ModeLexical`, `ModeVector`, and `ModeHybrid` let the benchmark compare those paths on identical cases.

The default `feature-hash-token-v1` embedder hashes local tokens and bigrams into normalized vectors. It is a small, deterministic feature baseline rather than a pretrained semantic model. It makes no network calls. `Embedder` is the model boundary; an optional OpenAI-compatible batch embedder can be configured with `AI_AGENT_EMBEDDING_API_KEY`, `AI_AGENT_EMBEDDING_MODEL`, and optional `AI_AGENT_EMBEDDING_ENDPOINT`. Vectors must be non-empty, finite, non-zero, and dimensionally consistent. Retrieval computes true cosine similarity, so providers do not have to return normalized vectors. External index construction and query embedding have bounded timeouts. Contact facts are excluded from the vector index. An inference error during search omits vector candidates while hybrid retrieval retains its lexical, entity, concept, and fuzzy rankings. If external index construction fails, service startup explicitly rebuilds it with the local baseline and records a fallback code; malformed explicit configuration remains an initialization error. The current local index is versioned as `profile-v1/feature-hash-token-v1`.

The held-out evaluation did not show a retrieval improvement from vector-only over lexical-only. See [evaluation results](./evaluation-testing.md) before making any quality claim. Local hashing has no model hosting cost. An external embedder sends query text and non-sensitive indexed profile statements off host and adds provider latency and billing; the benchmark records external embedding use and does not estimate its cost.

Lexical retrieval uses BM25F. The core term contribution is:

$$
S_{\operatorname{BM25F}}(t,d)
=
w_t\cdot\operatorname{IDF}(t)\cdot
\frac{\operatorname{wf}(t,d)(k_1+1)}{\operatorname{wf}(t,d)+k_1}
$$

Numeric terms get weight $1.35$, terms of length at most two get $1.15$, and other terms get $1.0$. Field weights are strongest for subject, concept, object, and context.

Entity retrieval uses explicit query entities and structural entity indexes. Person entities are intentionally weak with weight $0.25$, while projects and technologies are strong. This is one of the safeguards against a query containing João retrieving arbitrary facts about João.

Concept retrieval uses query concepts and structural concept indexes. Direct concept matches are stronger than expanded concepts. Fact importance is blended into the score.

Fuzzy retrieval is separate from entity fuzzy extraction. It considers only query terms of length at least four with no exact postings, gets candidate terms from character n-grams, applies length-sensitive thresholds, and scores with similarity, IDF, field weight, and frequency.
