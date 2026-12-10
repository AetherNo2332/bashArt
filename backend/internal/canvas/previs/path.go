package previs

import (
	"fmt"
	"math"
)

// ValidateMotionPathPoints validates the world-engine motion path: 2..max
// points, each a finite 3-number vector.
func ValidateMotionPathPoints(raw any, maxPoints int) ([]any, error) {
	points, ok := raw.([]any)
	if !ok || len(points) < 2 || len(points) > maxPoints {
		return nil, invalid("世界引擎 motionPath 点数无效")
	}
	for index, point := range points {
		value, ok := numberVec3(point)
		if !ok {
			return nil, invalid(fmt.Sprintf("世界引擎 motionPath 点 %d 无效", index))
		}
		if err := validateVec3(value, "motionPath point"); err != nil {
			return nil, err
		}
	}
	return points, nil
}

func validateVec3(value []float64, label string) error {
	if len(value) != 3 {
		return invalid(label + "必须是包含3个数字的数组")
	}
	for _, number := range value {
		if math.IsNaN(number) || math.IsInf(number, 0) || math.Abs(number) > 100000 {
			return invalid(label + "包含无效或超出范围的数字")
		}
	}
	return nil
}

func numberVec3(value any) ([]float64, bool) {
	result := make([]float64, 3)
	switch items := value.(type) {
	case []float64:
		if len(items) != 3 {
			return nil, false
		}
		copy(result, items)
	case []any:
		if len(items) != 3 {
			return nil, false
		}
		for index, item := range items {
			result[index] = paramNumber(item, math.NaN())
		}
	default:
		return nil, false
	}
	for _, number := range result {
		if math.IsNaN(number) || math.IsInf(number, 0) {
			return nil, false
		}
	}
	return result, true
}
