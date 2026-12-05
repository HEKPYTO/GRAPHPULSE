package tests

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"strings"
	"testing"

	"graphpulse/src/drift"
	"graphpulse/src/estimator"
	"graphpulse/src/ingest"
)

func FuzzGzip(f *testing.F) {
	f.Add(gzipSeed([]byte("1 2\n3 4\n")))
	f.Add(gzipSeed([]byte("# c\r\n7 8 1.5\r\n9 10\n")))
	f.Add(gzipSeed(nil))
	f.Add([]byte("1 2\n"))
	f.Add([]byte(nil))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1<<16 {
			data = data[:1<<16]
		}
		reader, err := ingest.OpenReader("fuzz", io.NopCloser(bytes.NewReader(data)), ingest.DefaultLimits)
		if err != nil {
			checkFuzzIngestError(t, err)
			return
		}
		defer func() { _ = reader.Close() }()
		for {
			_, ok, err := reader.Next()
			if err != nil {
				checkFuzzIngestError(t, err)
				return
			}
			if !ok {
				return
			}
		}
	})
}

func checkFuzzIngestError(t *testing.T, err error) {
	t.Helper()
	var structured *ingest.Error
	if errors.As(err, &structured) {
		return
	}
	for _, sentinel := range []error{ingest.ErrParse, ingest.ErrLimit, ingest.ErrIO, ingest.ErrChecksum} {
		if errors.Is(err, sentinel) {
			return
		}
	}
	t.Fatalf("unexpected ingest error: %v", err)
}

func FuzzEstimator(f *testing.F) {
	seed := make([]byte, 32)
	binary.BigEndian.PutUint64(seed[0:8], 1)
	binary.BigEndian.PutUint64(seed[8:16], 2)
	binary.BigEndian.PutUint64(seed[16:24], 2)
	binary.BigEndian.PutUint64(seed[24:32], 1)
	f.Add(seed)
	f.Add([]byte{})
	f.Add(bytes.Repeat([]byte{0xff}, 32))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 4096 {
			data = data[:4096]
		}
		cfg := estimator.Config{
			PHead:           0.5,
			PTail:           0.5,
			HeadMain:        0.5,
			HeadAux:         0.5,
			TailMain:        0.5,
			TailAux:         0.5,
			Seed:            17,
			MaxTrackedNodes: 64,
			MaxBudgetEdges:  64,
			MaxDegree:       16,
		}
		est := estimator.New(cfg, uint64(len(data)/16))
		for i := 0; i+16 <= len(data); i += 16 {
			err := est.AddEdgeChecked(binary.BigEndian.Uint64(data[i:i+8]), binary.BigEndian.Uint64(data[i+8:i+16]))
			if err != nil && !errors.Is(err, estimator.ErrTrackedNodes) && !errors.Is(err, estimator.ErrDegree) {
				t.Fatalf("AddEdgeChecked: %v", err)
			}
			assertStatsWithinCaps(t, est.Stats(), cfg)
			if err != nil {
				return
			}
		}
		assertStatsWithinCaps(t, est.Stats(), cfg)
	})
}

func FuzzDrift(f *testing.F) {
	seed := make([]byte, 32)
	binary.BigEndian.PutUint64(seed[0:8], 1)
	binary.BigEndian.PutUint64(seed[8:16], 2)
	binary.BigEndian.PutUint64(seed[16:24], 2)
	binary.BigEndian.PutUint64(seed[24:32], 3)
	f.Add(seed)
	f.Add([]byte{})
	f.Add(bytes.Repeat([]byte{0xff}, 32))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 4096 {
			data = data[:4096]
		}
		cfg := drift.Config{
			WindowEdges:     4,
			BaselineWindows: 1,
			Threshold:       0.5,
			Delta:           0.1,
			Eta:             0.1,
			Seed:            23,
			MaxWindows:      8,
			Estimator: estimator.Config{
				PHead:           0.5,
				PTail:           0.5,
				HeadMain:        0.5,
				HeadAux:         0.5,
				TailMain:        0.5,
				TailAux:         0.5,
				Seed:            23,
				MaxTrackedNodes: 32,
				MaxBudgetEdges:  32,
				MaxDegree:       8,
			},
		}
		result, err := drift.Monitor(cfg, func(emit func(src, dst uint64) error) error {
			for i := 0; i+16 <= len(data); i += 16 {
				if err := emit(binary.BigEndian.Uint64(data[i:i+8]), binary.BigEndian.Uint64(data[i+8:i+16])); err != nil {
					return err
				}
			}
			return nil
		})
		assertFiniteDriftResult(t, result)
		if err != nil && !errors.Is(err, drift.ErrWindowLimit) && !errors.Is(err, drift.ErrWindowOverflow) &&
			!errors.Is(err, estimator.ErrTrackedNodes) && !errors.Is(err, estimator.ErrBudget) &&
			!errors.Is(err, estimator.ErrDegree) && !errors.Is(err, estimator.ErrEdgesOverflow) &&
			!strings.HasPrefix(err.Error(), "stream produced") {
			t.Fatalf("unknown drift error: %v", err)
		}
		if len(result.Windows) > cfg.MaxWindows {
			t.Fatalf("windows = %d, cap = %d", len(result.Windows), cfg.MaxWindows)
		}
		if result.Edges > uint64(len(data)/16) {
			t.Fatalf("edges = %d, emitted at most %d", result.Edges, len(data)/16)
		}
		for i, window := range result.Windows {
			if window.Index != i {
				t.Fatalf("window %d index = %d", i, window.Index)
			}
			if window.Edges < uint64(cfg.WindowEdges) || window.StartEdge > window.EndEdge || window.EndEdge > result.Edges {
				t.Fatalf("window %d = %+v, edges = %d", i, window, result.Edges)
			}
			if i > 0 && window.StartEdge != result.Windows[i-1].EndEdge+1 {
				t.Fatalf("window %d start = %d, previous end = %d", i, window.StartEdge, result.Windows[i-1].EndEdge)
			}
		}
	})
}

func assertFiniteDriftResult(t *testing.T, result drift.Result) {
	t.Helper()
	check := func(name string, value float64) {
		t.Helper()
		if math.IsNaN(value) || math.IsInf(value, 0) {
			t.Fatalf("%s = %v", name, value)
		}
	}
	check("alert.distance", result.Alert.Distance)
	check("alert.threshold", result.Alert.Threshold)
	for _, window := range result.Windows {
		for _, value := range window.NDCC {
			check("window.ndcc", value)
		}
		for _, value := range window.WDCC {
			check("window.wdcc", value)
		}
		check("window.ndcc_distance", window.NDCCDistance)
		check("window.wdcc_distance", window.WDCCDistance)
		check("window.distance", window.Distance)
	}
}
