package tests

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const baseEstimatorTOML = `[admission]
p_head = 0.2
p_tail = 0.0015

[budget]
memory_fraction_of_stream = 0.10
head_main = 0.058
head_aux = 0.032
tail_main = 0.005
tail_aux = 0.005

[accuracy]
tau_min_nodes = 10
rhas_delta = 0.1
rhas_eta = 0.001
`

func cwd(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestRunEstimateWritesRequiredReportKeys(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "spec", "corpus"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "spec", "estimator.toml"), []byte(baseEstimatorTOML), 0o600); err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(root, "data", "tiny.txt")
	if err := os.MkdirAll(filepath.Dir(input), 0o755); err != nil {
		t.Fatal(err)
	}
	inputData := []byte("1 2\n1 3\n2 3\n")
	if err := os.WriteFile(input, inputData, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(inputData)
	corpus := filepath.Join(root, "spec", "corpus", "tiny.toml")
	contents := "[graph]\nname = \"tiny\"\nlocal_path = \"" + input + "\"\nsha256 = \"" + hex.EncodeToString(sum[:]) + "\"\nedges = 3\nnodes = 3\n\n[estimator]\nseed = 42\np_head = 1\np_tail = 1\n"
	if err := os.WriteFile(corpus, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	report := filepath.Join(root, "results", "trend.json")
	var stdout, stderr bytes.Buffer
	cmd := exec.Command("go", "run", "./cmd/graphpulse", "estimate", "--corpus", corpus, "--report", report)
	cmd.Dir = filepath.Dir(cwd(t))
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("run failed: %v, stderr: %s", err, stderr.String())
	}
	data, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("invalid report JSON: %v", err)
	}
	for _, key := range []string{"input_sha256", "edges", "skipped", "estimator_config", "budget_edges", "tau", "bins", "rhas"} {
		if _, ok := doc[key]; !ok {
			t.Fatalf("report missing %q", key)
		}
	}
	if strings.Count(stdout.String(), "\n") != 1 {
		t.Fatalf("summary has %d lines: %q", strings.Count(stdout.String(), "\n"), stdout.String())
	}
}

func writeBaseConfig(t *testing.T, root string) {
	t.Helper()
	writeBaseConfigWith(t, root, "")
}

func writeBaseConfigWith(t *testing.T, root, extra string) {
	t.Helper()
	path := filepath.Join(root, "spec", "estimator.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(baseEstimatorTOML+extra), 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeEstimateFixture(t *testing.T, inputData []byte, overrides string) (string, string, string) {
	t.Helper()
	root := t.TempDir()
	writeBaseConfig(t, root)
	input := filepath.Join(root, "data", "stream.txt")
	if err := os.MkdirAll(filepath.Dir(input), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input, inputData, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(inputData)
	digest := hex.EncodeToString(sum[:])
	corpus := filepath.Join(root, "spec", "corpus", "case.toml")
	if err := os.MkdirAll(filepath.Dir(corpus), 0o755); err != nil {
		t.Fatal(err)
	}
	contents := "[graph]\nname = \"case\"\nlocal_path = \"" + input + "\"\nsha256 = \"" + digest + "\"\nnodes = 2\nedges = 1\n" + overrides + "\n[estimator]\nseed = 42\n"
	if err := os.WriteFile(corpus, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return corpus, input, digest
}

func runGraphpulse(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "graphpulse")
	build := exec.Command("go", "build", "-o", binary, "./cmd/graphpulse")
	build.Dir = filepath.Dir(cwd(t))
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build failed: %v, output: %s", err, output)
	}
	cmd := exec.Command(binary, args...)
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

func TestEstimateSHAMismatchExitsOne(t *testing.T) {
	corpus, _, digest := writeEstimateFixture(t, []byte("1 2\n"), "")
	data, err := os.ReadFile(corpus)
	if err != nil {
		t.Fatal(err)
	}
	bad := strings.Replace(string(data), digest, strings.Repeat("0", 64), 1)
	if err := os.WriteFile(corpus, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := runGraphpulse(t, "estimate", "--corpus", corpus)
	if code != 1 || !strings.Contains(stderr, "sha256 mismatch") {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
}

func TestEstimateMissingInputExitsTwo(t *testing.T) {
	corpus, input, _ := writeEstimateFixture(t, []byte("1 2\n"), "")
	if err := os.Remove(input); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := runGraphpulse(t, "estimate", "--corpus", corpus)
	if code != 2 || !strings.Contains(stderr, "missing input") {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
}

func TestEstimateZeroSeedExitsTwo(t *testing.T) {
	corpus, _, _ := writeEstimateFixture(t, []byte("1 2\n"), "")
	data, err := os.ReadFile(corpus)
	if err != nil {
		t.Fatal(err)
	}
	bad := strings.Replace(string(data), "seed = 42", "seed = 0", 1)
	if err := os.WriteFile(corpus, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := runGraphpulse(t, "estimate", "--corpus", corpus)
	if code != 2 || !strings.Contains(stderr, "seed") {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
}

func TestEstimateRHASConfigErrorExitsTwo(t *testing.T) {
	corpus, input, _ := writeEstimateFixture(t, []byte("1 2\n"), "[accuracy]\nrhas_delta = -1\n")
	if err := os.Remove(input); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := runGraphpulse(t, "estimate", "--corpus", corpus, "--exact")
	if code != 2 || !strings.Contains(stderr, "rhas_delta") || strings.Contains(stderr, "missing input") {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
}

func TestEstimateNonExactIgnoresRHASConfig(t *testing.T) {
	corpus, _, _ := writeEstimateFixture(t, []byte("1 2\n"), "[accuracy]\nrhas_delta = -1\n")
	_, stderr, code := runGraphpulse(t, "estimate", "--corpus", corpus)
	if code != 0 {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
}

func TestEstimateOpenInputErrorExitsTwo(t *testing.T) {
	corpus, _, _ := writeEstimateFixture(t, []byte{0x1f, 0x8b, 0x01, 0x02}, "")
	_, stderr, code := runGraphpulse(t, "estimate", "--corpus", corpus)
	if code != 2 || !strings.Contains(stderr, "open input") {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
}

func TestEstimateReadInputErrorExitsTwo(t *testing.T) {
	corpus, _, _ := writeEstimateFixture(t, []byte("1 2 3 4\n"), "")
	_, stderr, code := runGraphpulse(t, "estimate", "--corpus", corpus)
	if code != 2 || !strings.Contains(stderr, "read input") {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
}

func TestEstimateEmptyStreamHasEmptyBins(t *testing.T) {
	corpus, _, _ := writeEstimateFixture(t, nil, "")
	report := filepath.Join(filepath.Dir(filepath.Dir(corpus)), "results", "empty.json")
	stdout, stderr, code := runGraphpulse(t, "estimate", "--corpus", corpus, "--report", report, "--input", "-")
	if code != 0 {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
	data, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Bins []json.RawMessage `json:"bins"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Bins) != 0 {
		t.Fatalf("bins = %d, want 0", len(doc.Bins))
	}
	if !strings.Contains(stdout, "bins=0") {
		t.Fatalf("summary = %q", stdout)
	}
}

func TestBenchRejectsZeroNodes(t *testing.T) {
	root := t.TempDir()
	writeBaseConfig(t, root)
	corpus := filepath.Join(root, "spec", "corpus", "bench.toml")
	if err := os.MkdirAll(filepath.Dir(corpus), 0o755); err != nil {
		t.Fatal(err)
	}
	contents := "[graph]\nnodes = 0\nedges = 10\nattach = 2\nseed = 7\n\n[estimator]\nseed = 42\n\n[budget]\nmax_rss_mb = 64\n"
	if err := os.WriteFile(corpus, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, code := runGraphpulse(t, "bench", "--stream", corpus)
	if code == 0 {
		t.Fatal("bench accepted nodes=0")
	}
}

func TestVersionReportsBuildVersion(t *testing.T) {
	stdout, stderr, code := runGraphpulse(t, "version")
	if code != 0 {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
	if stdout != "graphpulse v0.1.0\n" {
		t.Fatalf("version = %q", stdout)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q", stderr)
	}
}

func TestEstimateResourceConfig(t *testing.T) {
	cases := []struct {
		name       string
		resource   string
		input      string
		edges      int
		overrides  string
		wantCode   int
		wantStderr string
	}{
		{name: "zero tracked nodes", resource: "max_tracked_nodes = 0", input: "1 2\n", edges: 1, wantCode: 2, wantStderr: "max_tracked_nodes"},
		{name: "negative budget edges", resource: "max_budget_edges = -1", input: "1 2\n", edges: 1, wantCode: 2, wantStderr: "max_budget_edges"},
		{name: "zero max degree", resource: "max_degree = 0", input: "1 2\n", edges: 1, wantCode: 2, wantStderr: "max_degree"},
		{name: "valid override", resource: "max_tracked_nodes = 1", input: "1 2\n1 3\n", edges: 2, overrides: "[estimator]\nseed = 42\np_head = 0\np_tail = 1\n", wantCode: 2, wantStderr: "estimator: tracked node limit exceeded"},
		{name: "valid defaults", resource: "max_tracked_nodes = 2000000\nmax_budget_edges = 2000000\nmax_degree = 1000000", input: "1 2\n", edges: 1, wantCode: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeBaseConfigWith(t, root, "[resource]\n"+tc.resource+"\n")
			input := filepath.Join(root, "data", "stream.txt")
			if err := os.MkdirAll(filepath.Dir(input), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(input, []byte(tc.input), 0o600); err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256([]byte(tc.input))
			corpus := filepath.Join(root, "spec", "corpus", "case.toml")
			if err := os.MkdirAll(filepath.Dir(corpus), 0o755); err != nil {
				t.Fatal(err)
			}
			contents := "[graph]\nname = \"case\"\nlocal_path = \"" + input + "\"\nsha256 = \"" + hex.EncodeToString(sum[:]) + "\"\nnodes = 2\nedges = " + strconv.Itoa(tc.edges) + "\n"
			if tc.overrides != "" {
				contents += tc.overrides
			} else {
				contents += "[estimator]\nseed = 42\n"
			}
			if err := os.WriteFile(corpus, []byte(contents), 0o600); err != nil {
				t.Fatal(err)
			}
			stdout, stderr, code := runGraphpulse(t, "estimate", "--corpus", corpus)
			if code != tc.wantCode || !strings.Contains(stderr, tc.wantStderr) {
				t.Fatalf("exit=%d stderr=%q stdout=%q", code, stderr, stdout)
			}
		})
	}
}

func TestResourceCaps(t *testing.T) {
	cases := []struct {
		name    string
		command string
		flag    string
		corpus  string
		want    string
	}{
		{
			name: "estimate edges", command: "estimate", flag: "--corpus",
			corpus: "[graph]\nname = \"cap\"\nlocal_path = \"/nonexistent\"\nsha256 = \"0000000000000000000000000000000000000000000000000000000000000000\"\nnodes = 2\nedges = 100000001\n\n[estimator]\nseed = 42\n",
			want:   "[graph] edges=100000001",
		},
		{
			name: "bench edges", command: "bench", flag: "--stream",
			corpus: "[graph]\nnodes = 10\nedges = 100000001\nattach = 2\nseed = 7\n\n[estimator]\nseed = 42\n\n[budget]\nmax_rss_mb = 64\n",
			want:   "[graph] edges=100000001",
		},
		{
			name: "bench nodes", command: "bench", flag: "--stream",
			corpus: "[graph]\nnodes = 10000001\nedges = 10\nattach = 2\nseed = 7\n\n[estimator]\nseed = 42\n\n[budget]\nmax_rss_mb = 64\n",
			want:   "[graph] nodes=10000001",
		},
		{
			name: "drift edges", command: "drift", flag: "--inject",
			corpus: "[graph]\nnodes = 10\nedges = 100000001\nattach = 2\nseed = 7\n\n[window]\nedges = 1000\nbaseline_windows = 4\n\n[estimator]\nseed = 42\n",
			want:   "[graph] edges=100000001",
		},
		{
			name: "drift nodes", command: "drift", flag: "--inject",
			corpus: "[graph]\nnodes = 10000001\nedges = 10\nattach = 2\nseed = 7\n\n[window]\nedges = 1000\nbaseline_windows = 4\n\n[estimator]\nseed = 42\n",
			want:   "[graph] nodes=10000001",
		},
		{
			name: "drift window edges", command: "drift", flag: "--inject",
			corpus: "[graph]\nnodes = 10\nedges = 10\nattach = 2\nseed = 7\n\n[window]\nedges = 10000001\nbaseline_windows = 4\n\n[estimator]\nseed = 42\n",
			want:   "[window] edges=10000001",
		},
		{
			name: "drift baseline windows", command: "drift", flag: "--inject",
			corpus: "[graph]\nnodes = 10\nedges = 10\nattach = 2\nseed = 7\n\n[window]\nedges = 1000\nbaseline_windows = 1001\n\n[estimator]\nseed = 42\n",
			want:   "baseline_windows=1001",
		},
		{
			name: "bench attach max", command: "bench", flag: "--stream",
			corpus: "[graph]\nnodes = 10\nedges = 10\nattach = 1000001\nseed = 7\n\n[estimator]\nseed = 42\n\n[budget]\nmax_rss_mb = 64\n",
			want:   "[graph] attach=1000001",
		},
		{
			name: "bench attach above nodes", command: "bench", flag: "--stream",
			corpus: "[graph]\nnodes = 10\nedges = 10\nattach = 11\nseed = 7\n\n[estimator]\nseed = 42\n\n[budget]\nmax_rss_mb = 64\n",
			want:   "[graph] attach=11",
		},
		{
			name: "drift wedge pairs", command: "drift", flag: "--inject",
			corpus: "[graph]\nnodes = 10\nedges = 10\nattach = 2\nseed = 7\n\n[window]\nedges = 1000\nbaseline_windows = 4\nthreshold = 0.5\n\n[estimator]\nseed = 42\n\n[inject]\ndegree_low = 2\ndegree_high = 4\nwedge_pairs = 10000001\nseed = 3\n",
			want:   "[inject] wedge_pairs=10000001",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeBaseConfig(t, root)
			corpus := filepath.Join(root, "spec", "corpus", "cap.toml")
			if err := os.MkdirAll(filepath.Dir(corpus), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(corpus, []byte(tc.corpus), 0o600); err != nil {
				t.Fatal(err)
			}
			_, stderr, code := runGraphpulse(t, tc.command, tc.flag, corpus)
			if code != 2 || !strings.Contains(stderr, tc.want) {
				t.Fatalf("exit=%d stderr=%q", code, stderr)
			}
		})
	}
}
