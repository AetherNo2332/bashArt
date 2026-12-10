package bootstrap

import (
	"encoding/json"
	"reflect"
	"testing"

	kernel "yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func TestAgentParityDatabaseCanvasDeletionAndReorderEmitCompleteDelta(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	canvas := model.CanvasProject{ID: "parity-canvas", UserID: "user"}
	seedAppCanvasDoc(t, db, &canvas, `{"nodes":[{"id":"a","type":"text"},{"id":"b","type":"text"},{"id":"c","type":"text"}],"connections":[{"id":"gone-edge","fromNodeId":"a","toNodeId":"b"},{"id":"keep-edge","fromNodeId":"a","toNodeId":"c"}]}`)
	beforeDoc, _, err := s.repo.CanvasDocumentForProject(&canvas)
	if err != nil {
		t.Fatal(err)
	}
	beforeRaw, _ := json.Marshal(beforeDoc)
	doc, _, _ := s.repo.CanvasDocumentForProject(&canvas)
	nodes := creationMaps(doc["nodes"])
	doc["nodes"] = []map[string]any{nodes[2], nodes[0]}
	doc["connections"] = creationMaps(doc["connections"])[1:]
	policy, err := s.Platform().RuntimePolicy()
	if err != nil {
		t.Fatal(err)
	}
	if err := saveCloudAgentDocument(s.repo, &canvas, doc, policy); err != nil {
		t.Fatal(err)
	}
	state := cloudAgentRuntime{}
	if err := emitCloudAgentCanvasChange(s.repo, "run", &state, cloudAgentMutationInput{UserID: "user", CanvasID: canvas.ID, BeforeJSON: string(beforeRaw)}); err != nil {
		t.Fatal(err)
	}
	if len(state.Events) != 1 || state.Events[0].Payload["requiresRefresh"] == true {
		t.Fatal("complete deletion/reorder delta was replaced with a refresh")
	}
	cs := agentCanvasEventChangeSet(t, state.Events[0].Payload)
	for _, deletedKey := range []string{"node:b", "connection:gone-edge"} {
		entry, ok := agentChangeSetEntity(cs, deletedKey)
		if !ok || !entry.Delete {
			t.Fatalf("missing %s deletion entry in changeset: %+v", deletedKey, cs)
		}
	}
	// 画布经上游 operations 写入：节点数组顺序不是持久内容（上游堆叠顺序只在浏览器本地），
	// 增量里的顺序必须与真实落库的顺序一致，不能宣称一个没有保存的排序。
	_, _, storedDoc, err := s.repo.CanvasDocumentMap("user", canvas.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cs.NodeOrder != nil && !reflect.DeepEqual(cs.NodeOrder, kernel.ObjectOrder(storedDoc["nodes"])) {
		t.Fatal("node-order delta disagrees with the persisted order")
	}
	if !reflect.DeepEqual(cs.ConnectionOrder, []string{"keep-edge"}) {
		t.Fatal("connection-order delta lost its surviving edge")
	}
}
