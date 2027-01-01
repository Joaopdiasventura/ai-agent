package language

// PreparedFuzzy holds the normalized runes and character n-grams for a text
// that will be compared against multiple values.
type PreparedFuzzy struct {
	runes   []rune
	grams   []string
	gramSet map[string]struct{}
}

// PrepareFuzzy normalizes value and prepares the data used by fuzzy matching.
func PrepareFuzzy(value string) PreparedFuzzy {
	normalized := Normalize(value)
	grams := characterNGramsNormalized(normalized, 3, 4)
	gramSet := make(map[string]struct{}, len(grams))
	for _, gram := range grams {
		gramSet[gram] = struct{}{}
	}
	return PreparedFuzzy{
		runes:   []rune(normalized),
		grams:   grams,
		gramSet: gramSet,
	}
}

// Similarity returns the same edit and character n-gram score as
// FuzzySimilarity, reusing the prepared values on both sides.
func (left PreparedFuzzy) Similarity(right PreparedFuzzy) float64 {
	ngram := preparedNGramSimilarity(left, right)
	edit := editSimilarity(left.runes, right.runes)
	if edit > ngram {
		return edit
	}
	return ngram
}

func EditSimilarity(left, right string) float64 {
	return editSimilarity([]rune(Normalize(left)), []rune(Normalize(right)))
}

func editSimilarity(leftRunes, rightRunes []rune) float64 {
	if len(leftRunes) == 0 && len(rightRunes) == 0 {
		return 1
	}

	if len(leftRunes) == 0 || len(rightRunes) == 0 {
		return 0
	}

	distance := levenshteinDistance(
		leftRunes,
		rightRunes,
	)

	maxLength := len(leftRunes)

	if len(rightRunes) > maxLength {
		maxLength = len(rightRunes)
	}

	return 1 - float64(distance)/float64(maxLength)

}

func FuzzySimilarity(left string, right string) float64 {
	return PrepareFuzzy(left).Similarity(PrepareFuzzy(right))
}

func preparedNGramSimilarity(left, right PreparedFuzzy) float64 {
	if len(left.grams) == 0 || len(right.grams) == 0 {
		return 0
	}

	intersection := 0
	for _, gram := range left.grams {
		if _, exists := right.gramSet[gram]; exists {
			intersection++
		}
	}

	union := len(left.grams) + len(right.grams) - intersection
	if union == 0 {
		return 0
	}
	return float64(intersection) / float64(union)
}

func levenshteinDistance(
	left []rune,
	right []rune,
) int {
	if len(left) == 0 {
		return len(right)
	}

	if len(right) == 0 {
		return len(left)
	}

	width := len(right) + 1
	var inlineRows [128]int
	var rows []int
	if width <= len(inlineRows)/2 {
		rows = inlineRows[:width*2]
	} else {
		rows = make([]int, width*2)
	}
	previous := rows[:width]
	current := rows[width:]

	for index := range previous {
		previous[index] = index
	}

	for leftIndex := 1; leftIndex <= len(left); leftIndex++ {
		current[0] = leftIndex

		for rightIndex := 1; rightIndex <= len(right); rightIndex++ {
			cost := 0

			if left[leftIndex-1] != right[rightIndex-1] {
				cost = 1
			}

			deletion :=
				previous[rightIndex] + 1

			insertion :=
				current[rightIndex-1] + 1

			substitution :=
				previous[rightIndex-1] + cost

			current[rightIndex] = min(
				deletion,
				insertion,
				substitution,
			)
		}

		previous, current =
			current, previous
	}

	return previous[len(right)]
}
