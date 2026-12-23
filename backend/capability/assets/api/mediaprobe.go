// axis: assets.api.media-probe | root: MediaProber

package api

// MediaProber inspects media bytes with a pure-Go parser (no ffmpeg, no shell).
type MediaProber interface {
	Probe(data []byte) (ProbeInfo, error)
}

// ProbeInfo is the media verdict the probe subpackage returns.
type ProbeInfo struct {
	Container      string
	VideoCodec     string
	AudioCodec     string
	Width          int
	Height         int
	DurationMillis int64
	FastStart      bool
	NeedsTranscode bool
}
