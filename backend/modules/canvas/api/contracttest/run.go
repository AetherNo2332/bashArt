package contracttest

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"bashart/backend/foundation/identity"
	"bashart/backend/modules/canvas/api"
)

// contractFixedClock 是合同夹具注入的业务时钟：目录行时间戳可复现，不依赖墙钟。
var contractFixedClock = time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)

// NewModule 是被测模块的构造入口：拿注入的端口，返回读 / 写门面。
// 外部实现（装配层）用它验证自己的装配满足 canvas 冻结合同。
type NewModule func(api.Deps) (api.Read, api.Write, error)

// Run 跑一遍 canvas 冻结合同。它只依赖 api 的形状与语义，
// 因此同一组用例既能对域内实现跑，也能对接线后的真实实现跑。
func Run(t *testing.T, newModule NewModule) {
	t.Helper()

	t.Run("建节点后视图可见且水位推进", func(t *testing.T) {
		h := newHarness(t, newModule, nil)
		rec := h.apply(h.cmd(createText("你好")))
		if rec.Revision != 1 {
			t.Fatalf("首次写入 revision = %d，期望 1", rec.Revision)
		}
		if len(rec.Changes) != 1 {
			t.Fatalf("changes 长度 = %d，期望 1", len(rec.Changes))
		}
		c := rec.Changes[0]
		if c.Type != api.ChangeNodeUpsert || c.Seq != 1 {
			t.Fatalf("变更 = %+v，期望 node.upsert @seq 1", c)
		}
		if c.NodeType != "text" {
			t.Fatalf("node.upsert 必须带节点类型，实际 %q", c.NodeType)
		}
		if got := rawString(t, c.Fields["content"]); got != "你好" {
			t.Fatalf("变更里的 content = %q", got)
		}
		view := h.readCanvas()
		if view.Revision != 1 || len(view.Nodes) != 1 {
			t.Fatalf("视图 revision/节点数 = %d/%d", view.Revision, len(view.Nodes))
		}
		n := view.Nodes[0]
		if n.ID != c.NodeID || n.Type != "text" || n.Version != 1 {
			t.Fatalf("视图节点 = %+v", n)
		}
		if got := rawString(t, n.Fields["content"]); got != "你好" {
			t.Fatalf("视图 content = %q", got)
		}
		if t.Failed() {
			return
		}
		if len(n.Settings) != 0 || len(n.Runtime) != 0 {
			t.Fatalf("text 节点不应有 settings / runtime：%+v", n)
		}
	})

	t.Run("幂等重放返回原回执且不重复写", func(t *testing.T) {
		h := newHarness(t, newModule, nil)
		cmd := h.cmd(createText("a"))
		first := h.apply(cmd)
		second := h.apply(cmd)
		if !reflect.DeepEqual(first, second) {
			t.Fatalf("同 opId 同体必须返回原回执：\nfirst=%+v\nsecond=%+v", first, second)
		}
		if got := h.store.Revision(h.principal.UserID, h.canvasID); got != 1 {
			t.Fatalf("重放不得推进 revision，实际 %d", got)
		}
		if view := h.readCanvas(); len(view.Nodes) != 1 {
			t.Fatalf("重放不得重复建节点，实际 %d 个", len(view.Nodes))
		}
	})

	t.Run("同 opId 不同体被拒绝", func(t *testing.T) {
		h := newHarness(t, newModule, nil)
		cmd := h.cmd(createText("a"))
		h.apply(cmd)
		cmd.Creates[0].Fields["content"] = json.RawMessage(`"b"`)
		err := h.applyErr(cmd)
		assertReason(t, err, api.ReasonOperationIDReused)
	})

	t.Run("字段写入按 LWW 覆盖并回 superseded", func(t *testing.T) {
		h := newHarness(t, newModule, nil)
		nodeID := h.apply(h.cmd(createText("v1"))).Changes[0].NodeID

		rec := h.apply(h.fieldWrite(nodeID, "content", `"v2"`, 1))
		if len(rec.Conflicts) != 0 {
			t.Fatalf("基线一致时不应有冲突：%+v", rec.Conflicts)
		}
		// 断言走公开读面：存储路径是域内细节，合同只保证"视图里看到什么"。
		if got := rawString(t, h.readCanvas().Nodes[0].Fields["content"]); got != "v2" {
			t.Fatalf("字段未更新，视图 content = %q", got)
		}

		// 基线 1 已过期（当前 2）：写入照样生效，事后通知 superseded。
		rec = h.apply(h.fieldWrite(nodeID, "content", `"v3"`, 1))
		if got := rawString(t, h.readCanvas().Nodes[0].Fields["content"]); got != "v3" {
			t.Fatalf("LWW 必须让后到者生效，视图 content = %q", got)
		}
		if len(rec.Conflicts) != 1 {
			t.Fatalf("期望 1 条 superseded，实际 %+v", rec.Conflicts)
		}
		c := rec.Conflicts[0]
		if c.Type != api.ConflictSuperseded || c.Path != "content" || c.ServerVersion != 2 || c.ClientBaseVersion != 1 {
			t.Fatalf("superseded 明细 = %+v", c)
		}
	})

	t.Run("unset 删除字段行", func(t *testing.T) {
		h := newHarness(t, newModule, nil)
		nodeID := h.apply(h.cmd(createText("v1"))).Changes[0].NodeID
		rec := h.apply(api.Command{
			CanvasID: h.canvasID,
			Surface:  api.SurfaceUser, OpID: "op-unset", BaseRevision: h.store.Revision(h.principal.UserID, h.canvasID),
			FieldWrites: []api.FieldWrite{{NodeID: nodeID, Path: "content", Op: api.FieldOpUnset}},
		})
		if len(rec.Changes) != 1 || len(rec.Changes[0].Unset) != 1 || rec.Changes[0].Unset[0] != "content" {
			t.Fatalf("变更集必须带上被删除的 key：%+v", rec.Changes)
		}
		if _, ok := h.readCanvas().Nodes[0].Fields["content"]; ok {
			t.Fatal("视图不得再出现已删除字段")
		}
	})

	t.Run("未声明字段与面不可写字段一律 invalid_command", func(t *testing.T) {
		h := newHarness(t, newModule, nil)
		nodeID := h.apply(h.cmd(createText("v1"))).Changes[0].NodeID

		// text 没有 ratio；也不接受存储路径当 key。
		assertReason(t, h.applyErr(h.fieldWrite(nodeID, "ratio", `"1:1"`, 0)), api.ReasonInvalidCommand)
		// 故意拼一个"存储路径形态"的非法 key（不是真路径常量，只用于验证拒绝口径）。
		storageStylePath := "content" + "." + "text"
		assertReason(t, h.applyErr(h.fieldWrite(nodeID, storageStylePath, `"x"`, 0)), api.ReasonInvalidCommand)

		// agent 面不得写结构字段（声明里 Writers=[user program]）。
		cmd := h.fieldWrite(nodeID, "x", `12`, 0)
		cmd.Surface = api.SurfaceAgent
		assertReason(t, h.applyErr(cmd), api.ReasonInvalidCommand)

		// 值类型不合规同样是 invalid_command。
		assertReason(t, h.applyErr(h.fieldWrite(nodeID, "x", `"nope"`, 0)), api.ReasonInvalidCommand)

		// 未声明的节点类型不得出现在 creates 里（本阶段不支持的形状；image 本批已支持，探针用 html）。
		cmd = h.cmd(api.NodeCreate{Type: "html", Fields: map[string]json.RawMessage{}})
		assertReason(t, h.applyErr(cmd), api.ReasonNotSupported)

		// 上一个失败的命令不得落库（整条命令不生效）。
		if got := h.store.Revision(h.principal.UserID, h.canvasID); got != 1 {
			t.Fatalf("失败命令不得推进 revision，实际 %d", got)
		}
	})

	t.Run("写已删节点返回 entity_deleted 且视图不含该节点", func(t *testing.T) {
		h := newHarness(t, newModule, nil)
		nodeID := h.apply(h.cmd(createText("v1"))).Changes[0].NodeID
		h.apply(api.Command{
			CanvasID: h.canvasID,
			Surface:  api.SurfaceUser, OpID: "op-del", BaseRevision: h.store.Revision(h.principal.UserID, h.canvasID),
			Deletes: []string{nodeID},
		})
		assertReason(t, h.applyErr(h.fieldWrite(nodeID, "content", `"v2"`, 0)), api.ReasonEntityDeleted)
		if view := h.readCanvas(); len(view.Nodes) != 0 {
			t.Fatalf("已软删节点不得出现在视图：%+v", view.Nodes)
		}
	})

	t.Run("结构操作基线失效返回 revision_mismatch", func(t *testing.T) {
		h := newHarness(t, newModule, nil)
		cmd := h.cmd(createText("v1"))
		cmd.BaseRevision = 7
		assertReason(t, h.applyErr(cmd), api.ReasonRevisionMismatch)
		if view := h.readCanvas(); len(view.Nodes) != 0 {
			t.Fatalf("基线失效时不得建节点：%+v", view.Nodes)
		}
	})

	t.Run("空命令与非法面被拒绝", func(t *testing.T) {
		h := newHarness(t, newModule, nil)
		assertReason(t, h.applyErr(api.Command{Surface: api.SurfaceUser, OpID: "op-empty"}), api.ReasonInvalidCommand)
		cmd := h.cmd(createText("v1"))
		cmd.Surface = "robot"
		assertReason(t, h.applyErr(cmd), api.ReasonInvalidCommand)
		assertReason(t, h.applyErr(func() api.Command { c := h.cmd(createText("v1")); c.OpID = ""; return c }()), api.ReasonInvalidCommand)
	})

	t.Run("越权读统一 entity_deleted、越权写 unauthorized", func(t *testing.T) {
		h := newHarness(t, newModule, Policy{DenyRead: true, DenyWrite: true})
		_, err := h.read.Canvas(context.Background(), h.principal, h.canvasID)
		assertReason(t, err, api.ReasonEntityDeleted)
		_, err = h.read.History(context.Background(), h.principal, h.canvasID, "")
		assertReason(t, err, api.ReasonEntityDeleted)
		assertReason(t, h.applyErr(h.cmd(createText("v1"))), api.ReasonUnauthorized)
	})

	t.Run("授权端口报错按 fail-closed 处理", func(t *testing.T) {
		h := newHarness(t, newModule, Policy{Fail: errors.New("authz down")})
		assertReason(t, h.applyErr(h.cmd(createText("v1"))), api.ReasonUnauthorized)
		_, err := h.read.Canvas(context.Background(), h.principal, h.canvasID)
		assertReason(t, err, api.ReasonEntityDeleted)
	})

	t.Run("历史按 revision 升序并给出权威 Head", func(t *testing.T) {
		h := newHarness(t, newModule, nil)
		nodeID := h.apply(h.cmd(createText("v1"))).Changes[0].NodeID
		h.apply(h.fieldWrite(nodeID, "content", `"v2"`, 0))
		h.apply(h.fieldWrite(nodeID, "y", `40`, 0))

		page, err := h.read.History(context.Background(), h.principal, h.canvasID, "")
		if err != nil {
			t.Fatalf("History: %v", err)
		}
		if page.Head != 3 {
			t.Fatalf("Head = %d，期望 3", page.Head)
		}
		if len(page.Items) != 3 {
			t.Fatalf("历史条数 = %d，期望 3", len(page.Items))
		}
		for i, item := range page.Items {
			if item.Revision != int64(i+1) {
				t.Fatalf("历史必须按 revision 升序，第 %d 条 = %d", i, item.Revision)
			}
		}
		if page.NextCursor != "" {
			t.Fatalf("未满一页不应给 nextCursor，实际 %q", page.NextCursor)
		}
	})

	t.Run("未知画布：读 entity_deleted、写 unauthorized", func(t *testing.T) {
		h := newHarness(t, newModule, nil)
		_, err := h.read.Canvas(context.Background(), h.principal, "c_missing")
		assertReason(t, err, api.ReasonEntityDeleted)
		h.canvasID = "c_missing"
		assertReason(t, h.applyErr(h.cmd(createText("v1"))), api.ReasonUnauthorized)
	})

	// owner 下沉为复合主键 (owner_scope, canvas_id) 的核心证据：同一 canvasID
	// 在不同 scope 下是两块独立画布，一个账号的快照 / 命令 / 历史命中不到另一个账号的行。
	// 这条用例只走公开门面（换 Principal.UserID），不碰 Store 内部，真实实现同样要满足。
	t.Run("跨账号同 canvasID 互不可见", func(t *testing.T) {
		h := newHarness(t, newModule, nil)
		rec := h.apply(h.cmd(createText("alice")))
		if rec.Revision != 1 {
			t.Fatalf("首次写入 revision = %d，期望 1", rec.Revision)
		}

		bob := h.principal
		bob.UserID = "owner-2" // 另一个账号：同 canvasID，不同归属

		// A) bob 名下还没有这块画布：拿 alice 的 canvasID 走公开读面只能得到
		// entity_deleted，写则 unauthorized。取数在 ownerScope 边界内命中，
		// 不会落到 alice 的行上。
		_, err := h.read.Canvas(context.Background(), bob, h.canvasID)
		assertReason(t, err, api.ReasonEntityDeleted)
		_, err = h.read.History(context.Background(), bob, h.canvasID, "")
		assertReason(t, err, api.ReasonEntityDeleted)
		cmdDenied := h.cmd(createText("bob"))
		cmdDenied.OpID = "op-bob-denied"
		assertReason(t, h.applyErrAs(bob, cmdDenied), api.ReasonUnauthorized)

		// B) bob 在自己的 scope 下建同 canvasID 的画布（种画布属装配，不是域内写入）。
		// 复合主键意味着它与 alice 的同名画布 revision / 命令 / 内容完全独立。
		h.store.SeedCanvas(h.canvasID, bob.UserID, 0)
		cmd := h.cmd(createText("bob"))
		cmd.BaseRevision = 0 // alice 已到 1；若跨账号共享 revision 会因 CAS 失败
		cmd.OpID = "op-bob"
		bobRec, applyErr := h.write.Apply(context.Background(), bob, cmd)
		if applyErr != nil {
			t.Fatalf("bob 在自己的 scope 下写同 canvasID 应成功: %v", applyErr)
		}
		if bobRec.Revision != 1 {
			t.Fatalf("bob 的独立画布 revision = %d，期望 1（不得继承 alice 的 1）", bobRec.Revision)
		}

		// alice 的画布 revision 与内容不受 bob 影响。
		if got := h.store.Revision(h.principal.UserID, h.canvasID); got != 1 {
			t.Fatalf("alice 画布 revision 被 bob 影响，实际 %d", got)
		}
		if got := rawString(t, h.readCanvas().Nodes[0].Fields["content"]); got != "alice" {
			t.Fatalf("alice 画布内容被 bob 覆盖，实际 %q", got)
		}
		// bob 读自己的画布看到的是 "bob"，不是 alice 的 "alice"。
		bobView, readErr := h.read.Canvas(context.Background(), bob, h.canvasID)
		if readErr != nil {
			t.Fatalf("bob 读自己的画布失败: %v", readErr)
		}
		if got := rawString(t, bobView.Nodes[0].Fields["content"]); got != "bob" {
			t.Fatalf("bob 画布内容 = %q，期望 bob（不得读到 alice 的行）", got)
		}
	})
}

type harness struct {
	t         *testing.T
	store     *MemoryStore
	sink      *RecordingSink
	read      api.Read
	write     api.Write
	canvasID  string
	principal api.Principal
	seq       int
}

func newHarness(t *testing.T, newModule NewModule, authz api.Authorizer) *harness {
	t.Helper()
	store := NewMemoryStore()
	canvasID := "c_" + t.Name()
	store.SeedCanvas(canvasID, "owner-1", 0)
	sink := &RecordingSink{}
	if authz == nil {
		authz = AllowAll{}
	}
	read, write, err := newModule(api.Deps{Store: store, Directory: store, References: store, Authorizer: authz, ChangeSink: sink, ChangeSource: NeverWake{}, Now: func() time.Time { return contractFixedClock }})
	if err != nil {
		t.Fatalf("构造模块失败: %v", err)
	}
	if read == nil || write == nil {
		t.Fatal("构造入口必须同时返回读 / 写门面")
	}
	return &harness{t: t, store: store, sink: sink, read: read, write: write, canvasID: canvasID,
		principal: identity.Principal{
			UserID:       "owner-1",
			OwnerKind:    "user",
			Actor:        "user",
			Status:       "active",
			Capabilities: []identity.Capability{identity.CapRead, identity.CapWrite},
		}}
}

func (h *harness) cmd(creates ...api.NodeCreate) api.Command {
	h.seq++
	return api.Command{
		CanvasID:     h.canvasID,
		Surface:      api.SurfaceUser,
		OpID:         "op-" + string(rune('a'+h.seq)),
		BaseRevision: h.store.Revision(h.principal.UserID, h.canvasID),
		Creates:      creates,
	}
}

func (h *harness) fieldWrite(nodeID, path, value string, baseVersion int64) api.Command {
	h.seq++
	return api.Command{
		CanvasID:     h.canvasID,
		Surface:      api.SurfaceUser,
		OpID:         "op-" + string(rune('a'+h.seq)),
		BaseRevision: h.store.Revision(h.principal.UserID, h.canvasID),
		FieldWrites: []api.FieldWrite{{
			NodeID: nodeID, Path: path, Value: json.RawMessage(value), BaseVersion: baseVersion,
		}},
	}
}

func (h *harness) apply(cmd api.Command) api.Receipt {
	h.t.Helper()
	rec, err := h.write.Apply(context.Background(), h.principal, cmd)
	if err != nil {
		h.t.Fatalf("Apply(%s): %v", cmd.OpID, err)
	}
	return rec
}

func (h *harness) applyErr(cmd api.Command) error {
	return h.applyErrAs(h.principal, cmd)
}

// applyErrAs 用指定 Principal 提交并断言失败，供跨账号隔离用例换主体。
func (h *harness) applyErrAs(p api.Principal, cmd api.Command) error {
	h.t.Helper()
	if _, err := h.write.Apply(context.Background(), p, cmd); err != nil {
		return err
	}
	h.t.Fatalf("Apply(%s) 期望失败，实际成功", cmd.OpID)
	return nil
}

func (h *harness) readCanvas() api.View {
	h.t.Helper()
	view, err := h.read.Canvas(context.Background(), h.principal, h.canvasID)
	if err != nil {
		h.t.Fatalf("Canvas(%s): %v", h.canvasID, err)
	}
	return view
}

func createText(content string) api.NodeCreate {
	return api.NodeCreate{
		Type:   "text",
		Fields: map[string]json.RawMessage{"content": json.RawMessage(`"` + content + `"`)},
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

func rawString(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("值 %s 不是字符串: %v", raw, err)
	}
	return s
}
