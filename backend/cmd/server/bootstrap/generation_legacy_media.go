package bootstrap

import (
	"context"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider/legacymedia"
	"yingce/backend/internal/provider/transport"
	"yingce/backend/internal/storage"
)

func (r *generationRuntime) legacyMediaRuntime() *legacymedia.Runtime {
	return &legacymedia.Runtime{
		PostJSON: postJSON, GetJSON: getJSON, PostBinary: postBinary, GetBinary: getBinary, GetExternalBinary: getExternalBinary,
		PostGeminiJSON: postGeminiJSON, PostForm: postForm, DoJSON: doJSON,
		GeneratedFileLimit: func(ctx context.Context) (int64, error) {
			if !r.ready() {
				return 0, generation.ErrExecutionUnavailable
			}
			return r.transport.Effects.ResponseLimit(ctx)
		},
		FormatStorageLimit: storage.FormatStorageLimit,
		PollingDeadline:    legacymedia.PollingDeadline, ResumedProviderRequestID: generation.ExecutionProviderRequestID, WithProviderRequestKind: generation.WithExecutionRequestKind,
		RunDeclarative:       r.engine.RunDeclarative,
		RecoverProtocolMedia: r.recoverProtocolMedia, MaxResponseBytes: transport.MaxResponseBytes,
		FinishImageResult: r.finishLegacyImageResult, ValidateAudioBinding: legacymedia.ValidateAudioBinding,
	}
}

func (r *generationRuntime) finishLegacyImageResult(ctx context.Context, config generation.Config, references []protocol.MediaReference) (map[string]interface{}, error) {
	if r == nil || r.legacy == nil || r.transport == nil || r.transport.Ingestor == nil || r.media == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	return r.legacy.FinishLegacyImageResult(ctx, config, references, r.readStagedImage)
}
func (r *generationRuntime) readStagedImage(ctx context.Context, config generation.Config, value string, limit int64) ([]byte, string, error) {
	if r == nil || r.transport == nil || r.transport.Ingestor == nil || r.media == nil {
		return nil, "", generation.ErrExecutionUnavailable
	}
	return legacymedia.StagedImageReader{Ingestor: r.transport.Ingestor, Media: r.media}.Read(ctx, config, value, limit)
}
