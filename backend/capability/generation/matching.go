package generation

import "math"

// ResolutionWithinTolerance reports whether requested width/height drift from a
// declared preset is at most 2.5% on width, height and total pixel count.
func ResolutionWithinTolerance(requestedWidth, requestedHeight, presetWidth, presetHeight int) bool {
	if requestedWidth <= 0 || requestedHeight <= 0 || presetWidth <= 0 || presetHeight <= 0 {
		return false
	}
	dw := math.Abs(float64(requestedWidth-presetWidth)) / float64(presetWidth)
	dh := math.Abs(float64(requestedHeight-presetHeight)) / float64(presetHeight)
	da := math.Abs(float64(int64(requestedWidth)*int64(requestedHeight)-int64(presetWidth)*int64(presetHeight))) /
		float64(int64(presetWidth)*int64(presetHeight))
	return math.Max(dw, math.Max(dh, da)) <= 0.025+1e-12
}
