package previs

import (
	"math"
	"testing"
)

func TestValidateMotionPathPoints(t *testing.T) {
	points := []any{[]any{float64(0), float64(0), float64(0)}, []any{float64(1), float64(0), float64(2)}}
	got, err := ValidateMotionPathPoints(points, 4)
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %v", got, err)
	}
	for name, raw := range map[string]any{
		"empty":       []any{},
		"single":      []any{[]any{float64(0), float64(0), float64(0)}},
		"too many":    []any{points[0], points[1], points[0], points[1], points[0]},
		"bad vector":  []any{points[0], []any{float64(0), float64(1)}},
		"not numbers": []any{points[0], []any{"a", "b", "c"}},
		"infinite":    []any{points[0], []any{math.Inf(1), float64(0), float64(0)}},
	} {
		if _, err := ValidateMotionPathPoints(raw, 4); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
}
