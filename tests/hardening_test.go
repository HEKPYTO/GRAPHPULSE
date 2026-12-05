package tests

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	driftmon "graphpulse/src/drift"
	"graphpulse/src/estimator"
	"graphpulse/src/oracle"
)

func TestEstimatorHighCardinalityHitsTrackedNodeLimit(t *testing.T) {
	cfg := fullSamplingConfig()
	cfg.PHead = 0
	cfg.PTail = 1
	cfg.MaxTrackedNodes = 64
	cfg.MaxBudgetEdges = 100
	e := estimator.New(cfg, 128)
	var err error
	for i := uint64(1); i <= 200; i++ {
		if err = e.AddEdgeChecked(i, i+1); err != nil {
			break
		}
	}
	if !errors.Is(err, estimator.ErrTrackedNodes) {
		t.Fatalf("err=%v, want ErrTrackedNodes", err)
	}
	if !errors.Is(e.Err(), estimator.ErrTrackedNodes) {
		t.Fatalf("Err()=%v, want ErrTrackedNodes", e.Err())
	}
	result := e.Finish()
	if result.Edges == 0 || result.Edges >= 100 {
		t.Fatalf("partial edges=%d", result.Edges)
	}
	if result.BudgetEdges > 100 {
		t.Fatalf("budget edges=%d, cap=100", result.BudgetEdges)
	}
	if err := e.AddEdgeChecked(1, 2); !errors.Is(err, estimator.ErrTrackedNodes) {
		t.Fatalf("sticky err=%v", err)
	}
}

func TestEstimatorBudgetCapAndPreallocation(t *testing.T) {
	cfg := fullSamplingConfig()
	cfg.MaxBudgetEdges = 100
	e := estimator.New(cfg, ^uint64(0))
	result := e.Finish()
	if result.BudgetEdges != 100 {
		t.Fatalf("budget edges=%d, want 100", result.BudgetEdges)
	}
	samples := reflect.ValueOf(e).Elem().FieldByName("samples")
	for i := range 4 {
		if cap := samples.Index(i).FieldByName("edges").Cap(); cap > 4096 {
			t.Fatalf("reservoir %d preallocated %d edges", i, cap)
		}
	}
}

func TestEstimatorDegreeCap(t *testing.T) {
	cfg := fullSamplingConfig()
	cfg.PTail = 0
	cfg.MaxTrackedNodes = 100
	cfg.MaxBudgetEdges = 50
	cfg.MaxDegree = 5
	e := estimator.New(cfg, 32)
	var err error
	for i := uint64(2); i <= 12; i++ {
		if err = e.AddEdgeChecked(1, i); err != nil {
			break
		}
	}
	if !errors.Is(err, estimator.ErrDegree) || !errors.Is(e.Err(), estimator.ErrDegree) {
		t.Fatalf("err=%v Err()=%v, want ErrDegree", err, e.Err())
	}
	if edges := e.Finish().Edges; edges != 5 {
		t.Fatalf("accepted %d edges, want 5", edges)
	}
}

func TestDuplicateAndReversedEdgesKeepAdjacency(t *testing.T) {
	cfg := fullSamplingConfig()
	cfg.MaxBudgetEdges = 16
	e := estimator.New(cfg, 16)
	pairs := [][2]uint64{{1, 2}, {2, 1}, {2, 3}, {3, 2}, {1, 3}, {3, 1}}
	for range 200 {
		for _, pair := range pairs {
			if err := e.AddEdgeChecked(pair[0], pair[1]); err != nil {
				t.Fatal(err)
			}
		}
	}
	result := e.Finish()
	if len(result.Bins) == 0 {
		t.Fatal("duplicate stream produced no bins")
	}
	assertReservoirAdjacency(t, e)
}

func assertReservoirAdjacency(t *testing.T, e *estimator.Estimator) {
	t.Helper()
	samples := reflect.ValueOf(e).Elem().FieldByName("samples")
	for i := range 4 {
		stored := samples.Index(i).FieldByName("edges")
		want := make(map[[2]uint64]int)
		for j := range stored.Len() {
			pair := stored.Index(j)
			src := pair.FieldByName("src").Uint()
			dst := pair.FieldByName("dst").Uint()
			want[[2]uint64{src, dst}]++
			want[[2]uint64{dst, src}]++
		}
		neighbors := samples.Index(i).FieldByName("neighbors")
		got := make(map[[2]uint64]int)
		iter := neighbors.MapRange()
		for iter.Next() {
			node := iter.Key().Uint()
			adjacent := iter.Value()
			inner := adjacent.MapRange()
			for inner.Next() {
				count := inner.Value().Int()
				if count <= 0 {
					t.Fatalf("reservoir %d node %d neighbor %d count=%d", i, node, inner.Key().Uint(), count)
				}
				got[[2]uint64{node, inner.Key().Uint()}] = int(count)
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("reservoir %d adjacency=%v, want %v", i, got, want)
		}
	}
}

func TestEstimatorEdgeCountOverflow(t *testing.T) {
	limit := ^uint64(0)
	next, err := estimator.IncrementEdgeCount(limit)
	if !errors.Is(err, estimator.ErrEdgesOverflow) || next != limit {
		t.Fatalf("next=%d err=%v, want overflow", next, err)
	}
	next, err = estimator.IncrementEdgeCount(limit - 1)
	if err != nil || next != limit {
		t.Fatalf("next=%d err=%v, want %d", next, err, limit)
	}
}

func TestDriftTinyWindows(t *testing.T) {
	cfg := driftTestConfig()
	cfg.WindowEdges = 1
	cfg.BaselineWindows = 1
	cfg.MaxWindows = 10
	result, err := driftmon.Monitor(cfg, func(emit func(uint64, uint64) error) error {
		for i := uint64(1); i <= 4; i++ {
			if err := emit(i, i+1); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Windows) != 4 || result.Edges != 4 {
		t.Fatalf("windows=%d edges=%d", len(result.Windows), result.Edges)
	}
	for _, window := range result.Windows {
		if window.Edges != 1 || window.EndEdge-window.StartEdge+1 != 1 {
			t.Fatalf("window=%+v", window)
		}
	}
	if result.Alert.Fired {
		t.Fatalf("alert=%+v", result.Alert)
	}
}

func TestDriftWindowOverflowValidation(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*driftmon.Config)
	}{
		{"window edges", func(c *driftmon.Config) { c.WindowEdges = math.MaxInt }},
		{"baseline windows", func(c *driftmon.Config) { c.BaselineWindows = math.MaxInt }},
		{"window cap", func(c *driftmon.Config) { c.MaxWindows = math.MaxInt }},
		{"negative cap", func(c *driftmon.Config) { c.MaxWindows = -1 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := driftTestConfig()
			tc.mutate(&cfg)
			_, err := driftmon.Monitor(cfg, func(func(uint64, uint64) error) error { return nil })
			if !errors.Is(err, driftmon.ErrWindowOverflow) {
				t.Fatalf("err=%v, want ErrWindowOverflow", err)
			}
		})
	}
}

func TestDriftOnlySelfLoopsKeepsFullWindows(t *testing.T) {
	cfg := driftTestConfig()
	cfg.WindowEdges = 2
	cfg.BaselineWindows = 1
	cfg.MaxWindows = 10
	result, err := driftmon.Monitor(cfg, func(emit func(uint64, uint64) error) error {
		for i := uint64(1); i <= 6; i++ {
			if err := emit(i, i); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Windows) != 3 || result.Edges != 6 {
		t.Fatalf("windows=%d edges=%d", len(result.Windows), result.Edges)
	}
	for _, window := range result.Windows {
		if window.Edges != 2 || len(window.NDCC) != 0 || len(window.WDCC) != 0 {
			t.Fatalf("window=%+v", window)
		}
	}
	if result.Alert.Fired {
		t.Fatalf("alert=%+v", result.Alert)
	}
}

func TestDriftBaselineOnlyStream(t *testing.T) {
	cfg := driftTestConfig()
	result, err := driftmon.Monitor(cfg, func(emit func(uint64, uint64) error) error {
		for i := uint64(1); i <= 10000; i++ {
			if err := emit(i, i+1); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Windows) != cfg.BaselineWindows {
		t.Fatalf("windows=%d, want %d", len(result.Windows), cfg.BaselineWindows)
	}
	for _, window := range result.Windows {
		if !window.Baseline {
			t.Fatalf("window %d not baseline", window.Index)
		}
	}
	if result.Alert.Fired || result.Alert.Window != 0 {
		t.Fatalf("alert=%+v", result.Alert)
	}
}

func TestDriftPartialResultOnStreamError(t *testing.T) {
	cfg := driftTestConfig()
	cfg.WindowEdges = 2
	cfg.BaselineWindows = 1
	cfg.MaxWindows = 10
	stopped := errors.New("stream stopped")
	result, err := driftmon.Monitor(cfg, func(emit func(uint64, uint64) error) error {
		for i := uint64(1); i <= 5; i++ {
			if err := emit(i, i+1); err != nil {
				return err
			}
		}
		return stopped
	})
	if !errors.Is(err, stopped) {
		t.Fatalf("err=%v, want stream error", err)
	}
	if result.Edges != 5 || len(result.Windows) != 2 {
		t.Fatalf("edges=%d windows=%d", result.Edges, len(result.Windows))
	}
}

func TestDriftWindowCapReturnsPartialResult(t *testing.T) {
	cfg := driftTestConfig()
	cfg.WindowEdges = 1
	cfg.BaselineWindows = 1
	cfg.MaxWindows = 3
	result, err := driftmon.Monitor(cfg, func(emit func(uint64, uint64) error) error {
		for i := uint64(1); i <= 10; i++ {
			if err := emit(i, i+1); err != nil {
				return err
			}
		}
		return nil
	})
	if !errors.Is(err, driftmon.ErrWindowLimit) {
		t.Fatalf("err=%v, want ErrWindowLimit", err)
	}
	if len(result.Windows) != cfg.MaxWindows || result.Edges != 4 {
		t.Fatalf("windows=%d edges=%d", len(result.Windows), result.Edges)
	}
}

func TestReplayIsByteIdentical(t *testing.T) {
	cfg := driftTestConfig()
	first, err := driftmon.Monitor(cfg, driftTestStream(6000))
	if err != nil {
		t.Fatal(err)
	}
	second, err := driftmon.Monitor(cfg, driftTestStream(6000))
	if err != nil {
		t.Fatal(err)
	}
	firstText := fmt.Sprintf("%#v", first)
	secondText := fmt.Sprintf("%#v", second)
	if !bytes.Equal([]byte(firstText), []byte(secondText)) {
		t.Fatal("replayed drift result differs")
	}
	estimateCfg := cfg.Estimator
	firstEstimate := estimator.New(estimateCfg, 100)
	secondEstimate := estimator.New(estimateCfg, 100)
	for _, pair := range [][2]uint64{{1, 2}, {2, 3}, {1, 3}, {2, 4}, {3, 4}} {
		firstEstimate.AddEdgeChecked(pair[0], pair[1])
		secondEstimate.AddEdgeChecked(pair[0], pair[1])
	}
	firstResult, err := json.Marshal(firstEstimate.Finish())
	if err != nil {
		t.Fatal(err)
	}
	secondResult, err := json.Marshal(secondEstimate.Finish())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(firstResult, secondResult) {
		t.Fatal("replayed estimate differs")
	}
}

func writeHardeningEdges(t *testing.T, raw string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "edges.txt")
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOracleLoadKeepsUnlimitedBehavior(t *testing.T) {
	path := writeHardeningEdges(t, "1 2\n2 3\n3 4\n4 5\n")
	graph, err := oracle.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(graph.Adj) != 5 || len(graph.Adj[1]) != 1 || len(graph.Adj[3]) != 2 {
		t.Fatalf("graph=%+v", graph.Adj)
	}
}

func TestOracleLoadLimitedRejectsOversizedGraphs(t *testing.T) {
	path := writeHardeningEdges(t, "1 2\n2 3\n3 4\n4 5\n")
	cases := []struct {
		name     string
		nodes    int
		edges    int
		degree   uint64
		expected error
	}{
		{"nodes", 4, 0, 0, oracle.ErrNodeLimit},
		{"edges", 0, 3, 0, oracle.ErrEdgeLimit},
		{"duplicates count as edges", 0, 4, 0, oracle.ErrEdgeLimit},
		{"degree", 0, 0, 2, oracle.ErrDegreeLimit},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := "1 2\n2 3\n3 4\n4 5\n"
			if tc.name == "duplicates count as edges" {
				raw = "1 2\n1 2\n1 2\n1 2\n1 2\n"
			}
			if tc.degree > 0 {
				raw = "1 2\n1 3\n1 4\n"
			}
			limitedPath := writeHardeningEdges(t, raw)
			_, err := oracle.LoadLimited(limitedPath, tc.nodes, tc.edges, tc.degree)
			if !errors.Is(err, tc.expected) {
				t.Fatalf("err=%v, want %v", err, tc.expected)
			}
		})
	}
	if _, err := oracle.LoadLimited(path, 5, 4, 2); err != nil {
		t.Fatalf("within limits: %v", err)
	}
}

func TestHighCardinalitySkewedStreamStaysWithinLimits(t *testing.T) {
	cfg := fullSamplingConfig()
	cfg.MaxTrackedNodes = 10_000
	cfg.MaxBudgetEdges = 1000
	cfg.MaxDegree = 1000
	e := estimator.New(cfg, 10000)
	for i := uint64(1); i <= 2000; i++ {
		src := uint64(1)
		if i%3 != 0 {
			src = 1_000_000 + i
		}
		if err := e.AddEdgeChecked(src, 2_000_000+i); err != nil {
			t.Fatalf("edge %d: %v", i, err)
		}
	}
	result := e.Finish()
	if result.Edges != 2000 || result.BudgetEdges > 1000 {
		t.Fatalf("edges=%d budget=%d", result.Edges, result.BudgetEdges)
	}
}

func TestEstimatorInsertionCapsTrackedNodes(t *testing.T) {
	cfg := fullSamplingConfig()
	cfg.MaxTrackedNodes = 1
	cfg.MaxBudgetEdges = 4
	e := estimator.New(cfg, 4)
	if err := e.AddEdgeChecked(1, 2); !errors.Is(err, estimator.ErrTrackedNodes) {
		t.Fatalf("first edge err=%v, want ErrTrackedNodes", err)
	}
	stats := e.Stats()
	assertStatsWithinCaps(t, stats, cfg)
	if stats.HeadNodes != 1 || stats.TailNodes != 1 {
		t.Fatalf("stats=%+v, want one head and one tail node", stats)
	}
}

func TestEstimatorInsertionCapsTriangleKeys(t *testing.T) {
	cfg := estimator.Config{
		PHead:           0,
		PTail:           0.5,
		TailMain:        1,
		Seed:            72,
		MaxTrackedNodes: 3,
		MaxBudgetEdges:  100,
		MaxDegree:       100,
	}
	e := estimator.New(cfg, 100)
	pairs := [][2]uint64{{1, 2}, {3, 4}, {1, 3}, {2, 3}, {1, 4}, {2, 4}, {3, 4}}
	for i, pair := range pairs {
		err := e.AddEdgeChecked(pair[0], pair[1])
		if i == len(pairs)-1 {
			if !errors.Is(err, estimator.ErrTrackedNodes) {
				t.Fatalf("triangle edge err=%v, want ErrTrackedNodes", err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("edge %d: %v", i, err)
		}
	}
	stats := e.Stats()
	assertStatsWithinCaps(t, stats, cfg)
	if stats.TailTriangles != cfg.MaxTrackedNodes {
		t.Fatalf("tail triangles=%d, cap=%d", stats.TailTriangles, cfg.MaxTrackedNodes)
	}
}

func TestEstimatorBudgetSumDoesNotWrap(t *testing.T) {
	cfg := fullSamplingConfig()
	cfg.MaxBudgetEdges = math.MaxInt
	e := estimator.New(cfg, ^uint64(0))
	stats := e.Stats()
	if stats.BudgetEdges == 0 || stats.BudgetEdges > uint64(math.MaxInt) {
		t.Fatalf("stats budget=%d", stats.BudgetEdges)
	}
	result := e.Finish()
	if result.BudgetEdges == 0 || result.BudgetEdges > uint64(math.MaxInt) {
		t.Fatalf("finish budget=%d", result.BudgetEdges)
	}
}
