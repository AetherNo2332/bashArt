package previs

import (
	"encoding/json"
	"math"
	"testing"
)

func TestNumberValueRetainsAgentConversion(t *testing.T) {
	for _, item := range []struct {
		name  string
		value any
		want  float64
	}{
		{"float64", float64(2.5), 2.5},
		{"int", int(3), 3},
		{"int64", int64(4), 4},
		{"float32 fallback", float32(5), -7},
		{"json.Number", json.Number("6"), 6},
		{"invalid json.Number fallback", json.Number("not-a-number"), -7},
		{"string fallback", "8", -7},
		{"nil fallback", nil, -7},
		{"positive infinity", math.Inf(1), math.Inf(1)},
		{"negative infinity", math.Inf(-1), math.Inf(-1)},
		{"nan", math.NaN(), math.NaN()},
	} {
		t.Run(item.name, func(t *testing.T) {
			got := NumberValue(item.value, -7)
			if math.IsNaN(item.want) {
				if !math.IsNaN(got) {
					t.Fatalf("got %v, want NaN", got)
				}
				return
			}
			if got != item.want {
				t.Fatalf("got %v, want %v", got, item.want)
			}
		})
	}
}
