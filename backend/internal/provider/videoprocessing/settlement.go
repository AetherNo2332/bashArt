package videoprocessing

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
)

func (s *Service) taskIsVideoProcessing(task model.Task) bool {
	if !s.available() {
		return false
	}
	if taskmod.CapabilityFromTaskType(task.Type) != "video" || strings.TrimSpace(task.InputJSON) == "" {
		return false
	}
	raw, err := s.decrypt(task.InputJSON)
	if err != nil {
		return false
	}
	var input struct {
		Metadata struct {
			VideoProcessing bool `json:"videoProcessing"`
		} `json:"metadata"`
	}
	if json.Unmarshal([]byte(raw), &input) != nil {
		return false
	}
	return input.Metadata.VideoProcessing
}

func (s *Service) VideoProcessingOutputDurationMs(task model.Task) (int64, bool, error) {
	if !s.available() {
		return 0, false, ErrRuntimeUnavailable
	}
	if !s.taskIsVideoProcessing(task) {
		return 0, false, nil
	}
	if resourceID, _ := taskmod.OutputResource(task.ResultJSON, task.Type); resourceID != "" {
		if resource, err := s.repo.ResourceForUser(task.UserID, resourceID); err == nil && resource != nil && resource.DurationMs > 0 {
			return resource.DurationMs, true, nil
		}
	}
	var result struct {
		Usage map[string]any `json:"usage"`
	}
	if json.Unmarshal([]byte(task.ResultJSON), &result) == nil {
		if seconds, ok := generation.NumericScalar(result.Usage["outputDurationSeconds"]); ok && seconds > 0 {
			return int64(math.Ceil(seconds * 1000)), true, nil
		}
	}
	return 0, true, errors.New("视频处理结果缺少有效输出时长")
}

func (s *Service) SettleVideoProcessingBilling(task model.Task, providerRequestID string) (bool, error) {
	if !s.available() {
		return false, ErrRuntimeUnavailable
	}
	if task.BillingOrderID == "" {
		return false, nil
	}
	billing := s.billing
	order, err := billing.BillingOrder(task.BillingOrderID)
	if err != nil || order == nil || order.Capability != "video" || order.BillingMode != "per_second" {
		return false, err
	}
	durationMs, handled, err := s.VideoProcessingOutputDurationMs(task)
	if !handled {
		return false, nil
	}
	if err != nil {
		return true, err
	}
	return true, billing.SettleBillingWithAudioDuration(task.BillingOrderID, providerRequestID, durationMs)
}
