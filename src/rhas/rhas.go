package rhas

import (
	"math"
	"sort"
)

func Distance(a, b map[int]float64, delta, eta float64) float64 {
	keys := make([]int, 0, len(a)+len(b))
	seen := make(map[int]struct{}, len(a)+len(b))
	for key := range a {
		keys = append(keys, key)
		seen[key] = struct{}{}
	}
	for key := range b {
		if _, ok := seen[key]; !ok {
			keys = append(keys, key)
			seen[key] = struct{}{}
		}
	}
	if len(keys) == 0 {
		return 0
	}
	sort.Ints(keys)

	epsilon := 0.0
	for _, x := range keys {
		low := int(math.Ceil(float64(x) * (1 - delta)))
		high := int(math.Floor(float64(x) * (1 + delta)))
		start := sort.SearchInts(keys, low)
		end := sort.Search(len(keys), func(i int) bool { return keys[i] > high })
		bestA := math.Inf(1)
		bestB := math.Inf(1)
		for i := start; i < end; i++ {
			neighbor := keys[i]
			bestA = math.Min(bestA, requirement(a[x], b[neighbor], eta))
			bestB = math.Min(bestB, requirement(b[x], a[neighbor], eta))
		}
		if math.IsInf(bestA, 1) || math.IsInf(bestB, 1) {
			return math.Inf(1)
		}
		epsilon = math.Max(epsilon, math.Max(bestA, bestB))
	}
	return epsilon
}

func requirement(source, target, eta float64) float64 {
	if source <= 0 {
		if math.Abs(target) <= eta {
			return 0
		}
		return math.Inf(1)
	}
	return math.Max(0, (math.Abs(source-target)-eta)/source)
}
