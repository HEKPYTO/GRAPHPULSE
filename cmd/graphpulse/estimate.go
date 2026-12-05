package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"math/bits"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"

	"graphpulse/src/config"
	"graphpulse/src/estimator"
	"graphpulse/src/ingest"
	"graphpulse/src/oracle"
	"graphpulse/src/rhas"
)

const maxExactEdges = 5000000
const maxExactNodes = 1000000
const maxInputEdges = 100_000_000
const maxGraphNodes = 10_000_000
const maxWindowEdges = 10_000_000
const maxBaselineWindows = 1000

type jsonBin struct {
	Lower     uint64      `json:"lower"`
	Upper     uint64      `json:"upper"`
	NDCC      *float64    `json:"ndcc,omitempty"`
	WDCC      *float64    `json:"wdcc,omitempty"`
	NDCCTri   *[2]float64 `json:"ndcc_interval,omitempty"`
	WDCCTri   *[2]float64 `json:"wdcc_interval,omitempty"`
	Valid     bool        `json:"valid"`
	HeadNodes int         `json:"head_nodes"`
	TailNodes int         `json:"tail_nodes"`
}

type jsonReport struct {
	InputSHA256     string           `json:"input_sha256"`
	Edges           uint64           `json:"edges"`
	Skipped         uint64           `json:"skipped"`
	Label           string           `json:"label"`
	CodeCommit      string           `json:"code_commit"`
	EstimatorConfig estimator.Config `json:"estimator_config"`
	BudgetEdges     uint64           `json:"budget_edges"`
	Tau             uint64           `json:"tau"`
	Bins            []jsonBin        `json:"bins"`
	RHAS            any              `json:"rhas"`
	ExactBins       []jsonBin        `json:"exact_bins,omitempty"`
}

type reportFloat float64

type rhasReport struct {
	NDCC reportFloat `json:"ndcc"`
	WDCC reportFloat `json:"wdcc"`
}

func (value reportFloat) MarshalJSON() ([]byte, error) {
	switch {
	case math.IsInf(float64(value), 1):
		return []byte(`"Inf"`), nil
	case math.IsInf(float64(value), -1):
		return []byte(`"-Inf"`), nil
	case math.IsNaN(float64(value)):
		return []byte(`"NaN"`), nil
	default:
		return json.Marshal(float64(value))
	}
}

func estimate(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("estimate", flag.ContinueOnError)
	flags.SetOutput(stderr)
	corpusPath := flags.String("corpus", "", "corpus config path")
	reportPath := flags.String("report", "", "report output path")
	inputOverride := flags.String("input", "", "input edge file")
	exactRequested := flags.Bool("exact", false, "compute exact bins")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		usage(stderr)
		return 2
	}
	if *corpusPath == "" {
		fmt.Fprintln(stderr, "estimate requires --corpus")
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
	if err := validateEstimateCorpus(corpus, *inputOverride); err != nil {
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
	nodes, err := readPositiveInt(corpus, "graph", "nodes")
	if err != nil {
		fmt.Fprintf(stderr, "corpus config: %v\n", err)
		return 2
	}
	exact := *exactRequested || configTrue(corpus, "exact")
	var delta, eta float64
	if exact {
		var err error
		delta, eta, err = readRHAS(base, corpus)
		if err != nil {
			fmt.Fprintf(stderr, "accuracy config: %v\n", err)
			return 2
		}
		if edges > maxExactEdges || nodes > maxExactNodes {
			fmt.Fprintf(stderr, "--exact requires at most %d edges and %d nodes; declared %d edges and %d nodes\n", maxExactEdges, maxExactNodes, edges, nodes)
			return 2
		}
	}
	input := *inputOverride
	if input == "" {
		input = corpus.String("graph", "local_path")
	}
	if input == "-" && exact {
		fmt.Fprintln(stderr, "--exact requires a file input")
		return 2
	}
	if input != "-" {
		if _, err := os.Stat(input); err != nil {
			pinned := corpus.String("graph", "sha256")
			fmt.Fprintf(stderr, "missing input %s; pinned sha256 %s; run scripts/fetch-corpus.sh %s\n", input, pinned, *corpusPath)
			return 2
		}
	}

	limits := ingest.DefaultLimits
	limits.MaxEdges = uint64(edges)
	reader, err := ingest.OpenWithLimits(input, limits)
	if err != nil {
		fmt.Fprintf(stderr, "open input: %v\n", err)
		return 2
	}
	estimatorInstance := estimator.New(settings.config, uint64(edges))
	for {
		edge, ok, err := reader.Next()
		if err != nil {
			_ = reader.Close()
			if errors.Is(err, ingest.ErrLimit) && strings.Contains(err.Error(), "edge limit exceeded") {
				fmt.Fprintf(stderr, "edge count exceeds declared %d: %v\n", edges, err)
			} else {
				fmt.Fprintf(stderr, "read input: %v\n", err)
			}
			return 2
		}
		if !ok {
			break
		}
		if err := estimatorInstance.AddEdgeChecked(edge.Src, edge.Dst); err != nil {
			_ = reader.Close()
			fmt.Fprintf(stderr, "estimator: %v\n", err)
			return 2
		}
	}
	if err := reader.Close(); err != nil {
		fmt.Fprintf(stderr, "close input: %v\n", err)
		return 2
	}

	digest := hex.EncodeToString(reader.SHA256[:])
	if pinned := corpus.String("graph", "sha256"); pinned != "" && pinned != digest {
		fmt.Fprintf(stderr, "input sha256 mismatch: got %s, pinned %s\n", digest, pinned)
		return 1
	}
	if reader.Edges != uint64(edges) {
		if input == "-" {
			fmt.Fprintf(stderr, "stdin edge count: read %d, declared cap %d\n", reader.Edges, edges)
		} else {
			fmt.Fprintf(stderr, "edge count mismatch: read %d, declared %d\n", reader.Edges, edges)
			return 2
		}
	}
	label := corpus.String("graph", "source_label")
	if label == "" {
		label = corpus.String("graph", "name")
	}
	if label == "" {
		label = "unknown"
	}
	result := estimatorInstance.Finish()
	report := jsonReport{
		InputSHA256:     digest,
		Edges:           result.Edges,
		Skipped:         reader.Skipped,
		Label:           label,
		CodeCommit:      buildCodeCommit(),
		EstimatorConfig: settings.config,
		BudgetEdges:     result.BudgetEdges,
		Tau:             result.Tau,
		Bins:            convertBins(result.Bins),
		RHAS:            rhasReport{NDCC: reportFloat(math.NaN()), WDCC: reportFloat(math.NaN())},
	}

	if exact {
		graph, err := oracle.LoadLimited(input, maxExactNodes, maxExactEdges, 1_000_000)
		if err != nil {
			fmt.Fprintf(stderr, "exact graph: %v\n", err)
			return 2
		}
		exactBins := graph.Bins(^uint64(0))
		report.ExactBins = convertBins(exactBins)
		report.RHAS = rhasReport{
			NDCC: reportFloat(rhas.Distance(binValues(result.Bins, false), binValues(exactBins, false), delta, eta)),
			WDCC: reportFloat(rhas.Distance(binValues(result.Bins, true), binValues(exactBins, true), delta, eta)),
		}
	}

	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		fmt.Fprintf(stderr, "encode report: %v\n", err)
		return 1
	}
	if *reportPath != "" {
		if err := os.MkdirAll(filepath.Dir(*reportPath), 0o755); err != nil {
			fmt.Fprintf(stderr, "report directory: %v\n", err)
			return 2
		}
		if err := writeFileAtomic(*reportPath, data); err != nil {
			fmt.Fprintf(stderr, "write report: %v\n", err)
			return 2
		}
	}
	fmt.Fprintf(stdout, "estimate %s edges=%d bins=%d rhas=%s\n", corpus.String("graph", "name"), result.Edges, len(result.Bins), summarizeRHAS(report.RHAS))
	return 0
}

func convertBins(bins []estimator.Bin) []jsonBin {
	converted := make([]jsonBin, 0, len(bins))
	for _, bin := range bins {
		item := jsonBin{Lower: bin.Lower, Upper: bin.Upper, Valid: bin.Valid, HeadNodes: bin.HeadNodes, TailNodes: bin.TailNodes}
		if bin.Valid {
			ndcc := bin.NDCC
			wdcc := bin.WDCC
			ndccInterval := bin.NDCCTri
			wdccInterval := bin.WDCCTri
			item.NDCC = &ndcc
			item.WDCC = &wdcc
			item.NDCCTri = &ndccInterval
			item.WDCCTri = &wdccInterval
		}
		converted = append(converted, item)
	}
	return converted
}

func binValues(bins []estimator.Bin, wedge bool) map[int]float64 {
	values := make(map[int]float64, len(bins))
	for _, bin := range bins {
		if !bin.Valid {
			continue
		}
		index := bits.TrailingZeros64(bin.Lower)
		if wedge {
			values[index] = bin.WDCC
		} else {
			values[index] = bin.NDCC
		}
	}
	return values
}

func summarizeRHAS(value any) string {
	distances, ok := value.(rhasReport)
	if !ok {
		return "none"
	}
	return fmt.Sprintf("ndcc=%v wdcc=%v", float64(distances.NDCC), float64(distances.WDCC))
}

func buildCodeCommit() string {
	info, ok := debug.ReadBuildInfo()
	if ok {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" && setting.Value != "" {
				return setting.Value
			}
		}
	}
	return "dev"
}
