package tests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	driftmon "graphpulse/src/drift"
	"graphpulse/src/estimator"
	"graphpulse/src/synth"
)

func driftTestConfig() driftmon.Config {
	return driftmon.Config{
		WindowEdges:     5000,
		BaselineWindows: 2,
		Threshold:       0.2,
		Delta:           0.1,
		Eta:             0.005,
		Seed:            12,
		Estimator: estimator.Config{
			PHead:       0.2,
			PTail:       1,
			HeadMain:    0.058,
			HeadAux:     0.032,
			TailMain:    0.005,
			TailAux:     0.005,
			Seed:        42,
			TauMinNodes: 10,
		},
	}
}

func driftTestStream(wedgePairs int) driftmon.Stream {
	generator := synth.Drift{
		BA:            synth.BA{Nodes: 3000, Edges: 12000, Attach: 4, Seed: 11},
		DegreeLow:     8,
		DegreeHigh:    12,
		WedgePairs:    wedgePairs,
		InjectionSeed: 12,
	}
	return func(emit func(src, dst uint64) error) error {
		_, err := generator.Generate(emit)
		return err
	}
}

func belowThresholdDrift() (driftmon.Config, driftmon.Stream) {
	cfg := driftTestConfig()
	cfg.Eta = 0.015
	generator := synth.Drift{BA: synth.BA{Nodes: 5000, Edges: 15000, Attach: 4, Seed: 11}}
	return cfg, func(emit func(src, dst uint64) error) error {
		_, err := generator.Generate(emit)
		return err
	}
}

func TestDriftAlertFiresWithInjection(t *testing.T) {
	result, err := driftmon.Monitor(driftTestConfig(), driftTestStream(6000))
	if err != nil {
		t.Fatal(err)
	}
	if !result.Alert.Fired {
		t.Fatalf("alert did not fire; distances=%v", windowDistances(result))
	}
	if result.Alert.Window < driftTestConfig().BaselineWindows {
		t.Fatalf("alert window=%d, baseline windows=%d", result.Alert.Window, driftTestConfig().BaselineWindows)
	}
	if !(result.Alert.Distance > result.Alert.Threshold) {
		t.Fatalf("distance=%v threshold=%v", result.Alert.Distance, result.Alert.Threshold)
	}
	if result.Alert.StartEdge == 0 || result.Alert.EndEdge < result.Alert.StartEdge {
		t.Fatalf("edge range=%d-%d", result.Alert.StartEdge, result.Alert.EndEdge)
	}
	window := result.Windows[result.Alert.Window]
	if result.Alert.StartEdge != window.StartEdge || result.Alert.EndEdge != window.EndEdge {
		t.Fatalf("alert range=%d-%d window range=%d-%d", result.Alert.StartEdge, result.Alert.EndEdge, window.StartEdge, window.EndEdge)
	}
	if result.Alert.EndEdge-result.Alert.StartEdge+1 != window.Edges {
		t.Fatalf("range=%d-%d edges=%d", result.Alert.StartEdge, result.Alert.EndEdge, window.Edges)
	}
	if result.Alert.BudgetEdges == 0 || result.Alert.Seed != 12 || result.Alert.WindowEdges != 5000 {
		t.Fatalf("alert=%+v", result.Alert)
	}
}

func TestDriftNoAlertWithoutInjection(t *testing.T) {
	cfg, stream := belowThresholdDrift()
	result, err := driftmon.Monitor(cfg, stream)
	if err != nil {
		t.Fatal(err)
	}
	if result.Alert.Fired {
		t.Fatalf("alert fired without injection; distances=%v", windowDistances(result))
	}
}

func TestDriftIgnoresPartialTailWindow(t *testing.T) {
	generator := synth.Drift{
		BA:            synth.BA{Nodes: 3000, Edges: 10001, Attach: 4, Seed: 11},
		DegreeLow:     8,
		DegreeHigh:    12,
		WedgePairs:    5000,
		InjectionSeed: 12,
	}
	var edges [][2]uint64
	if _, err := generator.Generate(func(src, dst uint64) error {
		edges = append(edges, [2]uint64{src, dst})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(edges) != 15001 {
		t.Fatalf("generated %d edges, want 15001", len(edges))
	}
	cfg := driftTestConfig()
	stream := func(emit func(src, dst uint64) error) error {
		for _, edge := range edges[:10000] {
			if err := emit(edge[0], edge[1]); err != nil {
				return err
			}
		}
		for _, edge := range edges[10001:] {
			if err := emit(edge[0], edge[1]); err != nil {
				return err
			}
		}
		return emit(edges[10000][0], edges[10000][1])
	}
	result, err := driftmon.Monitor(cfg, stream)
	if err != nil {
		t.Fatal(err)
	}
	if result.Edges != 15001 || len(result.Windows) != 3 {
		t.Fatalf("edges=%d windows=%d distances=%v", result.Edges, len(result.Windows), windowDistances(result))
	}
	if !result.Alert.Fired || !(result.Alert.Distance > cfg.Threshold) {
		t.Fatalf("alert=%+v distances=%v", result.Alert, windowDistances(result))
	}
	if result.Alert.Window != 2 {
		t.Fatalf("alert window=%d, want 2", result.Alert.Window)
	}
}

func TestDriftKeepsFullWindowWithSelfLoop(t *testing.T) {
	generator := synth.Drift{BA: synth.BA{Nodes: 5000, Edges: 15001, Attach: 4, Seed: 11}}
	var edges [][2]uint64
	if _, err := generator.Generate(func(src, dst uint64) error {
		edges = append(edges, [2]uint64{src, dst})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(edges) != 15001 {
		t.Fatalf("generated %d edges, want 15001", len(edges))
	}
	edges[4] = [2]uint64{7, 7}
	result, err := driftmon.Monitor(driftTestConfig(), func(emit func(src, dst uint64) error) error {
		for _, edge := range edges {
			if err := emit(edge[0], edge[1]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Windows) != 3 || result.Edges != 15001 {
		t.Fatalf("windows=%d edges=%d", len(result.Windows), result.Edges)
	}
	window := result.Windows[0]
	if window.StartEdge != 1 || window.EndEdge != 5000 || window.Edges != 5000 {
		t.Fatalf("window=%+v", window)
	}
}

func TestDriftNoAlertReportsMaxDistance(t *testing.T) {
	cfg, stream := belowThresholdDrift()
	result, err := driftmon.Monitor(cfg, stream)
	if err != nil {
		t.Fatal(err)
	}
	if result.Alert.Fired || !(result.Alert.Distance > 0) || result.Alert.Distance > cfg.Threshold {
		t.Fatalf("alert=%+v distances=%v", result.Alert, windowDistances(result))
	}
	if result.Alert.Window != 2 || len(result.Windows) <= 2 {
		t.Fatalf("alert window=%d windows=%d", result.Alert.Window, len(result.Windows))
	}
	window := result.Windows[result.Alert.Window]
	if result.Alert.StartEdge != window.StartEdge || result.Alert.EndEdge != window.EndEdge {
		t.Fatalf("alert range=%d-%d window range=%d-%d", result.Alert.StartEdge, result.Alert.EndEdge, window.StartEdge, window.EndEdge)
	}
	if result.Alert.Threshold != cfg.Threshold || result.Alert.BaselineWindows != cfg.BaselineWindows || result.Alert.Seed != cfg.Seed || result.Alert.WindowEdges != cfg.WindowEdges || result.Alert.BudgetEdges == 0 {
		t.Fatalf("alert evidence=%+v", result.Alert)
	}
}

func TestDriftZeroDistanceStillReportsWindow(t *testing.T) {
	cfg := driftTestConfig()
	cfg.Eta = 0.02
	result, err := driftmon.Monitor(cfg, driftTestStream(6000))
	if err != nil {
		t.Fatal(err)
	}
	if result.Alert.Fired || result.Alert.Window != 2 || result.Alert.StartEdge != 10001 || result.Alert.EndEdge != 15000 {
		t.Fatalf("alert=%+v distances=%v", result.Alert, windowDistances(result))
	}
}

func TestDriftIgnoresNonFiniteDistance(t *testing.T) {
	cfg := driftTestConfig()
	cfg.Eta = 0.001
	result, err := driftmon.Monitor(cfg, driftTestStream(6000))
	if err != nil {
		t.Fatal(err)
	}
	if result.Alert.Fired || result.Alert.Distance != 0 || result.Alert.Window != 0 {
		t.Fatalf("alert=%+v distances=%v", result.Alert, windowDistances(result))
	}
}

func TestDriftEveryWindowUsesConfiguredBudget(t *testing.T) {
	result, err := driftmon.Monitor(driftTestConfig(), driftTestStream(6000))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Windows) == 0 {
		t.Fatal("no windows produced")
	}
	for _, window := range result.Windows {
		if window.BudgetEdges != 500 {
			t.Fatalf("window=%d budget=%d, want 500", window.Index, window.BudgetEdges)
		}
	}
}

func TestDriftSameSeedReproducesDistance(t *testing.T) {
	config := driftTestConfig()
	first, err := driftmon.Monitor(config, driftTestStream(6000))
	if err != nil {
		t.Fatal(err)
	}
	second, err := driftmon.Monitor(config, driftTestStream(6000))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(windowDistances(first), windowDistances(second)) {
		t.Fatalf("distances differ: %v vs %v", windowDistances(first), windowDistances(second))
	}
	if first.Alert.Distance != second.Alert.Distance {
		t.Fatalf("alert distances differ: %v vs %v", first.Alert.Distance, second.Alert.Distance)
	}
}

func TestDriftCommandWritesAlertRecord(t *testing.T) {
	root := t.TempDir()
	writeBaseConfig(t, root)
	corpus := writeDriftCorpus(t, root, 6000)
	report := filepath.Join(root, "results", "drift.json")
	stdout, stderr, code := runGraphpulse(t, "drift", "--inject", corpus, "--report", report)
	if code != 0 {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
	if strings.Count(stdout, "\n") != 1 {
		t.Fatalf("summary has %d lines: %q", strings.Count(stdout, "\n"), stdout)
	}
	assertDriftAlertReport(t, report, true)
}

func TestDriftReportWriteFailureKeepsOldFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}
	root := t.TempDir()
	writeBaseConfig(t, root)
	corpus := writeDriftCorpus(t, root, 6000)
	directory := filepath.Join(root, "results")
	if err := os.Mkdir(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	report := filepath.Join(directory, "drift.json")
	old := []byte("old report\n")
	if err := os.WriteFile(report, old, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(directory, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(directory, 0o700)
	_, stderr, code := runGraphpulse(t, "drift", "--inject", corpus, "--report", report)
	if !strings.Contains(stderr, "write report") {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
	data, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, old) {
		t.Fatalf("old report changed: %q", data)
	}
}

func TestDriftCommandWithoutInjectionExitsOne(t *testing.T) {
	root := t.TempDir()
	writeBaseConfig(t, root)
	corpus := writeDriftCorpus(t, root, 0)
	report := filepath.Join(root, "results", "drift.json")
	_, stderr, code := runGraphpulse(t, "drift", "--inject", corpus, "--report", report)
	if code != 1 {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
	assertDriftAlertReport(t, report, false)
}

func TestDriftCommandRejectsZeroSeeds(t *testing.T) {
	for _, seed := range []string{"seed = 11", "seed = 12"} {
		t.Run(seed, func(t *testing.T) {
			root := t.TempDir()
			writeBaseConfig(t, root)
			corpus := writeDriftCorpus(t, root, 0)
			data, err := os.ReadFile(corpus)
			if err != nil {
				t.Fatal(err)
			}
			bad := strings.Replace(string(data), seed, "seed = 0", 1)
			if err := os.WriteFile(corpus, []byte(bad), 0o600); err != nil {
				t.Fatal(err)
			}
			_, stderr, code := runGraphpulse(t, "drift", "--inject", corpus)
			if code != 2 || !strings.Contains(stderr, "seed") {
				t.Fatalf("exit=%d stderr=%q", code, stderr)
			}
		})
	}
}

func writeDriftCorpus(t *testing.T, root string, wedgePairs int) string {
	t.Helper()
	dir := filepath.Join(root, "spec", "corpus")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "drift.toml")
	nodes, edges, eta := 3000, 12000, 0.005
	if wedgePairs == 0 {
		nodes, edges, eta = 5000, 15000, 0.015
	}
	contents := fmt.Sprintf(`[graph]
name = "small-drift"
nodes = %d
edges = %d
attach = 4
seed = 11

[window]
edges = 5000
baseline_windows = 2
threshold = 0.2

[inject]
degree_low = 8
degree_high = 12
wedge_pairs = %d
seed = 12

[estimator]
seed = 42
p_tail = 1

[accuracy]
rhas_eta = %g
`, nodes, edges, wedgePairs, eta)
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func assertDriftAlertReport(t *testing.T, path string, fired bool) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	expected := []string{
		"fired", "window", "start_edge", "end_edge", "window_edges", "budget_edges",
		"seed", "distance", "threshold", "baseline_windows", "warning",
	}
	if len(doc) != len(expected) {
		t.Fatalf("report has %d keys, want %d: %v", len(doc), len(expected), keys(doc))
	}
	for _, key := range expected {
		if _, ok := doc[key]; !ok {
			t.Fatalf("report missing %q", key)
		}
	}
	var gotFired bool
	if err := json.Unmarshal(doc["fired"], &gotFired); err != nil {
		t.Fatal(err)
	}
	if gotFired != fired {
		t.Fatalf("fired=%t, want %t", gotFired, fired)
	}
	for key, want := range map[string]int{
		"window_edges":     5000,
		"budget_edges":     500,
		"seed":             12,
		"baseline_windows": 2,
	} {
		var got int
		if err := json.Unmarshal(doc[key], &got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("%s=%d, want %d", key, got, want)
		}
	}
	var warning string
	if err := json.Unmarshal(doc["warning"], &warning); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(warning, "no entity") || !strings.Contains(warning, "no verdict") {
		t.Fatalf("warning=%q", warning)
	}
}

func keys(doc map[string]json.RawMessage) []string {
	out := make([]string, 0, len(doc))
	for key := range doc {
		out = append(out, key)
	}
	return out
}

func windowDistances(result driftmon.Result) []float64 {
	out := make([]float64, len(result.Windows))
	for i, window := range result.Windows {
		out[i] = window.Distance
	}
	return out
}
