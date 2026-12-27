package lifecycle_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/foundation/identity"
	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/api/contracttest"
	"bashart/backend/modules/canvas/lifecycle"
)

// fixedClock 是夹具注入的业务时钟：目录行时间戳可复现，不依赖墙钟。
var fixedClock = time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)

func ownerPrincipal(userID string) api.Principal {
	return identity.Principal{
		UserID:       userID,
		OwnerKind:    "user",
		Actor:        "user",
		Status:       "active",
		Capabilities: []identity.Capability{identity.CapRead, identity.CapWrite},
	}
}

func newService(t *testing.T, authz api.Authorizer) (*lifecycle.Service, *contracttest.MemoryStore) {
	t.Helper()
	store := contracttest.NewMemoryStore()
	if authz == nil {
		authz = contracttest.AllowAll{}
	}
	svc, err := lifecycle.New(lifecycle.Deps{Directory: store, Authorizer: authz, Now: func() time.Time { return fixedClock }})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return svc, store
}

func TestLifecycle_DirectoryRoundTrip(t *testing.T) {
	svc, store := newService(t, nil)
	ctx := context.Background()
	alice := ownerPrincipal("alice")

	created, err := svc.Create(ctx, alice, "  我的画布  ")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.CanvasID == "" || created.Revision != 0 {
		t.Fatalf("Create 返回 = %+v", created)
	}

	store.PutNode("alice", created.CanvasID, api.NodeRecord{ID: "n1", Type: "text", Version: 1})
	store.PutNode("alice", created.CanvasID, api.NodeRecord{ID: "n2", Type: "text", Version: 2, Deleted: true})

	items, err := svc.List(ctx, alice)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(items) != 1 || items[0].ID != created.CanvasID {
		t.Fatalf("List = %+v", items)
	}
	wantStamp := fixedClock.Format(time.RFC3339Nano)
	if items[0].Title != "我的画布" || items[0].NodeCount != 1 {
		t.Fatalf("摘要字段 = %+v", items[0])
	}
	// 时间戳必须来自注入的固定时钟（而非墙钟）：CreatedAt / UpdatedAt 均为夹具口径。
	if items[0].CreatedAt != wantStamp || items[0].UpdatedAt != wantStamp {
		t.Fatalf("时间戳 = %q/%q，期望均为 %q（固定时钟注入）", items[0].CreatedAt, items[0].UpdatedAt, wantStamp)
	}

	renamed, err := svc.Rename(ctx, alice, created.CanvasID, "新标题")
	if err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if renamed.Title != "新标题" || renamed.NodeCount != 1 {
		t.Fatalf("Rename 返回 = %+v", renamed)
	}

	if err := svc.Delete(ctx, alice, created.CanvasID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	items, err = svc.List(ctx, alice)
	if err != nil {
		t.Fatalf("List after delete: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("删除后仍列出画布：%+v", items)
	}
	if _, err := svc.Rename(ctx, alice, created.CanvasID, "again"); api.ReasonOf(err) != api.ReasonEntityDeleted {
		t.Fatalf("重命名已删画布 reason = %q, err=%v", api.ReasonOf(err), err)
	}
	if err := svc.Delete(ctx, alice, created.CanvasID); api.ReasonOf(err) != api.ReasonEntityDeleted {
		t.Fatalf("重复删除 reason = %q, err=%v", api.ReasonOf(err), err)
	}
}

func TestLifecycle_ValidationAndIsolation(t *testing.T) {
	svc, _ := newService(t, nil)
	ctx := context.Background()
	alice := ownerPrincipal("alice")
	bob := ownerPrincipal("bob")

	if _, err := svc.Create(ctx, alice, "   "); api.ReasonOf(err) != api.ReasonInvalidCommand {
		t.Fatalf("空标题 reason = %q, err=%v", api.ReasonOf(err), err)
	}

	created, err := svc.Create(ctx, alice, "alice 的画布")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := svc.Rename(ctx, alice, created.CanvasID, ""); api.ReasonOf(err) != api.ReasonInvalidCommand {
		t.Fatalf("空标题重命名 reason = %q, err=%v", api.ReasonOf(err), err)
	}

	// bob 看不到、改不了、删不掉 alice 的画布。
	items, err := svc.List(ctx, bob)
	if err != nil {
		t.Fatalf("bob List: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("bob 不应看到他人画布：%+v", items)
	}
	if _, err := svc.Rename(ctx, bob, created.CanvasID, "hijack"); api.ReasonOf(err) != api.ReasonEntityDeleted {
		t.Fatalf("跨账号重命名 reason = %q, err=%v", api.ReasonOf(err), err)
	}
	if err := svc.Delete(ctx, bob, created.CanvasID); api.ReasonOf(err) != api.ReasonEntityDeleted {
		t.Fatalf("跨账号删除 reason = %q, err=%v", api.ReasonOf(err), err)
	}
	if ans, err := svc.List(ctx, alice); err != nil || len(ans) != 1 || ans[0].ID != created.CanvasID {
		t.Fatalf("alice 画布不应被 bob 影响：%+v, %v", ans, err)
	}
}

func TestLifecycle_AuthFailClosed(t *testing.T) {
	ctx := context.Background()
	alice := ownerPrincipal("alice")

	denyRead, _ := newService(t, contracttest.Policy{DenyRead: true})
	if _, err := denyRead.List(ctx, alice); api.ReasonOf(err) != api.ReasonUnauthorized {
		t.Fatalf("List 授权拒绝 reason = %q, err=%v", api.ReasonOf(err), err)
	}

	denyWrite, _ := newService(t, contracttest.Policy{DenyWrite: true})
	if _, err := denyWrite.Create(ctx, alice, "x"); api.ReasonOf(err) != api.ReasonUnauthorized {
		t.Fatalf("Create 授权拒绝 reason = %q, err=%v", api.ReasonOf(err), err)
	}
	if _, err := denyWrite.Rename(ctx, alice, "c1", "x"); api.ReasonOf(err) != api.ReasonUnauthorized {
		t.Fatalf("Rename 授权拒绝 reason = %q, err=%v", api.ReasonOf(err), err)
	}
	if err := denyWrite.Delete(ctx, alice, "c1"); api.ReasonOf(err) != api.ReasonUnauthorized {
		t.Fatalf("Delete 授权拒绝 reason = %q, err=%v", api.ReasonOf(err), err)
	}

	failAuth, _ := newService(t, contracttest.Policy{Fail: errors.New("authz down")})
	if _, err := failAuth.List(ctx, alice); api.ReasonOf(err) != api.ReasonUnauthorized {
		t.Fatalf("授权端口报错必须 fail-closed，reason = %q, err=%v", api.ReasonOf(err), err)
	}
}

func TestNewRejectsIncompleteDeps(t *testing.T) {
	if _, err := lifecycle.New(lifecycle.Deps{}); err == nil {
		t.Fatal("缺端口必须拒绝构造")
	}
	if _, err := lifecycle.New(lifecycle.Deps{Directory: contracttest.NewMemoryStore()}); err == nil {
		t.Fatal("缺 Authorizer 必须拒绝构造")
	}
	if _, err := lifecycle.New(lifecycle.Deps{Authorizer: contracttest.AllowAll{}}); err == nil {
		t.Fatal("缺 Directory 必须拒绝构造")
	}
	if _, err := lifecycle.New(lifecycle.Deps{Directory: contracttest.NewMemoryStore(), Authorizer: contracttest.AllowAll{}}); err == nil {
		t.Fatal("缺 Now 必须拒绝构造（业务时钟 fail-closed）")
	}
}
