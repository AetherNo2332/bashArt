package previs

import (
	"math"
	"testing"
)

func TestArrayOffsetsPatterns(t *testing.T) {
	line := ArrayOffsets("line", 3, 0, 4, 1)
	if len(line) != 3 || line[0] != [2]float64{-4, 0} || line[2] != [2]float64{4, 0} {
		t.Fatalf("line offsets: %#v", line)
	}
	grid := ArrayOffsets("grid", 4, 2, 2, 1)
	if len(grid) != 4 || grid[0] != [2]float64{-1, -1} || grid[3] != [2]float64{1, 1} {
		t.Fatalf("grid offsets: %#v", grid)
	}
	ring := ArrayOffsets("ring", 4, 0, 2, 1)
	if len(ring) != 4 || math.Abs(ring[0][1]-2) > 1e-9 || math.Abs(ring[1][0]-2) > 1e-9 {
		t.Fatalf("ring offsets: %#v", ring)
	}
	scatterA := ArrayOffsets("scatter", 5, 0, 3, 42)
	scatterB := ArrayOffsets("scatter", 5, 0, 3, 42)
	if len(scatterA) != 5 || len(scatterB) != 5 {
		t.Fatalf("scatter offsets: %#v %#v", scatterA, scatterB)
	}
	for index := range scatterA {
		if scatterA[index] != scatterB[index] {
			t.Fatalf("scatter is not seeded: %#v %#v", scatterA, scatterB)
		}
	}
}

func TestArraySpacingUsesFootprintOrSizeParams(t *testing.T) {
	if got := ArraySpacing("building", nil); got != 16 {
		t.Fatalf("building spacing = %v", got)
	}
	if got := ArraySpacing("building", map[string]any{"width": float64(30)}); got != 32 {
		t.Fatalf("building width spacing = %v", got)
	}
	if got := ArraySpacing("road", nil); got != 40 {
		t.Fatalf("road spacing = %v", got)
	}
	if got := ArraySpacing("unknown_prop", nil); got != 2 {
		t.Fatalf("unknown spacing = %v", got)
	}
}
