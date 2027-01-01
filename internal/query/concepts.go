package query

import (
	"sort"

	"ai-agent/internal/domain"
	"ai-agent/internal/language"
	"ai-agent/internal/ontology"
)

type ConceptExtractor struct {
	aliases map[domain.Language][]preparedConceptAlias
}

type preparedConceptAlias struct {
	alias      ontology.Alias
	fuzzy      language.PreparedFuzzy
	runeLength int
	singleWord bool
	tokenCount int
}

func NewConceptExtractor(
	currentOntology *ontology.Ontology,
) *ConceptExtractor {
	aliases := make(map[domain.Language][]preparedConceptAlias, 3)
	for _, targetLanguage := range []domain.Language{
		domain.LanguagePortuguese,
		domain.LanguageEnglish,
		domain.LanguageUnknown,
	} {
		values := currentOntology.Aliases(targetLanguage)
		prepared := make([]preparedConceptAlias, 0, len(values))
		for _, alias := range values {
			prepared = append(prepared, preparedConceptAlias{
				alias:      alias,
				fuzzy:      language.PrepareFuzzy(alias.Normalized),
				runeLength: runeLength(alias.Normalized),
				singleWord: isSingleToken(alias.Normalized),
				tokenCount: len(language.TokenizeNormalized(alias.Normalized)),
			})
		}
		aliases[targetLanguage] = prepared
	}
	return &ConceptExtractor{
		aliases: aliases,
	}
}

func (c *ConceptExtractor) Extract(
	normalized string,
	terms []string,
	targetLanguage domain.Language,
) []domain.ConceptMatch {
	matches := make(
		map[domain.ConceptID]domain.ConceptMatch,
	)

	aliases := c.aliases[targetLanguage]

	for _, preparedAlias := range aliases {
		alias := preparedAlias.alias
		if !containsPhrase(
			normalized,
			alias.Normalized,
		) {
			continue
		}

		score := alias.Weight

		if preparedAlias.tokenCount > 1 {
			score = maximum(
				score,
				0.98,
			)
		}

		updateConceptMatch(
			matches,
			domain.ConceptMatch{
				ConceptID:   alias.ConceptID,
				Score:       score,
				MatchedText: alias.Normalized,
			},
		)
	}

	for _, term := range terms {
		termLength := runeLength(term)
		if termLength < 5 {
			continue
		}
		preparedTerm := language.PrepareFuzzy(term)

		for _, preparedAlias := range aliases {
			alias := preparedAlias.alias
			if !preparedAlias.singleWord {
				continue
			}

			if preparedAlias.runeLength < 5 {
				continue
			}

			if term == alias.Normalized {
				continue
			}

			similarity := preparedTerm.Similarity(preparedAlias.fuzzy)

			if similarity <
				conceptFuzzyThreshold(
					term,
					alias.Normalized,
				) {
				continue
			}

			score :=
				similarity *
					alias.Weight *
					0.82

			updateConceptMatch(
				matches,
				domain.ConceptMatch{
					ConceptID:   alias.ConceptID,
					Score:       score,
					MatchedText: term,
				},
			)
		}
	}

	return sortedConceptMatches(
		matches,
	)
}

func updateConceptMatch(
	values map[domain.ConceptID]domain.ConceptMatch,
	candidate domain.ConceptMatch,
) {
	existing, found := values[candidate.ConceptID]

	if found && existing.Score >= candidate.Score {
		return
	}

	values[candidate.ConceptID] = candidate
}

func sortedConceptMatches(
	values map[domain.ConceptID]domain.ConceptMatch,
) []domain.ConceptMatch {
	result := make(
		[]domain.ConceptMatch,
		0,
		len(values),
	)

	for _, match := range values {
		result = append(result, match)
	}

	sort.Slice(
		result,
		func(i int, j int) bool {
			if result[i].Score != result[j].Score {
				return result[i].Score >
					result[j].Score
			}

			return result[i].ConceptID <
				result[j].ConceptID
		},
	)

	return result
}

func conceptFuzzyThreshold(
	left string,
	right string,
) float64 {
	shortest := runeLength(left)

	if value := runeLength(right); value < shortest {
		shortest = value
	}

	switch {
	case shortest >= 10:
		return 0.78
	case shortest >= 8:
		return 0.80
	case shortest >= 6:
		return 0.84
	default:
		return 0.9
	}
}
