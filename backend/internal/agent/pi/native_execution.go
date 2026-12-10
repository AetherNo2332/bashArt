package pi

import (
	"encoding/json"
	"fmt"
	"strings"
	agentcontext "yingce/backend/internal/agent/context"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
)

// NativeTask is a read projection, not a second task persistence model.
type NativeTask struct {
	ID, Status string
	Result     json.RawMessage
}
type NativeTaskReader interface {
	NativeTask(string) (NativeTask, error)
}
type NativeModelPorts struct {
	Read    func(string) (NativeTask, error)
	Enqueue func(NativeModelRequest, string) (NativeCall, error)
}

func ExecuteNativeModel(native *NativeCompaction, input NativeModelRequest, p NativeModelPorts) (*NativeModelView, error) {
	if native == nil || p.Read == nil || p.Enqueue == nil {
		return nil, ErrOwnerUnavailable
	}
	var prep NativePreparation
	_ = json.Unmarshal(native.Preparation, &prep)
	if err := ValidateNativeModelRequest(prep, native, input); err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(input)
	fingerprint := textDigest(string(raw))
	call, exists := native.Calls[input.CallID]
	if exists && call.Fingerprint != fingerprint {
		return nil, kernel.Forbidden("Pi 摘要子调用重试内容不一致")
	}
	if native.Checkpoint != nil && !exists {
		return nil, kernel.Forbidden("Pi 原生压缩已完成")
	}
	if !exists {
		var err error
		call, err = p.Enqueue(input, fingerprint)
		if err != nil {
			return nil, err
		}
	}
	task, err := p.Read(call.TaskID)
	if err != nil {
		return nil, err
	}
	view := &NativeModelView{Status: task.Status, TaskID: task.ID}
	if task.Status == "succeeded" {
		if _, err := NativeSummaryText(task); err != nil {
			view.Status = "failed"
		} else {
			view.Result = task.Result
		}
	}
	return view, nil
}

func CheckNativeCallsIdle(native *NativeCompaction, read func(string) (NativeTask, error)) error {
	if native == nil || read == nil {
		return ErrOwnerUnavailable
	}
	for _, previous := range native.Calls {
		task, err := read(previous.TaskID)
		if err != nil {
			return err
		}
		if task.Status == "queued" || task.Status == "running" {
			return kernel.Forbidden("Pi 上一个摘要子调用仍在执行")
		}
	}
	return nil
}

func NativeSummaryText(task NativeTask) (string, error) {
	if task.Status != "succeeded" {
		return "", fmt.Errorf("summary task failed")
	}
	var result struct {
		Text        string            `json:"text"`
		StopReason  string            `json:"stopReason"`
		StopKind    string            `json:"stopReasonKind"`
		Calls       []json.RawMessage `json:"toolCalls"`
		LegacyCalls []json.RawMessage `json:"tool_calls"`
	}
	if json.Unmarshal(task.Result, &result) != nil {
		return "", fmt.Errorf("invalid summary result")
	}
	stop := kernel.FirstNonEmpty(result.StopKind, agentruntime.NormalizeCloudAgentStopReason(result.StopReason))
	if (stop != "" && stop != "stop") || len(result.Calls)+len(result.LegacyCalls) > 0 || strings.TrimSpace(result.Text) == "" {
		return "", fmt.Errorf("incomplete or tool-bearing summary")
	}
	return result.Text, nil
}

type NativeSummaries struct {
	Texts  map[string]string
	Failed bool
	Usage  map[string]float64
}

func CollectNativeSummaries(prep NativePreparation, native *NativeCompaction, input NativeComplete, read func(string) (NativeTask, error)) (NativeSummaries, error) {
	result := NativeSummaries{Texts: map[string]string{}, Usage: map[string]float64{}}
	if native == nil || read == nil {
		return result, ErrOwnerUnavailable
	}
	for _, id := range NativeCallIDs(prep) {
		call, ok := native.Calls[id]
		if !ok {
			if input.Fallback && result.Failed {
				break
			}
			return result, kernel.BadAuthRequest("Pi 摘要子调用尚未提交")
		}
		task, err := read(call.TaskID)
		if err != nil {
			return result, err
		}
		if task.Status == "queued" || task.Status == "running" {
			return result, kernel.BadAuthRequest("Pi 摘要子调用尚未完成")
		}
		text, err := NativeSummaryText(task)
		if err != nil {
			result.Failed = true
		}
		result.Texts[id] = text
		AddNativeSummaryUsage(result.Usage, task.Result)
	}
	return result, nil
}

func AddNativeSummaryUsage(usage map[string]float64, resultRaw json.RawMessage) {
	var result struct {
		Usage map[string]json.RawMessage `json:"usage"`
	}
	if json.Unmarshal(resultRaw, &result) == nil {
		for _, key := range []string{"input", "output", "cacheRead", "cacheWrite", "totalTokens"} {
			var count float64
			if raw, ok := result.Usage[key]; ok && json.Unmarshal(raw, &count) == nil && count >= 0 {
				usage[key] += count
			}
		}
	}
}

type NativeFinishPorts struct {
	Read       func(string) (NativeTask, error)
	Checkpoint func(NativePreparation, NativeSummaries, NativeComplete) (agentcontext.Checkpoint, string, string, error)
	Save       func() error
}

// FinishNative publishes only after all server-owned subcall results match. Save
// keeps the host's run CAS and live canonical state in the same transaction.
func FinishNative(native *NativeCompaction, input NativeComplete, p NativeFinishPorts) error {
	if native == nil || p.Read == nil || p.Checkpoint == nil || p.Save == nil {
		return ErrOwnerUnavailable
	}
	var prep NativePreparation
	_ = json.Unmarshal(native.Preparation, &prep)
	texts, err := CollectNativeSummaries(prep, native, input, p.Read)
	if err != nil {
		return err
	}
	checkpoint, mode, reason, err := p.Checkpoint(prep, texts, input)
	if err != nil {
		return err
	}
	if _, err := agentcontext.Frame(checkpoint); err != nil {
		return kernel.BadAuthRequest("Pi 摘要检查点超限")
	}
	if native.Checkpoint != nil {
		a, _ := json.Marshal(native.Checkpoint)
		b, _ := json.Marshal(checkpoint)
		if string(a) != string(b) || native.Mode != mode {
			return kernel.Forbidden("Pi 完成重试内容不一致")
		}
		return nil
	}
	native.Checkpoint, native.Mode, native.Reason = &checkpoint, mode, reason
	if len(texts.Usage) > 0 {
		native.Usage, _ = json.Marshal(texts.Usage)
	}
	return p.Save()
}
