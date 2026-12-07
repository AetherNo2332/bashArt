// Package timeline owns the pure timeline render plan: snapshot DTOs,
// gap/overlay expansion, subtitle SRT, ffmpeg argument construction, fit
// selection, and AIGC metadata propagation.
//
// It deliberately has no persistence, HTTP, provider dispatch, media probing,
// or process execution dependencies. Callers materialize sources and run
// ffmpeg; this package only computes deterministic render products.
package timeline
