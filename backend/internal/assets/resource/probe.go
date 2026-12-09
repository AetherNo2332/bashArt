package resource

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

// probeStoredResourceMedia 探测已保存资源：本地存储直接读文件；对象存储通过窄
// SourceOpener 交给 transcode 只下载文件头，并在读取卡住时关闭读取流。
func (s *Service) ProbeStoredResourceMedia(ctx context.Context, resource *model.Resource) (transcode.ProbeResult, error) {
	if resource == nil || resource.Status != model.ResourceStatusReady || strings.TrimSpace(resource.ObjectKey) == "" {
		return transcode.ProbeResult{}, errors.New("资源未就绪")
	}
	if !transcode.ProbeAvailable() {
		return transcode.ProbeResult{}, transcode.ErrProbeUnavailable
	}
	if resource.Provider == "local" {
		return transcode.ProbeFile(ctx, filepath.Join(s.dataDir, "resources", filepath.FromSlash(resource.ObjectKey)))
	}
	return transcode.ProbeStream(ctx, transcode.SourceOpenerFunc(func(context.Context) (io.ReadCloser, error) {
		stream, err := s.OpenStoredResourceRange(resource.UserID, resource, fmt.Sprintf("bytes=0-%d", transcode.RemoteHeadBytes-1))
		if err != nil {
			return nil, err
		}
		return stream.Body, nil
	}))
}
