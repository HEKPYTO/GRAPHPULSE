package tests

import (
	"os"
	"reflect"
	"runtime"
	"strconv"
	"testing"
	"time"

	"graphpulse/src/estimator"
	"graphpulse/src/synth"
)

const (
	soakDefaultEdges = 5_000_000
	soakMaxEdges     = 20_000_000
	soakSkewedEdges  = 1_000_000
)

func soakEdgeCount(t *testing.T) int {
	t.Helper()
	raw := os.Getenv("GRAPHPULSE_SOAK_EDGES")
	if raw == "" {
		return soakDefaultEdges
	}
	count, err := strconv.Atoi(raw)
	if err != nil || count <= 0 {
		t.Fatalf("GRAPHPULSE_SOAK_EDGES = %q: expected positive integer", raw)
	}
	if count > soakMaxEdges {
		count = soakMaxEdges
	}
	return count
}

func soakConfig() estimator.Config {
	return estimator.Config{
		PHead:           1,
		PTail:           1,
		HeadMain:        1,
		HeadAux:         1,
		TailMain:        1,
		TailAux:         1,
		Seed:            101,
		TauMinNodes:     10,
		MaxTrackedNodes: estimator.DefaultMaxTrackedNodes,
		MaxBudgetEdges:  estimator.DefaultMaxBudgetEdges,
		MaxDegree:       estimator.DefaultMaxDegree,
	}
}

func assertStatsWithinCaps(t *testing.T, stats estimator.Stats, cfg estimator.Config) {
	t.Helper()
	if stats.HeadNodes > cfg.MaxTrackedNodes {
		t.Fatalf("head nodes = %d, cap = %d", stats.HeadNodes, cfg.MaxTrackedNodes)
	}
	if stats.TailNodes > cfg.MaxTrackedNodes {
		t.Fatalf("tail nodes = %d, cap = %d", stats.TailNodes, cfg.MaxTrackedNodes)
	}
	if stats.HeadTriangles > cfg.MaxTrackedNodes {
		t.Fatalf("head triangles = %d, cap = %d", stats.HeadTriangles, cfg.MaxTrackedNodes)
	}
	if stats.TailTriangles > cfg.MaxTrackedNodes {
		t.Fatalf("tail triangles = %d, cap = %d", stats.TailTriangles, cfg.MaxTrackedNodes)
	}
	if stats.BudgetEdges > uint64(cfg.MaxBudgetEdges) {
		t.Fatalf("budget edges = %d, cap = %d", stats.BudgetEdges, cfg.MaxBudgetEdges)
	}
}

func TestSoakSustainedStream(t *testing.T) {
	if testing.Short() {
		t.Skip("soak test")
	}
	edges := soakEdgeCount(t)
	cfg := soakConfig()
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	start := time.Now()
	est := estimator.New(cfg, uint64(edges))
	generated, err := (synth.BA{Nodes: 500_000, Edges: edges, Attach: 10, Seed: 2024}).Generate(func(src, dst uint64) error {
		return est.AddEdgeChecked(src, dst)
	})
	elapsed := time.Since(start)
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatalf("BA generate: %v", err)
	}
	want := uint64(edges)
	if limit := uint64(4_999_945); want > limit {
		want = limit
	}
	if generated != want {
		t.Fatalf("generated edges = %d, want %d (requested %d)", generated, want, edges)
	}
	if delta := after.HeapAlloc; delta > before.HeapAlloc && delta-before.HeapAlloc >= 1<<30 {
		t.Fatalf("heap delta = %d bytes, limit = 1 GiB", delta-before.HeapAlloc)
	}
	stats := est.Stats()
	assertStatsWithinCaps(t, stats, cfg)
	if stats.Edges != generated {
		t.Fatalf("tracked edges = %d, generated = %d", stats.Edges, generated)
	}
	result := est.Finish()
	if result.BudgetEdges > uint64(cfg.MaxBudgetEdges) {
		t.Fatalf("result budget edges = %d, cap = %d", result.BudgetEdges, cfg.MaxBudgetEdges)
	}
	if result.Edges != generated {
		t.Fatalf("result edges = %d, generated = %d", result.Edges, generated)
	}
	t.Logf("soak: requested=%d generated=%d elapsed=%s heap_alloc=%dMiB total_alloc_delta=%dMiB sys=%dMiB", edges, generated, elapsed, after.Alloc>>20, (after.TotalAlloc-before.TotalAlloc)>>20, after.Sys>>20)
}
func duplicateSkewedStream(edges int, emit func(src, dst uint64) error) error {
	const hub uint64 = 1
	for i := range edges {
		src := uint64(2 + i%1024)
		srcFirst := i%4 != 1 && i%4 != 3
		var err error
		if srcFirst {
			err = emit(src, hub)
		} else {
			err = emit(hub, src)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func TestSoakDuplicateSkewed(t *testing.T) {
	if testing.Short() {
		t.Skip("soak test")
	}
	cfg := soakConfig()
	cfg.MaxTrackedNodes = 4096
	cfg.MaxBudgetEdges = 4096
	cfg.MaxDegree = 2_000_000
	run := func() (estimator.Stats, estimator.Result) {
		est := estimator.New(cfg, soakSkewedEdges)
		if err := duplicateSkewedStream(soakSkewedEdges, func(src, dst uint64) error {
			return est.AddEdgeChecked(src, dst)
		}); err != nil {
			t.Fatalf("skewed stream: %v", err)
		}
		return est.Stats(), est.Finish()
	}
	firstStats, firstResult := run()
	secondStats, secondResult := run()
	if firstStats != secondStats {
		t.Fatalf("stats mismatch: %+v != %+v", firstStats, secondStats)
	}
	if !reflect.DeepEqual(firstResult, secondResult) {
		t.Fatal("result mismatch on deterministic replay")
	}
	assertStatsWithinCaps(t, firstStats, cfg)
	if firstResult.BudgetEdges > uint64(cfg.MaxBudgetEdges) {
		t.Fatalf("result budget edges = %d, cap = %d", firstResult.BudgetEdges, cfg.MaxBudgetEdges)
	}
	if firstStats.Edges != soakSkewedEdges {
		t.Fatalf("tracked edges = %d, want %d", firstStats.Edges, soakSkewedEdges)
	}
	t.Logf("skewed soak: edges=%d head=%d tail=%d head_triangles=%d tail_triangles=%d budget=%d", firstStats.Edges, firstStats.HeadNodes, firstStats.TailNodes, firstStats.HeadTriangles, firstStats.TailTriangles, firstStats.BudgetEdges)
}
