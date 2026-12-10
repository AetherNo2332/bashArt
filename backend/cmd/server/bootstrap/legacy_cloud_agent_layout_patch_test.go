package bootstrap

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

// 本文件从 dev 的 cloud_agent_layout_patch_test.go 恢复。
//
// 未恢复的用例：TestCloudAgentStoryboardAssetBindings —— 它断言 canvas_edit_storyboard 的
// patch 允许 assetBindings。上游（合并树取的那一侧）明确禁止改素材绑定，而我们自己的
// cloudAgentStoryboardBindingsInDoc / validateCloudAgentStoryboardBindings 也不在本次移植清单里，
// 因此这条断言依赖合并树不具备的能力，见报告"需要人工确认"。

// 兜底：单条事件载荷超过硬上限时降级为"需要刷新"（不再进检查点，但仍要过校验），
// 而不是让整轮判死。
func TestCloudAgentOversizedEventPayloadDegradesToRefresh(t *testing.T) {
	huge := strings.Repeat("x", cloudAgentEventPayloadLimitBytes+1024)
	state := &cloudAgentRuntime{Events: []cloudAgentEvent{{
		RunID: "run-1", Seq: 1, EventID: "event-1", Type: "canvas_updated",
		Payload: map[string]any{
			"canvasId": "canvas-1",
			"text":     "整理了 50 个节点",
			"changes":  map[string]any{"entities": []any{map[string]any{"key": "node:n1", "value": map[string]any{"id": "n1", "metadata": map[string]any{"content": huge}}}}},
		},
	}}}
	payload := cloudAgentBoundEventPayload(state.Events[0].Payload)
	state.Events[0].Payload = payload
	if _, exists := payload["changes"]; exists {
		t.Fatalf("超限的 changes 应被丢弃：%+v", payload)
	}
	if payload["requiresRefresh"] != true || payload["payloadSlimmedBytes"] == nil {
		t.Fatalf("应标记需要刷新并记录省略体积：%+v", payload)
	}
	raw, _ := json.Marshal(payload)
	if len(raw) > cloudAgentEventPayloadLimitBytes {
		t.Fatalf("治理后仍然超限：%d", len(raw))
	}
	state.Request = agentTestRequest()
	if _, policy, err := compileCloudAgentPolicies(state.Request, nil, "{}"); err == nil {
		state.Policy = policy
	} else {
		t.Fatal(err)
	}
	state.TaskIDs = []string{"task-1"}
	state.Decisions = map[string]string{}
	state.Events[0].CreatedAt = time.Now()
	if err := validateCloudAgentRuntime(&model.CloudAgentExecution{ID: "run-1"}, state); err != nil {
		t.Fatalf("治理后应能通过状态校验：%v", err)
	}
}

// 分镜/批量表读到的行正文必须原样保留：卸载机制已删除（它原本是被 512KiB 状态守卫逼出来的），
// 现在轮内只裁剪图片；正文改写历史中段既作废后续前缀缓存、又会让模型重复读取。
func TestCloudAgentReadBodiesForStoryboardAndBatchTableSurviveSave(t *testing.T) {
	body := strings.Repeat("镜头正文", 900)
	rows := make([]any, 0, 40)
	for index := 0; index < 40; index++ {
		rows = append(rows, map[string]any{"id": fmt.Sprintf("row-%02d", index), "shotNumber": float64(index + 1), "plotDescription": body, "dialogue": body})
	}
	request := canonicalAgentRequest{Messages: []map[string]any{
		{"role": "user", "content": "读一下分镜"},
		{"role": "assistant", "content": "", "tool_calls": []any{map[string]any{"id": "call-1", "function": map[string]any{"name": "canvas_read_storyboard", "arguments": "{}"}}}},
		{"role": "tool", "tool_call_id": "call-1", "content": patchTestJSON(map[string]any{"nodeId": "sb-1", "snapshotHash": "hash-1", "storyboard": map[string]any{"rows": rows, "hasMore": false, "nextOffset": 0}})},
		{"role": "assistant", "content": "", "tool_calls": []any{map[string]any{"id": "call-2", "function": map[string]any{"name": "canvas_read_batch_table", "arguments": "{}"}}}},
		{"role": "tool", "tool_call_id": "call-2", "content": patchTestJSON(map[string]any{"nodeId": "bt-1", "batchTable": map[string]any{"operation": "try_on", "rows": rows[:10], "hasMore": true, "nextOffset": 10}})},
		{"role": "assistant", "content": "读完了"},
		{"role": "user", "content": "继续"},
	}}
	before, _ := json.Marshal(request.Messages)
	state := cloudAgentRuntime{Canonical: request}
	if err := cloudAgentSave(&model.CloudAgentExecution{}, &state); err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(request.Messages)
	if string(before) != string(after) {
		t.Fatal("读到的行正文被改写了")
	}
	storyboard := mustDecodeJSON(t, request.Messages[2]["content"].(string))
	board, _ := storyboard["storyboard"].(map[string]any)
	if len(creationMaps(board["rows"])) != 40 {
		t.Fatalf("分镜行正文丢失：%+v", board)
	}
	table := mustDecodeJSON(t, request.Messages[4]["content"].(string))
	tableBody, _ := table["batchTable"].(map[string]any)
	if len(creationMaps(tableBody["rows"])) != 10 {
		t.Fatalf("批量表行正文丢失：%+v", tableBody)
	}
	if tableBody["operation"] != "try_on" {
		t.Fatalf("批量表事实字段丢失：%+v", tableBody)
	}
}

func patchTestJSON(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return string(raw)
}

func mustDecodeJSON(t *testing.T, raw string) map[string]any {
	t.Helper()
	var value map[string]any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		t.Fatalf("解码失败：%v", err)
	}
	return value
}
