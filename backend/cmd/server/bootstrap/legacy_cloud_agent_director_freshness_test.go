package bootstrap

import (
	"encoding/json"
	"testing"
)

func TestDirectorReadFactsAreSceneScoped(t *testing.T) {
	state := &cloudAgentRuntime{Request: CloudAgentRequest{CanvasID: "agent-canvas"}}
	cloudAgentRecordDirectorRead(state, map[string]any{"scene": map[string]any{"id": "A"}, "snapshotHash": "read-A", "nodeId": "node-A"})
	call := directorTestCall("write", map[string]any{"action": "apply_patch", "sceneId": "B", "patch": map[string]any{"operations": []any{}}})
	if _, err := cloudAgentCallWithServerToken(state, call); err == nil {
		t.Fatal("A 场景的读取授权了 B 场景")
	}
	call = directorTestCall("preview", map[string]any{"action": "preview", "nodeId": "node-A"})
	injected, err := cloudAgentCallWithServerToken(state, call)
	if err != nil {
		t.Fatal(err)
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(injected.Function.Arguments), &args); err != nil || args["expectedSceneHash"] != "read-A" {
		t.Fatalf("节点定位未使用对应场景依据: %#v %v", args, err)
	}
	if injected.Function.Arguments == call.Function.Arguments {
		t.Fatal("执行用调用没有单独构造")
	}
}
