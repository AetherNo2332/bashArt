// RunningHub 工作流的结果轮询、输出下载与错误码解析。
//
// 上游输出地址可能是相对路径或内网主机，统一改写到配置的根地址后再下载；
// 失败信息尽量翻译成用户可操作的提示（额度不足、队列满、参数非法等）。
//
// 状态码映射、产物地址与类型解析、失败文案在 internal/tools/workflow；本文件
// 只保留 HTTP 轮询、任务状态写回与下载编排。

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"yingce/backend/internal/outbound"

	workflowtools "yingce/backend/internal/tools/workflow"
)

func (s *Service) runningHubJSON(ctx context.Context, config providerConfig, endpoint string, body interface{}, target *map[string]any) error {
	encoded, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	outbound.ApplyOutboundHeaders(req, config.Headers)
	data, _, err := doBinary(req)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, target); err != nil {
		return err
	}
	return nil
}

func (s *Service) pollRunningHubWorkflow(ctx context.Context, config providerConfig, root string, taskID string, mode string) (map[string]interface{}, error) {
	if mode == "video" {
		return s.pollRunningHubVideoWorkflowWithPolicy(ctx, config, root, taskID, defaultVideoPollPolicy())
	}
	return s.pollRunningHubWorkflowLegacy(ctx, config, root, taskID)
}

func (s *Service) pollRunningHubVideoWorkflowWithPolicy(ctx context.Context, config providerConfig, root string, taskID string, policy videoPollPolicy) (map[string]interface{}, error) {
	return runVideoPollLoop(ctx, taskID, policy, func(ctx context.Context) (videoPollOutcome, error) {
		var response map[string]any
		err := s.runningHubJSON(withProviderRequestKind(ctx, "poll"), config, root+"/task/openapi/outputs", map[string]any{"apiKey": runningHubAPIKey(config), "taskId": taskID}, &response)
		if err != nil {
			return videoPollOutcome{}, fmt.Errorf("RunningHub 查询任务失败：%w", err)
		}
		code, validCode := runningHubPayloadCode(response)
		if !validCode {
			validCode = len(workflowtools.RunningHubOutputURLs(response["data"])) > 0
			code = 0
		}
		if !validCode {
			return videoPollOutcome{}, errors.New("RunningHub 查询响应缺少可识别状态")
		}
		if code == 0 {
			urls := runningHubResolvedOutputURLs(root, response["data"])
			if len(urls) == 0 {
				return videoPollOutcome{}, errors.New("RunningHub 任务成功但没有返回产物")
			}
			result, err := s.downloadWorkflowVideoOutputs(ctx, urls, taskID, policy)
			if err != nil {
				return videoPollOutcome{}, err
			}
			_ = s.updateWorkflowProviderState(ctx, taskID, "succeeded", nil)
			return videoPollOutcome{Done: true, Result: result}, nil
		}
		if code == 805 || code == 806 {
			return videoPollOutcome{}, fmt.Errorf("RunningHub 任务失败：%s", runningHubFailureMessage(response))
		}
		next := time.Now().Add(policy.Interval)
		_ = s.updateWorkflowProviderState(ctx, taskID, runningHubPollStage(code), &next)
		return videoPollOutcome{}, nil
	})
}

func (s *Service) pollRunningHubWorkflowLegacy(ctx context.Context, config providerConfig, root string, taskID string) (map[string]interface{}, error) {
	for deadline := providerPollingDeadline(ctx); time.Now().Before(deadline); {
		var response map[string]any
		err := s.runningHubJSON(withProviderRequestKind(ctx, "poll"), config, root+"/task/openapi/outputs", map[string]any{"apiKey": runningHubAPIKey(config), "taskId": taskID}, &response)
		if err != nil {
			return nil, fmt.Errorf("RunningHub 查询任务失败：%w", err)
		}
		code, validCode := runningHubPayloadCode(response)
		if !validCode {
			// 成功响应有时只有 outputs/results，没有显式状态码。
			validCode = len(workflowtools.RunningHubOutputURLs(response["data"])) > 0
			code = 0
		}
		if !validCode {
			return nil, errors.New("RunningHub 查询响应缺少可识别状态")
		}
		if code == 0 {
			urls := runningHubResolvedOutputURLs(root, response["data"])
			if len(urls) == 0 {
				return nil, errors.New("RunningHub 任务成功但没有返回产物")
			}
			_ = s.updateWorkflowProviderState(ctx, taskID, "succeeded", nil)
			return s.downloadWorkflowOutputs(ctx, urls)
		}
		if code == 805 || code == 806 {
			return nil, fmt.Errorf("RunningHub 任务失败：%s", runningHubFailureMessage(response))
		}
		_ = s.updateWorkflowProviderState(ctx, taskID, runningHubPollStage(code), ptr(time.Now().Add(2500*time.Millisecond)))
		if err := sleepContext(ctx, 2500*time.Millisecond); err != nil {
			return nil, err
		}
	}
	return nil, fmt.Errorf("RunningHub 任务超时（%s）", taskID)
}

// runningHubPollStage 把上游状态码映射到任务阶段的展示名；RunningHub 会扩展
// 暂态码，非明确失败一律继续轮询。
func runningHubPollStage(code int) string {
	switch code {
	case 813:
		return "queued"
	case 804:
		return "running"
	default:
		return "pending"
	}
}

func runningHubResolvedOutputURLs(root string, value interface{}) []string {
	urls := workflowtools.RunningHubOutputURLs(value)
	for index, rawURL := range urls {
		urls[index] = workflowtools.ResolveRunningHubOutputURL(root, rawURL)
	}
	return urls
}

func (s *Service) downloadWorkflowOutputs(ctx context.Context, urls []string) (map[string]interface{}, error) {
	return s.downloadWorkflowOutputsWithPolicy(ctx, urls, "", nil)
}

func (s *Service) downloadWorkflowVideoOutputs(ctx context.Context, urls []string, taskID string, policy videoPollPolicy) (map[string]interface{}, error) {
	return s.downloadWorkflowOutputsWithPolicy(ctx, urls, taskID, &policy)
}

func (s *Service) downloadWorkflowOutputsWithPolicy(ctx context.Context, urls []string, taskID string, policy *videoPollPolicy) (map[string]interface{}, error) {
	images := make([]map[string]any, 0)
	var video, audio map[string]any
	for _, rawURL := range urls {
		value, kind, err := s.downloadWorkflowOutput(ctx, rawURL, taskID, policy)
		if err != nil {
			return nil, err
		}
		if value == nil {
			continue
		}
		switch kind {
		case "image":
			images = append(images, value)
		case "video":
			video = value
		case "audio":
			audio = value
		}
	}
	return workflowtools.WorkflowOutputResult(images, video, audio)
}

// downloadWorkflowOutput 下载单个产物并归类；data URL 直接解码，非公开地址跳过。
func (s *Service) downloadWorkflowOutput(ctx context.Context, rawURL string, taskID string, policy *videoPollPolicy) (map[string]any, string, error) {
	if strings.HasPrefix(rawURL, "data:") {
		mimeType, data, err := decodeProviderDataURL(rawURL)
		if err != nil {
			return nil, "", err
		}
		item := workflowtools.WorkflowOutputValue(mimeType, data)
		return item, workflowtools.WorkflowOutputKind(mimeType), nil
	}
	if !isPublicMediaURL(rawURL) {
		return nil, "", nil
	}
	data, mimeType, err := s.fetchWorkflowOutputBytes(ctx, rawURL, taskID, policy)
	if err != nil {
		return nil, "", fmt.Errorf("下载 RunningHub 产物失败：%w", err)
	}
	mimeType = workflowtools.RunningHubOutputMimeType(rawURL, mimeType)
	item := workflowtools.WorkflowOutputValue(mimeType, data)
	return item, workflowtools.WorkflowOutputKind(mimeType), nil
}

func (s *Service) fetchWorkflowOutputBytes(ctx context.Context, rawURL string, taskID string, policy *videoPollPolicy) ([]byte, string, error) {
	if policy == nil {
		return getExternalBinary(withProviderRequestKind(ctx, "download"), rawURL)
	}
	return runVideoDownload(ctx, taskID, *policy, func(ctx context.Context) ([]byte, string, error) {
		return getExternalBinary(withProviderRequestKind(ctx, "download"), rawURL)
	})
}

// 以下 runningHub* 包装仍是管理端与本包提交路径的稳定入口；规则在
// internal/tools/workflow。
func runningHubAPIKey(config providerConfig) string {
	return workflowtools.RunningHubAPIKey(config)
}

func runningHubRootURL(value string) string {
	return workflowtools.RunningHubRootURL(value)
}

func runningHubFailureMessage(payload map[string]any) string {
	return workflowtools.RunningHubFailureMessage(payload)
}

func runningHubPayloadCode(payload map[string]any) (int, bool) {
	return workflowtools.RunningHubPayloadCode(payload)
}

func runningHubFileName(payload map[string]any) string {
	return workflowtools.RunningHubFileName(payload)
}
