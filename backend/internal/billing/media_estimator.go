package billing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *MediaEstimator) EstimateTaskBillingRaw(userID string, raw json.RawMessage, capability string) TokenEstimate {
	if s == nil || mediaEstimatorNil(s.repo) || mediaEstimatorNil(s.probe) {
		return TokenEstimate{Err: ErrMediaEstimatorUnavailable}
	}
	var input map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&input); err != nil {
		return TokenEstimate{Err: err}
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err != nil {
			return TokenEstimate{Err: err}
		}
		return TokenEstimate{Err: errors.New("task billing input JSON has trailing data")}
	}
	return s.estimateTaskBilling(userID, input, capability)
}

func (s *MediaEstimator) estimateTaskBilling(userID string, input map[string]any, capability string) TokenEstimate {
	estimate := EstimateTaskBillingTokens(input, capability)
	if capability == "video" && estimate.ReferenceVideos.Count > 0 {
		references := input["referenceVideos"]
		estimate.ReferenceVideos.Measure = func() (int64, error) {
			return s.measureReferenceVideoMillis(userID, references)
		}
	}
	return estimate
}

func (s *MediaEstimator) measureReferenceVideoMillis(userID string, raw any) (int64, error) {
	references, _ := raw.([]any)
	var total int64
	for index, rawReference := range references {
		media, _ := rawReference.(map[string]any)
		resourceID := ReferenceVideoResourceID(media)
		if resourceID == "" {
			return 0, kernel.BadAuthRequest(fmt.Sprintf("第 %d 个参考视频未保存到资源库，无法测量时长，暂不能按秒计费提交", index+1))
		}
		resource, err := s.repo.ResourceForUser(userID, resourceID)
		if err != nil || resource == nil || resource.Status != model.ResourceStatusReady {
			return 0, kernel.BadAuthRequest(fmt.Sprintf("第 %d 个参考视频不存在或尚未就绪，无法测量时长", index+1))
		}
		// probeStoredResourceMedia 自带 ffprobe 超时和远程读取看门狗。
		info, probeErr := s.probe.ProbeStoredResourceMedia(context.Background(), resource)
		if probeErr != nil || info.DurationMs <= 0 {
			return 0, kernel.BadAuthRequest(fmt.Sprintf("第 %d 个参考视频时长无法测量，暂不能按秒计费提交，请重新上传后再试", index+1))
		}
		if info.DurationMs > math.MaxInt64-total {
			return 0, kernel.BadAuthRequest("参考视频总时长超出计费范围")
		}
		total += info.DurationMs
	}
	return total, nil
}
