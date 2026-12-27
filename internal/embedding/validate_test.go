package embedding

import (
	"math"
	"testing"
)

func TestValidateVectorRejectsInvalidValues(t *testing.T) {
	tests := []struct {
		name      string
		vector    []float64
		dimension int
	}{
		{name: "empty"},
		{name: "zero", vector: []float64{0, 0}},
		{name: "dimension mismatch", vector: []float64{1, 2}, dimension: 3},
		{name: "nan", vector: []float64{1, math.NaN()}},
		{name: "positive infinity", vector: []float64{1, math.Inf(1)}},
		{name: "negative infinity", vector: []float64{math.Inf(-1)}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := ValidateVector(test.vector, test.dimension); err == nil {
				t.Fatal("expected invalid vector to be rejected")
			}
		})
	}
}

func TestValidateVectorsRequiresConsistentDimensions(t *testing.T) {
	if _, err := ValidateVectors([][]float64{{1, 2}, {1, 2, 3}}, 0); err == nil {
		t.Fatal("expected inconsistent dimensions to be rejected")
	}
	if _, err := ValidateVectors(nil, 0); err == nil {
		t.Fatal("expected empty batch to be rejected")
	}
	if dimension, err := ValidateVectors([][]float64{{1, 2}, {3, 4}}, 2); err != nil || dimension != 2 {
		t.Fatalf("valid batch got dimension=%d err=%v", dimension, err)
	}
}
