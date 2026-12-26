package writeback

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"bashart/backend/foundation/identity"
	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/api/contracttest"
	"bashart/backend/modules/canvas/node"
	"bashart/backend/modules/canvas/write"
)

type fixture struct {
	t      *testing.T
	ctx    context.Context
	store  *contracttest.MemoryStore
	writer *write.Applier
	svc    *Service
	p      api.Principal
	canvas string
	nodeID string
	seq    int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	store := contracttest.NewMemoryStore()
	store.SeedCanvas("cvs-1", "u1", 0)
	applier, err := write.New(write.Deps{
		Store: store, Authorizer: contracttest.AllowAll{}, ChangeSink: &contracttest.RecordingSink{},
	})
	if err != nil {
		t.Fatalf("write.New: %v", err)
	}
	svc, err := New(Deps{Store: store, Writer: applier})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	f := &fixture{t: t, ctx: ctx, store: store, writer: applier, svc: svc,
		p: identity.Principal{UserID: "u1"}, canvas: "cvs-1"}
	rec, err := applier.Apply(ctx, f.p, api.Command{
		CanvasID: "cvs-1", Surface: api.SurfaceUser, OpID: "op-create", BaseRevision: 0,
		Creates: []api.NodeCreate{{Type: "image", Fields: map[string]json.RawMessage{
			"model": json.RawMessage(`"img-model"`),
		}}},
	})
	if err != nil {
		t.Fatalf("create image: %v", err)
	}
	f.nodeID = rec.Changes[0].NodeID
	return f
}

func (f *fixture) runtime(key string) (json.RawMessage, bool) {
	f.t.Helper()
	snap, err := f.store.Snapshot(f.ctx, f.p.UserID, f.canvas)
	if err != nil {
		f.t.Fatalf("Snapshot: %v", err)
	}
	if key == "currentOutputVersion" {
		decl, _ := node.FieldOf("image", node.KeyCurrentOutputID)
		for _, row := range snap.Fields {
			if row.NodeID == f.nodeID && row.Path == decl.Path {
				b, _ := json.Marshal(row.Version)
				return b, true
			}
		}
		return nil, false
	}
	decl, ok := node.FieldOf("image", key)
	if !ok {
		f.t.Fatalf("field image/%s not declared", key)
	}
	for _, row := range snap.Fields {
		if row.NodeID == f.nodeID && row.Path == decl.Path {
			return row.Value, true
		}
	}
	return nil, false
}

func (f *fixture) pointerVersion() int64 {
	f.t.Helper()
	raw, ok := f.runtime("currentOutputVersion")
	if !ok {
		return 0
	}
	var v int64
	_ = json.Unmarshal(raw, &v)
	return v
}

func (f *fixture) programApply(opID string, writes ...api.FieldWrite) api.Receipt {
	f.t.Helper()
	rec, err := f.writer.Apply(f.ctx, f.p, api.Command{
		CanvasID: f.canvas, Surface: api.SurfaceProgram, OpID: opID,
		BaseRevision: f.store.Revision(f.p.UserID, f.canvas), FieldWrites: writes,
	})
	if err != nil {
		f.t.Fatalf("program apply %s: %v", opID, err)
	}
	return rec
}

func TestApplyResultSucceededAndReplay(t *testing.T) {
	f := newFixture(t)
	ref := api.EncodeBusinessRef(f.canvas, f.nodeID, f.pointerVersion())
	result := api.TaskResult{
		TaskID: "t1", BusinessRef: ref, Status: api.TaskStatusSucceeded, At: "2026-12-18T01:02:03Z",
		Resources: []api.TaskResource{{ID: "asset-9", Kind: "image", Role: "output"}},
	}
	rec, err := f.svc.ApplyResult(f.ctx, f.p, result)
	if err != nil {
		t.Fatalf("ApplyResult: %v", err)
	}
	if len(rec.Conflicts) != 0 {
		t.Fatalf("conflicts = %+v", rec.Conflicts)
	}
	rawOut, _ := f.runtime("outputs")
	outs, err := node.ParseOutputs(rawOut)
	if err != nil || len(outs) != 1 || outs[0].AssetID != "asset-9" || outs[0].TaskID != "t1" {
		t.Fatalf("outputs = %s (err=%v)", rawOut, err)
	}
	if raw, _ := f.runtime("currentOutputId"); string(raw) != `"`+outs[0].ID+`"` {
		t.Fatalf("currentOutputId = %s, want %s", raw, outs[0].ID)
	}
	if raw, _ := f.runtime("status"); string(raw) != `"succeeded"` {
		t.Fatalf("status = %s", raw)
	}
	if raw, _ := f.runtime("lastTaskId"); string(raw) != `"t1"` {
		t.Fatalf("lastTaskId = %s", raw)
	}
	// Re-delivery replays the stored receipt and does not append a second output.
	revBefore := f.store.Revision(f.p.UserID, f.canvas)
	again, err := f.svc.ApplyResult(f.ctx, f.p, result)
	if err != nil {
		t.Fatalf("ApplyResult replay: %v", err)
	}
	if again.Revision != rec.Revision || f.store.Revision(f.p.UserID, f.canvas) != revBefore {
		t.Fatalf("replay changed state: rec=%d again=%d rev=%d/%d", rec.Revision, again.Revision, f.store.Revision(f.p.UserID, f.canvas), revBefore)
	}
	rawOut2, _ := f.runtime("outputs")
	if string(rawOut2) != string(rawOut) {
		t.Fatalf("outputs changed on replay: %s vs %s", rawOut2, rawOut)
	}
}

// captureWriter 透传写核并留存最后一条命令，供断言回写侧组装的字段写入基线。
type captureWriter struct {
	inner api.Write
	last  api.Command
}

func (w *captureWriter) Apply(ctx context.Context, p api.Principal, cmd api.Command) (api.Receipt, error) {
	w.last = cmd
	return w.inner.Apply(ctx, p, cmd)
}

// TestApplyResultOutputsWriteCarriesBaseline 固定回写侧口径：outputs 写入携带合并所依据的
// 既有 outputs[] 行版本作为 BaseVersion（与指针写入同一基线口径），不再是无基线整体覆盖。
func TestApplyResultOutputsWriteCarriesBaseline(t *testing.T) {
	f := newFixture(t)
	f.programApply("op-seed", api.FieldWrite{
		NodeID: f.nodeID, Path: node.KeyOutputs,
		Value: json.RawMessage(`[{"id":"pre-1","assetId":"asset-x","version":1,"taskId":"t8"}]`),
	})
	decl, _ := node.FieldOf("image", node.KeyOutputs)
	seed, ok := f.store.Field(f.p.UserID, f.canvas, f.nodeID, decl.Path)
	if !ok {
		t.Fatal("既有 outputs 行缺失")
	}

	cap := &captureWriter{inner: f.writer}
	svc, err := New(Deps{Store: f.store, Writer: cap})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ref := api.EncodeBusinessRef(f.canvas, f.nodeID, f.pointerVersion())
	if _, err := svc.ApplyResult(f.ctx, f.p, api.TaskResult{
		TaskID: "t9", BusinessRef: ref, Status: api.TaskStatusSucceeded,
		Resources: []api.TaskResource{{ID: "asset-y", Kind: "image"}},
	}); err != nil {
		t.Fatalf("ApplyResult: %v", err)
	}
	var outputsWrite *api.FieldWrite
	for i := range cap.last.FieldWrites {
		if cap.last.FieldWrites[i].Path == node.KeyOutputs {
			outputsWrite = &cap.last.FieldWrites[i]
		}
	}
	if outputsWrite == nil {
		t.Fatal("命令未携带 outputs 写入")
	}
	if outputsWrite.BaseVersion != seed.Version {
		t.Fatalf("outputs BaseVersion = %d，期望既有行版本 %d", outputsWrite.BaseVersion, seed.Version)
	}
}

func TestApplyResultFailedRecordsStatusAndError(t *testing.T) {
	f := newFixture(t)
	ref := api.EncodeBusinessRef(f.canvas, f.nodeID, 0)
	if _, err := f.svc.ApplyResult(f.ctx, f.p, api.TaskResult{
		TaskID: "t2", BusinessRef: ref, Status: api.TaskStatusFailed, Error: "upstream boom",
	}); err != nil {
		t.Fatalf("ApplyResult: %v", err)
	}
	if raw, _ := f.runtime("status"); string(raw) != `"failed"` {
		t.Fatalf("status = %s", raw)
	}
	if raw, _ := f.runtime("error"); string(raw) != `"upstream boom"` {
		t.Fatalf("error = %s", raw)
	}
	if raw, ok := f.runtime(node.KeyCurrentOutputID); ok && len(raw) > 0 {
		t.Fatalf("failed task must not move pointer: %s", raw)
	}
}

func TestApplyResultPointerCASMismatchAppendsOnly(t *testing.T) {
	f := newFixture(t)
	// First program-produced output becomes the current pointer.
	f.programApply("op-out-1",
		api.FieldWrite{NodeID: f.nodeID, Path: node.KeyOutputs, Value: json.RawMessage(`[{"id":"out-1","assetId":"asset-1","version":1}]`)},
		api.FieldWrite{NodeID: f.nodeID, Path: node.KeyCurrentOutputID, Value: json.RawMessage(`"out-1"`)},
	)
	frozen := f.pointerVersion()
	// User-facing program write redirects the pointer to out-2 before the task returns.
	f.programApply("op-out-2",
		api.FieldWrite{NodeID: f.nodeID, Path: node.KeyOutputs, Value: json.RawMessage(`[{"id":"out-1","assetId":"asset-1","version":1},{"id":"out-2","assetId":"asset-2","version":1}]`)},
		api.FieldWrite{NodeID: f.nodeID, Path: node.KeyCurrentOutputID, Value: json.RawMessage(`"out-2"`), BaseVersion: frozen},
	)
	// Task submitted with the older frozen pointer version returns a new asset.
	rec, err := f.svc.ApplyResult(f.ctx, f.p, api.TaskResult{
		TaskID: "t3", BusinessRef: api.EncodeBusinessRef(f.canvas, f.nodeID, frozen),
		Status:    api.TaskStatusSucceeded,
		Resources: []api.TaskResource{{ID: "asset-3", Kind: "image"}},
	})
	if err != nil {
		t.Fatalf("ApplyResult: %v", err)
	}
	if len(rec.Conflicts) != 1 || rec.Conflicts[0].Type != api.ConflictPointerCAS {
		t.Fatalf("conflicts = %+v, want pointer_cas", rec.Conflicts)
	}
	if raw, _ := f.runtime("currentOutputId"); string(raw) != `"out-2"` {
		t.Fatalf("pointer = %s, want out-2 preserved", raw)
	}
	rawOut, _ := f.runtime("outputs")
	if !strings.Contains(string(rawOut), "asset-3") {
		t.Fatalf("outputs append lost: %s", rawOut)
	}
}

// TestApplyResultAppendsInOrderAndKeepsIDNumbering 固定运行域回写的追加语义：
//   - 终态资源按顺序追加，既有产出在前；
//   - 产出 ID 的序号取资源在终态列表里的位置（被跳过的资源也占号）。
func TestApplyResultAppendsInOrderAndKeepsIDNumbering(t *testing.T) {
	f := newFixture(t)
	ref := api.EncodeBusinessRef(f.canvas, f.nodeID, f.pointerVersion())
	// 第一个任务：首条资源没有资产 id（跳过，但仍占号），后两条正常产出。
	if _, err := f.svc.ApplyResult(f.ctx, f.p, api.TaskResult{
		TaskID: "t5", BusinessRef: ref, Status: api.TaskStatusSucceeded,
		Resources: []api.TaskResource{{ID: "  "}, {ID: "asset-a", Kind: "image"}, {ID: "asset-b", Kind: "image"}},
	}); err != nil {
		t.Fatalf("ApplyResult: %v", err)
	}
	rawOut, _ := f.runtime("outputs")
	outs, err := node.ParseOutputs(rawOut)
	if err != nil {
		t.Fatalf("ParseOutputs: %v", err)
	}
	if len(outs) != 2 {
		t.Fatalf("产出 %d 条，期望 2 条: %s", len(outs), rawOut)
	}
	if outs[0].ID != "out_t5_2" || outs[0].AssetID != "asset-a" {
		t.Fatalf("第一条产出 = %+v，期望 out_t5_2/asset-a", outs[0])
	}
	if outs[1].ID != "out_t5_3" || outs[1].AssetID != "asset-b" {
		t.Fatalf("第二条产出 = %+v，期望 out_t5_3/asset-b", outs[1])
	}
	if raw, _ := f.runtime("currentOutputId"); string(raw) != `"out_t5_2"` {
		t.Fatalf("currentOutputId = %s，期望指向本批第一条新产出", raw)
	}
	// 第二个任务：追加在既有产出之后，既有顺序不动。
	if _, err := f.svc.ApplyResult(f.ctx, f.p, api.TaskResult{
		TaskID: "t6", BusinessRef: api.EncodeBusinessRef(f.canvas, f.nodeID, f.pointerVersion()),
		Status:    api.TaskStatusSucceeded,
		Resources: []api.TaskResource{{ID: "asset-c", Kind: "image"}},
	}); err != nil {
		t.Fatalf("ApplyResult(第二任务): %v", err)
	}
	rawOut, _ = f.runtime("outputs")
	outs, err = node.ParseOutputs(rawOut)
	if err != nil {
		t.Fatalf("ParseOutputs: %v", err)
	}
	if len(outs) != 3 {
		t.Fatalf("产出 %d 条，期望 3 条: %s", len(outs), rawOut)
	}
	if outs[2].ID != "out_t6_1" || outs[2].AssetID != "asset-c" {
		t.Fatalf("第三条产出 = %+v，期望 out_t6_1/asset-c", outs[2])
	}
}

// TestApplyResultDedupesSameTaskAsset 固定追加的去重语义：去重键是 (taskId, assetId)。
//   - 同一次终态里重复出现的资产只留一条；
//   - 节点上已有同 (taskId, assetId) 的产出时，本批不新增产出（也不改指针）。
func TestApplyResultDedupesSameTaskAsset(t *testing.T) {
	f := newFixture(t)
	// 批内重复：同一条资源出现两次，只留第一条。
	if _, err := f.svc.ApplyResult(f.ctx, f.p, api.TaskResult{
		TaskID: "t7", BusinessRef: api.EncodeBusinessRef(f.canvas, f.nodeID, f.pointerVersion()),
		Status:    api.TaskStatusSucceeded,
		Resources: []api.TaskResource{{ID: "asset-a", Kind: "image"}, {ID: "asset-a", Kind: "image"}},
	}); err != nil {
		t.Fatalf("ApplyResult: %v", err)
	}
	rawOut, _ := f.runtime("outputs")
	outs, err := node.ParseOutputs(rawOut)
	if err != nil {
		t.Fatalf("ParseOutputs: %v", err)
	}
	if len(outs) != 1 || outs[0].ID != "out_t7_1" {
		t.Fatalf("产出 = %s，期望只留 out_t7_1 一条", rawOut)
	}
	// 已有同 (taskId, assetId) 的产出：本批不新增产出，指针不动。
	f2 := newFixture(t)
	f2.programApply("op-seed", api.FieldWrite{
		NodeID: f2.nodeID, Path: node.KeyOutputs,
		Value: json.RawMessage(`[{"id":"pre-1","assetId":"asset-x","version":1,"taskId":"t8"}]`),
	})
	seed, _ := f2.runtime("outputs")
	if _, err := f2.svc.ApplyResult(f2.ctx, f2.p, api.TaskResult{
		TaskID: "t8", BusinessRef: api.EncodeBusinessRef(f2.canvas, f2.nodeID, f2.pointerVersion()),
		Status:    api.TaskStatusSucceeded,
		Resources: []api.TaskResource{{ID: "asset-x", Kind: "image"}},
	}); err != nil {
		t.Fatalf("ApplyResult: %v", err)
	}
	rawOut, _ = f2.runtime("outputs")
	if string(rawOut) != string(seed) {
		t.Fatalf("重复产出被追加: %s（原有 %s）", rawOut, seed)
	}
	if raw, ok := f2.runtime("currentOutputId"); ok && len(raw) > 0 {
		t.Fatalf("无新增产出却移动了指针: %s", raw)
	}
}

func TestApplyResultIsIdempotentUnderRepeatedSnapshots(t *testing.T) {
	f := newFixture(t)
	ref := api.EncodeBusinessRef(f.canvas, f.nodeID, 0)
	r := api.TaskResult{TaskID: "t4", BusinessRef: ref, Status: api.TaskStatusSucceeded,
		Resources: []api.TaskResource{{ID: "asset-a", Kind: "image"}}}
	first, err := f.svc.ApplyResult(f.ctx, f.p, r)
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	second, err := f.svc.ApplyResult(f.ctx, f.p, r)
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	if first.Revision != second.Revision {
		t.Fatalf("revisions differ: %d vs %d", first.Revision, second.Revision)
	}
}
