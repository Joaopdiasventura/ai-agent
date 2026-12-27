package embedding

import (
	"fmt"
	"math"
)

// ValidateVector checks that an embedding is non-empty, finite, non-zero, and
// has the expected dimension when one is known.
func ValidateVector(vector []float64, expectedDimension int) error {
	if len(vector) == 0 {
		return fmt.Errorf("embedding vector is empty")
	}
	if expectedDimension > 0 && len(vector) != expectedDimension {
		return fmt.Errorf("embedding vector dimension %d does not match expected dimension %d", len(vector), expectedDimension)
	}
	nonZero := false
	for i, value := range vector {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return fmt.Errorf("embedding vector value %d is not finite", i)
		}
		if value != 0 {
			nonZero = true
		}
	}
	if !nonZero {
		return fmt.Errorf("embedding vector has zero magnitude")
	}
	return nil
}

// ValidateVectors checks a batch and returns its common dimension.
func ValidateVectors(vectors [][]float64, expectedDimension int) (int, error) {
	if len(vectors) == 0 {
		return 0, fmt.Errorf("embedding batch is empty")
	}
	dimension := expectedDimension
	for i, vector := range vectors {
		if dimension == 0 {
			dimension = len(vector)
		}
		if err := ValidateVector(vector, dimension); err != nil {
			return 0, fmt.Errorf("embedding vector %d: %w", i, err)
		}
	}
	return dimension, nil
}
