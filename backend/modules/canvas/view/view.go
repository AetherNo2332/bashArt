// axis: canvas.view | root: none

// Package view 是 canvas 读面的纯装配层：把 Store 的一致快照按 node 包字段声明表
// 装配成 api.View。
//
// 本包无状态、无缓存、无 IO 端口：不建 New、不持实例，只提供包级函数。
// 字段裁剪（Readers）、域分组（Domain）、节点排序全部派生自 node 的声明表，
// 本包不另写一份字段清单；节点是字段的装配视图，这里不回写真源。
package view

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/node"
)

// Assemble 从 store 读出 (ownerScope, canvasID) 的一致快照，并按指定操作面装配视图。
//
// surface 只决定"哪些字段对这个面可见"，不是权限依据：能不能读这块画布由
// api.Authorizer 判，本函数不做授权。ownerScope 只作为定位维度透传给 Store，
// 让取数在账号边界内命中；本函数不比对、不解释它。
func Assemble(ctx context.Context, store api.Store, ownerScope, canvasID string, surface api.Surface) (api.View, error) {
	if !surface.Valid() {
		// 未知面若按"Readers 不含"处理，会安静地返回一份全空的视图；这里直接拒绝。
		return api.View{}, fmt.Errorf("view: 未知操作面 %q", surface)
	}
	snap, err := store.Snapshot(ctx, ownerScope, canvasID)
	if err != nil {
		// ErrNotFound 原样向上，由读门面翻译成 entity_deleted；
		// 其它错误 wrap 后保留 errors.Is 链，不解析错误字符串。
		if errors.Is(err, api.ErrNotFound) {
			return api.View{}, err
		}
		return api.View{}, fmt.Errorf("view: 读取画布快照失败: %w", err)
	}

	// 节点行是装配的骨架：类型必须在声明表里（否则整块画布的字段语义无从判定），
	// 字段行必须挂在已知节点上（孤立字段行说明节点行丢了）。
	// 两种漂移都直接报错——静默跳过会让视图与字段行真源分叉。
	known := make(map[string]api.NodeRecord, len(snap.Nodes))
	for _, n := range snap.Nodes {
		if _, ok := node.Fields(n.Type); !ok {
			return api.View{}, fmt.Errorf("view: 节点 %q 的类型 %q 不在字段声明表内", n.ID, n.Type)
		}
		known[n.ID] = n
	}
	for _, row := range snap.Fields {
		if _, ok := known[row.NodeID]; !ok {
			return api.View{}, fmt.Errorf("view: 字段行 (%q, %q) 没有对应的节点行", row.NodeID, row.Path)
		}
	}

	// 字段行按节点归集。已软删节点的字段行随节点一起跳过：软删只打节点标记，
	// 不物理清理，行还在快照里，但不出现在任何面的视图中。
	fieldsByNode := make(map[string][]api.FieldRecord)
	for _, row := range snap.Fields {
		fieldsByNode[row.NodeID] = append(fieldsByNode[row.NodeID], row)
	}

	// 先收集未软删节点；视图输出按节点 id 字典序稳定排序。
	// 读面结果必须可复现、可对账：快照行本身无序，不排序会让两次装配的节点顺序漂移。
	nodes := make([]api.NodeRecord, 0, len(snap.Nodes))
	for _, n := range snap.Nodes {
		if !n.Deleted {
			nodes = append(nodes, n)
		}
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].ID < nodes[j].ID })

	out := api.View{CanvasID: canvasID, Revision: snap.Canvas.Revision, Nodes: make([]api.NodeView, 0, len(nodes))}
	for _, n := range nodes {
		nv := api.NodeView{
			ID:      n.ID,
			Type:    n.Type,
			Version: n.Version,
			// 三个 map 初始化为非 nil 空 map：JSON 序列化为 {} 而不是 null，
			// 消费方无需判空；key 一律用扁平 key，不携带存储路径前缀。
			Fields:   map[string]json.RawMessage{},
			Settings: map[string]json.RawMessage{},
			Runtime:  map[string]json.RawMessage{},
		}
		for _, row := range fieldsByNode[n.ID] {
			f, ok := node.FieldByPath(n.Type, row.Path)
			if !ok {
				// 字段行与声明表漂移：静默丢弃会让视图与字段行真源不一致，
				// 这里直接报错，把节点 id 与路径带出来便于定位，不裁剪、不忽略。
				return api.View{}, fmt.Errorf("view: 节点 %q（类型 %q）的字段行路径 %q 不在声明表内", n.ID, n.Type, row.Path)
			}
			if !f.ReadableBy(surface) {
				continue
			}
			switch f.Domain {
			case node.DomainStructural, node.DomainContent:
				nv.Fields[f.Key] = row.Value
			case node.DomainSetting:
				nv.Settings[f.Key] = row.Value
			case node.DomainRuntime:
				nv.Runtime[f.Key] = row.Value
			}
		}
		out.Nodes = append(out.Nodes, nv)
	}
	return out, nil
}
