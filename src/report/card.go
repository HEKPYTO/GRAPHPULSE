package report

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
)

const ProtocolVersion = "0.1"

type Trend struct {
	InputSHA256 string     `json:"input_sha256"`
	Edges       uint64     `json:"edges"`
	Skipped     uint64     `json:"skipped"`
	Label       string     `json:"label"`
	CodeCommit  string     `json:"code_commit"`
	BudgetEdges uint64     `json:"budget_edges"`
	Bins        []TrendBin `json:"bins"`
	RHAS        RHAS       `json:"rhas"`
}

type TrendBin struct {
	Lower     uint64     `json:"lower"`
	Upper     uint64     `json:"upper"`
	NDCC      float64    `json:"ndcc"`
	WDCC      float64    `json:"wdcc"`
	NDCCTri   [2]float64 `json:"ndcc_interval"`
	WDCCTri   [2]float64 `json:"wdcc_interval"`
	Valid     bool       `json:"valid"`
	HeadNodes int        `json:"head_nodes"`
	TailNodes int        `json:"tail_nodes"`
}

type RHAS struct {
	NDCC float64 `json:"ndcc"`
	WDCC float64 `json:"wdcc"`
}

type Drift struct {
	Fired           bool    `json:"fired"`
	Window          int     `json:"window"`
	StartEdge       uint64  `json:"start_edge"`
	EndEdge         uint64  `json:"end_edge"`
	WindowEdges     int     `json:"window_edges"`
	BudgetEdges     uint64  `json:"budget_edges"`
	Seed            uint64  `json:"seed"`
	Distance        float64 `json:"distance"`
	Threshold       float64 `json:"threshold"`
	BaselineWindows int     `json:"baseline_windows"`
	Warning         string  `json:"warning"`
}

type Card struct {
	Version         string     `json:"version"`
	ProtocolVersion string     `json:"protocol_version"`
	CodeCommit      string     `json:"code_commit"`
	Input           CardInput  `json:"input"`
	Memory          CardMemory `json:"memory"`
	Window          CardWindow `json:"window"`
	Seed            uint64     `json:"seed"`
	Bins            []CardBin  `json:"bins"`
	RHAS            RHAS       `json:"rhas"`
	Alert           Drift      `json:"alert"`
	Verdict         string     `json:"verdict"`
	VerdictReasons  []string   `json:"verdict_reasons"`
}

type CardInput struct {
	SHA256  string `json:"sha256"`
	Edges   uint64 `json:"edges"`
	Skipped uint64 `json:"skipped"`
	Label   string `json:"label"`
}

type CardMemory struct {
	BudgetEdges   uint64  `json:"budget_edges"`
	DeclaredRSSMB float64 `json:"declared_rss_mb"`
}

type CardWindow struct {
	Index     int    `json:"index"`
	Edges     int    `json:"edges"`
	StartEdge uint64 `json:"start_edge"`
	EndEdge   uint64 `json:"end_edge"`
}

type CardBin struct {
	Lower     uint64     `json:"lower"`
	Upper     uint64     `json:"upper"`
	NDCC      float64    `json:"ndcc"`
	WDCC      float64    `json:"wdcc"`
	NDCCTri   [2]float64 `json:"ndcc_interval"`
	WDCCTri   [2]float64 `json:"wdcc_interval"`
	Valid     bool       `json:"valid"`
	HeadNodes int        `json:"head_nodes"`
	TailNodes int        `json:"tail_nodes"`
}

type distance float64

func (value distance) MarshalJSON() ([]byte, error) {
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

func (value RHAS) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		NDCC distance `json:"ndcc"`
		WDCC distance `json:"wdcc"`
	}{distance(value.NDCC), distance(value.WDCC)})
}

func (value *RHAS) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return errors.New("rhas is null")
	}
	var raw struct {
		NDCC json.RawMessage `json:"ndcc"`
		WDCC json.RawMessage `json:"wdcc"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	ndcc, err := parseDistance(raw.NDCC)
	if err != nil {
		return fmt.Errorf("rhas ndcc: %w", err)
	}
	wdcc, err := parseDistance(raw.WDCC)
	if err != nil {
		return fmt.Errorf("rhas wdcc: %w", err)
	}
	value.NDCC = ndcc
	value.WDCC = wdcc
	return nil
}

func parseDistance(raw json.RawMessage) (float64, error) {
	if len(raw) == 0 {
		return 0, errors.New("missing value")
	}
	if raw[0] == '"' {
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return 0, err
		}
		switch text {
		case "NaN":
			return math.NaN(), nil
		case "Inf":
			return math.Inf(1), nil
		case "-Inf":
			return math.Inf(-1), nil
		default:
			return 0, fmt.Errorf("invalid value %q", text)
		}
	}
	var value float64
	if err := json.Unmarshal(raw, &value); err != nil {
		return 0, err
	}
	return value, nil
}

func Build(version string, trend Trend, drift Drift, declaredRSSMB float64) (Card, error) {
	if math.IsNaN(declaredRSSMB) || math.IsInf(declaredRSSMB, 0) {
		return Card{}, errors.New("declared_rss_mb must be finite")
	}
	bins := append([]TrendBin(nil), trend.Bins...)
	sort.Slice(bins, func(i, j int) bool {
		if bins[i].Lower == bins[j].Lower {
			return bins[i].Upper < bins[j].Upper
		}
		return bins[i].Lower < bins[j].Lower
	})
	cardBins := make([]CardBin, 0, len(bins))
	for _, bin := range bins {
		cardBins = append(cardBins, CardBin{
			Lower: bin.Lower, Upper: bin.Upper, NDCC: bin.NDCC, WDCC: bin.WDCC,
			NDCCTri: bin.NDCCTri, WDCCTri: bin.WDCCTri, Valid: bin.Valid,
			HeadNodes: bin.HeadNodes, TailNodes: bin.TailNodes,
		})
	}
	commit := trend.CodeCommit
	if commit == "" {
		commit = "dev"
	}
	label := trend.Label
	if label == "" {
		label = "unknown"
	}
	reasons := make([]string, 0, 5)
	if !drift.Fired {
		reasons = append(reasons, "drift alert did not fire")
	}
	if !(drift.Distance > drift.Threshold) {
		reasons = append(reasons, fmt.Sprintf("alert distance %g does not exceed threshold %g", drift.Distance, drift.Threshold))
	}
	for _, check := range []struct {
		name  string
		value float64
	}{{"ndcc", trend.RHAS.NDCC}, {"wdcc", trend.RHAS.WDCC}} {
		if math.IsNaN(check.value) || math.IsInf(check.value, 0) {
			reasons = append(reasons, fmt.Sprintf("rhas %s is not finite", check.name))
		} else if check.value > 0.5 {
			reasons = append(reasons, fmt.Sprintf("rhas %s %g exceeds 0.5", check.name, check.value))
		}
	}
	verdict := "FAIL"
	if len(reasons) == 0 {
		verdict = "PASS"
	}
	return Card{
		Version: version, ProtocolVersion: ProtocolVersion, CodeCommit: commit,
		Input:  CardInput{SHA256: trend.InputSHA256, Edges: trend.Edges, Skipped: trend.Skipped, Label: label},
		Memory: CardMemory{BudgetEdges: trend.BudgetEdges, DeclaredRSSMB: declaredRSSMB},
		Window: CardWindow{Index: drift.Window, Edges: drift.WindowEdges, StartEdge: drift.StartEdge, EndEdge: drift.EndEdge},
		Seed:   drift.Seed, Bins: cardBins, RHAS: trend.RHAS, Alert: drift,
		Verdict: verdict, VerdictReasons: reasons,
	}, nil
}
