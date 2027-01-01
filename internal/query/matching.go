package query

import (
	"strings"
	"unicode/utf8"
)

func containsPhrase(
	normalized string,
	phrase string,
) bool {
	if normalized == "" || phrase == "" {
		return false
	}

	if normalized == phrase {
		return true
	}

	for offset := 0; offset <= len(normalized)-len(phrase); {
		index := strings.Index(normalized[offset:], phrase)
		if index < 0 {
			return false
		}
		start := offset + index
		end := start + len(phrase)
		if (start == 0 || normalized[start-1] == ' ') &&
			(end == len(normalized) || normalized[end] == ' ') {
			return true
		}
		offset = start + 1
	}
	return false
}

func runeLength(value string) int {
	return utf8.RuneCountInString(value)
}

func isSingleToken(value string) bool {
	return !strings.ContainsRune(value, ' ')
}

func maximum(left, right float64) float64 {
	return max(left, right)
}
