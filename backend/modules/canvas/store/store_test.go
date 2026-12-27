package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
	"bashart/backend/migrations"
	"bashart/backend/modules/canvas"
	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/api/contracttest"

	_ "modernc.org/sqlite"
)

// openTestStore opens a fresh in-memory SQLite database, applies the real
// migration set (including 00046_canvas.sql) and returns the store under test.
func openTestStore(t *testing.T) (*S, error) {
	t.Helper()
	conn, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, err
	}
	conn.SetMaxOpenConns(1) // :memory: databases are per-connection.
	t.Cleanup(func() { _ = conn.Close() })
	if err := migrations.Apply(context.Background(), conn); err != nil {
		return nil, err
	}
	d, err := sqldb.Open(conn, "sqlite")
	if err != nil {
		return nil, err
	}
	return New(Deps{DB: d})
}

func mustTestStore(t *testing.T) *S {
	t.Helper()
	s, err := openTestStore(t)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

const seedCanvasSQL = `INSERT INTO canvas_canvases (owner_scope, canvas_id, revision)
VALUES (?, ?, ?)`

func seedCanvas(t *testing.T, s *S, ownerScope, canvasID string, revision int64) {
	t.Helper()
	if _, err := s.db.Exec(context.Background(), seedCanvasSQL, ownerScope, canvasID, revision); err != nil {
		t.Fatal(err)
	}
}

// testWrite is a structurally valid write: one node plus one field, with the
// receipt the write core would have planned for that base revision.
func testWrite(canvasID, opID string, base int64, content string) api.Tx {
	rev := base + 1
	return api.Tx{
		CanvasID:     canvasID,
		OpID:         opID,
		Surface:      api.SurfaceUser,
		BodyHash:     "hash-" + opID,
		BaseRevision: base,
		Nodes:        []api.NodeWrite{{ID: "n1", Type: "text", Version: 1}},
		Fields: []api.FieldMutation{{
			NodeID: "n1", Path: "content", Value: json.RawMessage(`"` + content + `"`), Version: 1,
		}},
		Receipt: api.Receipt{Revision: rev, Changes: []api.ChangeOp{{
			Seq: rev, Type: api.ChangeNodeUpsert, NodeID: "n1", NodeType: "text",
		}}},
	}
}

func TestCanvasStore_SnapshotAndCommit(t *testing.T) {
	s := mustTestStore(t)
	const scope, canvasID = "alice", "c1"
	seedCanvas(t, s, scope, canvasID, 0)

	snap, err := s.Snapshot(context.Background(), scope, canvasID)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Canvas.ID != canvasID || snap.Canvas.OwnerScope != scope || snap.Canvas.Revision != 0 {
		t.Fatalf("初始快照 = %+v", snap.Canvas)
	}
	if len(snap.Nodes) != 0 || len(snap.Fields) != 0 {
		t.Fatalf("初始快照不应有行：%+v", snap)
	}

	write := testWrite(canvasID, "op-1", 0, "hello")
	if err := s.Commit(context.Background(), scope, write); err != nil {
		t.Fatal(err)
	}

	snap, err = s.Snapshot(context.Background(), scope, canvasID)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Canvas.Revision != 1 {
		t.Fatalf("提交后 revision = %d，期望 1", snap.Canvas.Revision)
	}
	if len(snap.Nodes) != 1 || snap.Nodes[0].ID != "n1" || snap.Nodes[0].Type != "text" ||
		snap.Nodes[0].Version != 1 || snap.Nodes[0].Deleted {
		t.Fatalf("节点行 = %+v", snap.Nodes)
	}
	if len(snap.Fields) != 1 || snap.Fields[0].NodeID != "n1" || snap.Fields[0].Path != "content" ||
		string(snap.Fields[0].Value) != `"hello"` || snap.Fields[0].Version != 1 {
		t.Fatalf("字段行 = %+v", snap.Fields)
	}

	rec, ok, err := s.Command(context.Background(), scope, canvasID, "op-1")
	if err != nil || !ok {
		t.Fatalf("Command = (%+v, %v, %v)", rec, ok, err)
	}
	if rec.Revision != 1 || rec.BodyHash != "hash-op-1" || !reflect.DeepEqual(rec.Receipt, write.Receipt) {
		t.Fatalf("命令回执 = %+v，期望 %+v", rec.Receipt, write.Receipt)
	}
}

func TestCanvasStore_CommitStaleRevision(t *testing.T) {
	s := mustTestStore(t)
	const scope, canvasID = "alice", "c1"
	seedCanvas(t, s, scope, canvasID, 0)

	if err := s.Commit(context.Background(), scope, testWrite(canvasID, "op-1", 0, "first")); err != nil {
		t.Fatal(err)
	}
	// 另一个 op、仍拿旧基线 0 提交：CAS 必须在同一事务里拒绝，不写任何行。
	stale := testWrite(canvasID, "op-2", 0, "second")
	stale.Nodes[0].ID = "n2"
	if err := s.Commit(context.Background(), scope, stale); !errors.Is(err, api.ErrStaleRevision) {
		t.Fatalf("CAS 冲突 error = %v，期望 ErrStaleRevision", err)
	}

	snap, err := s.Snapshot(context.Background(), scope, canvasID)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Canvas.Revision != 1 || len(snap.Nodes) != 1 || len(snap.Fields) != 1 {
		t.Fatalf("失败提交不得落库：%+v", snap)
	}
	if _, ok, _ := s.Command(context.Background(), scope, canvasID, "op-2"); ok {
		t.Fatal("失败提交不得写命令日志")
	}
}

func TestCanvasStore_CommitOpIDIsScopedToCanvas(t *testing.T) {
	s := mustTestStore(t)
	const scope, canvasID = "alice", "c1"
	seedCanvas(t, s, scope, canvasID, 0)

	if err := s.Commit(context.Background(), scope, testWrite(canvasID, "op-dup", 0, "first")); err != nil {
		t.Fatal(err)
	}
	if err := s.Commit(context.Background(), scope, testWrite(canvasID, "op-next", 1, "second")); err != nil {
		t.Fatal(err)
	}
	// 基线已追平到 2，但 op-dup 已被占用：op_id 检查独立于 revision CAS。
	if err := s.Commit(context.Background(), scope, testWrite(canvasID, "op-dup", 2, "third")); !errors.Is(err, api.ErrOpIDTaken) {
		t.Fatalf("重复 op_id error = %v，期望 ErrOpIDTaken", err)
	}

	snap, err := s.Snapshot(context.Background(), scope, canvasID)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Canvas.Revision != 2 || len(snap.Fields) != 1 ||
		string(snap.Fields[0].Value) != `"second"` {
		t.Fatalf("重复 op_id 提交不得落库：%+v", snap)
	}
}

func TestCanvasStore_HistoryPaginationAndHead(t *testing.T) {
	s := mustTestStore(t)
	const scope, canvasID = "alice", "c1"
	seedCanvas(t, s, scope, canvasID, 0)

	for i := 0; i < 3; i++ {
		w := testWrite(canvasID, "op-"+string(rune('a'+i)), int64(i), "v"+string(rune('a'+i)))
		if err := s.Commit(context.Background(), scope, w); err != nil {
			t.Fatal(err)
		}
	}

	page, err := s.History(context.Background(), scope, canvasID, "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if page.Head != 3 || len(page.Items) != 2 {
		t.Fatalf("第一页 = %+v", page)
	}
	if page.Items[0].Revision != 1 || page.Items[1].Revision != 2 {
		t.Fatalf("历史必须按 revision 升序：%+v", page.Items)
	}
	for _, item := range page.Items {
		if item.Surface != api.SurfaceUser || len(item.Ops) != 1 {
			t.Fatalf("从回执还原的 HistoryItem = %+v", item)
		}
	}
	if page.NextCursor != api.NewCursor(2) {
		t.Fatalf("未满追平必须给 nextCursor，实际 %q", page.NextCursor)
	}

	page2, err := s.History(context.Background(), scope, canvasID, page.NextCursor, 2)
	if err != nil {
		t.Fatal(err)
	}
	if page2.Head != 3 || len(page2.Items) != 1 || page2.Items[0].Revision != 3 || page2.NextCursor != "" {
		t.Fatalf("第二页 = %+v", page2)
	}

	if _, err := s.History(context.Background(), scope, canvasID, "bad-cursor", 2); !errors.Is(err, api.ErrInvalidCursor) {
		t.Fatalf("非法游标 error = %v，期望 ErrInvalidCursor", err)
	}
}

func TestCanvasStore_CrossAccountIsolation(t *testing.T) {
	s := mustTestStore(t)
	const canvasID = "c-shared"
	seedCanvas(t, s, "alice", canvasID, 0)
	seedCanvas(t, s, "bob", canvasID, 0)

	if err := s.Commit(context.Background(), "alice", testWrite(canvasID, "op-same", 0, "alice")); err != nil {
		t.Fatal(err)
	}
	// 同 op_id 在另一个账号的同名画布下是全新的键，必须可提交。
	if err := s.Commit(context.Background(), "bob", testWrite(canvasID, "op-same", 0, "bob")); err != nil {
		t.Fatal(err)
	}

	alice, err := s.Snapshot(context.Background(), "alice", canvasID)
	if err != nil {
		t.Fatal(err)
	}
	bob, err := s.Snapshot(context.Background(), "bob", canvasID)
	if err != nil {
		t.Fatal(err)
	}
	if string(alice.Fields[0].Value) != `"alice"` || string(bob.Fields[0].Value) != `"bob"` {
		t.Fatalf("跨账号内容串台：alice=%s bob=%s", alice.Fields[0].Value, bob.Fields[0].Value)
	}
	if alice.Canvas.Revision != 1 || bob.Canvas.Revision != 1 {
		t.Fatalf("跨账号 revision 串台：%d / %d", alice.Canvas.Revision, bob.Canvas.Revision)
	}

	aliceCmd, ok, err := s.Command(context.Background(), "alice", canvasID, "op-same")
	if err != nil || !ok || aliceCmd.Receipt.Revision != 1 {
		t.Fatalf("alice 命令 = (%+v,%v,%v)", aliceCmd, ok, err)
	}
	bobCmd, ok, err := s.Command(context.Background(), "bob", canvasID, "op-same")
	if err != nil || !ok || bobCmd.Receipt.Revision != 1 {
		t.Fatalf("bob 命令 = (%+v,%v,%v)", bobCmd, ok, err)
	}

	alicePage, err := s.History(context.Background(), "alice", canvasID, "", 10)
	if err != nil || len(alicePage.Items) != 1 {
		t.Fatalf("alice 历史 = %+v, %v", alicePage, err)
	}
	bobPage, err := s.History(context.Background(), "bob", canvasID, "", 10)
	if err != nil || len(bobPage.Items) != 1 {
		t.Fatalf("bob 历史 = %+v, %v", bobPage, err)
	}
	if _, err := s.Snapshot(context.Background(), "charlie", canvasID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("未种画布的账号 error = %v，期望 ErrNotFound", err)
	}
}

func TestCanvasStore_EmptyOwnerScopeRejected(t *testing.T) {
	s := mustTestStore(t)
	ctx := context.Background()
	if _, err := s.Snapshot(ctx, "", "c1"); !errors.Is(err, ErrEmptyOwnerScope) {
		t.Fatalf("Snapshot 空 scope error = %v", err)
	}
	if err := s.Commit(ctx, "", testWrite("c1", "op-1", 0, "x")); !errors.Is(err, ErrEmptyOwnerScope) {
		t.Fatalf("Commit 空 scope error = %v", err)
	}
	if _, _, err := s.Command(ctx, "", "c1", "op-1"); !errors.Is(err, ErrEmptyOwnerScope) {
		t.Fatalf("Command 空 scope error = %v", err)
	}
	if _, err := s.History(ctx, "", "c1", "", 10); !errors.Is(err, ErrEmptyOwnerScope) {
		t.Fatalf("History 空 scope error = %v", err)
	}
}

// failingTx/failingDB force an Exec failure in the middle of Commit, proving
// the whole unit of work rolls back (node write must not survive a later error).
type failingTx struct {
	tx.Tx
	failAt int
	calls  *int
}

func (f *failingTx) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	*f.calls++
	if *f.calls == f.failAt {
		return 0, errors.New("injected exec failure")
	}
	return f.Tx.Exec(ctx, statement, args...)
}

type failingDB struct {
	tx.DB
	failAt int
}

func (d *failingDB) Atomic(ctx context.Context, fn func(tx.Tx) error) error {
	calls := 0
	return d.DB.Atomic(ctx, func(q tx.Tx) error {
		return fn(&failingTx{Tx: q, failAt: d.failAt, calls: &calls})
	})
}

func TestCanvasStore_CommitRollsBackOnMidWriteFailure(t *testing.T) {
	conn, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = conn.Close() })
	if err := migrations.Apply(context.Background(), conn); err != nil {
		t.Fatal(err)
	}
	d, err := sqldb.Open(conn, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Deps{DB: &failingDB{DB: d, failAt: 2}})
	if err != nil {
		t.Fatal(err)
	}
	seedCanvas(t, s, "alice", "c1", 0)

	// Exec 顺序：node upsert(1) → field upsert(2) → revision(3) → command(4)。
	// 让 field upsert 失败，节点写入与 revision 推进都必须回滚。
	if err := s.Commit(context.Background(), "alice", testWrite("c1", "op-1", 0, "x")); err == nil {
		t.Fatal("注入的写入失败必须返回 error")
	}
	snap, err := s.Snapshot(context.Background(), "alice", "c1")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Canvas.Revision != 0 || len(snap.Nodes) != 0 || len(snap.Fields) != 0 {
		t.Fatalf("失败事务不得部分落库：%+v", snap)
	}
	if _, ok, _ := s.Command(context.Background(), "alice", "c1", "op-1"); ok {
		t.Fatal("失败事务不得写命令日志")
	}
}

// contractStore 让冻结合同探针跑在真实 SQL store 上：四个方法都走被测的 *S；
// contracttest 自带的 fake 只作为种画布真源（newModule 看不到它）与写镜像，
// 使 harness 直接读 fake.Revision 的断言仍能观察到真实提交。
type contractStore struct {
	sql  *S
	fake *contracttest.MemoryStore
}

func (c *contractStore) seedFromFake(ctx context.Context, scope, canvasID string) error {
	_, err := c.sql.Snapshot(ctx, scope, canvasID)
	if err == nil {
		return nil
	}
	if !errors.Is(err, api.ErrNotFound) {
		return err
	}
	snap, err := c.fake.Snapshot(ctx, scope, canvasID)
	if err != nil {
		return err // 保留 ErrNotFound：未知画布仍按不存在处理。
	}
	_, err = c.sql.db.Exec(ctx, seedCanvasSQL, scope, canvasID, snap.Canvas.Revision)
	return err
}

func (c *contractStore) Snapshot(ctx context.Context, scope, canvasID string) (api.CanvasSnapshot, error) {
	if err := c.seedFromFake(ctx, scope, canvasID); err != nil {
		return api.CanvasSnapshot{}, err
	}
	return c.sql.Snapshot(ctx, scope, canvasID)
}

func (c *contractStore) Command(ctx context.Context, scope, canvasID, opID string) (api.CommandRecord, bool, error) {
	if err := c.seedFromFake(ctx, scope, canvasID); err != nil {
		return api.CommandRecord{}, false, err
	}
	return c.sql.Command(ctx, scope, canvasID, opID)
}

func (c *contractStore) History(ctx context.Context, scope, canvasID string, cur api.Cursor, limit int) (api.Page, error) {
	if err := c.seedFromFake(ctx, scope, canvasID); err != nil {
		return api.Page{}, err
	}
	return c.sql.History(ctx, scope, canvasID, cur, limit)
}

func (c *contractStore) OutputFieldRows(ctx context.Context, path string) ([]api.OutputFieldRow, error) {
	return c.sql.OutputFieldRows(ctx, path)
}

func (c *contractStore) Commit(ctx context.Context, scope string, write api.Tx) error {
	if err := c.seedFromFake(ctx, scope, write.CanvasID); err != nil {
		return err
	}
	if err := c.sql.Commit(ctx, scope, write); err != nil {
		return err
	}
	return c.fake.Commit(ctx, scope, write)
}

// TestCanvasStore_FrozenContract 用冻结合同探针验收：newModule 把 *S 注入 api.Deps，
// 由 canvas.New 组装读 / 写门面，合同用例逐条跑在真实 SQLite store 上。
func TestCanvasStore_FrozenContract(t *testing.T) {
	contracttest.Run(t, func(d api.Deps) (api.Read, api.Write, error) {
		fake, ok := d.Store.(*contracttest.MemoryStore)
		if !ok {
			return nil, nil, errors.New("contracttest 必须注入 *contracttest.MemoryStore")
		}
		s, err := openTestStore(t)
		if err != nil {
			return nil, nil, err
		}
		cs := &contractStore{sql: s, fake: fake}
		d.Store = cs
		d.References = cs
		m, err := canvas.New(d)
		if err != nil {
			return nil, nil, err
		}
		return m, m, nil
	})
}

var _ api.Store = (*contractStore)(nil)
