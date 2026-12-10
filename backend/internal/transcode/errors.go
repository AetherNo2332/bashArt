package transcode

import "errors"

// ErrProbeUnavailable 表示宿主机没有 ffprobe；它不代表媒体损坏。
var ErrProbeUnavailable = errors.New("媒体探测依赖未安装（需要 ffprobe）")

// ErrPlaybackNotReady 表示没有可用的浏览器兼容播放副本（未转码/转码中/失败）。
var ErrPlaybackNotReady = errors.New("播放副本尚未就绪")

// ErrTranscodeFailed 是 ffmpeg 播放副本转码失败的哨兵错误；底层 stderr 摘要会拼在其后。
var ErrTranscodeFailed = errors.New("ffmpeg 转码失败")

var (
	errEmptyMediaPath    = errors.New("媒体路径为空")
	errRemoteReadTimeout = errors.New("读取媒体文件头超时")
	errSourceUnavailable = errors.New("媒体来源未提供")
)
