package tests

import (
	"testing"

	"graphpulse/src/synth"
)

func TestBAStreamRespectsEdgeCap(t *testing.T) {
	generator := synth.BA{Nodes: 100, Edges: 137, Attach: 3, Seed: 7}
	emitted := 0
	first, err := generator.Generate(func(src, dst uint64) error {
		if src == dst {
			t.Fatal("self-loop emitted")
		}
		emitted++
		return nil
	})
	second, err2 := generator.Generate(func(src, dst uint64) error { return nil })
	if err != nil || err2 != nil {
		t.Fatalf("Generate failed: %v %v", err, err2)
	}
	if first != 137 || second != 137 || uint64(emitted) != first {
		t.Fatalf("emitted %d edges, reported %d and %d, want 137", emitted, first, second)
	}
}
