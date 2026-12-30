package write

import (
	"context"
	"encoding/json"
	"testing"

	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/api/contracttest"
	"bashart/backend/modules/canvas/node"
)

func newRuntimeFixture(t *testing.T) (*fixture, context.Context) {
	t.Helper()
	f := newFixture(t, nil)
	return f, context.Background()
}

func (f *fixture) programSet(nodeID string, writes ...api.FieldWrite) api.Command {
	f.seq++
	return api.Command{
		CanvasID: f.canvasID, Surface: api.SurfaceProgram, OpID: f.opID(),
		BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID),
		FieldWrites:  writes,
	}
}

func (f *fixture) nodeRuntime(nodeID, key string) (json.RawMessage, bool) {
	snap, err := f.store.Snapshot(context.Background(), f.principal.UserID, f.canvasID)
	if err != nil {
		f.t.Fatalf("Snapshot: %v", err)
	}
	decl, ok := node.FieldOf("image", key)
	if !ok {
		f.t.Fatalf("field image/%s not declared", key)
	}
	for _, row := range snap.Fields {
		if row.NodeID == nodeID && row.Path == decl.Path {
			return row.Value, true
		}
	}
	return nil, false
}

func imageNode(t *testing.T, f *fixture) string {
	t.Helper()
	f.seq++
	cmd := api.Command{
		CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(),
		BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID),
		Creates: []api.NodeCreate{{Type: "image", Fields: map[string]json.RawMessage{
			"model": json.RawMessage(`"img-model"`),
		}}},
	}
	return f.apply(cmd).Changes[0].NodeID
}

func TestRuntimeOutputsAppendAndPointerFirstAdoption(t *testing.T) {
	f, ctx := newRuntimeFixture(t)
	nodeID := imageNode(t, f)
	outputs := `[{"id":"out-1","assetId":"asset-1","version":1,"kind":"image"}]`
	rec := f.apply(f.programSet(nodeID,
		api.FieldWrite{NodeID: nodeID, Path: "outputs", Value: json.RawMessage(outputs)},
		api.FieldWrite{NodeID: nodeID, Path: "currentOutputId", Value: json.RawMessage(`"out-1"`)},
		api.FieldWrite{NodeID: nodeID, Path: "status", Value: json.RawMessage(`"succeeded"`)},
	))
	if len(rec.Conflicts) != 0 {
		t.Fatalf("unexpected conflicts: %+v", rec.Conflicts)
	}
	if got, ok := f.nodeRuntime(nodeID, "currentOutputId"); !ok || string(got) != `"out-1"` {
		t.Fatalf("currentOutputId = %s (ok=%v)", got, ok)
	}
	if _, err := f.applier.Apply(ctx, f.principal, f.programSet(nodeID,
		api.FieldWrite{NodeID: nodeID, Path: "outputs", Value: json.RawMessage(`[{"id":"x","assetId":"a","version":0}]`)},
	)); err == nil || api.ReasonOf(err) != api.ReasonInvalidCommand {
		t.Fatalf("bad version outputs err = %v, want invalid_command", err)
	}
	// A dangling pointer on a node without outputs is invalid (not a CAS skip).
	other := imageNode(t, f)
	if _, err := f.applier.Apply(ctx, f.principal, f.programSet(other,
		api.FieldWrite{NodeID: other, Path: "currentOutputId", Value: json.RawMessage(`"missing"`)},
	)); err == nil || api.ReasonOf(err) != api.ReasonInvalidCommand {
		t.Fatalf("dangling pointer err = %v, want invalid_command", err)
	}
}

func TestRuntimePointerCASMismatchAppendsOnly(t *testing.T) {
	f, ctx := newRuntimeFixture(t)
	nodeID := imageNode(t, f)
	f.apply(f.programSet(nodeID,
		api.FieldWrite{NodeID: nodeID, Path: "outputs", Value: json.RawMessage(`[{"id":"out-1","assetId":"asset-1","version":1}]`)},
		api.FieldWrite{NodeID: nodeID, Path: "currentOutputId", Value: json.RawMessage(`"out-1"`)},
	))
	// Freeze baseline version of currentOutputId row.
	snap, _ := f.store.Snapshot(ctx, f.principal.UserID, f.canvasID)
	decl, _ := node.FieldOf("image", node.KeyCurrentOutputID)
	var baseline int64
	for _, row := range snap.Fields {
		if row.NodeID == nodeID && row.Path == decl.Path {
			baseline = row.Version
		}
	}
	if baseline == 0 {
		t.Fatal("currentOutputId row version missing")
	}
	// Someone else moves the pointer: row version advances.
	f.apply(f.programSet(nodeID,
		api.FieldWrite{NodeID: nodeID, Path: "outputs", Value: json.RawMessage(`[{"id":"out-1","assetId":"asset-1","version":1},{"id":"out-2","assetId":"asset-2","version":1}]`)},
		api.FieldWrite{NodeID: nodeID, Path: "currentOutputId", Value: json.RawMessage(`"out-2"`), BaseVersion: baseline},
	))
	// Stale writer appends out-3 and tries to redirect the pointer with the old baseline.
	rec := f.apply(f.programSet(nodeID,
		api.FieldWrite{NodeID: nodeID, Path: "outputs", Value: json.RawMessage(`[{"id":"out-1","assetId":"asset-1","version":1},{"id":"out-2","assetId":"asset-2","version":1},{"id":"out-3","assetId":"asset-3","version":1}]`)},
		api.FieldWrite{NodeID: nodeID, Path: "currentOutputId", Value: json.RawMessage(`"out-3"`), BaseVersion: baseline},
	))
	if len(rec.Conflicts) != 1 || rec.Conflicts[0].Type != api.ConflictPointerCAS || rec.Conflicts[0].ServerVersion != baseline+1 {
		t.Fatalf("conflicts = %+v, want one pointer_cas with serverVersion=%d", rec.Conflicts, baseline+1)
	}
	if got, _ := f.nodeRuntime(nodeID, "currentOutputId"); string(got) != `"out-2"` {
		t.Fatalf("pointer moved despite CAS mismatch: %s", got)
	}
	if got, _ := f.nodeRuntime(nodeID, "outputs"); len(got) == 0 || !containsAll(string(got), "out-3") {
		t.Fatalf("outputs append lost on CAS mismatch: %s", got)
	}
	// The change frame for the skipped command carries no pointer write.
	if len(rec.Changes) == 1 && rec.Changes[0].Fields[node.KeyCurrentOutputID] != nil {
		t.Fatalf("skipped pointer write leaked into change frame: %+v", rec.Changes[0].Fields)
	}
	// Retry with the fresh baseline succeeds.
	fresh := baseline + 1
	rec = f.apply(f.programSet(nodeID,
		api.FieldWrite{NodeID: nodeID, Path: "currentOutputId", Value: json.RawMessage(`"out-3"`), BaseVersion: fresh},
	))
	if len(rec.Conflicts) != 0 {
		t.Fatalf("fresh CAS conflicts = %+v", rec.Conflicts)
	}
	if got, _ := f.nodeRuntime(nodeID, "currentOutputId"); string(got) != `"out-3"` {
		t.Fatalf("pointer = %s, want out-3", got)
	}
}

// TestRuntimeOutputsBaselineStaleReportsSuperseded 固定 outputs 写入的基线口径：
// 回写侧携带合并所依据的既有 outputs[] 行版本；基线过期时追加仍生效（LWW），
// 回执记一条 outputs 路径的 superseded 事后通知；刷新基线后再写不再报冲突。
func TestRuntimeOutputsBaselineStaleReportsSuperseded(t *testing.T) {
	f, ctx := newRuntimeFixture(t)
	nodeID := imageNode(t, f)
	f.apply(f.programSet(nodeID,
		api.FieldWrite{NodeID: nodeID, Path: "outputs", Value: json.RawMessage(`[{"id":"out-1","assetId":"asset-1","version":1}]`)},
		api.FieldWrite{NodeID: nodeID, Path: "currentOutputId", Value: json.RawMessage(`"out-1"`)},
	))
	snap, _ := f.store.Snapshot(ctx, f.principal.UserID, f.canvasID)
	decl, _ := node.FieldOf("image", node.KeyOutputs)
	var base int64
	for _, row := range snap.Fields {
		if row.NodeID == nodeID && row.Path == decl.Path {
			base = row.Version
		}
	}
	if base == 0 {
		t.Fatal("outputs 行版本缺失")
	}
	// 另一方先把 outputs 推进一行（无基线写入）。
	f.apply(f.programSet(nodeID,
		api.FieldWrite{NodeID: nodeID, Path: "outputs", Value: json.RawMessage(`[{"id":"out-1","assetId":"asset-1","version":1},{"id":"out-2","assetId":"asset-2","version":1}]`)},
	))
	// 过期基线（仍按 v1）追加：写入仍生效，回执记一条 outputs superseded。
	rec := f.apply(f.programSet(nodeID,
		api.FieldWrite{NodeID: nodeID, Path: "outputs",
			Value:       json.RawMessage(`[{"id":"out-1","assetId":"asset-1","version":1},{"id":"out-2","assetId":"asset-2","version":1},{"id":"out-3","assetId":"asset-3","version":1}]`),
			BaseVersion: base,
		},
	))
	if len(rec.Conflicts) != 1 {
		t.Fatalf("conflicts = %+v，期望 1 条 superseded", rec.Conflicts)
	}
	c := rec.Conflicts[0]
	if c.Type != api.ConflictSuperseded || c.Path != node.KeyOutputs || c.ServerVersion != base+1 || c.ClientBaseVersion != base {
		t.Fatalf("superseded 明细 = %+v", c)
	}
	if got, _ := f.nodeRuntime(nodeID, "outputs"); !containsAll(string(got), "out-3") {
		t.Fatalf("过期基线追加被丢弃: %s", got)
	}
	// 刷新到当前行版本后再写：不再报冲突。
	snap, _ = f.store.Snapshot(ctx, f.principal.UserID, f.canvasID)
	var fresh int64
	for _, row := range snap.Fields {
		if row.NodeID == nodeID && row.Path == decl.Path {
			fresh = row.Version
		}
	}
	rec = f.apply(f.programSet(nodeID,
		api.FieldWrite{NodeID: nodeID, Path: "outputs",
			Value:       json.RawMessage(`[{"id":"out-1","assetId":"asset-1","version":1},{"id":"out-2","assetId":"asset-2","version":1},{"id":"out-3","assetId":"asset-3","version":1},{"id":"out-4","assetId":"asset-4","version":1}]`),
			BaseVersion: fresh,
		},
	))
	if len(rec.Conflicts) != 0 {
		t.Fatalf("新鲜基线不应有冲突: %+v", rec.Conflicts)
	}
}

// TestAppendOutputsMergesDedupesAndKeepsOrder 固定追加语义：既有产出在前、本批新增在后；
// 去重键是产出自身的 (taskId, assetId)——既有产出优先，批内重复只留第一条。
func TestAppendOutputsMergesDedupesAndKeepsOrder(t *testing.T) {
	existing := []node.Output{
		{ID: "out_t1_1", AssetID: "asset-1", Version: 1, TaskID: "t1"},
		{ID: "out_t0_1", AssetID: "asset-0", Version: 1, TaskID: "t0"},
	}
	added := []node.Output{
		{ID: "out_t2_1", AssetID: "asset-1", Version: 1, TaskID: "t2"}, // 跨任务同资产：不是重复
		{ID: "out_t2_2", AssetID: "asset-2", Version: 1, TaskID: "t2"},
		{ID: "out_t2_3", AssetID: "asset-1", Version: 1, TaskID: "t2"}, // 批内重复：跳过
		{ID: "out_t1_9", AssetID: "asset-1", Version: 1, TaskID: "t1"}, // 与既有同 (taskId, assetId)：跳过
		{ID: "out_t3_1", AssetID: "asset-3", Version: 1, TaskID: "t3"},
	}
	merged := AppendOutputs(existing, added)
	want := []string{"out_t1_1", "out_t0_1", "out_t2_1", "out_t2_2", "out_t3_1"}
	if len(merged) != len(want) {
		t.Fatalf("合并后 %d 条，期望 %d 条: %+v", len(merged), len(want), merged)
	}
	for i, id := range want {
		if merged[i].ID != id {
			t.Fatalf("合并后第 %d 条 = %q，期望 %q", i, merged[i].ID, id)
		}
	}
	// 空批次：结果与既有等价，且不与入参共享底层数组。
	empty := AppendOutputs(existing, nil)
	if len(empty) != len(existing) {
		t.Fatalf("空批次后 %d 条，期望 %d 条", len(empty), len(existing))
	}
	empty[0].ID = "mutated"
	if existing[0].ID != "out_t1_1" {
		t.Fatalf("合并结果与入参共享底层数组: %+v", existing[0])
	}
	// 空产出列表：结果为空（不是 nil 之外的东西，也不报错）。
	if got := AppendOutputs(nil, nil); len(got) != 0 {
		t.Fatalf("空产出列表合并出 %d 条", len(got))
	}
}

// TestOutputIDMintsStableSequentialIDs 固定产出 ID 的铸造规则：out_<taskID>_<n>。
func TestOutputIDMintsStableSequentialIDs(t *testing.T) {
	if got := OutputID("t1", 1); got != "out_t1_1" {
		t.Fatalf("OutputID(t1,1) = %q", got)
	}
	if got := OutputID("t1", 12); got != "out_t1_12" {
		t.Fatalf("OutputID(t1,12) = %q", got)
	}
}

func containsAll(haystack string, needles ...string) bool {
	for _, n := range needles {
		found := false
		for i := 0; i+len(n) <= len(haystack); i++ {
			if haystack[i:i+len(n)] == n {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func TestRuntimeUserCannotWriteRuntimeFields(t *testing.T) {
	f := newFixture(t, nil)
	nodeID := imageNode(t, f)
	err := f.applyErr(f.setField(nodeID, "outputs", `[]`, 0))
	if api.ReasonOf(err) != api.ReasonInvalidCommand {
		t.Fatalf("err = %v, want invalid_command", err)
	}
}

func TestMentionValidationAtWriteTime(t *testing.T) {
	f := newFixture(t, nil)
	// Create image with a dangling @ mention -> rejected with invalid_command + subcode.
	f.seq++
	bad := api.Command{
		CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(),
		BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID),
		Creates: []api.NodeCreate{{Type: "image", Fields: map[string]json.RawMessage{
			"prompt": json.RawMessage(`"一只猫 @参考图"`),
		}}},
	}
	err := f.applyErr(bad)
	if api.ReasonOf(err) != api.ReasonInvalidCommand || api.SubcodeOf(err) != api.SubcodeMentionUnresolved {
		t.Fatalf("err = %v, want invalid_command/mention_unresolved", err)
	}
	// Same prompt with a matching text literal slot passes.
	f.seq++
	good := api.Command{
		CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(),
		BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID),
		Creates: []api.NodeCreate{{Type: "image", Fields: map[string]json.RawMessage{
			"prompt":     json.RawMessage(`"一只猫 @参考图"`),
			"references": json.RawMessage(`{"s1":{"kind":"text","label":"参考图","source":{"type":"literal","literal":"赛博朋克"}}}`),
		}}},
	}
	nodeID := f.apply(good).Changes[0].NodeID
	// Clearing the slots while the prompt still mentions them is rejected.
	f.seq++
	err = f.applyErr(api.Command{
		CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(),
		BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID),
		FieldWrites:  []api.FieldWrite{{NodeID: nodeID, Path: "references", Op: api.FieldOpUnset}},
	})
	if api.SubcodeOf(err) != api.SubcodeMentionUnresolved {
		t.Fatalf("unset references err = %v, want mention_unresolved", err)
	}
	// Rewriting the prompt without @ then unsetting slots is fine.
	f.apply(f.setField(nodeID, "prompt", `"一只猫"`, 0))
	f.apply(api.Command{
		CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: "op-unset-refs",
		BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID),
		FieldWrites:  []api.FieldWrite{{NodeID: nodeID, Path: "references", Op: api.FieldOpUnset}},
	})
	if api.ReasonOf(f.applyErr(f.setField(nodeID, "prompt", `"@参考图"`, 0))) != api.ReasonInvalidCommand {
		t.Fatal("dangling mention after slot removal accepted")
	}
}

var _ api.ChangeSource = contracttest.NeverWake{}
