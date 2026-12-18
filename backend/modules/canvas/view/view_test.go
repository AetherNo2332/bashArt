package view

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/api/contracttest"
)

// testScope 是本文件所有画布的归属范围（= 账号 ID），与 seedStore 一致。
const testScope = "owner-1"

// seedStore 种一块 revision=7 的空画布，供装配用例造节点与字段行。
func seedStore(canvasID string) *contracttest.MemoryStore {
	s := contracttest.NewMemoryStore()
	s.SeedCanvas(canvasID, testScope, 7)
	return s
}

// putText 写一个 text 节点及其字段行；paths 给出 扁平key→存储路径 之外的行，
// content 与 x 在各用例里按需单独铺。
func putText(s *contracttest.MemoryStore, canvasID, nodeID string, version int64, deleted bool) {
	s.PutNode(testScope, canvasID, api.NodeRecord{ID: nodeID, Type: "text", Version: version, Deleted: deleted})
}

func rawString(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var v string
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("值 %s 不是字符串: %v", raw, err)
	}
	return v
}

func TestAssembleGroupsFields(t *testing.T) {
	s := seedStore("c_group")
	putText(s, "c_group", "n1", 3, false)
	s.PutField(testScope, "c_group", "n1", "content.text", json.RawMessage(`"你好"`), 3)
	s.PutField(testScope, "c_group", "n1", "geometry.x", json.RawMessage(`12`), 3)

	v, err := Assemble(context.Background(), s, testScope, "c_group", api.SurfaceUser)
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	if v.CanvasID != "c_group" || v.Revision != 7 {
		t.Fatalf("View 身份 = %q/%d，期望 c_group/7", v.CanvasID, v.Revision)
	}
	if len(v.Nodes) != 1 {
		t.Fatalf("节点数 = %d，期望 1", len(v.Nodes))
	}
	n := v.Nodes[0]
	if n.ID != "n1" || n.Type != "text" || n.Version != 3 {
		t.Fatalf("NodeView 身份 = %+v", n)
	}
	if got := rawString(t, n.Fields["content"]); got != "你好" {
		t.Fatalf("content = %q，期望 你好", got)
	}
	if n.Fields["x"] == nil {
		t.Fatal("结构字段 x 应在 Fields 里")
	}
	// 没有 setting / runtime 字段时，两个 map 也必须是非 nil 空 map（序列化为 {}）。
	if n.Settings == nil || len(n.Settings) != 0 {
		t.Fatalf("Settings 应为非 nil 空 map，实际 %+v", n.Settings)
	}
	if n.Runtime == nil || len(n.Runtime) != 0 {
		t.Fatalf("Runtime 应为非 nil 空 map，实际 %+v", n.Runtime)
	}
}

func TestAgentSurfaceFiltersStructural(t *testing.T) {
	s := seedStore("c_surface")
	putText(s, "c_surface", "n1", 1, false)
	s.PutField(testScope, "c_surface", "n1", "content.text", json.RawMessage(`"正文"`), 1)
	s.PutField(testScope, "c_surface", "n1", "geometry.x", json.RawMessage(`12`), 1)
	s.PutField(testScope, "c_surface", "n1", "geometry.y", json.RawMessage(`34`), 1)
	s.PutField(testScope, "c_surface", "n1", "structural.locked", json.RawMessage(`true`), 1)

	// agent 面：正文可见，结构字段全部裁掉。
	av, err := Assemble(context.Background(), s, testScope, "c_surface", api.SurfaceAgent)
	if err != nil {
		t.Fatalf("Assemble(agent): %v", err)
	}
	an := av.Nodes[0]
	if got := rawString(t, an.Fields["content"]); got != "正文" {
		t.Fatalf("agent 面 content = %q，期望 正文", got)
	}
	for _, key := range []string{"x", "y", "locked", "width", "height", "scopeId"} {
		if _, ok := an.Fields[key]; ok {
			t.Fatalf("agent 面不得出现结构字段 %q", key)
		}
	}

	// user 面：全集可见。
	uv, err := Assemble(context.Background(), s, testScope, "c_surface", api.SurfaceUser)
	if err != nil {
		t.Fatalf("Assemble(user): %v", err)
	}
	un := uv.Nodes[0]
	for _, key := range []string{"content", "x", "y", "locked"} {
		if _, ok := un.Fields[key]; !ok {
			t.Fatalf("user 面应包含字段 %q", key)
		}
	}
}

func TestDeletedNodeAndFieldsSkipped(t *testing.T) {
	s := seedStore("c_del")
	putText(s, "c_del", "n_alive", 1, false)
	putText(s, "c_del", "n_gone", 2, true)
	s.PutField(testScope, "c_del", "n_alive", "content.text", json.RawMessage(`"活节点"`), 1)
	// 已删节点的字段行保留在快照里，但必须随节点一起跳过。
	s.PutField(testScope, "c_del", "n_gone", "content.text", json.RawMessage(`"已删"`), 2)
	s.PutField(testScope, "c_del", "n_gone", "geometry.x", json.RawMessage(`5`), 2)

	v, err := Assemble(context.Background(), s, testScope, "c_del", api.SurfaceUser)
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	if len(v.Nodes) != 1 || v.Nodes[0].ID != "n_alive" {
		t.Fatalf("视图节点 = %+v，期望只剩 n_alive", v.Nodes)
	}
}

func TestUnknownFieldPathDriftErrors(t *testing.T) {
	s := seedStore("c_drift")
	putText(s, "c_drift", "n1", 1, false)
	// text 声明表里没有这条存储路径：字段行与声明漂移，必须报错，不得静默丢弃。
	s.PutField(testScope, "c_drift", "n1", "settings.ratio", json.RawMessage(`"1:1"`), 1)

	_, err := Assemble(context.Background(), s, testScope, "c_drift", api.SurfaceUser)
	if err == nil {
		t.Fatal("路径不在声明表内必须返回错误")
	}
	if !strings.Contains(err.Error(), "n1") || !strings.Contains(err.Error(), "settings.ratio") {
		t.Fatalf("错误应带节点 id 与路径，实际: %v", err)
	}
}

func TestNodesSortedByID(t *testing.T) {
	s := seedStore("c_sort")
	// 种子顺序故意乱序：b 先写、a 后写。
	putText(s, "c_sort", "b", 1, false)
	putText(s, "c_sort", "a", 1, false)
	s.PutField(testScope, "c_sort", "b", "content.text", json.RawMessage(`"B"`), 1)
	s.PutField(testScope, "c_sort", "a", "content.text", json.RawMessage(`"A"`), 1)

	v, err := Assemble(context.Background(), s, testScope, "c_sort", api.SurfaceUser)
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	if len(v.Nodes) != 2 {
		t.Fatalf("节点数 = %d，期望 2", len(v.Nodes))
	}
	if v.Nodes[0].ID != "a" || v.Nodes[1].ID != "b" {
		t.Fatalf("节点顺序 = [%s %s]，期望按 id 字典序 [a b]", v.Nodes[0].ID, v.Nodes[1].ID)
	}
}

func TestSnapshotNotFoundPropagates(t *testing.T) {
	s := contracttest.NewMemoryStore()
	_, err := Assemble(context.Background(), s, testScope, "c_missing", api.SurfaceUser)
	if !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("ErrNotFound 必须原样向上，实际 %v", err)
	}
}

func TestOrphanFieldRowErrors(t *testing.T) {
	// 字段行没有对应节点行说明节点行丢了：静默跳过会让视图与真源分叉。
	s := seedStore("c_orphan")
	s.PutField(testScope, "c_orphan", "n_missing", "content.text", json.RawMessage(`"x"`), 1)

	_, err := Assemble(context.Background(), s, testScope, "c_orphan", api.SurfaceUser)
	if err == nil {
		t.Fatal("孤立字段行必须报错")
	}
	if !strings.Contains(err.Error(), "n_missing") {
		t.Fatalf("错误应带节点 id，实际: %v", err)
	}
}

func TestUnknownNodeTypeErrors(t *testing.T) {
	// 未声明的节点类型无法判定字段语义（分组 / 裁剪都靠声明），不得以空视图蒙过去。
	s := seedStore("c_unknowntype")
	s.PutNode(testScope, "c_unknowntype", api.NodeRecord{ID: "n1", Type: "html", Version: 1})

	_, err := Assemble(context.Background(), s, testScope, "c_unknowntype", api.SurfaceUser)
	if err == nil {
		t.Fatal("未声明的节点类型必须报错")
	}
	if !strings.Contains(err.Error(), "html") {
		t.Fatalf("错误应带类型名，实际: %v", err)
	}
}

func TestUnknownSurfaceRejected(t *testing.T) {
	// 未知面若按"Readers 不含"处理，会安静返回全空视图；这里要求显式拒绝。
	s := seedStore("c_badsurface")
	putText(s, "c_badsurface", "n1", 1, false)
	s.PutField(testScope, "c_badsurface", "n1", "content.text", json.RawMessage(`"x"`), 1)

	if _, err := Assemble(context.Background(), s, testScope, "c_badsurface", api.Surface("robot")); err == nil {
		t.Fatal("未知操作面必须报错")
	}
}
