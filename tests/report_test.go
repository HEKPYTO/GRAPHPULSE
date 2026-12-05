package tests

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"graphpulse/src/report"
)

func reportTrend() report.Trend {
	return report.Trend{
		InputSHA256:     strings.Repeat("a", 64),
		EstimatorConfig: report.EstimatorConfig{Seed: 7},
		Edges:           14484,
		Skipped:         3,
		Label:           "sample graph",
		CodeCommit:      "abc123",
		BudgetEdges:     1447,
		Bins: []report.TrendBin{
			{Lower: 8, Upper: 16, NDCC: 0.7, WDCC: 0.6, NDCCTri: [2]float64{0.5, 0.9}, WDCCTri: [2]float64{0.4, 0.8}, Valid: true, HeadNodes: 12, TailNodes: 4},
			{Lower: 2, Upper: 4, NDCC: 0.2, WDCC: 0.3, NDCCTri: [2]float64{0.1, 0.4}, WDCCTri: [2]float64{0.2, 0.5}, Valid: true, HeadNodes: 8, TailNodes: 1},
		},
		RHAS: report.RHAS{NDCC: 0.21, WDCC: 0.33},
	}
}

func reportDrift() report.Drift {
	return report.Drift{
		Fired: true, Window: 3, StartEdge: 12000, EndEdge: 14500, WindowEdges: 2500,
		BudgetEdges: 1447, Seed: 42, Distance: 0.372, Threshold: 0.2, BaselineWindows: 4,
	}
}

func assertJSONKeys(t *testing.T, value map[string]json.RawMessage, keys ...string) {
	t.Helper()
	for _, key := range keys {
		if _, ok := value[key]; !ok {
			t.Fatalf("missing JSON key %q", key)
		}
	}
}

func unmarshalObject(t *testing.T, data []byte) map[string]json.RawMessage {
	t.Helper()
	var value map[string]json.RawMessage
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestBuildCardHasRequiredFields(t *testing.T) {
	card, err := report.Build("v0.1.0-dev", reportTrend(), reportDrift(), 256)
	if err != nil {
		t.Fatal(err)
	}
	if card.Verdict != "PASS" || len(card.VerdictReasons) != 0 {
		t.Fatalf("verdict=%s reasons=%v", card.Verdict, card.VerdictReasons)
	}
	if card.ProtocolVersion != "0.1" || card.CodeCommit != "abc123" || card.Seed != 7 || card.Alert.Seed != 42 {
		t.Fatalf("card header=%+v", card)
	}
	if card.Bins[0].Lower != 2 || card.Bins[1].Lower != 8 {
		t.Fatalf("bins not sorted: %+v", card.Bins)
	}
	data, err := json.Marshal(card)
	if err != nil {
		t.Fatal(err)
	}
	doc := unmarshalObject(t, data)
	assertJSONKeys(t, doc, "version", "protocol_version", "code_commit", "input", "memory", "window", "seed", "bins", "rhas", "alert", "verdict", "verdict_reasons")
	assertJSONKeys(t, unmarshalObject(t, doc["input"]), "sha256", "edges", "skipped", "label")
	assertJSONKeys(t, unmarshalObject(t, doc["memory"]), "budget_edges", "budget_rss_mb")
	assertJSONKeys(t, unmarshalObject(t, doc["window"]), "index", "edges", "start_edge", "end_edge")
	assertJSONKeys(t, unmarshalObject(t, doc["rhas"]), "ndcc", "wdcc")
	assertJSONKeys(t, unmarshalObject(t, doc["alert"]), "fired", "window", "start_edge", "end_edge", "window_edges", "budget_edges", "seed", "distance", "threshold", "baseline_windows", "warning")
	var bins []map[string]json.RawMessage
	if err := json.Unmarshal(doc["bins"], &bins); err != nil {
		t.Fatal(err)
	}
	assertJSONKeys(t, bins[0], "lower", "upper", "ndcc", "wdcc", "ndcc_interval", "wdcc_interval", "head_nodes", "tail_nodes")
}

func TestBuildRequiresEstimatorSeed(t *testing.T) {
	trend := reportTrend()
	trend.EstimatorConfig.Seed = 0
	if _, err := report.Build("v0.1.0-dev", trend, reportDrift(), 256); err == nil {
		t.Fatal("missing estimator seed accepted")
	}
}

func TestBuildCardFailVerdicts(t *testing.T) {
	tests := []struct {
		name   string
		change func(*report.Trend, *report.Drift)
		reason string
	}{
		{"not fired", func(_ *report.Trend, drift *report.Drift) { drift.Fired = false }, "did not fire"},
		{"distance equal", func(_ *report.Trend, drift *report.Drift) { drift.Distance = drift.Threshold }, "does not exceed"},
		{"ndcc nan", func(trend *report.Trend, _ *report.Drift) { trend.RHAS.NDCC = math.NaN() }, "rhas ndcc is not finite"},
		{"wdcc inf", func(trend *report.Trend, _ *report.Drift) { trend.RHAS.WDCC = math.Inf(1) }, "rhas wdcc is not finite"},
		{"ndcc high", func(trend *report.Trend, _ *report.Drift) { trend.RHAS.NDCC = 0.75 }, "exceeds 0.5"},
		{"wdcc high", func(trend *report.Trend, _ *report.Drift) { trend.RHAS.WDCC = 0.51 }, "exceeds 0.5"},
	}
	for _, item := range tests {
		t.Run(item.name, func(t *testing.T) {
			trend, drift := reportTrend(), reportDrift()
			item.change(&trend, &drift)
			card, err := report.Build("v0.1.0-dev", trend, drift, 256)
			if err != nil {
				t.Fatal(err)
			}
			if card.Verdict != "FAIL" || len(card.VerdictReasons) == 0 {
				t.Fatalf("verdict=%s reasons=%v", card.Verdict, card.VerdictReasons)
			}
			found := false
			for _, reason := range card.VerdictReasons {
				if strings.Contains(reason, item.reason) {
					found = true
				}
			}
			if !found {
				t.Fatalf("reasons=%v missing %q", card.VerdictReasons, item.reason)
			}
			if _, err := json.Marshal(card); err != nil {
				t.Fatalf("card cannot be encoded: %v", err)
			}
		})
	}
}

func TestBuildRejectsInvalidEvidence(t *testing.T) {
	tests := []struct {
		name   string
		change func(*report.Trend, *report.Drift, *float64)
		reason string
	}{
		{"rss negative", func(_ *report.Trend, _ *report.Drift, rss *float64) { *rss = -1 }, "budget rss"},
		{"rss nan", func(_ *report.Trend, _ *report.Drift, rss *float64) { *rss = math.NaN() }, "budget rss"},
		{"threshold negative", func(_ *report.Trend, drift *report.Drift, _ *float64) { drift.Threshold = -1 }, "alert threshold"},
		{"threshold nan", func(_ *report.Trend, drift *report.Drift, _ *float64) { drift.Threshold = report.Distance(math.NaN()) }, "alert threshold"},
		{"no valid bins", func(trend *report.Trend, _ *report.Drift, _ *float64) { trend.Bins = nil }, "no valid bins"},
		{"bin ndcc nan", func(trend *report.Trend, _ *report.Drift, _ *float64) { trend.Bins[0].NDCC = math.NaN() }, "ndcc=NaN"},
		{"bin interval nan", func(trend *report.Trend, _ *report.Drift, _ *float64) { trend.Bins[0].NDCCTri[1] = math.NaN() }, "ndcc_interval high"},
		{"bin interval unordered", func(trend *report.Trend, _ *report.Drift, _ *float64) { trend.Bins[0].WDCCTri = [2]float64{0.9, 0.2} }, "interval is not ordered"},
		{"rhas negative", func(trend *report.Trend, _ *report.Drift, _ *float64) { trend.RHAS.NDCC = -0.1 }, "rhas ndcc -0.1 is negative"},
		{"rhas missing", func(trend *report.Trend, _ *report.Drift, _ *float64) { trend.RHAS = report.RHAS{} }, "rhas missing"},
		{"distance inf", func(_ *report.Trend, drift *report.Drift, _ *float64) { drift.Distance = report.Distance(math.Inf(1)) }, "drift distance is not finite"},
		{"distance nan", func(_ *report.Trend, drift *report.Drift, _ *float64) { drift.Distance = report.Distance(math.NaN()) }, "drift distance is not finite"},
		{"sha missing", func(trend *report.Trend, _ *report.Drift, _ *float64) { trend.InputSHA256 = "" }, "input sha256 is missing"},
		{"trend edges zero", func(trend *report.Trend, _ *report.Drift, _ *float64) { trend.Edges = 0 }, "trend edges 0"},
		{"trend budget zero", func(trend *report.Trend, _ *report.Drift, _ *float64) { trend.BudgetEdges = 0 }, "trend budget edges 0"},
		{"window edges zero", func(_ *report.Trend, drift *report.Drift, _ *float64) { drift.WindowEdges = 0 }, "window edges 0"},
		{"window budget zero", func(_ *report.Trend, drift *report.Drift, _ *float64) { drift.BudgetEdges = 0 }, "window budget edges 0"},
		{"baseline windows zero", func(_ *report.Trend, drift *report.Drift, _ *float64) { drift.BaselineWindows = 0 }, "baseline windows 0"},
		{"alert window negative", func(_ *report.Trend, drift *report.Drift, _ *float64) { drift.Window = -1 }, "alert window -1"},
		{"reversed edge span", func(_ *report.Trend, drift *report.Drift, _ *float64) { drift.StartEdge, drift.EndEdge = 100, 99 }, "end before start"},
		{"start edge zero", func(_ *report.Trend, drift *report.Drift, _ *float64) { drift.StartEdge = 0 }, "start edge must be positive"},
		{"bin bounds equal", func(trend *report.Trend, _ *report.Drift, _ *float64) { trend.Bins[0].Upper = trend.Bins[0].Lower }, "lower must be less than upper"},
	}
	for _, item := range tests {
		t.Run(item.name, func(t *testing.T) {
			trend, drift, rss := reportTrend(), reportDrift(), 256.0
			item.change(&trend, &drift, &rss)
			card, err := report.Build("v0.1.0-dev", trend, drift, rss)
			if err != nil {
				t.Fatal(err)
			}
			if card.Verdict == "PASS" {
				t.Fatalf("invalid evidence passed: %+v", card)
			}
			found := false
			for _, reason := range card.VerdictReasons {
				if strings.Contains(reason, item.reason) {
					found = true
				}
			}
			if !found {
				t.Fatalf("reasons=%v missing %q", card.VerdictReasons, item.reason)
			}
		})
	}
}

func buildGraphpulseBinary(t *testing.T) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "graphpulse")
	build := exec.Command("go", "build", "-o", binary, "./cmd/graphpulse")
	build.Dir = filepath.Dir(cwd(t))
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build failed: %v, output: %s", err, output)
	}
	return binary
}

func runReportBinary(t *testing.T, binary, dir string, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command(binary, args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return stdout.String(), stderr.String(), 0
	}
	var exitError *exec.ExitError
	if errors.As(err, &exitError) {
		return stdout.String(), stderr.String(), exitError.ExitCode()
	}
	t.Fatalf("run failed: %v, stderr: %s", err, stderr.String())
	return "", "", -1
}

func copyReportFile(t *testing.T, src, dst string) {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestReportRegenByteIdenticalAndExitCodes(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Dir(cwd(t))
	copyReportFile(t, filepath.Join(repo, "results", "trend.json"), filepath.Join(root, "results", "trend.json"))
	copyReportFile(t, filepath.Join(repo, "tests", "testdata", "drift.json"), filepath.Join(root, "results", "drift.json"))
	copyReportFile(t, filepath.Join(repo, "spec", "corpus", "synthetic-10x.toml"), filepath.Join(root, "spec", "corpus", "synthetic-10x.toml"))
	binary := buildGraphpulseBinary(t)

	stdout, stderr, code := runReportBinary(t, binary, root, "report", "--regen")
	if code != 0 || !strings.Contains(stdout, "verdict=PASS") || strings.Count(stdout, "\n") != 1 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	firstCard, err := os.ReadFile(filepath.Join(root, "results", "card.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cardDoc report.Card
	if err := json.Unmarshal(firstCard, &cardDoc); err != nil {
		t.Fatal(err)
	}
	if cardDoc.Seed != 42 || cardDoc.Alert.Seed != 42 || cardDoc.Memory.BudgetRSSMB != 256 {
		t.Fatalf("card seed=%d alert seed=%d rss=%g", cardDoc.Seed, cardDoc.Alert.Seed, cardDoc.Memory.BudgetRSSMB)
	}
	firstHTML, err := os.ReadFile(filepath.Join(root, "results", "report.html"))
	if err != nil {
		t.Fatal(err)
	}
	firstCardSum := sha256.Sum256(firstCard)
	firstHTMLSum := sha256.Sum256(firstHTML)

	stdout, stderr, code = runReportBinary(t, binary, root, "report", "--regen")
	if code != 0 || !strings.Contains(stdout, "verdict=PASS") || strings.Count(stdout, "\n") != 1 {
		t.Fatalf("second regen: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	secondCard, err := os.ReadFile(filepath.Join(root, "results", "card.json"))
	if err != nil {
		t.Fatal(err)
	}
	secondHTML, err := os.ReadFile(filepath.Join(root, "results", "report.html"))
	if err != nil {
		t.Fatal(err)
	}
	secondCardSum := sha256.Sum256(secondCard)
	secondHTMLSum := sha256.Sum256(secondHTML)
	if hex.EncodeToString(firstCardSum[:]) != hex.EncodeToString(secondCardSum[:]) || hex.EncodeToString(firstHTMLSum[:]) != hex.EncodeToString(secondHTMLSum[:]) {
		t.Fatalf("regen differs: card %s vs %s, html %s vs %s",
			hex.EncodeToString(firstCardSum[:]), hex.EncodeToString(secondCardSum[:]),
			hex.EncodeToString(firstHTMLSum[:]), hex.EncodeToString(secondHTMLSum[:]))
	}

	driftPath := filepath.Join(root, "results", "drift.json")
	failDrift := reportDrift()
	failDrift.Fired = false
	data, err := json.Marshal(failDrift)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(driftPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code = runReportBinary(t, binary, root, "report", "--regen")
	if code != 1 || !strings.Contains(stdout, "verdict=FAIL") {
		t.Fatalf("fail regen: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	if err := os.WriteFile(driftPath, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, stderr, code = runReportBinary(t, binary, root, "report", "--regen")
	if code != 2 || !strings.Contains(stderr, "drift:") {
		t.Fatalf("malformed drift: code=%d stderr=%q", code, stderr)
	}
	if err := os.Remove(filepath.Join(root, "results", "trend.json")); err != nil {
		t.Fatal(err)
	}
	_, stderr, code = runReportBinary(t, binary, root, "report", "--regen")
	if code != 2 || !strings.Contains(stderr, "trend:") {
		t.Fatalf("missing trend: code=%d stderr=%q", code, stderr)
	}
	_, _, code = runReportBinary(t, binary, root, "report", "--regen", "extra")
	if code != 2 {
		t.Fatalf("extra arg exit=%d", code)
	}
}

func TestReportRegenCorpusBudgetErrors(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Dir(cwd(t))
	copyReportFile(t, filepath.Join(repo, "results", "trend.json"), filepath.Join(root, "results", "trend.json"))
	copyReportFile(t, filepath.Join(repo, "tests", "testdata", "drift.json"), filepath.Join(root, "results", "drift.json"))
	corpusPath := filepath.Join(root, "spec", "corpus", "synthetic-10x.toml")
	binary := buildGraphpulseBinary(t)
	cases := []struct {
		name    string
		content string
		want    string
	}{
		{"missing", "", "corpus config:"},
		{"absent key", "[budget]\nother = 1\n", "max_rss_mb"},
		{"invalid", "[budget]\nmax_rss_mb = nope\n", "invalid float"},
		{"zero", "[budget]\nmax_rss_mb = 0\n", "must be finite and positive"},
		{"negative", "[budget]\nmax_rss_mb = -1\n", "must be finite and positive"},
		{"nan", "[budget]\nmax_rss_mb = nan\n", "must be finite and positive"},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			if item.content == "" {
				_ = os.Remove(corpusPath)
			} else {
				if err := os.MkdirAll(filepath.Dir(corpusPath), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(corpusPath, []byte(item.content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			_, stderr, code := runReportBinary(t, binary, root, "report", "--regen")
			if code != 2 || !strings.Contains(stderr, item.want) {
				t.Fatalf("code=%d stderr=%q want %q", code, stderr, item.want)
			}
		})
	}
}

func TestEstimateWithoutExactRegenFailsWithRHASReason(t *testing.T) {
	root := t.TempDir()
	writeBaseConfig(t, root)
	input := filepath.Join(root, "data", "stream.txt")
	if err := os.MkdirAll(filepath.Dir(input), 0o755); err != nil {
		t.Fatal(err)
	}
	data := []byte("1 2\n1 3\n2 3\n")
	if err := os.WriteFile(input, data, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	corpus := filepath.Join(root, "spec", "corpus", "case.toml")
	if err := os.MkdirAll(filepath.Dir(corpus), 0o755); err != nil {
		t.Fatal(err)
	}
	contents := fmt.Sprintf("[graph]\nname = \"case\"\nlocal_path = %q\nsha256 = %q\nnodes = 3\nedges = 3\n\n[estimator]\nseed = 42\n", input, hex.EncodeToString(sum[:]))
	if err := os.WriteFile(corpus, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	results := filepath.Join(root, "results")
	if err := os.MkdirAll(results, 0o755); err != nil {
		t.Fatal(err)
	}
	binary := buildGraphpulseBinary(t)
	trendPath := filepath.Join(results, "trend.json")
	stdout, stderr, code := runReportBinary(t, binary, root, "estimate", "--corpus", corpus, "--report", trendPath)
	if code != 0 {
		t.Fatalf("estimate: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	trendData, err := os.ReadFile(trendPath)
	if err != nil {
		t.Fatal(err)
	}
	rhasDoc := unmarshalObject(t, unmarshalObject(t, trendData)["rhas"])
	var ndcc string
	if err := json.Unmarshal(rhasDoc["ndcc"], &ndcc); err != nil {
		t.Fatal(err)
	}
	if ndcc != "NaN" {
		t.Fatalf("rhas ndcc=%q, want NaN", ndcc)
	}
	copyReportFile(t, filepath.Join(filepath.Dir(cwd(t)), "tests", "testdata", "drift.json"), filepath.Join(results, "drift.json"))
	budgetPath := filepath.Join(root, "spec", "corpus", "synthetic-10x.toml")
	if err := os.WriteFile(budgetPath, []byte("[budget]\nmax_rss_mb = 256\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code = runReportBinary(t, binary, root, "report", "--regen")
	if code != 1 || !strings.Contains(stdout, "verdict=FAIL") {
		t.Fatalf("regen: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if strings.Contains(stderr, "null") || strings.Contains(stderr, "decode") {
		t.Fatalf("regen decode error: %q", stderr)
	}
	cardData, err := os.ReadFile(filepath.Join(results, "card.json"))
	if err != nil {
		t.Fatal(err)
	}
	var card report.Card
	if err := json.Unmarshal(cardData, &card); err != nil {
		t.Fatal(err)
	}
	reasons := strings.Join(card.VerdictReasons, " ")
	if !strings.Contains(reasons, "rhas") || !strings.Contains(reasons, "exact") {
		t.Fatalf("reasons=%q", reasons)
	}
}

func TestReportRegenWritesCardForInfiniteDrift(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Dir(cwd(t))
	copyReportFile(t, filepath.Join(repo, "results", "trend.json"), filepath.Join(root, "results", "trend.json"))
	copyReportFile(t, filepath.Join(repo, "spec", "corpus", "synthetic-10x.toml"), filepath.Join(root, "spec", "corpus", "synthetic-10x.toml"))
	drift := reportDrift()
	drift.Distance = report.Distance(math.Inf(1))
	drift.Threshold = report.Distance(math.NaN())
	data, err := json.MarshalIndent(drift, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "results", "drift.json"), append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	binary := buildGraphpulseBinary(t)
	stdout, stderr, code := runReportBinary(t, binary, root, "report", "--regen")
	if code != 1 || !strings.Contains(stdout, "verdict=FAIL") {
		t.Fatalf("regen: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if strings.Contains(stderr, "encode card") || strings.Contains(stderr, "decode") {
		t.Fatalf("regen failed to write card: %q", stderr)
	}
	cardData, err := os.ReadFile(filepath.Join(root, "results", "card.json"))
	if err != nil {
		t.Fatal(err)
	}
	var card report.Card
	if err := json.Unmarshal(cardData, &card); err != nil {
		t.Fatal(err)
	}
	if !math.IsInf(float64(card.Alert.Distance), 1) || !math.IsNaN(float64(card.Alert.Threshold)) {
		t.Fatalf("card alert=%+v", card.Alert)
	}
	found := false
	for _, reason := range card.VerdictReasons {
		if strings.Contains(reason, "drift distance is not finite") {
			found = true
		}
	}
	if !found {
		t.Fatalf("reasons=%v", card.VerdictReasons)
	}
}
