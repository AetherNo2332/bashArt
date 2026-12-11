package legacymedia

import (
	"context"
	"errors"
	"io"
	"os"
	"time"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/protocol"
)

// PollingDeadline returns the caller deadline or the legacy one-hour default.
func PollingDeadline(ctx context.Context) time.Time {
	if deadline, ok := ctx.Deadline(); ok {
		return deadline
	}
	return time.Now().Add(time.Hour)
}

// StagedImageReader adapts task media download and temp-file ownership to the
// legacy image result path without importing the task capability.
type StagedImageReader struct {
	ReadImage func(ctx context.Context, rawURL string, limit int64, open func() (io.ReadCloser, string, error)) ([]byte, string, error)
	Download  func(ctx context.Context, config generation.Config, value, mode string) (name string, mimeType string, err error)
	TempPath  func(name string) string
	WrapError func(error) error
}

func (r StagedImageReader) Open(ctx context.Context, config generation.Config, value string, limit int64) ([]byte, string, error) {
	if r.ReadImage == nil || r.Download == nil || r.TempPath == nil {
		return nil, "", generation.ErrExecutionUnavailable
	}
	var stagedPath string
	defer func() {
		if stagedPath != "" {
			_ = os.Remove(stagedPath)
		}
	}()
	return r.ReadImage(ctx, value, limit, func() (io.ReadCloser, string, error) {
		name, mimeType, err := r.Download(ctx, config, value, "image")
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				return nil, "", context.DeadlineExceeded
			}
			if r.WrapError != nil {
				err = r.WrapError(err)
			}
			return nil, "", err
		}
		stagedPath = r.TempPath(name)
		file, err := os.Open(stagedPath)
		if err != nil {
			if r.WrapError != nil {
				err = r.WrapError(err)
			}
			return nil, "", err
		}
		return file, mimeType, nil
	})
}

// FinishImage binds one runtime and staged reader to the legacy image finish
// callback expected by Runtime.FinishImageResult.
func FinishImage(runtime *Runtime, reader StagedImageReader) func(context.Context, generation.Config, []protocol.MediaReference) (map[string]interface{}, error) {
	return func(ctx context.Context, config generation.Config, references []protocol.MediaReference) (map[string]interface{}, error) {
		if runtime == nil {
			return nil, generation.ErrExecutionUnavailable
		}
		return runtime.FinishLegacyImageResult(ctx, config, references, func(ctx context.Context, value string, limit int64) ([]byte, string, error) {
			return reader.Open(ctx, config, value, limit)
		})
	}
}
