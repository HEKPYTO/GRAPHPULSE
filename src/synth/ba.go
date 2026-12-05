package synth

import (
	"fmt"
	"math/rand/v2"
)

type BA struct {
	Nodes  int
	Edges  int
	Attach int
	Seed   uint64
}

func (b BA) Generate(emit func(src, dst uint64) error) (uint64, error) {
	if emit == nil {
		return 0, fmt.Errorf("emit function is required")
	}
	if b.Nodes <= 0 || b.Edges <= 0 || b.Attach <= 0 {
		return 0, nil
	}

	rng := rand.New(rand.NewPCG(b.Seed, b.Seed^0x9e3779b97f4a7c15))
	tree := make([]uint64, b.Nodes+2)
	add := func(id uint64) {
		for i := id; i < uint64(len(tree)); i += i & -i {
			tree[i]++
		}
	}
	find := func(target uint64) uint64 {
		index := 0
		bit := uint64(1)
		for bit<<1 < uint64(len(tree)) {
			bit <<= 1
		}
		for bit > 0 {
			next := index + int(bit)
			if next < len(tree) && tree[next] <= target {
				index = next
				target -= tree[next]
			}
			bit >>= 1
		}
		return uint64(index + 1)
	}

	var sent uint64
	capEdges := uint64(b.Edges)
	emitEdge := func(src, dst uint64) error {
		if sent == capEdges {
			return nil
		}
		sent++
		return emit(src, dst)
	}

	clique := b.Attach + 1
	if clique > b.Nodes {
		clique = b.Nodes
	}
	total := uint64(0)
	for i := 1; i <= clique; i++ {
		for j := i + 1; j <= clique; j++ {
			if err := emitEdge(uint64(i), uint64(j)); err != nil {
				return sent, err
			}
			if sent == capEdges {
				return sent, nil
			}
			add(uint64(i))
			add(uint64(j))
			total += 2
		}
	}

	chosen := make([]uint64, 0, b.Attach)
	for id := clique + 1; id <= b.Nodes; id++ {
		chosen = chosen[:0]
		for range b.Attach {
			for {
				neighbor := find(rng.Uint64N(total))
				duplicate := false
				for _, previous := range chosen {
					if previous == neighbor {
						duplicate = true
						break
					}
				}
				if duplicate {
					continue
				}
				chosen = append(chosen, neighbor)
				add(neighbor)
				total++
				break
			}
			if err := emitEdge(uint64(id), chosen[len(chosen)-1]); err != nil {
				return sent, err
			}
			if sent == capEdges {
				return sent, nil
			}
		}
		for range b.Attach {
			add(uint64(id))
			total++
		}
	}
	return sent, nil
}
