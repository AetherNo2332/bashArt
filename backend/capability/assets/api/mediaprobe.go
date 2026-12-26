// axis: assets.api.media-probe | root: MediaProber

package api

// MediaProber inspects media bytes with a pure-Go parser (no ffmpeg, no shell).
type MediaProber interface {
	Probe(data []byte) (ProbeInfo, error)
}

// ProbeInfo is the media verdict the probe subpackage returns.
type ProbeInfo struct {
	Container      string `json:"container"`
	VideoCodec     string `json:"video_codec"`
	AudioCodec     string `json:"audio_codec"`
	Width          int    `json:"width"`
	Height         int    `json:"height"`
	DurationMillis int64  `json:"duration_millis"`
	FastStart      bool   `json:"fast_start"`
	NeedsTranscode bool   `json:"needs_transcode"`
}
