package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"

	"graphpulse/src/config"
	"graphpulse/src/estimator"
	"graphpulse/src/mem"
	"graphpulse/src/synth"
)

const maxAttach = 1_000_000

type benchReport struct {
	Edges     uint64  `json:"edges"`
	PeakRSSMB float64 `json:"peak_rss_mb"`
	BudgetMB  float64 `json:"budget_mb"`
	Verdict   string  `json:"verdict"`
}

func bench(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("bench", flag.ContinueOnError)
	flags.SetOutput(stderr)
	stream := flags.Bool("stream", false, "generate the synthetic stream")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if !*stream {
		fmt.Fprintln(stderr, "bench requires --stream")
		return 2
	}
	if flags.NArg() != 1 {
		usage(stderr)
		return 2
	}

	corpus, err := config.Load(flags.Arg(0))
	if err != nil {
		fmt.Fprintf(stderr, "corpus config: %v\n", err)
		return 1
	}
	base, err := loadBaseConfig(flags.Arg(0))
	if err != nil {
		fmt.Fprintf(stderr, "estimator config: %v\n", err)
		return 1
	}
	settings, err := readEstimatorSettings(base, corpus)
	if err != nil {
		fmt.Fprintf(stderr, "estimator config: %v\n", err)
		return 1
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
	if edges > maxInputEdges {
		fmt.Fprintf(stderr, "corpus config: [graph] edges=%d: exceeds max %d\n", edges, maxInputEdges)
		return 2
	}
	if nodes > maxGraphNodes {
		fmt.Fprintf(stderr, "corpus config: [graph] nodes=%d: exceeds max %d\n", nodes, maxGraphNodes)
		return 2
	}
	attach, err := readPositiveInt(corpus, "graph", "attach")
	if err != nil {
		fmt.Fprintf(stderr, "corpus config: %v\n", err)
		return 2
	}

	if attach > maxAttach {
		fmt.Fprintf(stderr, "corpus config: [graph] attach=%d: exceeds max %d\n", attach, maxAttach)
		return 2
	}
	if attach > nodes {
		fmt.Fprintf(stderr, "corpus config: [graph] attach=%d: exceeds nodes=%d\n", attach, nodes)
		return 2
	}
	seed, err := readNonNegativeInt(corpus, "graph", "seed", false)
	if err != nil {
		fmt.Fprintf(stderr, "corpus config: %v\n", err)
		return 2
	}
	budget, err := base.StrictFloat("budget", "max_rss_mb")
	if corpus.Has("budget", "max_rss_mb") {
		budget, err = corpus.StrictFloat("budget", "max_rss_mb")
	}
	if err != nil {
		fmt.Fprintf(stderr, "budget config: %v\n", err)
		return 1
	}
	if err := checkFraction("budget", "max_rss_mb", budget); err != nil {
		fmt.Fprintf(stderr, "budget config: %v\n", err)
		return 1
	}

	before, beforeOK := mem.PeakRSSBytes()
	instance := estimator.New(settings.config, uint64(edges))
	generator := synth.BA{Nodes: nodes, Edges: edges, Attach: attach, Seed: uint64(seed)}
	emitted, err := generator.Generate(func(src, dst uint64) error {
		return instance.AddEdgeChecked(src, dst)
	})
	if err != nil {
		fmt.Fprintf(stderr, "estimator: %v\n", err)
		return 2
	}
	if emitted != uint64(edges) {
		fmt.Fprintf(stderr, "emitted %d edges, expected %d\n", emitted, edges)
		return 1
	}
	peak, peakOK := mem.PeakRSSBytes()
	if beforeOK && before > peak {
		peak = before
	}

	if !beforeOK || !peakOK {
		fmt.Fprintln(stderr, "peak rss unavailable")
	}

	peakMB := float64(peak) / (1024 * 1024)
	verdict := "PASS"
	if !beforeOK || !peakOK || peakMB > budget || budget <= 0 {
		verdict = "FAIL"
	}
	report := benchReport{Edges: emitted, PeakRSSMB: peakMB, BudgetMB: budget, Verdict: verdict}
	if err := json.NewEncoder(stdout).Encode(report); err != nil {
		fmt.Fprintf(stderr, "encode report: %v\n", err)
		return 1
	}
	if verdict == "FAIL" {
		return 1
	}
	return 0
}
