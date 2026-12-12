package read

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestDirectorReadFactsAreSceneScoped(t *testing.T) {
	snapshots := RecordDirectorRead(nil, map[string]any{
		"scene": map[string]any{"id": "A"}, "snapshotHash": "read-A", "nodeId": "node-A",
	})
	if _, err := DirectorCallWithRead(snapshots, `{"action":"apply_patch","sceneId":"B","patch":{"operations":[]}}`); !errors.Is(err, ErrDirectorRereadRequired) {
		t.Fatalf("A 场景的读取不应授权 B 场景：%v", err)
	}
	arguments := `{"action":"preview","nodeId":"node-A"}`
	injected, err := DirectorCallWithRead(snapshots, arguments)
	if err != nil {
		t.Fatal(err)
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(injected), &args); err != nil || args["expectedSceneHash"] != "read-A" {
		t.Fatalf("节点定位未使用对应场景依据：%#v %v", args, err)
	}
	if injected == arguments {
		t.Fatal("执行用参数没有单独构造")
	}
	RecordDirectorRead(snapshots, map[string]any{"sceneId": "A", "sceneHash": "failed-read", "error": "failed"})
	if snapshots["director:A"] != "read-A" {
		t.Fatal("失败读取覆盖了有效依据")
	}
}
