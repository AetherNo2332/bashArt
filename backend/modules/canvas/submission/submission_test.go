package submission

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	fsubmission "bashart/backend/foundation/submission"
	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/node"
)

func raw(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func pathOf(nodeType, key string) string {
	f, ok := node.FieldOf(nodeType, key)
	if !ok {
		panic("field not declared: " + nodeType + "/" + key)
	}
	return f.Path
}

func snapshot() api.CanvasSnapshot {
	return api.CanvasSnapshot{
		Canvas: api.CanvasRecord{ID: "cvs-1", OwnerScope: "user-1", Revision: 9},
		Nodes: []api.NodeRecord{
			{ID: "img", Type: "image", Version: 3},
			{ID: "src", Type: "image", Version: 2},
		},
		Fields: []api.FieldRecord{
			{NodeID: "src", Path: pathOf("image", node.KeyCurrentOutputID), Value: raw("out-1"), Version: 5},
			{NodeID: "src", Path: pathOf("image", node.KeyOutputs), Value: raw([]map[string]any{
				{"id": "out-1", "assetId": "asset-1", "version": 2, "kind": "image"},
			}), Version: 4},
			{NodeID: "img", Path: pathOf("image", node.KeyPrompt), Value: raw("一只猫 @参考图 1"), Version: 1},
			{NodeID: "img", Path: pathOf("image", node.KeyModel), Value: raw("img-model"), Version: 2},
			{NodeID: "img", Path: pathOf("image", "seed"), Value: raw(42), Version: 2},
			{NodeID: "img", Path: pathOf("image", node.KeyCurrentOutputID), Value: raw("old-out"), Version: 7},
			{NodeID: "img", Path: pathOf("image", node.KeyReferences), Value: raw(map[string]any{
				"slot-a": map[string]any{"kind": "media.image", "label": "参考图 1", "role": "style",
					"source": map[string]any{"type": "node", "nodeId": "src"}},
			}), Version: 3},
		},
	}
}

func TestAssembleProducesCanonicalSnapshot(t *testing.T) {
	view, err := Assemble(snapshot(), "img")
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	if view.CanvasID != "cvs-1" || view.NodeID != "img" || view.Capability != "image" || view.Model != "img-model" {
		t.Fatalf("view header = %+v", view)
	}
	if view.Prompt != "一只猫 [参考图 1]" {
		t.Fatalf("prompt = %q", view.Prompt)
	}
	if view.PointerVersion != 7 {
		t.Fatalf("pointerVersion = %d, want 7", view.PointerVersion)
	}
	snap := view.Snapshot
	if snap.Kind != "image.generate" || snap.OwnerScope != "user-1" || snap.Fingerprint == "" {
		t.Fatalf("canonical = %+v", snap)
	}
	if err := fsubmission.Validate(snap); err != nil {
		t.Fatalf("canonical invalid: %v", err)
	}
	if len(snap.Refs) != 1 || snap.Refs[0].Index != 1 || snap.Refs[0].Media.AssetID != "asset-1" || snap.Refs[0].Role != "style" {
		t.Fatalf("refs = %+v", snap.Refs)
	}
	// Declaration order: count, model, ratio(default), seed, sizeSource. Empty-default fields (size) skipped.
	wantKeys := []string{"count", "model", "ratio", "seed", "sizeSource"}
	if len(snap.Settings.Values) != len(wantKeys) {
		t.Fatalf("settings = %+v, want keys %v", snap.Settings.Values, wantKeys)
	}
	for i, k := range wantKeys {
		if snap.Settings.Values[i].Key != k {
			t.Fatalf("settings[%d].key = %q, want %q", i, snap.Settings.Values[i].Key, k)
		}
	}
	if got, _ := snap.Settings.Get("ratio"); got.Kind != "string" || got.String != "1:1" {
		t.Fatalf("ratio = %+v, want default 1:1", got)
	}
	if got, _ := snap.Settings.Get("seed"); got.Number != 42 {
		t.Fatalf("seed = %+v", got)
	}
	if view.Options["count"] != float64(1) || view.Options["ratio"] != "1:1" || view.Options["seed"] != float64(42) {
		t.Fatalf("options = %+v", view.Options)
	}
	if _, hasModel := view.Options["model"]; hasModel {
		t.Fatalf("options must not duplicate model: %+v", view.Options)
	}
	canvasID, nodeID, pointerVersion, err := api.DecodeBusinessRef(view.BusinessRef)
	if err != nil || canvasID != "cvs-1" || nodeID != "img" || pointerVersion != 7 {
		t.Fatalf("businessRef roundtrip = (%s,%s,%d,%v)", canvasID, nodeID, pointerVersion, err)
	}
}

func TestAssembleFailsClosed(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(*api.CanvasSnapshot)
		nodeID  string
		reason  api.Reason
		subcode string
	}{
		{"deleted node", func(s *api.CanvasSnapshot) { s.Nodes[0].Deleted = true }, "img", api.ReasonEntityDeleted, ""},
		{"missing node", func(s *api.CanvasSnapshot) {}, "nope", api.ReasonEntityDeleted, ""},
		{"non media type", func(s *api.CanvasSnapshot) {
			s.Nodes = append(s.Nodes, api.NodeRecord{ID: "txt", Type: "text", Version: 1})
		}, "txt", api.ReasonInvalidCommand, api.SubcodeNotSubmittable},
		{"draw 节点不承载生成提交", func(s *api.CanvasSnapshot) {
			s.Nodes = append(s.Nodes, api.NodeRecord{ID: "drw", Type: "draw", Version: 1})
		}, "drw", api.ReasonInvalidCommand, api.SubcodeNotSubmittable},
		{"missing model", func(s *api.CanvasSnapshot) {
			out := s.Fields[:0]
			for _, f := range s.Fields {
				if f.NodeID == "img" && f.Path == pathOf("image", node.KeyModel) {
					continue
				}
				out = append(out, f)
			}
			s.Fields = out
		}, "img", api.ReasonInvalidCommand, api.SubcodeModelMissing},
		{"unresolved mention", func(s *api.CanvasSnapshot) {
			for i, f := range s.Fields {
				if f.NodeID == "img" && f.Path == pathOf("image", node.KeyPrompt) {
					s.Fields[i].Value = raw("@不存在")
				}
			}
		}, "img", api.ReasonInvalidCommand, api.SubcodeMentionUnresolved},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snap := snapshot()
			tc.mutate(&snap)
			_, err := Assemble(snap, tc.nodeID)
			if err == nil {
				t.Fatalf("Assemble succeeded, want %s/%s", tc.reason, tc.subcode)
			}
			if got := api.ReasonOf(err); got != tc.reason {
				t.Fatalf("reason = %q, want %q (%v)", got, tc.reason, err)
			}
			if got := api.SubcodeOf(err); got != tc.subcode {
				t.Fatalf("subcode = %q, want %q (%v)", got, tc.subcode, err)
			}
			if tc.reason == api.ReasonEntityDeleted && !errors.Is(err, api.ErrEntityDeleted) {
				t.Fatalf("err %v is not ErrEntityDeleted", err)
			}
		})
	}
}

// TestAssembleRejectsDrawBeforeModelCheck 锁定 DEBT-CANVAS-AX-04 的修复：
// draw 是 media.image 引用源（笔迹可被别的节点引用为图像），但它不承载生成提交。
//
// 修复前：生成能力派生自 offers，draw 通过"是否承载生成提交"这道门，
// 之后才在模型为空处被 model_missing 挡下——失败语义答非所问（它压根不该提交）。
// 修复后：draw 在能力这道门就被 early 拒绝（not_submittable）。
//
// 本用例就是"早期"的证据：draw 节点没有任何字段，若代码走到模型检查，
// 必然得到 model_missing；这里拿到的是 not_submittable，说明拒绝发生在更早的位置。
func TestAssembleRejectsDrawBeforeModelCheck(t *testing.T) {
	snap := snapshot()
	snap.Nodes = append(snap.Nodes, api.NodeRecord{ID: "drw", Type: "draw", Version: 1})

	_, err := Assemble(snap, "drw")
	if err == nil {
		t.Fatal("draw 节点被装配成提交视图，期望被拒")
	}
	if got := api.ReasonOf(err); got != api.ReasonInvalidCommand {
		t.Fatalf("reason = %q，期望 %q（%v）", got, api.ReasonInvalidCommand, err)
	}
	if got := api.SubcodeOf(err); got != api.SubcodeNotSubmittable {
		t.Fatalf("subcode = %q，期望 %q（%v）", got, api.SubcodeNotSubmittable, err)
	}
	if !strings.Contains(err.Error(), "不承载生成提交") {
		t.Fatalf("错误 %q 未说明「不承载生成提交」", err.Error())
	}
}

func TestAssembleFingerprintStableAcrossReassemblies(t *testing.T) {
	a, err := Assemble(snapshot(), "img")
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	b, err := Assemble(snapshot(), "img")
	if err != nil {
		t.Fatalf("Assemble second: %v", err)
	}
	if a.Snapshot.Fingerprint != b.Snapshot.Fingerprint {
		t.Fatalf("fingerprint drifted: %s vs %s", a.Snapshot.Fingerprint, b.Snapshot.Fingerprint)
	}
}
