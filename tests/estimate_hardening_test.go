package tests

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func buildGraphpulseForTest(t *testing.T) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "graphpulse")
	build := exec.Command("go", "build", "-o", binary, "./cmd/graphpulse")
	build.Dir = filepath.Dir(cwd(t))
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build failed: %v, output: %s", err, output)
	}
	return binary
}

func runGraphpulseBinary(t *testing.T, binary string, stdin string, args ...string) (string, string, int) {
	t.Helper()
	command := exec.Command(binary, args...)
	if stdin != "" {
		command.Stdin = strings.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	err := command.Run()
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

func writeCountFixture(t *testing.T, root string, inputData []byte, edges int, nodes int, pin bool) (string, string) {
	t.Helper()
	writeBaseConfig(t, root)
	input := filepath.Join(root, "data", "stream.txt")
	if err := os.MkdirAll(filepath.Dir(input), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input, inputData, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(inputData)
	contents := fmt.Sprintf("[graph]\nname = \"case\"\nlocal_path = %q\nnodes = %d\nedges = %d\n", input, nodes, edges)
	if pin {
		contents += fmt.Sprintf("sha256 = %q\n", hex.EncodeToString(sum[:]))
	}
	contents += "\n[estimator]\nseed = 42\n"
	corpus := filepath.Join(root, "spec", "corpus", "case.toml")
	if err := os.MkdirAll(filepath.Dir(corpus), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(corpus, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return corpus, input
}

func TestEstimateEdgeCountPolicy(t *testing.T) {
	binary := buildGraphpulseForTest(t)
	cases := []struct {
		name          string
		inputData     string
		declaredEdges int
		stdin         bool
		pin           bool
		wantCode      int
		wantText      string
		wantInStdout  bool
	}{
		{name: "file fewer", inputData: "1 2\n", declaredEdges: 2, pin: true, wantCode: 2, wantText: "edge count mismatch: read 1, declared 2"},
		{name: "file more", inputData: "1 2\n3 4\n", declaredEdges: 1, pin: true, wantCode: 2, wantText: "edge count exceeds declared 1"},
		{name: "file exact", inputData: "1 2\n", declaredEdges: 1, pin: true, wantCode: 0, wantText: "edges=1", wantInStdout: true},
		{name: "stdin fewer warns", inputData: "1 2\n", declaredEdges: 2, stdin: true, wantCode: 0, wantText: "stdin edge count: read 1, declared cap 2"},
		{name: "stdin more is capped", inputData: "1 2\n3 4\n", declaredEdges: 1, stdin: true, wantCode: 2, wantText: "edge count exceeds declared 1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			corpus, _ := writeCountFixture(t, root, []byte(tc.inputData), tc.declaredEdges, 2, tc.pin)
			args := []string{"estimate", "--corpus", corpus}
			stdin := tc.inputData
			if tc.stdin {
				args = append(args, "--input", "-")
			} else {
				stdin = ""
			}
			stdout, stderr, code := runGraphpulseBinary(t, binary, stdin, args...)
			if code != tc.wantCode {
				t.Fatalf("exit=%d stderr=%q stdout=%q", code, stderr, stdout)
			}
			output := stderr
			if tc.wantInStdout {
				output = stdout
			}
			if !strings.Contains(output, tc.wantText) {
				t.Fatalf("output %q missing %q", output, tc.wantText)
			}
		})
	}
}

func TestEstimateExactCaps(t *testing.T) {
	binary := buildGraphpulseForTest(t)
	cases := []struct {
		name  string
		edges int
		nodes int
	}{
		{name: "edges above cap", edges: 5000001, nodes: 1},
		{name: "nodes above cap", edges: 1, nodes: 1000001},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			corpus, _ := writeCountFixture(t, root, []byte("1 2\n"), tc.edges, tc.nodes, true)
			_, stderr, code := runGraphpulseBinary(t, binary, "", "estimate", "--corpus", corpus, "--exact")
			if code != 2 || !strings.Contains(stderr, "--exact requires at most") {
				t.Fatalf("exit=%d stderr=%q", code, stderr)
			}
		})
	}
}

func TestEstimateReportWriteFailureKeepsOldFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}
	binary := buildGraphpulseForTest(t)
	root := t.TempDir()
	corpus, _ := writeCountFixture(t, root, []byte("1 2\n"), 1, 2, true)
	directory := filepath.Join(root, "results")
	if err := os.Mkdir(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	report := filepath.Join(directory, "trend.json")
	old := []byte("old report\n")
	if err := os.WriteFile(report, old, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(directory, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(directory, 0o700)
	_, stderr, code := runGraphpulseBinary(t, binary, "", "estimate", "--corpus", corpus, "--report", report)
	if code != 2 || !strings.Contains(stderr, "write report") {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
	data, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, old) {
		t.Fatalf("old file changed: %q", data)
	}
}

func TestEstimateReportDirectoryFailureExitsTwo(t *testing.T) {
	binary := buildGraphpulseForTest(t)
	root := t.TempDir()
	corpus, _ := writeCountFixture(t, root, []byte("1 2\n"), 1, 2, true)
	blocker := filepath.Join(root, "blocker")
	if err := os.WriteFile(blocker, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := runGraphpulseBinary(t, binary, "", "estimate", "--corpus", corpus, "--report", filepath.Join(blocker, "trend.json"))
	if code != 2 || !strings.Contains(stderr, "report directory") {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
}

func TestEstimateReportReplacedAtomically(t *testing.T) {
	binary := buildGraphpulseForTest(t)
	root := t.TempDir()
	corpus, _ := writeCountFixture(t, root, []byte("1 2\n"), 1, 2, true)
	directory := filepath.Join(root, "results")
	if err := os.Mkdir(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	report := filepath.Join(directory, "trend.json")
	old := []byte("old report\n")
	if err := os.WriteFile(report, old, 0o600); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := runGraphpulseBinary(t, binary, "", "estimate", "--corpus", corpus, "--report", report)
	if code != 0 {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
	data, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(data, old) {
		t.Fatal("old report was not replaced")
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".graphpulse-") {
			t.Fatalf("temporary file left behind: %s", entry.Name())
		}
	}
}
