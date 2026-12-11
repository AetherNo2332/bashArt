package bootstrap

import (
	"context"
	"log"
	"strings"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/provider/transport"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
)

type transportEffects struct{ svc *Host }

func (h *transportEffects) ResponseLimit(context.Context) (int64, error) {
	if h == nil || h.svc == nil || h.svc.Platform() == nil {
		return 0, generation.ErrExecutionUnavailable
	}
	policy, err := h.svc.Platform().RuntimePolicy()
	return kernel.Megabytes(policy.Resource.GeneratedFileMB), err
}
func (h *transportEffects) CircuitOpen(ctx context.Context, id string) (bool, error) {
	if h == nil || h.svc == nil || h.svc.PlatformCoordinator() == nil {
		return false, generation.ErrExecutionUnavailable
	}
	return h.svc.PlatformCoordinator().CircuitOpen(ctx, id)
}
func (h *transportEffects) AcquireChannelSlot(ctx context.Context, id, slot string, timeout time.Duration) (func(), int, error) {
	if h == nil || h.svc == nil || h.svc.Platform() == nil {
		return nil, 0, generation.ErrExecutionUnavailable
	}
	return h.svc.Platform().AcquireChannelSlot(ctx, id, slot, timeout)
}
func (h *transportEffects) RecordChannelResult(ctx context.Context, id string, failed bool) error {
	if h == nil || h.svc == nil || h.svc.Platform() == nil {
		return generation.ErrExecutionUnavailable
	}
	return h.svc.Platform().RecordChannelResult(ctx, id, failed)
}
func (h *transportEffects) RecordRequest(ctx context.Context, metadata generation.ExecutionMetadata, observation generation.RequestObservation) {
	if h == nil || h.svc == nil || observation.Request == nil || observation.Request.URL == nil {
		return
	}
	_, effects, _ := generation.ExecutionFromContext(ctx)
	if effects.SuppressTransportEffects {
		return
	}
	callLog, channelSlotFailure := transport.CallLogBuilder{Ports: transport.CallLogPorts{
		RequestPayload: platform.RequestPayloadForLog, SanitizePayload: platform.SanitizeAPICallPayload, SlotFailureDetails: platform.ChannelSlotFailureDetails,
	}}.Build(metadata, observation)
	if callLog.Status == model.ApiCallStatusSucceeded && (callLog.RequestKind == "create" || callLog.RequestKind == "poll") && (metadata.Capability == "image" || metadata.Capability == "video") {
		if engine := h.svc.GenerationEngine(); engine != nil {
			engine.SyncProgress(metadata.TaskID, observation.Body)
		}
	}
	h.svc.EnrichAPICallLog(&callLog, observation.Body)
	callLog.Error = withUserVisibleLogError(observation.Err, callLog.Error)
	h.logProviderCall(metadata, callLog, channelSlotFailure)
}
func withUserVisibleLogError(requestErr error, stored string) string {
	stored = strings.TrimSpace(stored)
	visible := userVisibleFailureLabel(requestErr, stored)
	if visible == "" || strings.Contains(stored, visible) {
		return kernel.TruncateRunes(stored, 2_000)
	}
	if stored == "" {
		return visible
	}
	return kernel.TruncateRunes(visible+" "+stored, 2_000)
}
func userVisibleFailureLabel(requestErr error, stored string) string {
	texts := make([]string, 0, 3)
	if requestErr != nil {
		texts = append(texts, taskapp.FailureMessage(requestErr), requestErr.Error())
	}
	if stored != "" {
		texts = append(texts, stored)
	}
	network, unavailable := false, false
	for _, text := range texts {
		if provider.SpeechResourceDeniedUserMessage(text) != "" {
			return provider.VolcengineSpeechResourceDeniedMessage
		}
		switch taskmod.UserFacingError(text) {
		case taskmod.NetworkErrorMessage:
			network = true
		case taskmod.UnavailableErrorMessage:
			unavailable = true
		}
	}
	if network {
		return taskmod.NetworkErrorMessage
	}
	if unavailable {
		return taskmod.UnavailableErrorMessage
	}
	return ""
}
func (h *transportEffects) logProviderCall(metadata generation.ExecutionMetadata, callLog model.ApiCallLog, channelSlotFailure bool) {
	if err := h.svc.LogAPICall(callLog); err != nil {
		if !channelSlotFailure && h.svc.TaskBillingRuntime() != nil {
			if uncertainErr := h.svc.TaskBillingRuntime().MarkBillingUncertain(metadata.BillingOrderID, "上游调用日志写入失败，费用状态待核对"); uncertainErr != nil {
				// 这里无法把日志落库错误返回给已完成的 HTTP 请求，只能把计费边界失败写入进程日志，交给待核对审计继续处理。
				log.Printf("provider billing uncertainty update failed: task_id=%s billing_order_id=%s error=%v", metadata.TaskID, metadata.BillingOrderID, uncertainErr)
			}
		}
	}
}
