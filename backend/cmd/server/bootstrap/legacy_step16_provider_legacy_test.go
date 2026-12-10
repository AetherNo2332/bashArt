package bootstrap

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider/legacymedia"
	"yingce/backend/internal/provider/transport"
	"yingce/backend/internal/storage"
)

func runProtocolAdapterTask(ctx context.Context, input legacyFixtureCanvasGenerationInput, adapter protocol.Adapter) (map[string]interface{}, error) {
	return runProtocolAdapterTaskWithPolicy(ctx, input, adapter, declarativeProtocolPollPolicy(input.Mode))
}
func declarativeProtocolPollPolicy(mode string) videoPollPolicy {
	return standaloneGenerationEngine().DeclarativePollPolicy(context.Background(), mode, asyncPollTransientRetries())
}
func runAudioTask(ctx context.Context, input legacyFixtureCanvasGenerationInput) (map[string]interface{}, error) {
	return legacyMediaRuntime().RunAudioTask(ctx, input)
}
func runAsyncAudioTask(ctx context.Context, input legacyFixtureCanvasGenerationInput, body map[string]interface{}, format string) (map[string]interface{}, error) {
	return legacyMediaRuntime().RunAsyncAudioTask(ctx, input, body, format)
}
func asyncAudioResult(ctx context.Context, config legacyFixtureProviderConfig, id string, state map[string]interface{}, format string) (map[string]interface{}, error) {
	return legacyMediaRuntime().AsyncAudioResult(ctx, config, id, state, format)
}
func runImageTask(ctx context.Context, input legacyFixtureCanvasGenerationInput) (map[string]interface{}, error) {
	return legacyMediaRuntime().RunImageTask(ctx, input)
}
func runGeminiImageTask(ctx context.Context, input legacyFixtureCanvasGenerationInput) (map[string]interface{}, error) {
	return legacyMediaRuntime().RunGeminiImageTask(ctx, input)
}
func runGrokImageTask(ctx context.Context, input legacyFixtureCanvasGenerationInput) (map[string]interface{}, error) {
	return legacyMediaRuntime().RunGrokImageTask(ctx, input)
}
func runVolcengineArkImageTask(ctx context.Context, input legacyFixtureCanvasGenerationInput) (map[string]interface{}, error) {
	return legacyMediaRuntime().RunVolcengineArkImageTask(ctx, input)
}
func imageDataURLs(ctx context.Context, config legacyFixtureProviderConfig, payload legacyFixtureImageResponse) (map[string]interface{}, error) {
	return legacyMediaRuntime().ImageDataURLs(ctx, config, payload)
}
func runVolcengineJiMengImageTask(ctx context.Context, input legacyFixtureCanvasGenerationInput) (map[string]interface{}, error) {
	return legacyMediaRuntime().RunVolcengineJiMengImageTask(ctx, input)
}
func submitJiMengTask(ctx context.Context, config legacyFixtureProviderConfig, body map[string]interface{}) (string, error) {
	return legacyMediaRuntime().SubmitJiMengTask(ctx, config, body)
}
func pollJiMengTask(ctx context.Context, config legacyFixtureProviderConfig, taskID string, reqJSON string) (jiMengResponse, error) {
	return legacyMediaRuntime().PollJiMengTask(ctx, config, taskID, reqJSON)
}
func postJiMengJSON(ctx context.Context, config legacyFixtureProviderConfig, action string, body interface{}, target interface{}) error {
	return legacyMediaRuntime().PostJiMengJSON(ctx, config, action, body, target)
}
func jiMengImageDataURLs(ctx context.Context, payload jiMengResponse) ([]string, error) {
	return legacyMediaRuntime().JiMengImageDataURLs(ctx, payload)
}

type jiMengResponse = legacymedia.JiMengResponse

func recoverProtocolMedia(ctx context.Context, c generation.Config, mode string, refs []protocol.MediaReference) (map[string]any, bool, error) {
	return (step16TestLifecycle{}).RecoverProtocolMedia(ctx, c, mode, refs)
}
func legacyMediaRuntime() *legacymedia.Runtime {
	return &legacymedia.Runtime{
		PostJSON: legacyFixturePostJSON, GetJSON: legacyFixtureGetJSON, PostBinary: legacyFixturePostBinary, GetBinary: legacyFixtureGetBinary, GetExternalBinary: legacyFixtureGetExternalBinary, PostGeminiJSON: legacyFixturePostGeminiJSON, PostForm: legacyFixturePostForm, DoJSON: legacyFixtureDoJSON,
		GeneratedFileLimit: func(ctx context.Context) (int64, error) {
			_, e, _ := generation.ExecutionFromContext(ctx)
			if e.Transport != nil {
				return e.Transport.ResponseLimit(ctx)
			}
			return transport.MaxResponseBytes, nil
		},
		FormatStorageLimit: storage.FormatStorageLimit, PollingDeadline: legacyFixtureProviderPollingDeadline, ResumedProviderRequestID: generation.ExecutionProviderRequestID, WithProviderRequestKind: generation.WithExecutionRequestKind,
		RunDeclarative: runDeclarativeProtocolTask, RecoverProtocolMedia: recoverProtocolMedia, MaxResponseBytes: transport.MaxResponseBytes,
		FinishImageResult: finishLegacyImageResult, ValidateAudioBinding: legacyFixtureValidateLegacyAudioBinding,
	}
}
func finishLegacyImageResult(ctx context.Context, c generation.Config, refs []protocol.MediaReference) (map[string]any, error) {
	return legacyMediaRuntime().FinishLegacyImageResult(ctx, c, refs, downloadLegacyImage)
}
func downloadLegacyImage(ctx context.Context, c generation.Config, url string, limit int64) ([]byte, string, error) {
	client := step16TestTransport()
	return client.Ingestor.ReadImage(ctx, url, limit, func() (io.ReadCloser, string, error) {
		data, mimeType, err := client.DownloadExternal(generation.WithExecutionRequestKind(ctx, "download"), c, url)
		if err != nil {
			return nil, "", err
		}
		return io.NopCloser(bytes.NewReader(data)), mimeType, nil
	})
}
func legacyFixtureValidateLegacyAudioBinding(input legacyFixtureCanvasGenerationInput) error {
	if resolved, ok := input.Metadata["resolvedCharacterVersions"].([]interface{}); ok && len(resolved) > 0 {
		voiceKey := legacyFixtureMetadataString(input.Metadata, "resolvedCharacterVoiceKey")
		if voiceKey == "" || strings.TrimSpace(input.Config.AudioVoice) != voiceKey {
			return errors.New("角色配音缺少已解析的声音绑定")
		}
	}
	return nil
}
