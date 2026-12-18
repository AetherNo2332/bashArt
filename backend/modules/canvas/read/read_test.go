package read

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"bashart/backend/foundation/identity"
	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/api/contracttest"
)

var testPrincipal = identity.Principal{UserID: "owner-1"}

func newReader(t *testing.T, store api.Store, authz api.Authorizer) *Reader {
	t.Helper()
	r, err := New(Deps{Store: store, Authorizer: authz})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return r
}

func rawString(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var v string
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("值 %s 不是字符串: %v", raw, err)
	}
	return v
}

func assertEntityDeleted(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("期望失败，实际成功")
	}
	if got := api.ReasonOf(err); got != api.ReasonEntityDeleted {
		t.Fatalf("reason = %q，期望 %q（err: %v）", got, api.ReasonEntityDeleted, err)
	}
}

func TestNewRejectsMissingPorts(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("缺 Store 与 Authorizer 必须 fail-closed 报错")
	}
	s := contracttest.NewMemoryStore()
	if _, err := New(Deps{Store: s}); err == nil {
		t.Fatal("缺 Authorizer 必须报错（授权不得放行所有人）")
	}
	if _, err := New(Deps{Authorizer: contracttest.AllowAll{}}); err == nil {
		t.Fatal("缺 Store 必须报错")
	}
}

func TestCanvasDenyReadReturnsEntityDeleted(t *testing.T) {
	s := contracttest.NewMemoryStore()
	s.SeedCanvas("c", "owner-1", 0)
	r := newReader(t, s, contracttest.Policy{DenyRead: true})
	_, err := r.Canvas(context.Background(), testPrincipal, "c")
	assertEntityDeleted(t, err)
}

func TestCanvasAuthorizeFailReturnsEntityDeleted(t *testing.T) {
	s := contracttest.NewMemoryStore()
	s.SeedCanvas("c", "owner-1", 0)
	r := newReader(t, s, contracttest.Policy{Fail: errors.New("authz down")})
	_, err := r.Canvas(context.Background(), testPrincipal, "c")
	assertEntityDeleted(t, err)
}

func TestCanvasNotFoundReturnsEntityDeleted(t *testing.T) {
	r := newReader(t, contracttest.NewMemoryStore(), contracttest.AllowAll{})
	_, err := r.Canvas(context.Background(), testPrincipal, "c_missing")
	assertEntityDeleted(t, err)
}

func TestCanvasAssemblesUserView(t *testing.T) {
	s := contracttest.NewMemoryStore()
	s.SeedCanvas("c", "owner-1", 3)
	s.PutNode(testPrincipal.UserID, "c", api.NodeRecord{ID: "n1", Type: "text", Version: 2})
	s.PutField(testPrincipal.UserID, "c", "n1", "content.text", json.RawMessage(`"你好"`), 2)

	r := newReader(t, s, contracttest.AllowAll{})
	v, err := r.Canvas(context.Background(), testPrincipal, "c")
	if err != nil {
		t.Fatalf("Canvas: %v", err)
	}
	if v.CanvasID != "c" || v.Revision != 3 {
		t.Fatalf("View 身份 = %q/%d，期望 c/3", v.CanvasID, v.Revision)
	}
	if len(v.Nodes) != 1 {
		t.Fatalf("节点数 = %d，期望 1", len(v.Nodes))
	}
	if got := rawString(t, v.Nodes[0].Fields["content"]); got != "你好" {
		t.Fatalf("content = %q，期望 你好", got)
	}
}

// commitRevision 经 store 提交一条 revision=rev 的命令，喂历史回放。
func commitRevision(t *testing.T, s *contracttest.MemoryStore, canvasID string, rev int64) {
	t.Helper()
	err := s.Commit(context.Background(), testPrincipal.UserID, api.Tx{
		CanvasID:     canvasID,
		OpID:         fmt.Sprintf("op-%d", rev),
		BaseRevision: rev - 1,
		Receipt: api.Receipt{
			Revision: rev,
			Changes:  []api.ChangeOp{{Seq: rev, Type: api.ChangeNodeUpsert, NodeID: "n1", NodeType: "text"}},
		},
	})
	if err != nil {
		t.Fatalf("Commit rev %d: %v", rev, err)
	}
}

func TestHistoryAscendingHeadAndEmptyCursor(t *testing.T) {
	s := contracttest.NewMemoryStore()
	s.SeedCanvas("c", "owner-1", 0)
	for rev := int64(1); rev <= 3; rev++ {
		commitRevision(t, s, "c", rev)
	}

	r := newReader(t, s, contracttest.AllowAll{})
	page, err := r.History(context.Background(), testPrincipal, "c", "")
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	// Head 是权威水位：零事件不等于追平，必须原样来自 store。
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
}

func TestHistoryResumesAfterCursor(t *testing.T) {
	s := contracttest.NewMemoryStore()
	s.SeedCanvas("c", "owner-1", 0)
	for rev := int64(1); rev <= 3; rev++ {
		commitRevision(t, s, "c", rev)
	}
	r := newReader(t, s, contracttest.AllowAll{})

	page, err := r.History(context.Background(), testPrincipal, "c", api.NewCursor(1))
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	if len(page.Items) != 2 || page.Items[0].Revision != 2 || page.Items[1].Revision != 3 {
		t.Fatalf("游标之后的条目 = %+v", page.Items)
	}
	if page.Head != 3 {
		t.Fatalf("Head = %d，期望 3", page.Head)
	}
}

func TestHistoryInvalidCursor(t *testing.T) {
	s := contracttest.NewMemoryStore()
	s.SeedCanvas("c", "owner-1", 0)
	r := newReader(t, s, contracttest.AllowAll{})

	_, err := r.History(context.Background(), testPrincipal, "c", api.Cursor("bogus"))
	if err == nil {
		t.Fatal("非法游标必须返回错误")
	}
	if got := api.ReasonOf(err); got != api.ReasonInvalidCommand {
		t.Fatalf("reason = %q，期望 %q（err: %v）", got, api.ReasonInvalidCommand, err)
	}
}

func TestHistoryNotFoundReturnsEntityDeleted(t *testing.T) {
	r := newReader(t, contracttest.NewMemoryStore(), contracttest.AllowAll{})
	_, err := r.History(context.Background(), testPrincipal, "c_missing", "")
	assertEntityDeleted(t, err)
}

func TestHistoryDenyAndFailReturnEntityDeleted(t *testing.T) {
	s := contracttest.NewMemoryStore()
	s.SeedCanvas("c", "owner-1", 0)

	cases := []contracttest.Policy{
		{DenyRead: true},
		{Fail: errors.New("authz down")},
	}
	for _, pol := range cases {
		r := newReader(t, s, pol)
		_, err := r.History(context.Background(), testPrincipal, "c", "")
		assertEntityDeleted(t, err)
	}
}
