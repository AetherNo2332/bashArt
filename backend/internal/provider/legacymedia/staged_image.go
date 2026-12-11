package legacymedia

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/generation"
)

// StagedImageMedia is the task-media staging surface needed by legacy image
// results. The task media owner keeps checkpoints and temp files.
type StagedImageMedia interface {
	MediaTempPath(name string) string
	DownloadTaskMediaRaw(ctx context.Context, raw json.RawMessage, url, mode string) (string, string, error)
}

// StagedImageReader downloads a legacy image result through the ingest boundary
// and exposes the staged bytes. It removes only the staged file it opened.
type StagedImageReader struct {
	Ingestor *assets.MediaIngestor
	Media    StagedImageMedia
}

func (r StagedImageReader) Read(ctx context.Context, config generation.Config, value string, limit int64) ([]byte, string, error) {
	if r.Ingestor == nil || r.Media == nil {
		return nil, "", generation.ErrExecutionUnavailable
	}
	var stagedPath string
	defer func() {
		if stagedPath != "" {
			_ = os.Remove(stagedPath)
		}
	}()
	return r.Ingestor.ReadImage(ctx, value, limit, func() (io.ReadCloser, string, error) {
		raw, err := json.Marshal(config)
		if err != nil {
			return nil, "", err
		}
		name, mimeType, err := r.Media.DownloadTaskMediaRaw(ctx, raw, value, "image")
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				return nil, "", context.DeadlineExceeded
			}
			return nil, "", assets.MediaDownloadLogError(err)
		}
		stagedPath = r.Media.MediaTempPath(name)
		file, err := os.Open(stagedPath)
		if err != nil {
			return nil, "", assets.MediaDownloadLogError(err)
		}
		return file, mimeType, nil
	})
}
