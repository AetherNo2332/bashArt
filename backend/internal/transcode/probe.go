package transcode

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// SourceOpener 打开一次远端媒体读取流。实现方负责鉴权、范围与并发限制；
// ProbeStream 只读取有界文件头并落临时文件，使 ffprobe 能以普通路径探测。
type SourceOpener interface {
	OpenSource(ctx context.Context) (io.ReadCloser, error)
}

// SourceOpenerFunc 把函数适配为 SourceOpener。
type SourceOpenerFunc func(ctx context.Context) (io.ReadCloser, error)

func (f SourceOpenerFunc) OpenSource(ctx context.Context) (io.ReadCloser, error) {
	if f == nil {
		return nil, errSourceUnavailable
	}
	return f(ctx)
}

// ProbeAvailable 报告宿主机 PATH 中是否存在 ffprobe。
func ProbeAvailable() bool {
	_, err := exec.LookPath("ffprobe")
	return err == nil
}

// ProbeFile 运行一次 ffprobe。ctx 取消或超过 ProbeTimeout 时终止子进程。
func ProbeFile(ctx context.Context, path string) (ProbeResult, error) {
	if strings.TrimSpace(path) == "" {
		return ProbeResult{}, errEmptyMediaPath
	}
	bin, err := exec.LookPath("ffprobe")
	if err != nil {
		return ProbeResult{}, ErrProbeUnavailable
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, ProbeTimeout)
	defer cancel()
	output, err := exec.CommandContext(ctx, bin,
		"-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=width,height:stream_side_data=rotation:format=duration:format_tags",
		"-of", "json", path).Output()
	if err != nil {
		return ProbeResult{}, fmt.Errorf("媒体探测失败：%w", err)
	}
	return ParseProbeOutput(output)
}

// ParseProbeOutput 解析 ffprobe 的 JSON 输出。显示旋转 ±90° 的视频交换宽高，
// 与 ffmpeg 默认 autorotate 后实际参与滤镜的画面一致。
func ParseProbeOutput(raw []byte) (ProbeResult, error) {
	var document struct {
		Streams []struct {
			Width        int `json:"width"`
			Height       int `json:"height"`
			SideDataList []struct {
				Rotation *float64 `json:"rotation"`
			} `json:"side_data_list"`
		} `json:"streams"`
		Format struct {
			Duration string            `json:"duration"`
			Tags     map[string]string `json:"tags"`
		} `json:"format"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		return ProbeResult{}, fmt.Errorf("媒体探测结果无效：%w", err)
	}
	info := ProbeResult{Tags: document.Format.Tags}
	if len(document.Streams) > 0 {
		stream := document.Streams[0]
		if stream.Width > 0 && stream.Height > 0 && stream.Width <= MaxDimension && stream.Height <= MaxDimension {
			info.Width, info.Height = stream.Width, stream.Height
			for _, side := range stream.SideDataList {
				if side.Rotation != nil && int(math.Abs(math.Round(*side.Rotation)))%180 == 90 {
					info.Width, info.Height = info.Height, info.Width
					break
				}
			}
		}
	}
	if seconds, err := strconv.ParseFloat(strings.TrimSpace(document.Format.Duration), 64); err == nil && seconds > 0 && !math.IsNaN(seconds) && !math.IsInf(seconds, 0) {
		info.DurationMs = int64(math.Ceil(seconds * 1000))
	}
	return info, nil
}

// ProbeDurationMs 只取时长；探测不可用或失败时返回 0（按秒结算会转人工或回退上游用量）。
func ProbeDurationMs(path string) int64 {
	info, err := ProbeFile(context.Background(), path)
	if err != nil {
		return 0
	}
	return info.DurationMs
}

// ProbeTag 按大小写不敏感读取容器标签；mp4 的 mdta 键与 Matroska 标签大小写不一。
func ProbeTag(tags map[string]string, key string) string {
	if value, ok := tags[key]; ok {
		return value
	}
	for name, value := range tags {
		if strings.EqualFold(name, key) {
			return value
		}
	}
	return ""
}

// ProbeStream 通过窄 SourceOpener 读取远端媒体文件头并探测。最多读取 RemoteHeadBytes，
// 读取超过 RemoteReadTimeout 时关闭来源并把超时作为错误返回。
func ProbeStream(ctx context.Context, opener SourceOpener) (ProbeResult, error) {
	if opener == nil {
		return ProbeResult{}, errSourceUnavailable
	}
	if ctx == nil {
		ctx = context.Background()
	}
	stream, err := opener.OpenSource(ctx)
	if err != nil {
		return ProbeResult{}, err
	}
	var stalled atomic.Bool
	watchdog := time.AfterFunc(RemoteReadTimeout, func() {
		stalled.Store(true)
		_ = stream.Close()
	})
	defer watchdog.Stop()
	defer stream.Close()
	file, err := os.CreateTemp("", "yingce-probe-*")
	if err != nil {
		return ProbeResult{}, err
	}
	defer os.Remove(file.Name())
	_, copyErr := io.Copy(file, io.LimitReader(stream, RemoteHeadBytes))
	closeErr := file.Close()
	if copyErr != nil {
		if stalled.Load() {
			return ProbeResult{}, errRemoteReadTimeout
		}
		return ProbeResult{}, copyErr
	}
	if closeErr != nil {
		return ProbeResult{}, closeErr
	}
	return ProbeFile(ctx, file.Name())
}
