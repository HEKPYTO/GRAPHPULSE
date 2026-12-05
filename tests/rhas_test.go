package tests

import (
	"math"
	"testing"

	"graphpulse/src/rhas"
)

func TestRHASZeroForIdenticalMaps(t *testing.T) {
	a := map[int]float64{8: 0.1, 10: 0.5, 12: 0.2}
	b := map[int]float64{8: 0.1, 10: 0.5, 12: 0.2}
	if got := rhas.Distance(a, b, 0.1, 0.001); got != 0 {
		t.Fatalf("identical distance = %v, want 0", got)
	}
}

func TestRHASPositiveForShiftedMaps(t *testing.T) {
	a := map[int]float64{10: 0.5, 12: 0.1}
	b := map[int]float64{10: 0.1, 12: 0.5}
	got := rhas.Distance(a, b, 0.1, 0.001)
	if !(got > 0) || math.IsInf(got, 0) {
		t.Fatalf("shifted distance = %v, want finite positive", got)
	}
	if rhas.Distance(b, a, 0.1, 0.001) != got {
		t.Fatalf("distance is not symmetric: %v vs %v", got, rhas.Distance(b, a, 0.1, 0.001))
	}
}

func TestRHASInfiniteWhenNoEpsilonWorks(t *testing.T) {
	a := map[int]float64{10: 0.5}
	b := map[int]float64{20: 0.5}
	if got := rhas.Distance(a, b, 0.1, 0.001); !math.IsInf(got, 1) {
		t.Fatalf("disjoint distance = %v, want +Inf", got)
	}
}
