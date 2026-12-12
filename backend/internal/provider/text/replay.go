package text

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"yingce/backend/internal/model"
)

// 文本回放：前端自管的文本持久化任务把正文增量与最终正文存到后端，只用于
// SSE 展示和断线续读。这里只定义读取规则和缓存计量，任务状态机、归属校验和
// 数据库访问仍由调用方通过 ReplayStore 提供。

const (
	// ReplaySuccessRetention 是成功任务增量归并后的保留期。
	ReplaySuccessRetention = 24 * time.Hour
	// ReplayDraftRetention 是失败/取消任务草稿的保留期。
	ReplayDraftRetention = 7 * 24 * time.Hour
)

// ReplayDelta 是一条文本增量。
type ReplayDelta struct {
	ID        string
	UserID    string
	TaskID    string
	Sequence  int64
	Content   string
	ByteCount int64
	CreatedAt time.Time
	ExpiresAt time.Time
}

// ReplaySnapshot 是任务侧的回放快照；ResultJSON 只在成功任务上读取最终正文。
type ReplaySnapshot struct {
	Status     string
	Stage      string
	Progress   int
	Error      string
	TextDraft  string
	ResultJSON string
}

// ReplayResult 是回放读取的完整结果。
type ReplayResult struct {
	Deltas    []ReplayDelta
	TextDraft string
	FinalText string
	Complete  bool
	Status    string
	Stage     string
	Progress  int
	Error     string
}

// ReplayStore 是回放读取端口：实现方负责归属校验和持久化读取，text 只组合规则。
type ReplayStore interface {
	ReplaySnapshot(ctx context.Context, userID, taskID string) (ReplaySnapshot, error)
	ReplayDeltas(ctx context.Context, userID, taskID string, after int64, limit int) ([]ReplayDelta, error)
}

// IsReplayRequest 识别前端自管的文本持久化请求（input 带 replay=true）。
// 这类任务由前端直连模型流式生成，仅作正文的后端存档与回放，不经过 worker 队列生成。
func IsReplayRequest(input map[string]any) bool {
	value, ok := input["replay"]
	if !ok {
		return false
	}
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		return strings.EqualFold(strings.TrimSpace(typed), "true")
	default:
		return false
	}
}

// TaskResultText 从任务结果 JSON 里取正文。
func TaskResultText(raw string) string {
	var result struct {
		Text string `json:"text"`
	}
	if json.Unmarshal([]byte(raw), &result) != nil {
		return ""
	}
	return result.Text
}

// LoadReplay 读取一次文本回放：先取任务快照，再取游标之后的增量。
func LoadReplay(ctx context.Context, store ReplayStore, userID, taskID string, after int64) (*ReplayResult, error) {
	snapshot, err := store.ReplaySnapshot(ctx, userID, taskID)
	if err != nil {
		return nil, err
	}
	deltas, err := store.ReplayDeltas(ctx, userID, taskID, after, 1000)
	if err != nil {
		return nil, err
	}
	result := &ReplayResult{
		Deltas: deltas, TextDraft: snapshot.TextDraft,
		Complete: ReplayComplete(snapshot.Status),
		Status:   snapshot.Status, Stage: snapshot.Stage, Progress: snapshot.Progress, Error: snapshot.Error,
	}
	if snapshot.Status == string(model.TaskStatusSucceeded) {
		result.FinalText = TaskResultText(snapshot.ResultJSON)
	}
	return result, nil
}

// ReplayComplete 判断任务是否已经进入终态。
func ReplayComplete(status string) bool {
	switch status {
	case string(model.TaskStatusSucceeded), string(model.TaskStatusFailed), string(model.TaskStatusCancelled):
		return true
	default:
		return false
	}
}

// EstimateReplayBytes 估算缓存条目的字节数，用于有界读缓存的内存预算。
func EstimateReplayBytes(result *ReplayResult) int {
	if result == nil {
		return 0
	}
	bytes := 512 + len(result.TextDraft) + len(result.FinalText) + len(result.Error) + len(result.Stage)
	for _, delta := range result.Deltas {
		bytes += 256 + len(delta.Content) + len(delta.ID) + len(delta.UserID) + len(delta.TaskID)
	}
	return bytes
}

// ReplayCacheKey 是回放读缓存的键。userID 进入键，避免跨账号串数据；游标保留在键中，
// 避免重连读取到其他客户端已经越过的增量窗口。
type ReplayCacheKey struct {
	UserID string
	TaskID string
	After  int64
}
