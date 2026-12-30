package store

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/modules/canvas/api"
)

func TestCanvasStore_DirectoryLifecycle(t *testing.T) {
	s := mustTestStore(t)
	ctx := context.Background()
	const scope = "alice"

	empty, err := s.List(ctx, scope)
	if err != nil {
		t.Fatalf("List empty: %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("空列表必须是非 nil 空切片：%#v", empty)
	}

	created, err := s.Create(ctx, scope, "c1", "画布一", "2026-12-17T00:00:00Z")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID != "c1" || created.Title != "画布一" || created.NodeCount != 0 ||
		created.CreatedAt != "2026-12-17T00:00:00Z" || created.UpdatedAt != created.CreatedAt {
		t.Fatalf("Create 返回 = %+v", created)
	}
	if _, err := s.Create(ctx, scope, "c2", "画布二", "2026-12-17T00:00:01Z"); err != nil {
		t.Fatalf("Create second: %v", err)
	}

	// 节点计数只统计未软删节点。
	if _, err := s.db.Exec(ctx, nodeUpsertSQL, scope, "c1", "n1", "text", 1, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(ctx, nodeUpsertSQL, scope, "c1", "n2", "text", 2, 1); err != nil {
		t.Fatal(err)
	}

	items, err := s.List(ctx, scope)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(items) != 2 || items[0].ID != "c2" || items[1].ID != "c1" {
		t.Fatalf("列表必须按 updated_at 降序：%+v", items)
	}
	if items[1].NodeCount != 1 {
		t.Fatalf("c1 未删节点数 = %d，期望 1", items[1].NodeCount)
	}

	renamed, err := s.Rename(ctx, scope, "c1", "改名", "2026-12-17T00:00:02Z")
	if err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if renamed.Title != "改名" || renamed.UpdatedAt != "2026-12-17T00:00:02Z" || renamed.NodeCount != 1 {
		t.Fatalf("Rename 返回 = %+v", renamed)
	}
	items, err = s.List(ctx, scope)
	if err != nil || len(items) != 2 || items[0].ID != "c1" {
		t.Fatalf("重命名后应按新时间排前：%+v, %v", items, err)
	}

	if _, err := s.Rename(ctx, scope, "missing", "x", "2026-12-17T00:00:03Z"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("重命名不存在画布 error = %v，期望 ErrNotFound", err)
	}

	if err := s.Delete(ctx, scope, "c1", "2026-12-17T00:00:04Z"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := s.Snapshot(ctx, scope, "c1"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("软删画布 Snapshot error = %v，期望 ErrNotFound", err)
	}
	if err := s.Commit(ctx, scope, testWrite("c1", "op-x", 0, "x")); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("软删画布 Commit error = %v，期望 ErrNotFound", err)
	}
	items, err = s.List(ctx, scope)
	if err != nil || len(items) != 1 || items[0].ID != "c2" {
		t.Fatalf("软删后列表 = %+v, %v", items, err)
	}
	if err := s.Delete(ctx, scope, "c1", "2026-12-17T00:00:05Z"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("重复删除 error = %v，期望 ErrNotFound", err)
	}
}

func TestCanvasStore_DirectoryCrossAccountAndEmptyScope(t *testing.T) {
	s := mustTestStore(t)
	ctx := context.Background()

	if _, err := s.Create(ctx, "alice", "c-shared", "alice 的", "t1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "bob", "c-shared", "bob 的", "t2"); err != nil {
		t.Fatalf("同 canvas_id 在另一账号下必须独立：%v", err)
	}
	alice, err := s.List(ctx, "alice")
	if err != nil || len(alice) != 1 || alice[0].Title != "alice 的" {
		t.Fatalf("alice 列表 = %+v, %v", alice, err)
	}
	if err := s.Delete(ctx, "alice", "c-shared", "t3"); err != nil {
		t.Fatal(err)
	}
	bob, err := s.List(ctx, "bob")
	if err != nil || len(bob) != 1 || bob[0].Title != "bob 的" {
		t.Fatalf("alice 删除不应影响 bob：%+v, %v", bob, err)
	}

	if _, err := s.List(ctx, ""); !errors.Is(err, ErrEmptyOwnerScope) {
		t.Fatalf("List 空 scope error = %v", err)
	}
	if _, err := s.Create(ctx, "", "c", "t", "t"); !errors.Is(err, ErrEmptyOwnerScope) {
		t.Fatalf("Create 空 scope error = %v", err)
	}
	if _, err := s.Rename(ctx, "", "c", "t", "t"); !errors.Is(err, ErrEmptyOwnerScope) {
		t.Fatalf("Rename 空 scope error = %v", err)
	}
	if err := s.Delete(ctx, "", "c", "t"); !errors.Is(err, ErrEmptyOwnerScope) {
		t.Fatalf("Delete 空 scope error = %v", err)
	}
}

func TestCanvasStore_SummariesByIDs(t *testing.T) {
	s := mustTestStore(t)
	ctx := context.Background()

	if _, err := s.Create(ctx, "alice", "c1", "画布一", "2026-12-17T00:00:01Z"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "alice", "c2", "画布二", "2026-12-17T00:00:02Z"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "alice", "c3", "画布三", "2026-12-17T00:00:03Z"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "bob", "c1", "bob 的", "2026-12-17T00:00:04Z"); err != nil {
		t.Fatal(err)
	}

	// c1 一条活节点 + 一条软删节点；NodeCount 只统计活节点。
	if _, err := s.db.Exec(ctx, nodeUpsertSQL, "alice", "c1", "n1", "text", 1, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(ctx, nodeUpsertSQL, "alice", "c1", "n2", "text", 2, 1); err != nil {
		t.Fatal(err)
	}

	got, err := s.SummariesByIDs(ctx, "alice", []string{"c1", "c3", "missing", "c2"})
	if err != nil {
		t.Fatalf("SummariesByIDs: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("结果数量 = %d, %+v", len(got), got)
	}
	// 顺序与 List 一致：updated_at desc → c3, c2, c1。
	wantIDs := []string{"c3", "c2", "c1"}
	for i, want := range wantIDs {
		if got[i].ID != want {
			t.Fatalf("顺序 = %+v，期望 %v", got, wantIDs)
		}
	}
	if got[2].NodeCount != 1 {
		t.Fatalf("c1 活节点数 = %d，期望 1", got[2].NodeCount)
	}

	// 跨账号隔离：bob 的 c1 不在 alice 结果内；bob 只读到自己的 c1。
	bobBatch, err := s.SummariesByIDs(ctx, "bob", []string{"c2", "c1"})
	if err != nil || len(bobBatch) != 1 || bobBatch[0].Title != "bob 的" {
		t.Fatalf("bob 批量摘要 = %+v, %v", bobBatch, err)
	}

	// 空列表返回非 nil 空切片。
	empty, err := s.SummariesByIDs(ctx, "alice", nil)
	if err != nil || len(empty) != 0 || empty == nil {
		t.Fatalf("空列表 = %#v, %v", empty, err)
	}

	// 空 scope 拒绝（fail-closed）。
	if _, err := s.SummariesByIDs(ctx, "", []string{"c1"}); !errors.Is(err, ErrEmptyOwnerScope) {
		t.Fatalf("空 scope error = %v", err)
	}

	// 软删条目被过滤。
	if err := s.Delete(ctx, "alice", "c1", "2026-12-17T00:00:05Z"); err != nil {
		t.Fatal(err)
	}
	after, err := s.SummariesByIDs(ctx, "alice", []string{"c1", "c2", "c3"})
	if err != nil || len(after) != 2 {
		t.Fatalf("软删后 = %+v, %v", after, err)
	}
}
