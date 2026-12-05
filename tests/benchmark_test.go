package tests

import (
	"testing"

	"graphpulse/src/estimator"
	"graphpulse/src/synth"
)

type benchEdge struct {
	src uint64
	dst uint64
}

const (
	benchNodes  = 100006
	benchEdges  = 1000000
	benchAttach = 10
	benchSeed   = 7
)

var benchResult estimator.Result
var benchEstimator *estimator.Estimator

func benchmarkConfig() estimator.Config {
	return estimator.Config{
		PHead:       0.2,
		PTail:       0.005,
		HeadMain:    0.058,
		HeadAux:     0.032,
		TailMain:    0.005,
		TailAux:     0.005,
		Seed:        42,
		TauMinNodes: 10,
	}
}

func benchmarkEdges(b *testing.B) []benchEdge {
	b.Helper()
	edges := make([]benchEdge, 0, benchEdges)
	generator := synth.BA{Nodes: benchNodes, Edges: benchEdges, Attach: benchAttach, Seed: benchSeed}
	sent, err := generator.Generate(func(src, dst uint64) error {
		edges = append(edges, benchEdge{src: src, dst: dst})
		return nil
	})
	if err != nil {
		b.Fatal(err)
	}
	if sent != benchEdges || len(edges) != benchEdges {
		b.Fatalf("generated %d edges, reported %d, want %d", len(edges), sent, benchEdges)
	}
	return edges
}

func benchmarkEstimator(b *testing.B, edges []benchEdge) *estimator.Estimator {
	b.Helper()
	e := estimator.New(benchmarkConfig(), benchEdges)
	for _, pair := range edges {
		e.AddEdge(pair.src, pair.dst)
	}
	return e
}

func BenchmarkEstimateStream(b *testing.B) {
	edges := benchmarkEdges(b)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		benchEstimator = benchmarkEstimator(b, edges)
	}
}

func BenchmarkBAGenerate(b *testing.B) {
	generator := synth.BA{Nodes: benchNodes, Edges: benchEdges, Attach: benchAttach, Seed: benchSeed}
	b.ReportAllocs()
	for range b.N {
		sent, err := generator.Generate(func(uint64, uint64) error {
			return nil
		})
		if err != nil || sent != benchEdges {
			b.Fatalf("generated %d edges, err %v, want %d", sent, err, benchEdges)
		}
	}
}

func BenchmarkFinish(b *testing.B) {
	edges := benchmarkEdges(b)
	e := benchmarkEstimator(b, edges)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		benchResult = e.Finish()
	}
}

const hardeningBenchEdges = 20_000

func BenchmarkHighCardinalitySkewedStream(b *testing.B) {
	cfg := benchmarkConfig()
	cfg.MaxTrackedNodes = 100_000
	cfg.MaxBudgetEdges = 20_000
	cfg.MaxDegree = 20_000
	b.ReportAllocs()
	for range b.N {
		e := estimator.New(cfg, hardeningBenchEdges)
		for i := uint64(1); i <= hardeningBenchEdges; i++ {
			src := uint64(1)
			if i%4 != 0 {
				src = 1_000_000 + i
			}
			_ = e.AddEdgeChecked(src, 2_000_000+i)
		}
		benchEstimator = e
		benchResult = e.Finish()
	}
}
