package tests

import (
	"math"
	"reflect"
	"testing"

	"graphpulse/src/estimator"
)

func fullSamplingConfig() estimator.Config {
	return estimator.Config{
		PHead:       1,
		PTail:       1,
		HeadMain:    1,
		HeadAux:     1,
		TailMain:    1,
		TailAux:     1,
		TauMinNodes: 10,
	}
}

func degreeTwoBin(t *testing.T, result estimator.Result) estimator.Bin {
	t.Helper()
	for _, bin := range result.Bins {
		if bin.Lower == 2 && bin.Upper == 4 {
			return bin
		}
	}
	t.Fatalf("degree-two bin missing from %+v", result.Bins)
	return estimator.Bin{}
}

func TestTriangleHeadEstimateIsExact(t *testing.T) {
	e := estimator.New(fullSamplingConfig(), 100)
	e.AddEdge(1, 2)
	e.AddEdge(1, 3)
	e.AddEdge(2, 3)
	result := e.Finish()
	bin := degreeTwoBin(t, result)
	if !bin.Valid {
		t.Fatalf("degree-two bin is invalid: %+v", bin)
	}
	if math.Abs(bin.NDCC-1) > 1e-9 || math.Abs(bin.WDCC-1) > 1e-9 {
		t.Fatalf("triangle estimate = (%v, %v), want (1, 1)", bin.NDCC, bin.WDCC)
	}
}

func TestTailCorrectionWithFullTailSamplingReturnsExactDegrees(t *testing.T) {
	cfg := fullSamplingConfig()
	cfg.PHead = 0
	e := estimator.New(cfg, 100)
	e.AddEdge(1, 2)
	e.AddEdge(1, 3)
	e.AddEdge(2, 3)
	result := e.Finish()
	bin := degreeTwoBin(t, result)
	if bin.HeadNodes != 0 || bin.TailNodes != 3 {
		t.Fatalf("sampled nodes = (%d, %d), want (0, 3)", bin.HeadNodes, bin.TailNodes)
	}
	if math.Abs(bin.NDCC-1) > 1e-9 || math.Abs(bin.WDCC-1) > 1e-9 {
		t.Fatalf("tail estimate = (%v, %v), want (1, 1)", bin.NDCC, bin.WDCC)
	}
}

func TestReservoirsStayWithinBudget(t *testing.T) {
	cfg := fullSamplingConfig()
	cfg.HeadMain = 0.01
	cfg.HeadAux = 0.01
	cfg.TailMain = 0.01
	cfg.TailAux = 0.01
	e := estimator.New(cfg, 10000)
	for i := uint64(1); i <= 10000; i++ {
		e.AddEdge(i, i+1)
	}
	budgets := []int{100, 100, 100, 100}
	samples := reflect.ValueOf(e).Elem().FieldByName("samples")
	if !samples.IsValid() {
		t.Fatal("estimator samples field missing")
	}
	for i, budget := range budgets {
		stored := samples.Index(i).FieldByName("edges").Len()
		if stored > budget {
			t.Fatalf("reservoir %d stored %d edges, budget %d", i, stored, budget)
		}
	}
}

func TestSameSeedReproducesResult(t *testing.T) {
	cfg := fullSamplingConfig()
	cfg.PHead = 0.2
	cfg.PTail = 0.01
	cfg.HeadMain = 0.05
	cfg.HeadAux = 0.03
	cfg.TailMain = 0.01
	cfg.TailAux = 0.01
	first := estimator.New(cfg, 10000)
	second := estimator.New(cfg, 10000)
	for i := uint64(1); i <= 300; i++ {
		first.AddEdge(i, i+1)
		first.AddEdge(i, i+2)
		second.AddEdge(i, i+1)
		second.AddEdge(i, i+2)
	}
	if !reflect.DeepEqual(first.Finish(), second.Finish()) {
		t.Fatal("same-seed estimates differ")
	}
}

func TestSelfLoopDoesNotChangeEstimate(t *testing.T) {
	cfg := fullSamplingConfig()
	withLoop := estimator.New(cfg, 100)
	withLoop.AddEdge(1, 1)
	withLoop.AddEdge(1, 2)
	withLoop.AddEdge(1, 3)
	withLoop.AddEdge(2, 3)
	withoutLoop := estimator.New(cfg, 100)
	withoutLoop.AddEdge(1, 2)
	withoutLoop.AddEdge(1, 3)
	withoutLoop.AddEdge(2, 3)
	if !reflect.DeepEqual(withLoop.Finish(), withoutLoop.Finish()) {
		t.Fatal("self-loop changed estimate")
	}
}

func tailTestConfig(seed uint64) estimator.Config {
	cfg := fullSamplingConfig()
	cfg.PHead = 0
	cfg.PTail = 0.5
	cfg.HeadMain = 0
	cfg.HeadAux = 0
	cfg.TailMain = 1
	cfg.TailAux = 1
	cfg.Seed = seed
	return cfg
}

func binForRange(t *testing.T, result estimator.Result, lower, upper uint64) estimator.Bin {
	t.Helper()
	for _, bin := range result.Bins {
		if bin.Lower == lower && bin.Upper == upper {
			return bin
		}
	}
	t.Fatalf("bin [%d,%d) missing from %+v", lower, upper, result.Bins)
	return estimator.Bin{}
}

func TestTailInverseOnStarGraph(t *testing.T) {
	e := estimator.New(tailTestConfig(3), 2)
	for leaf := uint64(2); leaf <= 9; leaf++ {
		e.AddEdge(1, leaf)
	}
	bin := binForRange(t, e.Finish(), 8, 16)
	if !bin.Valid || bin.TailNodes != 1 || bin.HeadNodes != 0 {
		t.Fatalf("star bin = %+v", bin)
	}
	if math.Abs(bin.NDCC) > 1e-9 || math.Abs(bin.WDCC) > 1e-9 {
		t.Fatalf("star clustering = (%v, %v), want (0, 0)", bin.NDCC, bin.WDCC)
	}
}

func TestTailMixedTriangleWeight(t *testing.T) {
	e := estimator.New(tailTestConfig(1), 2)
	e.AddEdge(1, 2)
	e.AddEdge(2, 3)
	e.AddEdge(1, 3)
	for node := uint64(4); node <= 6; node++ {
		e.AddEdge(1, node)
	}
	bin := binForRange(t, e.Finish(), 4, 8)
	if !bin.Valid || bin.TailNodes != 1 {
		t.Fatalf("mixed bin = %+v", bin)
	}
	want := 1.0 / 15
	if math.Abs(bin.NDCC-want) > 1e-9 || math.Abs(bin.WDCC-want) > 1e-9 {
		t.Fatalf("mixed clustering = (%v, %v), want (%v, %v)", bin.NDCC, bin.WDCC, want, want)
	}
}

func TestTailBothAuxiliaryTriangleWeight(t *testing.T) {
	e := estimator.New(tailTestConfig(22), 2)
	e.AddEdge(1, 2)
	e.AddEdge(1, 3)
	e.AddEdge(2, 3)
	for node := uint64(4); node <= 6; node++ {
		e.AddEdge(2, node)
	}
	bin := binForRange(t, e.Finish(), 4, 8)
	if !bin.Valid || bin.TailNodes != 1 {
		t.Fatalf("both-aux bin = %+v", bin)
	}
	want := 1.0 / 10
	if math.Abs(bin.NDCC-want) > 1e-9 || math.Abs(bin.WDCC-want) > 1e-9 {
		t.Fatalf("both-aux clustering = (%v, %v), want (%v, %v)", bin.NDCC, bin.WDCC, want, want)
	}
}

func TestBudgetOneSecondProbabilityPath(t *testing.T) {
	e := estimator.New(tailTestConfig(1), 1)
	e.AddEdge(1, 2)
	e.AddEdge(2, 3)
	e.AddEdge(1, 3)
	for node := uint64(4); node <= 6; node++ {
		e.AddEdge(1, node)
	}
	bin := binForRange(t, e.Finish(), 4, 8)
	if !bin.Valid || bin.TailNodes != 1 {
		t.Fatalf("budget-one bin = %+v", bin)
	}
	want := 1.0 / 15
	if math.Abs(bin.NDCC-want) > 1e-9 || math.Abs(bin.WDCC-want) > 1e-9 {
		t.Fatalf("budget-one clustering = (%v, %v), want (%v, %v)", bin.NDCC, bin.WDCC, want, want)
	}
}
