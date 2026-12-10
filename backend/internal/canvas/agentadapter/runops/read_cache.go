package runops

import (
	"encoding/json"
	"errors"
	"fmt"
	agentread "yingce/backend/internal/agent/read"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	storyboardagent "yingce/backend/internal/canvas/agentadapter/storyboard"
	"yingce/backend/internal/kernel"
)

// ReadCacheView borrows only read-cache ownership; it is never a checkpoint.
// The caller must copy replaced maps and counters back on every return path.
type ReadCacheView struct {
	ToolReadResults map[string]canvasruntime.CachedToolResult
	ToolReadReplays map[string]int
	ReadToolCalls   int
	Limit           int
	InContext       func(json.RawMessage) bool
}
type ReadOperation interface {
	Read(cacheExecution bool) (json.RawMessage, error)
}
type CanvasRevisionReader interface {
	CanvasRevision(userID, canvasID string) (int64, error)
}

var CacheableReadTools = []string{"canvas_get_state", "storyboard", "canvas"}
var ReadOnlyToolNames = []string{"web_search", "canvas_get_state", "canvas_read_content", "canvas_list_assets", "shortplay_list_assets", "canvas_search_nodes", "canvas_read_batch_table", "canvas_list_node_types", "model_list", "task_get", "drama_read_episode"}

func ReadToolCacheable(name string) bool { return agentread.Cacheable(name, CacheableReadTools) }
func ReadToolReadOnly(name string) bool  { return agentread.ReadOnly(name, ReadOnlyToolNames) }
func ReadCall(call canvasruntime.Call) bool {
	if call.Function.Name == "canvas" {
		return !canvasruntime.WriteCall(call)
	}
	return ReadToolReadOnly(call.Function.Name) || (call.Function.Name == "storyboard" && !canvasruntime.WriteCall(call))
}
func ReadCacheKey(call canvasruntime.Call) string {
	var zero []string
	switch call.Function.Name {
	case "canvas_get_state", "storyboard", "canvas_read_batch_table":
		zero = []string{"offset", "connectionOffset", "storyboardOffset"}
	}
	return agentread.CacheKey(call.Function.Name, call.Function.Arguments, zero)
}
func ReadCacheKeyForCanvas(reader CanvasRevisionReader, userID, canvasID string, call canvasruntime.Call) string {
	key := ReadCacheKey(call)
	switch call.Function.Name {
	case "canvas_get_state", "storyboard", "canvas_read_content", "canvas_search_nodes", "model_list", "canvas":
		if reader != nil {
			if revision, err := reader.CanvasRevision(userID, canvasID); err == nil {
				return fmt.Sprintf("%s:canvas-revision:%d", key, revision)
			}
		}
	}
	return key
}
func ReadCached(view *ReadCacheView, call canvasruntime.Call, key string, liveModels bool, operation ReadOperation) (json.RawMessage, error) {
	if missing(operation) {
		return nil, ErrUnavailable
	}
	if !ReadCall(call) {
		return operation.Read(false)
	}
	if view == nil {
		return nil, errors.New("Agent 只读工具缺少运行时状态")
	}
	if view.ReadToolCalls >= view.Limit {
		return nil, &canvasruntime.ReadLoopError{ToolName: call.Function.Name, Count: view.ReadToolCalls + 1, Budget: true}
	}
	cache := ReadToolCacheable(call.Function.Name) && !liveModels
	if cache {
		if cached, ok := view.ToolReadResults[key]; ok {
			result, handled, err := ReplayCachedRead(view, key, cached)
			if handled {
				if err != nil {
					return nil, err
				}
				return json.Marshal(result)
			}
		}
	}
	view.ReadToolCalls++
	result, err := operation.Read(cache)
	if cache {
		if cacheErr := CacheReadOutcome(view, key, json.RawMessage(result), err); cacheErr != nil {
			return result, cacheErr
		}
	}
	return result, err
}

// ReplayCachedRead 重放缓存的只读结果或错误。handled=false 表示缓存条目
// 已失效（仅缓存过一次的错误会被清除），需要真实执行。
func ReplayCachedRead(state *ReadCacheView, key string, cached canvasruntime.CachedToolResult) (any, bool, error) {
	if cached.Error != "" {
		if cached.ArgumentError {
			return nil, true, ReplayCachedError(cached)
		}
		delete(state.ToolReadResults, key)
		return nil, false, nil
	}
	if state.ToolReadReplays == nil {
		state.ToolReadReplays = map[string]int{}
	}
	cached.ReplayCount = state.ToolReadReplays[key] + 1
	state.ToolReadReplays[key] = cached.ReplayCount
	state.ToolReadResults[key] = cached
	if len(cached.Result) == 0 {
		return nil, true, errors.New("缓存的 Agent 只读结果无效")
	}
	if state.InContext == nil || !state.InContext(cached.Result) {
		var restored any
		if err := json.Unmarshal(cached.Result, &restored); err != nil {
			return nil, true, errors.New("缓存的 Agent 只读结果无效")
		}
		return restored, true, nil
	}
	return map[string]any{"cacheReplay": true, "replayCount": cached.ReplayCount, "message": "结果与上次读取相同，可直接使用；若用户刚修改过画布或纠正了你，请重新读取需要的节点"}, true, nil
}

// ReplayCachedError 依据缓存的错误分类重建参数错误：字段级问题保留
// field/issue，rowId 类问题附带无效与重复清单。
func ReplayCachedError(cached canvasruntime.CachedToolResult) error {
	var err error = canvasruntime.NewArgumentError(kernel.BadAuthRequest(cached.Error))
	if cached.Field != "" {
		err = canvasruntime.NewFieldArgumentError(err, cached.Field, cached.Issue)
	}
	if len(cached.InvalidRowIDs)+len(cached.DuplicateRowIDs) > 0 {
		err = &storyboardagent.RowIDError{Cause: err, InvalidRowIDs: append([]string{}, cached.InvalidRowIDs...), DuplicateRowIDs: append([]string{}, cached.DuplicateRowIDs...)}
	}
	return err
}

// CacheReadOutcome 把执行结果写回缓存：参数类错误按分类缓存以便重放，
// 成功结果编码后缓存。编码失败原样向上返回。
func CacheReadOutcome(state *ReadCacheView, key string, result any, err error) error {
	if err != nil {
		var argumentErr *canvasruntime.ArgumentError
		if errors.As(err, &argumentErr) {
			if state.ToolReadResults == nil {
				state.ToolReadResults = map[string]canvasruntime.CachedToolResult{}
			}
			cached := canvasruntime.CachedToolResult{Error: canvasruntime.CloudAgentSafeToolError(err), ArgumentError: true}
			var fieldErr *canvasruntime.FieldArgumentError
			if errors.As(err, &fieldErr) {
				cached.Field, cached.Issue = fieldErr.Field, fieldErr.Issue
			}
			var rowErr *storyboardagent.RowIDError
			if errors.As(err, &rowErr) {
				cached.InvalidRowIDs = append([]string(nil), rowErr.InvalidRowIDs...)
				cached.DuplicateRowIDs = append([]string(nil), rowErr.DuplicateRowIDs...)
			}
			state.ToolReadResults[key] = cached
		}
		return nil
	}
	encoded, marshalErr := json.Marshal(result)
	if marshalErr != nil {
		return marshalErr
	}
	if state.ToolReadResults == nil {
		state.ToolReadResults = map[string]canvasruntime.CachedToolResult{}
	}
	state.ToolReadResults[key] = canvasruntime.CachedToolResult{Result: encoded}
	return nil
}
