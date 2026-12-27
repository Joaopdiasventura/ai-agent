# Domain and Knowledge

[Index](./README.md) | [Português](../pt/domain-knowledge.md)

`internal/domain` defines shared contracts: `Entity`, `Fact`, `Query`, matches, relations, fact categories, intents, query targets, periods, temporal scopes, localized text, and evidence signals.

An `Entity` has an ID, type, localized name, and aliases. Entity types are semantically important: human languages use `EntityTypeLanguage`, while technologies use `EntityTypeTechnology`. This separation prevents Portuguese and English from being treated as Java, Go, JavaScript, or TypeScript.

A `Fact` is the evidence atom. It has subject, predicate, object, category, concepts, context, localized statement, optional period, importance, and source. Validation checks IDs, object shape, current period consistency, localized statements, and importance range.

`internal/knowledge/data/profile.json` is the versioned source of truth, embedded at build time and loaded through `knowledge.New()`. Schema version, stable entity/fact IDs, references, English and Portuguese variants, provenance source IDs, fact categories, experience kinds, and overlapping role/location contradictions are validated before service construction. Professional roles, personal projects, and academic records are distinguished. Facts are not synthesized from adjacent records. Skill facts are explicit, not generated for every technology.

Periods store only a year and month. The résumé records João's uFind end month and ColmeIA start month as September 2026, so the data preserves both source dates but cannot state which day the transition occurred. Same-context role records that share only a boundary month are accepted as ambiguous; longer overlaps in one context are rejected. Roles in different contexts may coexist, such as volunteer mentoring alongside an internship.

Contact facts have a `sensitive` marker. They can be used for a direct contact question, but are excluded from optional LLM evidence for other intents. The app does not log raw question or evidence content.

The key knowledge invariant is absence-aware behavior. If there is no fact about age, birth date, salary, height, marital status, favorite food, favorite game, or explicit preference, the agent should abstain instead of answering with unrelated João facts.
