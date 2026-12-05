package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"

	"graphpulse/src/config"
	"graphpulse/src/report"
	"graphpulse/src/web"
)

func reportRegen(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("report", flag.ContinueOnError)
	flags.SetOutput(stderr)
	regen := flags.Bool("regen", false, "regenerate report artifacts")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if !*regen || flags.NArg() != 0 {
		usage(stderr)
		return 2
	}
	var trend report.Trend
	if err := readJSONFile("results/trend.json", &trend); err != nil {
		fmt.Fprintf(stderr, "trend: %v\n", err)
		return 2
	}
	var drift report.Drift
	if err := readJSONFile("results/drift.json", &drift); err != nil {
		fmt.Fprintf(stderr, "drift: %v\n", err)
		return 2
	}
	corpus, err := config.Load("spec/corpus/synthetic-10x.toml")
	if err != nil {
		fmt.Fprintf(stderr, "corpus config: %v\n", err)
		return 2
	}
	budgetRSSMB, err := corpus.StrictFloat("budget", "max_rss_mb")
	if err != nil {
		fmt.Fprintf(stderr, "corpus config: %v\n", err)
		return 2
	}
	if math.IsNaN(budgetRSSMB) || math.IsInf(budgetRSSMB, 0) || budgetRSSMB <= 0 {
		fmt.Fprintf(stderr, "corpus config: [budget] max_rss_mb must be finite and positive\n")
		return 2
	}
	card, err := report.Build(version, trend, drift, budgetRSSMB)
	if err != nil {
		fmt.Fprintf(stderr, "card: %v\n", err)
		return 2
	}
	cardJSON, err := json.MarshalIndent(card, "", "  ")
	if err != nil {
		fmt.Fprintf(stderr, "encode card: %v\n", err)
		return 1
	}
	html, err := web.Render(card)
	if err != nil {
		fmt.Fprintf(stderr, "render: %v\n", err)
		return 1
	}
	if err := os.MkdirAll("results", 0o755); err != nil {
		fmt.Fprintf(stderr, "results directory: %v\n", err)
		return 1
	}
	if err := os.WriteFile("results/card.json", append(cardJSON, '\n'), 0o600); err != nil {
		fmt.Fprintf(stderr, "write card: %v\n", err)
		return 1
	}
	if err := os.WriteFile("results/report.html", html, 0o600); err != nil {
		fmt.Fprintf(stderr, "write report: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "report verdict=%s reasons=%d card=results/card.json html=results/report.html\n", card.Verdict, len(card.VerdictReasons))
	if card.Verdict != "PASS" {
		return 1
	}
	return 0
}

func readJSONFile(path string, out any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(out); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return errors.New("trailing data")
	}
	return nil
}
