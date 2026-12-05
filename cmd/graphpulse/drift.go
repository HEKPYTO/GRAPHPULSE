package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"graphpulse/src/config"
	driftmon "graphpulse/src/drift"
	"graphpulse/src/synth"
)

const maxWedgePairs = 10_000_000

type driftAlertReport struct {
	Fired           bool        `json:"fired"`
	Window          int         `json:"window"`
	StartEdge       uint64      `json:"start_edge"`
	EndEdge         uint64      `json:"end_edge"`
	WindowEdges     int         `json:"window_edges"`
	BudgetEdges     uint64      `json:"budget_edges"`
	Seed            uint64      `json:"seed"`
	Distance        reportFloat `json:"distance"`
	Threshold       reportFloat `json:"threshold"`
	BaselineWindows int         `json:"baseline_windows"`
	Warning         string      `json:"warning"`
}

func runDrift(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("drift", flag.ContinueOnError)
	flags.SetOutput(stderr)
	corpusPath := flags.String("inject", "", "drift corpus config path")
	reportPath := flags.String("report", "", "report output path")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		usage(stderr)
		return 2
	}
	if *corpusPath == "" {
		fmt.Fprintln(stderr, "drift requires --inject")
		return 2
	}

	corpus, err := config.Load(*corpusPath)
	if err != nil {
		fmt.Fprintf(stderr, "corpus config: %v\n", err)
		return 2
	}
	base, err := loadBaseConfig(*corpusPath)
	if err != nil {
		fmt.Fprintf(stderr, "estimator config: %v\n", err)
		return 2
	}
	settings, err := readEstimatorSettings(base, corpus)
	if err != nil {
		fmt.Fprintf(stderr, "estimator config: %v\n", err)
		return 2
	}
	delta, eta, err := readRHAS(base, corpus)
	if err != nil {
		fmt.Fprintf(stderr, "accuracy config: %v\n", err)
		return 2
	}
	nodes, err := readPositiveInt(corpus, "graph", "nodes")
	if err != nil {
		fmt.Fprintf(stderr, "corpus config: %v\n", err)
		return 2
	}
	edges, err := readPositiveInt(corpus, "graph", "edges")
	if err != nil {
		fmt.Fprintf(stderr, "corpus config: %v\n", err)
		return 2
	}
	attach, err := readPositiveInt(corpus, "graph", "attach")
	if err != nil {
		fmt.Fprintf(stderr, "corpus config: %v\n", err)
		return 2
	}
	graphSeed, err := readPositiveInt(corpus, "graph", "seed")
	if err != nil {
		fmt.Fprintf(stderr, "corpus config: %v\n", err)
		return 2
	}
	windowEdges, err := readPositiveInt(corpus, "window", "edges")
	if err != nil {
		fmt.Fprintf(stderr, "corpus config: %v\n", err)
		return 2
	}
	baselineWindows, err := readPositiveInt(corpus, "window", "baseline_windows")
	if err != nil {
		fmt.Fprintf(stderr, "corpus config: %v\n", err)
		return 2
	}
	if edges > maxInputEdges {
		fmt.Fprintf(stderr, "corpus config: [graph] edges=%d: exceeds max %d\n", edges, maxInputEdges)
		return 2
	}
	if nodes > maxGraphNodes {
		fmt.Fprintf(stderr, "corpus config: [graph] nodes=%d: exceeds max %d\n", nodes, maxGraphNodes)
		return 2
	}
	if windowEdges > maxWindowEdges {
		fmt.Fprintf(stderr, "corpus config: [window] edges=%d: exceeds max %d\n", windowEdges, maxWindowEdges)
		return 2
	}
	if baselineWindows > maxBaselineWindows {
		fmt.Fprintf(stderr, "corpus config: [window] baseline_windows=%d: exceeds max %d\n", baselineWindows, maxBaselineWindows)
		return 2
	}
	threshold, err := corpus.StrictFloat("window", "threshold")
	if err != nil {
		fmt.Fprintf(stderr, "corpus config: %v\n", err)
		return 2
	}
	if err := checkFraction("window", "threshold", threshold); err != nil {
		fmt.Fprintf(stderr, "corpus config: %v\n", err)
		return 2
	}
	degreeLow, err := readPositiveInt(corpus, "inject", "degree_low")
	if err != nil {
		fmt.Fprintf(stderr, "corpus config: %v\n", err)
		return 2
	}
	degreeHigh, err := readPositiveInt(corpus, "inject", "degree_high")
	if err != nil {
		fmt.Fprintf(stderr, "corpus config: %v\n", err)
		return 2
	}
	if degreeHigh < degreeLow {
		fmt.Fprintf(stderr, "corpus config: [inject] degree_high=%d: expected >= degree_low=%d\n", degreeHigh, degreeLow)
		return 2
	}
	wedgePairs, err := readNonNegativeInt(corpus, "inject", "wedge_pairs", false)
	if err != nil {
		fmt.Fprintf(stderr, "corpus config: %v\n", err)
		return 2
	}

	if wedgePairs > maxWedgePairs {
		fmt.Fprintf(stderr, "corpus config: [inject] wedge_pairs=%d: exceeds max %d\n", wedgePairs, maxWedgePairs)
		return 2
	}
	injectSeed, err := readPositiveInt(corpus, "inject", "seed")
	if err != nil {
		fmt.Fprintf(stderr, "corpus config: %v\n", err)
		return 2
	}

	generator := synth.Drift{
		BA: synth.BA{
			Nodes:  nodes,
			Edges:  edges,
			Attach: attach,
			Seed:   uint64(graphSeed),
		},
		DegreeLow:     degreeLow,
		DegreeHigh:    degreeHigh,
		WedgePairs:    wedgePairs,
		InjectionSeed: uint64(injectSeed),
	}
	monitorConfig := driftmon.Config{
		WindowEdges:     windowEdges,
		BaselineWindows: baselineWindows,
		Threshold:       threshold,
		Delta:           delta,
		Eta:             eta,
		Seed:            uint64(injectSeed),
		Estimator:       settings.config,
	}
	result, err := driftmon.Monitor(monitorConfig, func(emit func(src, dst uint64) error) error {
		_, err := generator.Generate(emit)
		return err
	})
	if err != nil {
		fmt.Fprintf(stderr, "drift monitor: %v\n", err)
		return 1
	}

	report := driftAlertReport{
		Fired:           result.Alert.Fired,
		Window:          result.Alert.Window,
		StartEdge:       result.Alert.StartEdge,
		EndEdge:         result.Alert.EndEdge,
		WindowEdges:     result.Alert.WindowEdges,
		BudgetEdges:     result.Alert.BudgetEdges,
		Seed:            result.Alert.Seed,
		Distance:        reportFloat(result.Alert.Distance),
		Threshold:       reportFloat(result.Alert.Threshold),
		BaselineWindows: result.Alert.BaselineWindows,
		Warning:         result.Alert.Warning,
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		fmt.Fprintf(stderr, "encode report: %v\n", err)
		return 1
	}
	if *reportPath != "" {
		if err := os.MkdirAll(filepath.Dir(*reportPath), 0o755); err != nil {
			fmt.Fprintf(stderr, "report directory: %v\n", err)
			return 1
		}
		if err := writeFileAtomic(*reportPath, data); err != nil {
			fmt.Fprintf(stderr, "write report: %v\n", err)
			return 1
		}
	}

	distances := make([]string, len(result.Windows))
	for i, window := range result.Windows {
		distances[i] = fmt.Sprintf("%d:%v", window.Index, window.Distance)
	}
	fmt.Fprintf(stdout, "drift %s edges=%d windows=%d fired=%t window=%d distance=%v threshold=%v distances=[%s]\n",
		corpus.String("graph", "name"), result.Edges, len(result.Windows), report.Fired, report.Window,
		float64(report.Distance), float64(report.Threshold), strings.Join(distances, ","))
	if report.Fired {
		return 0
	}
	return 1
}
