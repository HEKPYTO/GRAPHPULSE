package oracle

import (
	"errors"
	"fmt"
	"math/bits"
	"sort"

	"graphpulse/src/estimator"
	"graphpulse/src/ingest"
)

type Graph struct {
	Adj map[uint64]map[uint64]struct{}
}

type accumulator struct {
	nodes       int
	triangleSum float64
	wedgeSum    float64
	lccSum      float64
}

var (
	ErrNodeLimit   = errors.New("oracle: node limit exceeded")
	ErrEdgeLimit   = errors.New("oracle: edge limit exceeded")
	ErrDegreeLimit = errors.New("oracle: degree limit exceeded")
)

func Load(path string) (*Graph, error) {
	return LoadLimited(path, 0, 0, 0)
}

func LoadLimited(path string, maxNodes, maxEdges int, maxDegree uint64) (*Graph, error) {
	reader, err := ingest.Open(path)
	if err != nil {
		return nil, err
	}
	graph := &Graph{Adj: make(map[uint64]map[uint64]struct{})}
	rawEdges := 0
	add := func(src, dst uint64) error {
		rawEdges++
		if maxEdges > 0 && rawEdges > maxEdges {
			return fmt.Errorf("%w: edges=%d", ErrEdgeLimit, rawEdges)
		}
		if _, ok := graph.Adj[src][dst]; ok {
			return nil
		}
		newNodes := 0
		if _, ok := graph.Adj[src]; !ok {
			newNodes++
		}
		if _, ok := graph.Adj[dst]; !ok {
			newNodes++
		}
		if maxNodes > 0 && len(graph.Adj)+newNodes > maxNodes {
			return fmt.Errorf("%w: nodes=%d", ErrNodeLimit, len(graph.Adj)+newNodes)
		}
		if maxDegree > 0 {
			if uint64(len(graph.Adj[src])) >= maxDegree {
				return fmt.Errorf("%w: node=%d degree=%d", ErrDegreeLimit, src, len(graph.Adj[src]))
			}
			if src != dst && uint64(len(graph.Adj[dst])) >= maxDegree {
				return fmt.Errorf("%w: node=%d degree=%d", ErrDegreeLimit, dst, len(graph.Adj[dst]))
			}
		}
		if graph.Adj[src] == nil {
			graph.Adj[src] = make(map[uint64]struct{})
		}
		if graph.Adj[dst] == nil {
			graph.Adj[dst] = make(map[uint64]struct{})
		}
		graph.Adj[src][dst] = struct{}{}
		graph.Adj[dst][src] = struct{}{}
		return nil
	}
	for {
		edge, ok, err := reader.Next()
		if err != nil {
			_ = reader.Close()
			return nil, err
		}
		if !ok {
			break
		}
		if err := add(edge.Src, edge.Dst); err != nil {
			_ = reader.Close()
			return nil, err
		}
	}
	if err := reader.Close(); err != nil {
		return nil, err
	}
	return graph, nil
}

func (g *Graph) Bins(maxDegree uint64) []estimator.Bin {
	for id := range g.Adj {
		degree := uint64(len(g.Adj[id]))
		if degree > maxDegree {
			maxDegree = degree
		}
	}
	if maxDegree < 2 {
		return nil
	}

	ids := make([]uint64, 0, len(g.Adj))
	for id := range g.Adj {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })

	highest := bits.Len64(maxDegree) - 1
	accumulators := make([]accumulator, highest+1)
	for _, id := range ids {
		neighbors := g.Adj[id]
		degree := uint64(len(neighbors))
		if degree < 2 {
			continue
		}
		index := bits.Len64(degree) - 1
		if index > highest {
			continue
		}
		triangles := float64(g.localTriangles(id, neighbors))
		wedges := float64(degree) * float64(degree-1) / 2
		if wedges <= 0 {
			continue
		}
		entry := &accumulators[index]
		entry.nodes++
		entry.triangleSum += triangles
		entry.wedgeSum += wedges
		entry.lccSum += triangles / wedges
	}

	bins := make([]estimator.Bin, 0, highest)
	for index := 1; index <= highest; index++ {
		lower, upper := estimator.BinBounds(index)
		entry := accumulators[index]
		bin := estimator.Bin{Lower: lower, Upper: upper}
		if entry.nodes > 0 && entry.wedgeSum > 0 {
			bin.Valid = true
			bin.NDCC = entry.lccSum / float64(entry.nodes)
			bin.WDCC = entry.triangleSum / entry.wedgeSum
		}
		bins = append(bins, bin)
	}
	return bins
}

func (g *Graph) localTriangles(id uint64, neighbors map[uint64]struct{}) uint64 {
	if len(neighbors) < 2 {
		return 0
	}
	var count uint64
	for first := range neighbors {
		other := g.Adj[first]
		for second := range neighbors {
			if second == id {
				continue
			}
			if _, ok := other[second]; ok {
				count++
			}
		}
	}
	return count / 2
}
