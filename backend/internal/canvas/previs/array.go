package previs

import (
	"math"
	"math/rand"
)

// ArrayMax is the most copies one object_array_add may create.
const ArrayMax = 30

// ArrayVaryKeys are the parameters that may vary per copy in a staggered
// array; sizes and positions stay uniform.
var ArrayVaryKeys = map[string]bool{"floors": true, "tiers": true, "height": true, "bays": true, "steps": true}

// ArrayOffsets expands a row/grid/ring/scatter pattern into ground offsets.
// The default pattern is a centered row. The rules match
// web/src/lib/canvas/previs/previs-array.ts.
func ArrayOffsets(pattern string, count, columns int, spacing float64, seed int64) [][2]float64 {
	offsets := make([][2]float64, 0, count)
	switch pattern {
	case "grid":
		if columns <= 0 {
			columns = int(math.Ceil(math.Sqrt(float64(count))))
		}
		rows := int(math.Ceil(float64(count) / float64(columns)))
		for index := 0; index < count; index++ {
			offsets = append(offsets, [2]float64{(float64(index%columns) - float64(columns-1)/2) * spacing, (float64(index/columns) - float64(rows-1)/2) * spacing})
		}
	case "ring":
		radius := 0.0
		if count > 1 {
			radius = math.Max(spacing, float64(count)*spacing/(2*math.Pi))
		}
		for index := 0; index < count; index++ {
			angle := float64(index) / float64(count) * 2 * math.Pi
			offsets = append(offsets, [2]float64{math.Sin(angle) * radius, math.Cos(angle) * radius})
		}
	case "scatter":
		random := rand.New(rand.NewSource(seed))
		half := spacing * math.Sqrt(float64(count)) * 1.3 / 2
		for attempt := 0; len(offsets) < count && attempt < count*40; attempt++ {
			candidate := [2]float64{(random.Float64()*2 - 1) * half, (random.Float64()*2 - 1) * half}
			ok := true
			for _, point := range offsets {
				if math.Hypot(point[0]-candidate[0], point[1]-candidate[1]) < spacing*0.85 {
					ok = false
					break
				}
			}
			if ok {
				offsets = append(offsets, candidate)
			}
		}
		for len(offsets) < count {
			offsets = append(offsets, [2]float64{(float64(len(offsets)) - float64(count)/2) * spacing, half + spacing})
		}
	default:
		for index := 0; index < count; index++ {
			offsets = append(offsets, [2]float64{(float64(index) - float64(count-1)/2) * spacing, 0})
		}
	}
	return offsets
}

// ArraySpacing is the default spacing: the largest width/depth/length parameter
// for procedural props, otherwise the catalog footprint. Linear props butt end
// to end.
func ArraySpacing(propID string, params map[string]any) float64 {
	size := Footprints[propID]
	for _, key := range []string{"width", "depth", "length"} {
		if value, ok := params[key]; ok {
			size = math.Max(size, paramNumber(value, 0))
		}
	}
	if propID == "road" || propID == "wall" || propID == "fence_line" {
		return math.Max(1, size)
	}
	return math.Max(1, size+2)
}
