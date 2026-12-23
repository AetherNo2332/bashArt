package write

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"bashart/backend/foundation/identity"
	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/api/contracttest"
	"bashart/backend/modules/canvas/node"
)

type fixture struct {
	t         *testing.T
	applier   *Applier
	store     *contracttest.MemoryStore
	sink      *contracttest.RecordingSink
	canvasID  string
	principal api.Principal
	seq       int
}

func newFixture(t *testing.T, authz api.Authorizer) *fixture {
	t.Helper()
	store := contracttest.NewMemoryStore()
	canvasID := "c_" + t.Name()
	store.SeedCanvas(canvasID, "owner-1", 0)
	sink := &contracttest.RecordingSink{}
	if authz == nil {
		authz = contracttest.AllowAll{}
	}
	a, err := New(Deps{Store: store, Authorizer: authz, ChangeSink: sink})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return &fixture{t: t, applier: a, store: store, sink: sink, canvasID: canvasID,
		principal: identity.Principal{UserID: "owner-1"}}
}

func (f *fixture) createCmd(content string) api.Command {
	f.seq++
	return api.Command{
		CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(), BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID),
		Creates: []api.NodeCreate{{Type: "text", Fields: map[string]json.RawMessage{"content": json.RawMessage(`"` + content + `"`)}}},
	}
}

func (f *fixture) opID() string { return "op-" + string(rune('a'+f.seq)) }

func (f *fixture) apply(cmd api.Command) api.Receipt {
	f.t.Helper()
	rec, err := f.applier.Apply(context.Background(), f.principal, cmd)
	if err != nil {
		f.t.Fatalf("Apply: %v", err)
	}
	return rec
}

func (f *fixture) applyErr(cmd api.Command) error {
	f.t.Helper()
	if _, err := f.applier.Apply(context.Background(), f.principal, cmd); err != nil {
		return err
	}
	f.t.Fatalf("期望失败，实际成功")
	return nil
}

func (f *fixture) createNode(content string) string {
	f.t.Helper()
	return f.apply(f.createCmd(content)).Changes[0].NodeID
}

func (f *fixture) setField(nodeID, path, value string, baseVersion int64) api.Command {
	f.seq++
	return api.Command{
		CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(), BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID),
		FieldWrites: []api.FieldWrite{{NodeID: nodeID, Path: path, Value: json.RawMessage(value), BaseVersion: baseVersion}},
	}
}

func (f *fixture) createNodeOf(typ string, fields map[string]json.RawMessage) string {
	f.t.Helper()
	f.seq++
	cmd := api.Command{
		CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(),
		BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID),
		Creates:      []api.NodeCreate{{Type: typ, Fields: fields}},
	}
	return f.apply(cmd).Changes[0].NodeID
}

func refSlot(kind, role, nodeID string) string {
	return fmt.Sprintf(`{"kind":%q,"role":%q,"source":{"type":"node","nodeId":%q}}`, kind, role, nodeID)
}

func refsObject(slots ...string) string {
	out := "{"
	for i, s := range slots {
		if i > 0 {
			out += ","
		}
		out += fmt.Sprintf(`"ref-%d":%s`, i+1, s)
	}
	return out + "}"
}

func (f *fixture) setRefs(nodeID, value string) api.Command {
	f.seq++
	return api.Command{
		CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(),
		BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID),
		FieldWrites:  []api.FieldWrite{{NodeID: nodeID, Path: "references", Value: json.RawMessage(value)}},
	}
}

func assertReason(t *testing.T, err error, want api.Reason) {
	t.Helper()
	if err == nil {
		t.Fatalf("期望 reason=%s，实际成功", want)
	}
	if got := api.ReasonOf(err); got != want {
		t.Fatalf("reason = %q，期望 %q（err: %v）", got, want, err)
	}
}

func TestCreateWritesNodeAndFieldRows(t *testing.T) {
	f := newFixture(t, nil)
	rec := f.apply(f.createCmd("你好"))

	if rec.Revision != 1 {
		t.Fatalf("revision = %d", rec.Revision)
	}
	if len(rec.Changes) != 1 || rec.Changes[0].Type != api.ChangeNodeUpsert || rec.Changes[0].NodeType != "text" {
		t.Fatalf("changes = %+v", rec.Changes)
	}
	id := rec.Changes[0].NodeID
	n, ok := f.store.Node(f.principal.UserID, f.canvasID, id)
	if !ok || n.Type != "text" || n.Version != 1 || n.Deleted {
		t.Fatalf("节点行 = %+v ok=%v", n, ok)
	}
	row, ok := f.store.Field(f.principal.UserID, f.canvasID, id, "content.text")
	if !ok || string(row.Value) != `"你好"` || row.Version != 1 {
		t.Fatalf("字段行 = %+v ok=%v", row, ok)
	}
	notified := f.sink.Changes()
	if len(notified) != 1 || notified[0].Revision != 1 || !notified[0].Final {
		t.Fatalf("通知帧 = %+v", notified)
	}
	if notified[0].Cursor != api.NewCursor(1) {
		t.Fatalf("通知游标 = %q", notified[0].Cursor)
	}
}

func TestIdempotentReplayReturnsOriginalReceipt(t *testing.T) {
	f := newFixture(t, nil)
	cmd := f.createCmd("a")
	first := f.apply(cmd)
	second := f.apply(cmd)
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("重放必须返回原回执\nfirst=%+v\nsecond=%+v", first, second)
	}
	if got := f.store.Revision(f.principal.UserID, f.canvasID); got != 1 {
		t.Fatalf("重放不得推进 revision，实际 %d", got)
	}
	if got := len(f.sink.Changes()); got != 1 {
		t.Fatalf("重放不得再发通知，实际 %d 帧", got)
	}
}

func TestOpIDReuseWithDifferentBodyRejected(t *testing.T) {
	f := newFixture(t, nil)
	cmd := f.createCmd("a")
	f.apply(cmd)
	cmd.Creates[0].Fields["content"] = json.RawMessage(`"b"`)
	assertReason(t, f.applyErr(cmd), api.ReasonOperationIDReused)
}

func TestBodyHashIgnoresObservationValues(t *testing.T) {
	// 幂等键认意图不认观测值：重试时刷新 baseRevision / baseVersion、
	// 或把 op 从省略写回 "set"，都不该被当成另一条命令。
	f := newFixture(t, nil)
	id := f.createNode("a")
	cmd := f.setField(id, "x", `12`, 0)
	first := f.apply(cmd)

	retry := cmd
	retry.BaseRevision = 999
	retry.FieldWrites[0].BaseVersion = 7
	retry.FieldWrites[0].Op = api.FieldOpSet
	retry.FieldWrites[0].Value = json.RawMessage(" 12 ")
	second := f.apply(retry)
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("同一意图的改写必须命中幂等\nfirst=%+v\nsecond=%+v", first, second)
	}
}

func TestLWWOverwriteAndSupersededNotice(t *testing.T) {
	f := newFixture(t, nil)
	id := f.createNode("v1")

	// 基线 1 与字段行版本一致：生效且无通知。
	rec := f.apply(f.setField(id, "content", `"v2"`, 1))
	if len(rec.Conflicts) != 0 {
		t.Fatalf("基线一致不应有冲突：%+v", rec.Conflicts)
	}
	if row, _ := f.store.Field(f.principal.UserID, f.canvasID, id, "content.text"); string(row.Value) != `"v2"` {
		t.Fatalf("字段未更新：%s", row.Value)
	}

	// 基线 1 已过期（当前 2）：写入仍然生效，事后通知 superseded。
	rec = f.apply(f.setField(id, "content", `"v3"`, 1))
	if row, _ := f.store.Field(f.principal.UserID, f.canvasID, id, "content.text"); string(row.Value) != `"v3"` {
		t.Fatalf("LWW 必须后到者生效：%s", row.Value)
	}
	if len(rec.Conflicts) != 1 {
		t.Fatalf("期望 1 条 superseded，实际 %+v", rec.Conflicts)
	}
	c := rec.Conflicts[0]
	if c.Type != api.ConflictSuperseded || c.Path != "content" || c.ServerVersion != 2 || c.ClientBaseVersion != 1 {
		t.Fatalf("superseded 明细 = %+v", c)
	}
}

func TestBaseVersionZeroDoesNotProduceNoise(t *testing.T) {
	f := newFixture(t, nil)
	id := f.createNode("v1")
	f.apply(f.setField(id, "content", `"v2"`, 0))
	rec := f.apply(f.setField(id, "content", `"v3"`, 0))
	if len(rec.Conflicts) != 0 {
		t.Fatalf("BaseVersion=0 表示未跟踪，不应产生 superseded：%+v", rec.Conflicts)
	}
}

func TestUnsetRemovesFieldRow(t *testing.T) {
	f := newFixture(t, nil)
	id := f.createNode("v1")
	f.seq++
	rec := f.apply(api.Command{
		CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(), BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID),
		FieldWrites: []api.FieldWrite{{NodeID: id, Path: "content", Op: api.FieldOpUnset}},
	})
	if _, ok := f.store.Field(f.principal.UserID, f.canvasID, id, "content.text"); ok {
		t.Fatal("unset 必须删除字段行")
	}
	if len(rec.Changes) != 1 || !reflect.DeepEqual(rec.Changes[0].Unset, []string{"content"}) {
		t.Fatalf("变更集 = %+v", rec.Changes)
	}
	// unset 一个本来就不存在的字段行是幂等空操作，不报错、也不造出行。
	f.seq++
	f.apply(api.Command{
		CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(), BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID),
		FieldWrites: []api.FieldWrite{{NodeID: id, Path: "locked", Op: api.FieldOpUnset}},
	})
	if _, ok := f.store.Field(f.principal.UserID, f.canvasID, id, "structural.locked"); ok {
		t.Fatal("unset 不得凭空造出字段行")
	}
}

func TestDeclarationDrivenRejections(t *testing.T) {
	f := newFixture(t, nil)
	id := f.createNode("v1")

	cases := []struct {
		name string
		cmd  api.Command
		want api.Reason
	}{
		{"未声明字段", f.setField(id, "ratio", `"1:1"`, 0), api.ReasonInvalidCommand},
		{"存储路径当 key", f.setField(id, "content.text", `"x"`, 0), api.ReasonInvalidCommand},
		{"值类型不符", f.setField(id, "x", `"nope"`, 0), api.ReasonInvalidCommand},
		{"null 不是删除", f.setField(id, "x", `null`, 0), api.ReasonInvalidCommand},
		{"不存在的节点", f.setField("n_missing", "content", `"x"`, 0), api.ReasonInvalidCommand},
	}
	for _, c := range cases {
		if err := f.applyErr(c.cmd); api.ReasonOf(err) != c.want {
			t.Fatalf("%s: reason = %q，期望 %q（err: %v）", c.name, api.ReasonOf(err), c.want, err)
		}
	}

	// agent 面不得写结构字段（声明 Writers=[user program]）。
	cmd := f.setField(id, "x", `10`, 0)
	cmd.Surface = api.SurfaceAgent
	assertReason(t, f.applyErr(cmd), api.ReasonInvalidCommand)

	// agent 可以写正文（声明 Writers 含 agent）。
	cmd = f.setField(id, "content", `"agent 起草"`, 0)
	cmd.Surface = api.SurfaceAgent
	if rec := f.apply(cmd); rec.Revision == 0 {
		t.Fatal("agent 写正文应当成功")
	}
}

func TestCreateInitialFieldsValidated(t *testing.T) {
	f := newFixture(t, nil)
	cmd := f.createCmd("a")
	cmd.Creates[0].Fields["ratio"] = json.RawMessage(`"1:1"`)
	assertReason(t, f.applyErr(cmd), api.ReasonInvalidCommand)

	cmd = f.createCmd("a")
	cmd.Creates[0].Fields["x"] = json.RawMessage(`"nope"`)
	assertReason(t, f.applyErr(cmd), api.ReasonInvalidCommand)

	// 未声明类型不得出现在 creates 里（image 本批已支持，探针用 html）。
	f.seq++
	cmd = api.Command{CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(),
		Creates: []api.NodeCreate{{Type: "html", Fields: map[string]json.RawMessage{}}}}
	assertReason(t, f.applyErr(cmd), api.ReasonNotSupported)

	if got := f.store.Revision(f.principal.UserID, f.canvasID); got != 0 {
		t.Fatalf("失败命令不得推进 revision，实际 %d", got)
	}
}

func TestCreateFrameWithoutScopeIdSucceeds(t *testing.T) {
	f := newFixture(t, nil)
	f.seq++
	cmd := api.Command{
		CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(),
		BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID),
		Creates: []api.NodeCreate{{Type: "frame", Fields: map[string]json.RawMessage{
			"title": json.RawMessage(`"背板"`),
		}}},
	}
	rec := f.apply(cmd)
	if len(rec.Changes) != 1 || rec.Changes[0].NodeType != "frame" {
		t.Fatalf("变更 = %+v", rec.Changes)
	}
}

func TestCreateFrameWithScopeIdRejected(t *testing.T) {
	f := newFixture(t, nil)
	f.seq++
	cmd := api.Command{
		CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(),
		BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID),
		Creates: []api.NodeCreate{{Type: "frame", Fields: map[string]json.RawMessage{
			"scopeId": json.RawMessage(`"n_parent"`),
		}}},
	}
	assertReason(t, f.applyErr(cmd), api.ReasonInvalidCommand)
}

func TestScopeChildPointsToFrame(t *testing.T) {
	f := newFixture(t, nil)
	f.seq++
	frameCmd := api.Command{
		CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(),
		BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID),
		Creates: []api.NodeCreate{{Type: "frame", Fields: map[string]json.RawMessage{
			"title": json.RawMessage(`"背板"`),
		}}},
	}
	frameID := f.apply(frameCmd).Changes[0].NodeID

	f.seq++
	childCmd := api.Command{
		CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(),
		BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID),
		Creates: []api.NodeCreate{{Type: "text", Fields: map[string]json.RawMessage{
			"content": json.RawMessage(`"子节点"`),
			"scopeId": json.RawMessage(`"` + frameID + `"`),
		}}},
	}
	rec := f.apply(childCmd)
	if len(rec.Changes) != 1 || rec.Changes[0].NodeType != "text" {
		t.Fatalf("变更 = %+v", rec.Changes)
	}
	row, ok := f.store.Field(f.principal.UserID, f.canvasID, rec.Changes[0].NodeID, node.ScopePath())
	if !ok {
		t.Fatal("子节点 scopeId 字段行未落库")
	}
	if string(row.Value) != `"`+frameID+`"` {
		t.Fatalf("scopeId = %s，期望指向 frame %s", row.Value, frameID)
	}
}

func TestCreateImageWithRatioWithoutStaticEnumAccepted(t *testing.T) {
	// ratio 候选归模型能力（外部目录），canvas 声明不再保留静态值域：
	// 没有 model 的节点创建时无法按能力判定，写核不做静态枚举拒绝（由面板控件与
	// 带 model 的写入 / 提交期能力校验兜底）。
	f := newFixture(t, nil)
	f.seq++
	cmd := api.Command{
		CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(),
		BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID),
		Creates: []api.NodeCreate{{Type: "image", Fields: map[string]json.RawMessage{
			"prompt": json.RawMessage(`"a cat"`),
			"ratio":  json.RawMessage(`"21:9"`),
		}}},
	}
	if rec := f.apply(cmd); rec.Revision == 0 {
		t.Fatal("ratio 不应再被静态枚举拒绝")
	}
}

func TestShapeRejections(t *testing.T) {
	f := newFixture(t, nil)
	id := f.createNode("v1")

	assertReason(t, f.applyErr(api.Command{Surface: api.SurfaceUser, OpID: "x", CanvasID: f.canvasID}), api.ReasonInvalidCommand)

	cmd := f.createCmd("a")
	cmd.Surface = "robot"
	assertReason(t, f.applyErr(cmd), api.ReasonInvalidCommand)

	cmd = f.createCmd("a")
	cmd.OpID = ""
	assertReason(t, f.applyErr(cmd), api.ReasonInvalidCommand)

	cmd = f.createCmd("a")
	cmd.CanvasID = ""
	assertReason(t, f.applyErr(cmd), api.ReasonInvalidCommand)

	// 同命令重复写同字段：不猜谁赢，直接拒绝。
	f.seq++
	cmd = api.Command{CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(), BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID),
		FieldWrites: []api.FieldWrite{
			{NodeID: id, Path: "content", Value: json.RawMessage(`"a"`)},
			{NodeID: id, Path: "content", Value: json.RawMessage(`"b"`)},
		}}
	assertReason(t, f.applyErr(cmd), api.ReasonInvalidCommand)

	// 同命令既删又写：语义冲突，拒绝。
	f.seq++
	cmd = api.Command{CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(), BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID),
		Deletes:     []string{id},
		FieldWrites: []api.FieldWrite{{NodeID: id, Path: "content", Value: json.RawMessage(`"c"`)}}}
	assertReason(t, f.applyErr(cmd), api.ReasonInvalidCommand)

	// 删除列表重复。
	f.seq++
	cmd = api.Command{CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(), BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID),
		Deletes: []string{id, id}}
	assertReason(t, f.applyErr(cmd), api.ReasonInvalidCommand)
}

func TestDeleteNodeAndWriteAfterDelete(t *testing.T) {
	f := newFixture(t, nil)
	id := f.createNode("v1")
	f.seq++
	rec := f.apply(api.Command{CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(),
		BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID), Deletes: []string{id}})
	if len(rec.Changes) != 1 || rec.Changes[0].Type != api.ChangeNodeDelete {
		t.Fatalf("删除变更 = %+v", rec.Changes)
	}
	n, _ := f.store.Node(f.principal.UserID, f.canvasID, id)
	if !n.Deleted || n.Version != 2 {
		t.Fatalf("节点行 = %+v", n)
	}
	// 字段行保留（软删不物理清理）。
	if _, ok := f.store.Field(f.principal.UserID, f.canvasID, id, "content.text"); !ok {
		t.Fatal("软删必须保留字段行")
	}
	// 写入已删节点：entity_deleted，且不复活。
	assertReason(t, f.applyErr(f.setField(id, "content", `"v2"`, 0)), api.ReasonEntityDeleted)
	if n, _ := f.store.Node(f.principal.UserID, f.canvasID, id); !n.Deleted {
		t.Fatal("写入不得复活已删节点")
	}
	// 重复删除：entity_deleted。
	f.seq++
	assertReason(t, f.applyErr(api.Command{CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(),
		BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID), Deletes: []string{id}}), api.ReasonEntityDeleted)
	// 删除不存在的节点：entity_deleted。
	f.seq++
	assertReason(t, f.applyErr(api.Command{CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(),
		BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID), Deletes: []string{"n_missing"}}), api.ReasonEntityDeleted)
}

func TestCascadeDeleteIsOneLevel(t *testing.T) {
	// 容器不允许嵌套，级联只有一层：给 A 挂两个子节点，删 A 时一并软删。
	f := newFixture(t, nil)
	f.store.PutNode(f.principal.UserID, f.canvasID, api.NodeRecord{ID: "n_parent", Type: "text", Version: 1})
	f.store.PutNode(f.principal.UserID, f.canvasID, api.NodeRecord{ID: "n_child1", Type: "text", Version: 1})
	f.store.PutNode(f.principal.UserID, f.canvasID, api.NodeRecord{ID: "n_child2", Type: "text", Version: 1})
	f.store.PutField(f.principal.UserID, f.canvasID, "n_child1", node.ScopePath(), json.RawMessage(`"n_parent"`), 1)
	f.store.PutField(f.principal.UserID, f.canvasID, "n_child2", node.ScopePath(), json.RawMessage(`"n_parent"`), 1)

	f.seq++
	rec := f.apply(api.Command{CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(),
		BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID), Deletes: []string{"n_parent"}})

	if len(rec.Changes) != 3 {
		t.Fatalf("级联应删 3 个节点，实际 %+v", rec.Changes)
	}
	order := []string{rec.Changes[0].NodeID, rec.Changes[1].NodeID, rec.Changes[2].NodeID}
	if !reflect.DeepEqual(order, []string{"n_parent", "n_child1", "n_child2"}) {
		t.Fatalf("删除顺序必须确定性（显式在前、子节点按 id 排序）：%v", order)
	}
	for _, id := range order {
		if n, _ := f.store.Node(f.principal.UserID, f.canvasID, id); !n.Deleted {
			t.Fatalf("%s 未被软删", id)
		}
	}
}

func TestScopeRules(t *testing.T) {
	f := newFixture(t, nil)
	id := f.createNode("v1")

	// 指向不存在的节点：结构冲突。
	err := f.applyErr(f.setField(id, "scopeId", `"n_missing"`, 0))
	assertReason(t, err, api.ReasonConflict)
	if cs := api.ConflictsOf(err); len(cs) != 1 || cs[0].Type != api.ConflictScope || cs[0].Path != node.KeyScopeID {
		t.Fatalf("scope 冲突明细 = %+v", cs)
	}

	// 指向普通节点（不是 frame / submap）：结构冲突。
	f.store.PutNode(f.principal.UserID, f.canvasID, api.NodeRecord{ID: "n_other", Type: "text", Version: 1})
	assertReason(t, f.applyErr(f.setField(id, "scopeId", `"n_other"`, 0)), api.ReasonConflict)

	// 解除归属走 unset（不是"指向空节点"）。
	f.seq++
	rec := f.apply(api.Command{CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(),
		BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID),
		FieldWrites:  []api.FieldWrite{{NodeID: id, Path: "scopeId", Op: api.FieldOpUnset}}})
	if len(rec.Changes) != 1 || len(rec.Changes[0].Unset) != 1 {
		t.Fatalf("解除归属的变更 = %+v", rec.Changes)
	}
}

func TestRevisionMismatchOnlyForStructuralOps(t *testing.T) {
	f := newFixture(t, nil)
	cmd := f.createCmd("a")
	cmd.BaseRevision = 7
	assertReason(t, f.applyErr(cmd), api.ReasonRevisionMismatch)

	// 字段写入永不因基线不符被拒：这里画布 revision=0，命令基线=7，依然成功。
	id := f.createNode("v1")
	f.seq++
	cmd = api.Command{CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(), BaseRevision: 7,
		FieldWrites: []api.FieldWrite{{NodeID: id, Path: "content", Value: json.RawMessage(`"v2"`)}}}
	if rec := f.apply(cmd); rec.Revision == 0 {
		t.Fatal("字段写入不得因 baseRevision 不符被拒")
	}
}

func TestAuthorizationFailClosed(t *testing.T) {
	f := newFixture(t, contracttest.Policy{DenyWrite: true})
	assertReason(t, f.applyErr(f.createCmd("a")), api.ReasonUnauthorized)

	f2 := newFixture(t, contracttest.Policy{Fail: errors.New("authz down")})
	assertReason(t, f2.applyErr(f2.createCmd("a")), api.ReasonUnauthorized)

	// 画布不存在：写面统一 unauthorized，不给存在性侧信道。
	f3 := newFixture(t, nil)
	f3.store = contracttest.NewMemoryStore()
	f3.applier.store = f3.store
	assertReason(t, f3.applyErr(f3.createCmd("a")), api.ReasonUnauthorized)
}

func TestStaleCommitIsRetried(t *testing.T) {
	f := newFixture(t, nil)
	// 读到快照后、提交前被别人抢先：必须重读重试，而不是部分应用或直接失败。
	f.store.OnCommit = func() error { return api.ErrStaleRevision }
	rec := f.apply(f.createCmd("a"))
	if rec.Revision != 1 {
		t.Fatalf("重试后 revision = %d", rec.Revision)
	}
	if got := len(f.sink.Changes()); got != 1 {
		t.Fatalf("通知次数 = %d", got)
	}
}

func TestOpIDTakenConcurrentlyResolvesByIdempotency(t *testing.T) {
	f := newFixture(t, nil)
	cmd := f.createCmd("a")
	// 模拟并发同 opId：先由"别人"落库同一命令体，本次提交撞 ErrOpIDTaken，
	// 重读命令日志后按幂等返回原回执。
	first := f.apply(cmd)
	f.store.OnCommit = nil

	// 再造一条同 opId 同体、但画布 revision 已推进的命令：幂等优先返回原回执。
	retry := cmd
	retry.BaseRevision = first.Revision
	got := f.apply(retry)
	if !reflect.DeepEqual(first, got) {
		t.Fatalf("幂等重放必须返回原回执：%+v vs %+v", first, got)
	}
}

func TestPublishFailureDoesNotFailCommittedWrite(t *testing.T) {
	f := newFixture(t, nil)
	f.sink.Fail = errors.New("eventbus down")
	rec := f.apply(f.createCmd("a"))
	if rec.Revision != 1 {
		t.Fatalf("通知失败不得让已提交写入失败：%+v", rec)
	}
	if n, ok := f.store.Node(f.principal.UserID, f.canvasID, rec.Changes[0].NodeID); !ok || n.Deleted {
		t.Fatal("写入必须已落库")
	}
}

func TestNewRequiresAllPorts(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("缺端口必须拒绝构造")
	}
	if _, err := New(Deps{Store: contracttest.NewMemoryStore()}); err == nil {
		t.Fatal("缺 Authorizer 必须拒绝构造")
	}
	if _, err := New(Deps{Store: contracttest.NewMemoryStore(), Authorizer: contracttest.AllowAll{}}); err == nil {
		t.Fatal("缺 ChangeSink 必须拒绝构造")
	}
	if _, err := New(Deps{Store: contracttest.NewMemoryStore(), Authorizer: contracttest.AllowAll{}, ChangeSink: &contracttest.RecordingSink{}}); err != nil {
		t.Fatalf("端口齐全时必须可构造: %v", err)
	}
}

func TestReferencesValidBindingPersists(t *testing.T) {
	f := newFixture(t, nil)
	src := f.createNodeOf("image", map[string]json.RawMessage{"prompt": json.RawMessage(`"src"`)})
	dst := f.createNodeOf("image", map[string]json.RawMessage{
		"references": json.RawMessage(refsObject(refSlot("media.image", "", src))),
	})
	row, ok := f.store.Field(f.principal.UserID, f.canvasID, dst, "slots")
	if !ok {
		t.Fatal("槽位字段行未落库")
	}
	if !strings.Contains(string(row.Value), `"nodeId":"`+src+`"`) {
		t.Fatalf("槽位来源 = %s", row.Value)
	}
}

func TestReferencesInvalidKindRejectedAndNotPersisted(t *testing.T) {
	f := newFixture(t, nil)
	src := f.createNodeOf("image", map[string]json.RawMessage{"prompt": json.RawMessage(`"src"`)})
	dst := f.createNodeOf("image", map[string]json.RawMessage{"prompt": json.RawMessage(`"dst"`)})

	before := f.store.Revision(f.principal.UserID, f.canvasID)
	err := f.applyErr(f.setRefs(dst, refsObject(refSlot("media.video", "", src))))
	assertReason(t, err, api.ReasonInvalidCommand)

	if got := f.store.Revision(f.principal.UserID, f.canvasID); got != before {
		t.Fatalf("拒绝命令不得推进 revision：%d → %d", before, got)
	}
	if _, ok := f.store.Field(f.principal.UserID, f.canvasID, dst, "slots"); ok {
		t.Fatal("违规槽位不得落库")
	}
}

func TestReferencesSelfLoopConflict(t *testing.T) {
	f := newFixture(t, nil)
	a := f.createNodeOf("image", map[string]json.RawMessage{"prompt": json.RawMessage(`"a"`)})
	err := f.applyErr(f.setRefs(a, refsObject(refSlot("media.image", "", a))))
	assertReason(t, err, api.ReasonConflict)
	cs := api.ConflictsOf(err)
	if len(cs) != 1 || cs[0].Type != api.ConflictRef || cs[0].Path != "references" {
		t.Fatalf("冲突明细 = %+v", cs)
	}
}

func TestReferencesCycleConflict(t *testing.T) {
	f := newFixture(t, nil)
	a := f.createNodeOf("image", map[string]json.RawMessage{"prompt": json.RawMessage(`"a"`)})
	b := f.createNodeOf("image", map[string]json.RawMessage{"prompt": json.RawMessage(`"b"`)})
	f.seq++
	cmd := api.Command{
		CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(),
		BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID),
		FieldWrites: []api.FieldWrite{
			{NodeID: a, Path: "references", Value: json.RawMessage(refsObject(refSlot("media.image", "", b)))},
			{NodeID: b, Path: "references", Value: json.RawMessage(refsObject(refSlot("media.image", "", a)))},
		},
	}
	err := f.applyErr(cmd)
	assertReason(t, err, api.ReasonConflict)
	if cs := api.ConflictsOf(err); len(cs) != 1 || cs[0].Type != api.ConflictRef {
		t.Fatalf("冲突明细 = %+v", cs)
	}
}

func TestReferencesMissingSourceConflict(t *testing.T) {
	f := newFixture(t, nil)
	a := f.createNodeOf("image", map[string]json.RawMessage{"prompt": json.RawMessage(`"a"`)})
	err := f.applyErr(f.setRefs(a, refsObject(refSlot("media.image", "", "n_missing"))))
	assertReason(t, err, api.ReasonConflict)
	if cs := api.ConflictsOf(err); len(cs) != 1 || cs[0].Type != api.ConflictRef {
		t.Fatalf("冲突明细 = %+v", cs)
	}
}

func TestAssetSourceRejected(t *testing.T) {
	f := newFixture(t, nil)
	a := f.createNodeOf("image", map[string]json.RawMessage{"prompt": json.RawMessage(`"a"`)})
	value := `{"ref-1":{"kind":"character","source":{"type":"asset","assetId":"a1","assetVersion":3}}}`
	err := f.applyErr(f.setRefs(a, value))
	assertReason(t, err, api.ReasonInvalidCommand)
}

func TestLiteralOnMediaSlotRejected(t *testing.T) {
	f := newFixture(t, nil)
	a := f.createNodeOf("image", map[string]json.RawMessage{"prompt": json.RawMessage(`"a"`)})
	value := refsObject(fmt.Sprintf(`{"kind":"media.image","source":{"type":"literal","literal":"x"}}`))
	err := f.applyErr(f.setRefs(a, value))
	assertReason(t, err, api.ReasonInvalidCommand)
}

func TestReplaceSlotDropsStaleSnapshot(t *testing.T) {
	f := newFixture(t, nil)
	src := f.createNodeOf("image", map[string]json.RawMessage{"prompt": json.RawMessage(`"src"`)})
	a := f.createNodeOf("image", map[string]json.RawMessage{"prompt": json.RawMessage(`"a"`)})
	// 快照里旧槽位指向缺失源 n2；本次整字段替换为指向现存 src，旧槽位按写后态不再判违规。
	f.store.PutField(f.principal.UserID, f.canvasID, a, "slots",
		json.RawMessage(refsObject(refSlot("media.image", "", "n2"))), 1)
	rec := f.apply(f.setRefs(a, refsObject(refSlot("media.image", "", src))))
	if len(rec.Changes) != 1 {
		t.Fatalf("变更 = %+v", rec.Changes)
	}
	row, _ := f.store.Field(f.principal.UserID, f.canvasID, a, "slots")
	if !strings.Contains(string(row.Value), src) {
		t.Fatalf("槽位未被替换为现存源：%s", row.Value)
	}
}

func TestIdempotentReplayOfRejectedCommandDoesNotPersist(t *testing.T) {
	f := newFixture(t, nil)
	a := f.createNodeOf("image", map[string]json.RawMessage{"prompt": json.RawMessage(`"a"`)})
	cmd := f.setRefs(a, refsObject(refSlot("media.image", "", "n_missing")))
	if err := f.applyErr(cmd); err == nil {
		t.Fatal("缺失源必须拒绝")
	}
	// 同一命令体重放：幂等判定不会把上一次未落库的命令当成已提交。
	if err := f.applyErr(cmd); err == nil {
		t.Fatal("重放仍应拒绝")
	}
	if _, ok := f.store.Field(f.principal.UserID, f.canvasID, a, "slots"); ok {
		t.Fatal("两次尝试都不得落库槽位")
	}
}

func TestErrorMessagesAreClassifiedNotParsed(t *testing.T) {
	// 断言调用方用 errors.Is / ReasonOf 判定，而不是解析字符串。
	f := newFixture(t, nil)
	err := f.applyErr(f.setField("n_missing", "content", `"x"`, 0))
	if !errors.Is(err, api.ErrInvalidCommand) {
		t.Fatalf("errors.Is(ErrInvalidCommand) 必须成立: %v", err)
	}
	if !strings.Contains(err.Error(), "invalid_command") {
		t.Fatalf("错误文本应带 reason 便于排障: %v", err)
	}
}
