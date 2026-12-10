package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider/legacymedia"
	"yingce/backend/internal/provider/transport"
	"yingce/backend/internal/storage"
	taskapp "yingce/backend/internal/task/application"
)

func (r *step16GenerationRuntime) legacyMediaRuntime() *legacymedia.Runtime {
	return &legacymedia.Runtime{
		PostJSON: postJSON, GetJSON: getJSON, PostBinary: postBinary, GetBinary: getBinary, GetExternalBinary: getExternalBinary,
		PostGeminiJSON: postGeminiJSON, PostForm: postForm, DoJSON: doJSON,
		GeneratedFileLimit: r.generatedFileLimit, FormatStorageLimit: storage.FormatStorageLimit,
		PollingDeadline: providerPollingDeadline, ResumedProviderRequestID: generation.ExecutionProviderRequestID, WithProviderRequestKind: generation.WithExecutionRequestKind,
		RunDeclarative:       r.engine.RunDeclarative,
		RecoverProtocolMedia: r.recoverProtocolMedia, MaxResponseBytes: transport.MaxResponseBytes,
		FinishImageResult: r.finishLegacyImageResult, ValidateAudioBinding: validateLegacyAudioBinding,
	}
}

func (r *step16GenerationRuntime) generatedFileLimit(ctx context.Context) (int64, error) {
	if !r.ready() {
		return 0, generation.ErrExecutionUnavailable
	}
	return r.transport.Effects.ResponseLimit(ctx)
}
func providerPollingDeadline(ctx context.Context) time.Time {
	if deadline, ok := ctx.Deadline(); ok {
		return deadline
	}
	return time.Now().Add(time.Hour)
}
func (r *step16GenerationRuntime) finishLegacyImageResult(ctx context.Context, config generation.Config, references []protocol.MediaReference) (map[string]interface{}, error) {
	if r == nil || r.legacy == nil || r.transport == nil || r.transport.Ingestor == nil || r.media == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	return r.legacy.FinishLegacyImageResult(ctx, config, references, r.readStagedImage)
}
func (r *step16GenerationRuntime) readStagedImage(ctx context.Context, config generation.Config, value string, limit int64) ([]byte, string, error) {
	if r == nil || r.transport == nil || r.transport.Ingestor == nil || r.media == nil {
		return nil, "", generation.ErrExecutionUnavailable
	}
	var stagedPath string
	defer func() {
		if stagedPath != "" {
			_ = os.Remove(stagedPath)
		}
	}()
	return r.transport.Ingestor.ReadImage(ctx, value, limit, func() (io.ReadCloser, string, error) {
		name, mimeType, err := r.downloadMedia(ctx, config, value, "image")
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				return nil, "", context.DeadlineExceeded
			}
			return nil, "", taskapp.MediaDownloadLogError(err)
		}
		stagedPath = r.media.MediaTempPath(name)
		file, err := os.Open(stagedPath)
		if err != nil {
			return nil, "", taskapp.MediaDownloadLogError(err)
		}
		return file, mimeType, nil
	})
}

func (r *step16GenerationRuntime) downloadMedia(ctx context.Context, config generation.Config, url, mode string) (string, string, error) {
	raw, err := json.Marshal(config)
	if err != nil {
		return "", "", err
	}
	return r.media.DownloadTaskMediaRaw(ctx, raw, url, mode)
}
