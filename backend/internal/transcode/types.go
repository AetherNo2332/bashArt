package transcode

import "time"

const (
	// ProbeTimeout 是单次 ffprobe 的上限；探测只读容器头，正常远小于该值。
	ProbeTimeout = 20 * time.Second
	// MaxDimension 过滤损坏容器报出的离谱尺寸，避免把垃圾值写进资源。
	MaxDimension = 16384
	// RemoteHeadBytes 是远端资源探测时下载的文件头上限。moov 在文件头（faststart）
	// 的视频足够探测；moov 在文件尾的视频会探测失败并保持尺寸未知，不为补尺寸下载整段视频。
	RemoteHeadBytes int64 = 8 << 20
	// RemoteReadTimeout 防止远端读取卡住时占住请求或回填任务。
	RemoteReadTimeout = 60 * time.Second
	// MaxMoovSize 限制单个 moov box 的内存读取，避免损坏文件触发巨量分配。
	MaxMoovSize = 128 << 20
	// PlaybackDirName 是播放副本相对数据目录的固定子目录。
	PlaybackDirName = "playback"
)

// Codec 是 MP4 sample entry 对应的视频编码标识。
type Codec string

const (
	CodecH264  Codec = "h264"
	CodecH265  Codec = "h265"
	CodecAV1   Codec = "av1"
	CodecVP9   Codec = "vp9"
	CodecMPEG4 Codec = "mpeg4"
)

// String 返回 ffprobe/stsd 判定的编码标识。
func (c Codec) String() string {
	return string(c)
}

// Dimensions 是一组显示宽高；只有两者都大于 0 才有效。
type Dimensions struct {
	Width  int
	Height int
}

func (d Dimensions) Valid() bool {
	return d.Width > 0 && d.Height > 0
}

// ProbeResult 是 ffprobe 对一个媒体来源的探测结果。没有视频流（纯音频）时宽高为 0；
// Tags 是容器级（format）标签，键保持 ffprobe 输出的原样大小写。
type ProbeResult struct {
	Width      int
	Height     int
	DurationMs int64
	Tags       map[string]string
}

// Dimensions 返回探测到的显示宽高。
func (r ProbeResult) Dimensions() Dimensions {
	return Dimensions{Width: r.Width, Height: r.Height}
}

// CodecInfo 是 codec 判定结果及浏览器兼容性结论。
type CodecInfo struct {
	Codec             Codec
	BrowserCompatible bool
}

// TranscodeRequest 是一次播放副本转码的源与目标路径。
type TranscodeRequest struct {
	SourcePath      string
	DestinationPath string
}

// PlaybackArtifact 是生成的浏览器兼容播放副本。
type PlaybackArtifact struct {
	Path      string
	ObjectKey string
	Codec     Codec
}

// PlaybackState 是判断播放副本能否直接读取所需的最小事实，不包含消费者语义。
type PlaybackState struct {
	Local         bool
	ResourceReady bool
	ArtifactReady bool
	ObjectKey     string
}

// PlaybackReady 判断资源是否具备可直接读取的本地播放副本。
func PlaybackReady(state PlaybackState) bool {
	return state.Local && state.ResourceReady && state.ArtifactReady && state.ObjectKey != ""
}

// ResourceRef 是尺寸回填所需的最小资源标识。
type ResourceRef struct {
	UserID     string
	ResourceID string
}
