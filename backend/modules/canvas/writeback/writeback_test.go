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
