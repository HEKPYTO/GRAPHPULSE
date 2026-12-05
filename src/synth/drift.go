package synth

import (
	"fmt"
	"math/rand/v2"
	"sort"
)

type Drift struct {
	BA            BA
	DegreeLow     int
	DegreeHigh    int
	WedgePairs    int
	InjectionSeed uint64
}

type driftCandidate struct {
	neighbors []uint64
}

func (d Drift) Generate(emit func(src, dst uint64) error) (uint64, error) {
	if emit == nil {
		return 0, fmt.Errorf("emit function is required")
	}
	if d.WedgePairs < 0 {
		return 0, fmt.Errorf("wedge_pairs=%d: expected non-negative", d.WedgePairs)
	}
	if d.WedgePairs > 0 && (d.DegreeLow <= 0 || d.DegreeHigh < d.DegreeLow) {
		return 0, fmt.Errorf("degree range [%d,%d]: expected positive low and high >= low", d.DegreeLow, d.DegreeHigh)
	}

	adjacency := make(map[uint64]map[uint64]struct{})
	add := func(src, dst uint64) {
		if adjacency[src] == nil {
			adjacency[src] = make(map[uint64]struct{})
		}
		if adjacency[dst] == nil {
			adjacency[dst] = make(map[uint64]struct{})
		}
		adjacency[src][dst] = struct{}{}
		adjacency[dst][src] = struct{}{}
	}

	var sent uint64
	_, err := d.BA.Generate(func(src, dst uint64) error {
		if err := emit(src, dst); err != nil {
			return err
		}
		add(src, dst)
		sent++
		return nil
	})
	if err != nil {
		return sent, err
	}
	if d.WedgePairs == 0 {
		return sent, nil
	}

	candidates := make([]driftCandidate, 0)
	for _, neighbors := range adjacency {
		degree := len(neighbors)
		if degree < d.DegreeLow || degree > d.DegreeHigh || degree < 2 {
			continue
		}
		ids := make([]uint64, 0, degree)
		for id := range neighbors {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		candidates = append(candidates, driftCandidate{neighbors: ids})
	}
	sort.Slice(candidates, func(i, j int) bool {
		a := candidates[i].neighbors
		b := candidates[j].neighbors
		for k := 0; k < len(a) && k < len(b); k++ {
			if a[k] != b[k] {
				return a[k] < b[k]
			}
		}
		return len(a) < len(b)
	})
	if len(candidates) == 0 {
		return sent, fmt.Errorf("no nodes with degree in [%d,%d]", d.DegreeLow, d.DegreeHigh)
	}

	rng := rand.New(rand.NewPCG(d.InjectionSeed, d.InjectionSeed^0x9e3779b97f4a7c15))
	maxAttempts := ^uint64(0)
	if uint64(d.WedgePairs) <= (^uint64(0)-1024)/256 {
		maxAttempts = uint64(d.WedgePairs)*256 + 1024
	}
	var attempts uint64
	injected := 0
	for injected < d.WedgePairs && attempts < maxAttempts {
		attempts++
		neighbors := candidates[rng.IntN(len(candidates))].neighbors
		src := neighbors[rng.IntN(len(neighbors))]
		dst := neighbors[rng.IntN(len(neighbors))]
		if src == dst {
			continue
		}
		_, hasForward := adjacency[src][dst]
		_, hasReverse := adjacency[dst][src]
		if hasForward || hasReverse {
			continue
		}
		add(src, dst)
		if err := emit(src, dst); err != nil {
			return sent, err
		}
		sent++
		injected++
	}
	if injected < d.WedgePairs {
		return sent, fmt.Errorf("injected %d of %d wedge edges", injected, d.WedgePairs)
	}
	return sent, nil
}
