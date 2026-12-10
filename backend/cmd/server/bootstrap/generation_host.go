package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/generation/polling"
	"yingce/backend/internal/model"
	"yingce/backend/internal/prompts"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider/transport"
	"yingce/backend/internal/tools"
	workflowtools "yingce/backend/internal/tools/workflow"
)

func (h *generationHost) registrySnapshot() *protocol.Registry {
	if !h.ready() {
		return nil
	}
	return h.runtime.svc.PluginApplication.ProtocolRegistry()
}

func (h *generationHost) HydrateGenerationMedia(userID string, input *generation.Input, preferURL bool) error {
	if !h.ready() || input == nil {
		return generation.ErrExecutionUnavailable
	}
	return h.runtime.hydrator.Hydrate(userID, input, generation.MediaHydrationPolicy{PreferURL: preferURL})
}

func (h *generationHost) SyncProviderTaskProgress(taskID string, responseBody []byte) {
	if !h.ready() || h.runtime.svc.HostRepository() == nil {
		return
	}
	progress, ok := generation.ProgressFromResponse(responseBody)
	if !ok {
		return
	}
	_ = h.runtime.svc.HostRepository().UpdateTaskProviderProgress(taskID, progress)
}

func (h *generationHost) Log(userID, taskID, level, message, payload string) error {
	if !h.ready() {
		return generation.ErrExecutionUnavailable
	}
	return h.runtime.svc.ProjectLog(userID, taskID, level, message, payload)
}

func (h *generationHost) MarkBillingUncertain(taskID, reason string) error {
	if !h.ready() {
		return generation.ErrExecutionUnavailable
	}
	return h.runtime.svc.TaskBillingRuntime().MarkBillingUncertain(taskID, reason)
}

func (h *generationHost) Settle(taskID string) error {
	if !h.ready() {
		return generation.ErrExecutionUnavailable
	}
	return h.runtime.svc.TaskBillingRuntime().SettleBilling(taskID, "")
}

func (h *generationHost) Refund(taskID, reason string) error {
	if !h.ready() {
		return generation.ErrExecutionUnavailable
	}
	return h.runtime.svc.TaskBillingRuntime().RefundBilling(taskID, reason)
}

func (h *generationHost) RestoreRefunded(taskID, reason string) error {
	if !h.ready() {
		return generation.ErrExecutionUnavailable
	}
	return h.runtime.svc.TaskBillingRuntime().RestoreRefundedBilling(taskID, reason)
}

func (h *generationHost) AcquireChannelSlot(ctx context.Context, channelID string) (func(), error) {
	if !h.ready() {
		return nil, generation.ErrExecutionUnavailable
	}
	timeout := transport.HTTPTimeout + time.Minute
	if deadline, ok := ctx.Deadline(); ok {
		if remaining := time.Until(deadline); remaining > 0 {
			timeout = remaining + time.Minute
		}
	}
	slotID := channelID
	if slotID == "" {
		slotID = "custom"
	}
	release, _, err := h.runtime.svc.Platform().AcquireChannelSlot(ctx, channelID, slotID, timeout)
	return release, err
}

func (h *generationHost) RecordChannelResult(channelID string, success bool) {
	if !h.ready() {
		return
	}
	_ = h.runtime.svc.Platform().RecordChannelResult(context.Background(), channelID, !success)
}

func (h *generationHost) PersistGeneratedMediaResult(_ context.Context, userID, _ string, result map[string]interface{}) (map[string]interface{}, error) {
	if !h.ready() {
		return nil, generation.ErrExecutionUnavailable
	}
	return h.runtime.persistResult(userID, result)
}

func (h *generationHost) ResumedProviderRequestID(ctx context.Context) string {
	return generation.ExecutionProviderRequestID(ctx)
}

func (h *generationHost) SubmissionKey(ctx context.Context) string {
	key := generation.SubmissionKeyFromContext(ctx)
	if key == "" {
		m, _, _ := generation.ExecutionFromContext(ctx)
		key = m.SubmissionKey
	}
	return strings.TrimSpace(key)
}

func (h *generationHost) RecordDetachedProviderTask(ctx context.Context, providerTaskID string, _ time.Time) error {
	if !h.ready() {
		return generation.ErrExecutionUnavailable
	}
	return h.runtime.RecordProviderTask(ctx, providerTaskID, time.Now().Add(generation.DetachedProviderPollDelay))
}

func (h *generationHost) RecordTerminalFailure(ctx context.Context, failure generation.TerminalError) {
	if !h.ready() {
		return
	}
	h.runtime.RecordTerminalFailure(ctx, failure)
}

func (h *generationHost) RecoverProtocolMedia(ctx context.Context, config generation.Config, mode string, references []protocol.MediaReference) (map[string]interface{}, bool, error) {
	if !h.ready() {
		return nil, true, generation.ErrExecutionUnavailable
	}
	return h.runtime.recoverProtocolMedia(ctx, config, mode, references)
}

func (h *generationHost) DefaultVideoPollPolicy() polling.Policy {
	return defaultVideoPollPolicy()
}

func (h *generationHost) PreparePrompt(userID string, input *generation.Input) (string, error) {
	if !h.ready() || input == nil {
		return "", generation.ErrExecutionUnavailable
	}
	promptTemplateOperation := metadataString(input.Metadata, "promptTemplateOperation")
	if input.Mode != "video" && promptTemplateOperation != "" {
		values := metadataStringValues(input.Metadata["promptTemplateVariables"])
		compiled, compileErr := prompts.New(h.runtime.svc.HostRepository(), nil).CompilePrompt(userID, promptTemplateOperation, values)
		if compileErr != nil {
			return "", fmt.Errorf("编译用户提示词失败：%w", compileErr)
		}
		input.Prompt = compiled.Content
	}
	if strings.TrimSpace(input.Prompt) == "" {
		return promptTemplateOperation, nil
	}
	resolved, err := tools.New(h.runtime.svc.HostRepository(), h.runtime.svc.HostRepository()).ResolveToolMentionTokens(userID, input.Mode, input.Prompt)
	if err != nil {
		return "", err
	}
	input.Prompt = resolved
	return promptTemplateOperation, nil
}

func (h *generationHost) ResolveConfig(config generation.Config) (generation.Config, error) {
	if !h.ready() {
		return generation.Config{}, generation.ErrExecutionUnavailable
	}
	return h.runtime.resolver.Resolve(config)
}

func (h *generationHost) IsWorkflowInterface(interfaceType string) bool {
	return isStep16WorkflowInterface(interfaceType)
}

func (h *generationHost) ConfigureTextStreaming(ctx context.Context, taskType, userID string, input *generation.Input) (func(), error) {
	if !h.ready() || input == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	return h.runtime.svc.ConfigureGenerationTextStreaming(ctx, taskType, userID, input)
}

func (h *generationHost) RunWorkflow(ctx context.Context, userID string, input generation.Input) (map[string]interface{}, error) {
	if !h.ready() {
		return nil, fmt.Errorf("未配置工作流执行服务")
	}
	return h.runtime.processWorkflowGenerationTask(ctx, userID, input)
}

func (h *generationHost) ApplyStyleProfile(userID string, projectID string, input *generation.Input) error {
	if !h.ready() {
		return generation.ErrExecutionUnavailable
	}
	return h.runtime.style.Apply(userID, projectID, input)
}

func (h *generationHost) ValidateCapabilityAndAssets(_ context.Context, userID string, input *generation.Input, _ bool) error {
	if !h.ready() || input == nil {
		return generation.ErrExecutionUnavailable
	}
	if input.Mode == "image" {
		if err := h.runtime.resolver.ValidateImageCapability(input); err != nil {
			return err
		}
	}
	if input.Mode == "video" {
		if err := h.runtime.resolver.ValidateVideoCapability(input); err != nil {
			return err
		}
	}
	return h.runtime.svc.ArkRuntime.ValidateArkPortraitReferences(userID, input)
}

func (h *generationHost) HydrateAndPrepareMedia(ctx context.Context, userID string, input *generation.Input, policy generation.MediaHydrationPolicy) error {
	if !h.ready() {
		return generation.ErrExecutionUnavailable
	}
	if err := h.runtime.hydrator.Hydrate(userID, input, policy); err != nil {
		return err
	}
	if err := h.runtime.prepareArkPrivateAssetReferences(ctx, userID, input); err != nil {
		return err
	}
	if input.Mode == "video" && input.VideoCapability != nil {
		return generation.ValidateVideoTask(input.VideoCapability, *input)
	}
	return nil
}

func (h *generationHost) ExecuteProtocolTextCreate(ctx context.Context, input generation.Input, spec protocol.RequestSpec) ([]byte, *protocol.Result, error) {
	if !h.ready() {
		return nil, nil, generation.ErrExecutionUnavailable
	}
	return h.runtime.text.ExecuteProtocolCreateRequest(ctx, input, spec)
}

func (h *generationHost) ShouldUseLegacyMode(_ context.Context, input generation.Input) bool {
	if input.Mode == "image" && input.Config.InterfaceType == string(model.ChannelInterfaceOpenAIImage) {
		return true
	}
	if input.Mode == "text" {
		if input.AgentRequests != nil {
			return true
		}
		if _, batchable := ecommercePlanningBatchable(input); batchable {
			return true
		}
	}
	return false
}

func (h *generationHost) RunLegacyMode(ctx context.Context, userID string, input generation.Input, promptTemplateOperation string) (map[string]interface{}, error) {
	if !h.ready() {
		return nil, generation.ErrExecutionUnavailable
	}
	switch input.Mode {
	case "image":
		return h.runtime.legacy.RunImageTask(ctx, input)
	case "text":
		return h.runtime.processTextGenerationTask(ctx, userID, input, promptTemplateOperation)
	case "video":
		return h.runtime.runVideoTask(ctx, input)
	case "audio":
		return h.runtime.legacy.RunAudioTask(ctx, input)
	default:
		return nil, fmt.Errorf("不支持的生成模式：%s", input.Mode)
	}
}

func (h *generationHost) PostProcessTextResult(userID string, input generation.Input, promptTemplateOperation string, result map[string]interface{}) error {
	if !h.ready() {
		return generation.ErrExecutionUnavailable
	}
	if h.runtime.svc != nil {
		if err := h.runtime.postProcessWorkbenchResult(userID, input, result); err != nil {
			return err
		}
	}
	if promptTemplateOperation != "" {
		return prompts.ValidatePromptTemplateResult(promptTemplateOperation, result)
	}
	return nil
}

func validateLegacyAudioBinding(input canvasGenerationInput) error {
	if resolved, ok := input.Metadata["resolvedCharacterVersions"].([]interface{}); ok && len(resolved) > 0 {
		voiceKey := metadataString(input.Metadata, "resolvedCharacterVoiceKey")
		if voiceKey == "" || strings.TrimSpace(input.Config.AudioVoice) != voiceKey {
			return errors.New("角色配音缺少已解析的声音绑定")
		}
	}
	return nil
}

func isStep16WorkflowInterface(value string) bool {
	_, ok := workflowtools.WorkflowPluginIDForInterface(value)
	return ok
}

func (h *generationHost) ready() bool { return h != nil && h.runtime.ready() }
