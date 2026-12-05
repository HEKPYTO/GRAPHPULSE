package drift

import (
	"errors"
	"fmt"
	"math"
	"math/bits"

	"graphpulse/src/estimator"
	"graphpulse/src/rhas"
)

const Warning = "structural drift only; this alert identifies no entity and renders no verdict about one"

const DefaultMaxWindows = 100_000

var (
	ErrWindowLimit    = errors.New("drift: window limit exceeded")
	ErrWindowOverflow = errors.New("drift: window counter overflow")
)

type Config struct {
	WindowEdges     int
	BaselineWindows int
	Threshold       float64
	Delta           float64
	Eta             float64
	Seed            uint64
	Estimator       estimator.Config
	MaxWindows      int `json:"-"`
}

type Stream func(emit func(src, dst uint64) error) error

type Window struct {
	Index        int             `json:"index"`
	StartEdge    uint64          `json:"start_edge"`
	EndEdge      uint64          `json:"end_edge"`
	Edges        uint64          `json:"edges"`
	BudgetEdges  uint64          `json:"budget_edges"`
	NDCC         map[int]float64 `json:"ndcc"`
	WDCC         map[int]float64 `json:"wdcc"`
	NDCCDistance float64         `json:"ndcc_distance"`
	WDCCDistance float64         `json:"wdcc_distance"`
	Distance     float64         `json:"distance"`
	Baseline     bool            `json:"baseline"`
}

type Alert struct {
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

type Result struct {
	Alert   Alert    `json:"alert"`
	Edges   uint64   `json:"edges"`
	Windows []Window `json:"windows"`
}

func Monitor(cfg Config, stream Stream) (Result, error) {
	if err := cfg.validate(); err != nil {
		return Result{}, err
	}
	if stream == nil {
		return Result{}, fmt.Errorf("stream function is required")
	}
	if cfg.MaxWindows == 0 {
		cfg.MaxWindows = DefaultMaxWindows
	}

	result := Result{
		Alert: Alert{
			WindowEdges:     cfg.WindowEdges,
			Seed:            cfg.Seed,
			Threshold:       cfg.Threshold,
			BaselineWindows: cfg.BaselineWindows,
			Warning:         Warning,
		},
	}
	var current *estimator.Estimator
	var start, edges uint64
	index := 0
	var stopped error
	flush := func() error {
		if current == nil {
			return nil
		}
		finished := current.Finish()
		current = nil
		span := edges - start + 1
		if span < uint64(cfg.WindowEdges) {
			return nil
		}
		if len(result.Windows) >= cfg.MaxWindows {
			return ErrWindowLimit
		}
		if index >= math.MaxInt {
			return ErrWindowOverflow
		}
		result.Windows = append(result.Windows, Window{
			Index:       index,
			StartEdge:   start,
			EndEdge:     edges,
			Edges:       span,
			BudgetEdges: finished.BudgetEdges,
			NDCC:        binValues(finished.Bins, false),
			WDCC:        binValues(finished.Bins, true),
			Baseline:    index < cfg.BaselineWindows,
		})
		index++
		return nil
	}

	err := stream(func(src, dst uint64) error {
		if stopped != nil {
			return stopped
		}
		if current == nil {
			current = estimator.New(cfg.Estimator, uint64(cfg.WindowEdges))
			start = edges + 1
		}
		if err := current.AddEdgeChecked(src, dst); err != nil {
			stopped = err
			return err
		}
		next, err := estimator.IncrementEdgeCount(edges)
		if err != nil {
			stopped = err
			return err
		}
		edges = next
		if edges%uint64(cfg.WindowEdges) == 0 {
			if err := flush(); err != nil {
				stopped = err
				return err
			}
		}
		return nil
	})
	result.Edges = edges
	if err != nil {
		return result, err
	}
	if stopped != nil {
		return result, stopped
	}
	if err := flush(); err != nil {
		return result, err
	}
	if edges == 0 {
		return result, fmt.Errorf("stream produced no edges")
	}
	if len(result.Windows) < cfg.BaselineWindows {
		return result, fmt.Errorf("stream produced %d windows, expected at least %d", len(result.Windows), cfg.BaselineWindows)
	}
	if len(result.Windows) == 0 {
		return result, fmt.Errorf("stream produced no complete windows")
	}

	ndccKeys := commonKeys(result.Windows, false)
	wdccKeys := commonKeys(result.Windows, true)
	baselineNDCC := withKeys(averageValues(result.Windows, false, cfg.BaselineWindows), ndccKeys)
	baselineWDCC := withKeys(averageValues(result.Windows, true, cfg.BaselineWindows), wdccKeys)
	seenPostBaseline := false
	setAlert := func(window *Window) {
		result.Alert.Distance = window.Distance
		result.Alert.Window = window.Index
		result.Alert.StartEdge = window.StartEdge
		result.Alert.EndEdge = window.EndEdge
		result.Alert.BudgetEdges = window.BudgetEdges
	}
	for i := range result.Windows {
		window := &result.Windows[i]
		window.NDCCDistance = rhas.Distance(withKeys(window.NDCC, ndccKeys), baselineNDCC, cfg.Delta, cfg.Eta)
		window.WDCCDistance = rhas.Distance(withKeys(window.WDCC, wdccKeys), baselineWDCC, cfg.Delta, cfg.Eta)
		window.Distance = math.Max(window.NDCCDistance, window.WDCCDistance)
		if window.Index >= cfg.BaselineWindows && !result.Alert.Fired {
			finite := !math.IsNaN(window.Distance) && !math.IsInf(window.Distance, 0)
			if finite && window.Distance > cfg.Threshold {
				result.Alert.Fired = true
				setAlert(window)
			} else if finite && (!seenPostBaseline || window.Distance > result.Alert.Distance) {
				seenPostBaseline = true
				setAlert(window)
			}
		}
	}
	return result, nil
}

func (c Config) validate() error {
	if c.WindowEdges <= 0 || c.WindowEdges == math.MaxInt {
		return fmt.Errorf("%w: window.edges=%d", ErrWindowOverflow, c.WindowEdges)
	}
	if c.BaselineWindows <= 0 {
		return fmt.Errorf("window.baseline_windows=%d: expected positive", c.BaselineWindows)
	}
	if c.BaselineWindows >= math.MaxInt {
		return fmt.Errorf("%w: window.baseline_windows=%d", ErrWindowOverflow, c.BaselineWindows)
	}
	if c.MaxWindows < 0 || c.MaxWindows >= math.MaxInt {
		return fmt.Errorf("%w: window.max_windows=%d", ErrWindowOverflow, c.MaxWindows)
	}
	for _, field := range []struct {
		name  string
		value float64
		max   float64
	}{
		{"threshold", c.Threshold, math.Inf(1)},
		{"delta", c.Delta, 1},
		{"eta", c.Eta, math.Inf(1)},
	} {
		if math.IsNaN(field.value) || math.IsInf(field.value, 0) || field.value < 0 || field.value > field.max {
			return fmt.Errorf("%s=%v: expected finite non-negative value", field.name, field.value)
		}
	}
	return nil
}

func averageValues(windows []Window, wedge bool, count int) map[int]float64 {
	sums := make(map[int]float64)
	for _, window := range windows[:count] {
		values := window.NDCC
		if wedge {
			values = window.WDCC
		}
		for key, value := range values {
			sums[key] += value
		}
	}
	average := make(map[int]float64, len(sums))
	for key, sum := range sums {
		average[key] = sum / float64(count)
	}
	return average
}

func commonKeys(windows []Window, wedge bool) map[int]struct{} {
	var keys map[int]struct{}
	for i, window := range windows {
		values := window.NDCC
		if wedge {
			values = window.WDCC
		}
		if i == 0 {
			keys = make(map[int]struct{}, len(values))
			for key := range values {
				keys[key] = struct{}{}
			}
			continue
		}
		for key := range keys {
			if _, ok := values[key]; !ok {
				delete(keys, key)
			}
		}
	}
	if keys == nil {
		return map[int]struct{}{}
	}
	return keys
}

func withKeys(values map[int]float64, keys map[int]struct{}) map[int]float64 {
	padded := make(map[int]float64, len(keys))
	for key := range keys {
		padded[key] = 0
	}
	for key, value := range values {
		if _, ok := keys[key]; ok {
			padded[key] = value
		}
	}
	return padded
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
