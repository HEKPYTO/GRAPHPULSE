package main

import (
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"

	"graphpulse/src/config"
	"graphpulse/src/estimator"
)

var version = "v0.2.0"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return 2
	}
	switch args[0] {
	case "version":
		if len(args) != 1 {
			usage(stderr)
			return 2
		}
		fmt.Fprintln(stdout, "graphpulse", version)
		return 0
	case "estimate":
		return estimate(args[1:], stdout, stderr)
	case "drift":
		return runDrift(args[1:], stdout, stderr)
	case "bench":
		return bench(args[1:], stdout, stderr)
	case "report":
		return reportRegen(args[1:], stdout, stderr)
	case "serve":
		return serve(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown command %q\n", args[0])
		usage(stderr)
		return 2
	}
}

func usage(stderr io.Writer) {
	fmt.Fprintf(stderr, "usage: graphpulse version | estimate --corpus FILE [--report FILE] [--input FILE] [--exact] | drift --inject FILE [--report FILE] | bench --stream CORPUS | report --regen | serve --card FILE [--addr ADDRESS] [--max-card-bytes N] [--max-connections N] [--shutdown-timeout D] [--log-format json|text] [--log-level LEVEL]\n")
}

func loadBaseConfig(corpusPath string) (config.File, error) {
	candidate := filepath.Join(filepath.Dir(filepath.Dir(corpusPath)), "estimator.toml")
	base, err := config.Load(candidate)
	if err == nil {
		return base, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%s: %w", candidate, err)
	}
	return config.Load("spec/estimator.toml")
}

func configTrue(file config.File, key string) bool {
	for section := range file {
		if file.Has(section, key) && file.Bool(section, key) {
			return true
		}
	}
	return false
}

type estimatorSettings struct {
	config estimator.Config
}

func readEstimatorSettings(base, corpus config.File) (estimatorSettings, error) {
	var settings estimatorSettings
	fields := []struct {
		section string
		key     string
		target  *float64
	}{
		{"admission", "p_head", &settings.config.PHead},
		{"admission", "p_tail", &settings.config.PTail},
		{"budget", "head_main", &settings.config.HeadMain},
		{"budget", "head_aux", &settings.config.HeadAux},
		{"budget", "tail_main", &settings.config.TailMain},
		{"budget", "tail_aux", &settings.config.TailAux},
	}
	for _, field := range fields {
		value, err := base.StrictFloat(field.section, field.key)
		if err != nil {
			return settings, err
		}
		*field.target = value
	}
	memory, err := base.StrictFloat("budget", "memory_fraction_of_stream")
	if err != nil {
		return settings, err
	}
	tau, err := base.StrictInt("accuracy", "tau_min_nodes")
	if err != nil {
		return settings, err
	}
	if tau <= 0 {
		return settings, fmt.Errorf("[accuracy] tau_min_nodes=%d: expected positive", tau)
	}
	seed, err := readPositiveInt(corpus, "estimator", "seed")
	if err != nil {
		return settings, err
	}
	sources := map[string]string{
		"p_head":    "admission",
		"p_tail":    "admission",
		"head_main": "budget",
		"head_aux":  "budget",
		"tail_main": "budget",
		"tail_aux":  "budget",
	}
	overrides := []struct {
		key    string
		target *float64
	}{
		{"p_head", &settings.config.PHead},
		{"p_tail", &settings.config.PTail},
		{"head_main", &settings.config.HeadMain},
		{"head_aux", &settings.config.HeadAux},
		{"tail_main", &settings.config.TailMain},
		{"tail_aux", &settings.config.TailAux},
	}
	for _, override := range overrides {
		if !corpus.Has("estimator", override.key) {
			continue
		}
		value, err := corpus.StrictFloat("estimator", override.key)
		if err != nil {
			return settings, err
		}
		*override.target = value
		sources[override.key] = "estimator"
	}
	for _, field := range []struct {
		key   string
		value float64
	}{
		{"p_head", settings.config.PHead},
		{"p_tail", settings.config.PTail},
	} {
		if err := checkProbability(sources[field.key], field.key, field.value); err != nil {
			return settings, err
		}
	}
	fractions := []struct {
		key   string
		value float64
	}{
		{"head_main", settings.config.HeadMain},
		{"head_aux", settings.config.HeadAux},
		{"tail_main", settings.config.TailMain},
		{"tail_aux", settings.config.TailAux},
	}
	for _, fraction := range fractions {
		if err := checkFraction(sources[fraction.key], fraction.key, fraction.value); err != nil {
			return settings, err
		}
	}
	if err := checkFraction("budget", "memory_fraction_of_stream", memory); err != nil {
		return settings, err
	}
	sum := 0.0
	for _, fraction := range fractions {
		sum += fraction.value
	}
	if math.Abs(sum-memory) > 1e-12 {
		return settings, fmt.Errorf("[budget] head_main+head_aux+tail_main+tail_aux=%v: expected memory_fraction_of_stream=%v", sum, memory)
	}
	settings.config.Seed = uint64(seed)
	settings.config.TauMinNodes = tau
	for _, field := range []struct {
		key    string
		target *int
	}{
		{"max_tracked_nodes", &settings.config.MaxTrackedNodes},
		{"max_budget_edges", &settings.config.MaxBudgetEdges},
	} {
		if !base.Has("resource", field.key) {
			continue
		}
		value, err := readPositiveInt(base, "resource", field.key)
		if err != nil {
			return settings, err
		}
		*field.target = value
	}
	if base.Has("resource", "max_degree") {
		degree, err := readPositiveInt(base, "resource", "max_degree")
		if err != nil {
			return settings, err
		}
		settings.config.MaxDegree = uint64(degree)
	}
	return settings, nil
}

func readRHAS(base, corpus config.File) (float64, float64, error) {
	delta, err := base.StrictFloat("accuracy", "rhas_delta")
	if err != nil {
		return 0, 0, err
	}
	eta, err := base.StrictFloat("accuracy", "rhas_eta")
	if err != nil {
		return 0, 0, err
	}
	if corpus.Has("accuracy", "rhas_delta") {
		delta, err = corpus.StrictFloat("accuracy", "rhas_delta")
		if err != nil {
			return 0, 0, err
		}
	}
	if corpus.Has("accuracy", "rhas_eta") {
		eta, err = corpus.StrictFloat("accuracy", "rhas_eta")
		if err != nil {
			return 0, 0, err
		}
	}
	if err := checkProbability("accuracy", "rhas_delta", delta); err != nil {
		return 0, 0, err
	}
	if err := checkFraction("accuracy", "rhas_eta", eta); err != nil {
		return 0, 0, err
	}
	return delta, eta, nil
}

func validateEstimateCorpus(corpus config.File, inputOverride string) error {
	if _, err := readPositiveInt(corpus, "graph", "nodes"); err != nil {
		return err
	}
	if _, err := readPositiveInt(corpus, "graph", "edges"); err != nil {
		return err
	}
	if inputOverride == "" {
		if _, err := corpus.StrictString("graph", "local_path"); err != nil {
			return err
		}
	}
	if inputOverride == "" || corpus.Has("graph", "sha256") {
		return validateSHA(corpus)
	}
	return nil
}

func validateSHA(corpus config.File) error {
	pinned, err := corpus.StrictString("graph", "sha256")
	if err != nil {
		return err
	}
	if len(pinned) != 64 {
		return fmt.Errorf("[graph] sha256=%q: expected 64 hex characters", pinned)
	}
	if _, err := hex.DecodeString(pinned); err != nil {
		return fmt.Errorf("[graph] sha256=%q: expected 64 hex characters", pinned)
	}
	return nil
}

func readPositiveInt(file config.File, section, key string) (int, error) {
	value, err := file.StrictInt(section, key)
	if err != nil {
		return 0, err
	}
	if value <= 0 {
		return 0, fmt.Errorf("[%s] %s=%d: expected positive", section, key, value)
	}
	return value, nil
}

func readNonNegativeInt(file config.File, section, key string, optional bool) (int, error) {
	if optional && !file.Has(section, key) {
		return 0, nil
	}
	value, err := file.StrictInt(section, key)
	if err != nil {
		return 0, err
	}
	if value < 0 {
		return 0, fmt.Errorf("[%s] %s=%d: expected non-negative", section, key, value)
	}
	return value, nil
}

func checkProbability(section, key string, value float64) error {
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 1 {
		return fmt.Errorf("[%s] %s=%v: expected finite probability in [0,1]", section, key, value)
	}
	return nil
}

func checkFraction(section, key string, value float64) error {
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
		return fmt.Errorf("[%s] %s=%v: expected finite non-negative fraction", section, key, value)
	}
	return nil
}
