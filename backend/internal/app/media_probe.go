package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"yingce/backend/internal/model"
	"yingce/backend/internal/transcode"
)

// 媒体探测的 app 侧门面：ffprobe 执行、JSON 解析与远端读取看门狗都在 internal/transcode。

const (
	mediaProbeTimeout = transcode.ProbeTimeout
)

// errMediaProbeUnavailable 表示宿主机没有 ffprobe；它不代表媒体损坏。
var errMediaProbeUnavailable = transcode.ErrProbeUnavailable

// mediaProbeInfo 是 ffprobe 对一个本地媒体文件的探测结果。
type mediaProbeInfo = transcode.ProbeResult

func mediaProbeAvailable() bool {
	return transcode.ProbeAvailable()
}

// probeMediaFile 运行一次 ffprobe。ctx 取消或超过 mediaProbeTimeout 时终止子进程。
func probeMediaFile(ctx context.Context, path string) (mediaProbeInfo, error) {
	return transcode.ProbeFile(ctx, path)
}

// parseMediaProbeOutput 解析 ffprobe 的 JSON 输出，保留 app 内测试与兼容调用。
func parseMediaProbeOutput(raw []byte) (mediaProbeInfo, error) {
	return transcode.ParseProbeOutput(raw)
}

// probeMediaDurationMs 只取时长；探测不可用或失败时返回 0。
func probeMediaDurationMs(path string) int64 {
	return transcode.ProbeDurationMs(path)
}

// mediaProbeTag 按大小写不敏感读取容器标签。
func mediaProbeTag(tags map[string]string, key string) string {
	return transcode.ProbeTag(tags, key)
}

// probeStoredResourceMedia 探测已保存资源：本地存储直接读文件；对象存储通过窄
// SourceOpener 交给 transcode 只下载文件头，并在读取卡住时关闭读取流。
func (s *Service) probeStoredResourceMedia(ctx context.Context, resource *model.Resource) (mediaProbeInfo, error) {
	if resource == nil || resource.Status != model.ResourceStatusReady || strings.TrimSpace(resource.ObjectKey) == "" {
		return mediaProbeInfo{}, errors.New("资源未就绪")
	}
	if !transcode.ProbeAvailable() {
		return mediaProbeInfo{}, transcode.ErrProbeUnavailable
	}
	if resource.Provider == "local" {
		return transcode.ProbeFile(ctx, filepath.Join(s.dataDir, "resources", filepath.FromSlash(resource.ObjectKey)))
	}
	return transcode.ProbeStream(ctx, transcode.SourceOpenerFunc(func(context.Context) (io.ReadCloser, error) {
		stream, err := s.openResourceRange(resource.UserID, resource, fmt.Sprintf("bytes=0-%d", transcode.RemoteHeadBytes-1))
		if err != nil {
			return nil, err
		}
		return stream.Body, nil
	}))
}
