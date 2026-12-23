// axis: canvas.constraint | root: Violation

// Package constraint 是参考/关联字段的纯求值引擎：按 node 声明校验写入期不变量。
//
// 引擎只读快照 + 本命令写后态，零 IO、无状态、无缓存；不含任何节点类型名或字段名
// 分支（类型语义全部来自 node 声明表）。规则分两类：
//   - 声明合同：槽位形状、Kind/Role/Source 是否被声明接受、literal 仅限文本、槽位数上限；
//   - 跨类型一致的图不变量：node 源存在未删、禁自连、offers 匹配、来源不重复、不成环；
//   - RefScope：scopeId 目标必须存在未删且是 frame / submap 容器。
package constraint

import (
	"encoding/json"
	"fmt"

	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/node"
	"bashart/backend/modules/canvas/slot"
)

// Env 是引擎输入：一致快照（节点行 + 字段行）。
type Env struct {
	Nodes  map[string]api.NodeRecord
	Fields map[string]map[string]api.FieldRecord
}

// Pending 是本命令待判动作；Key 为字段声明的扁平 key。
type Pending struct {
	NodeID string
	Type   string
	Key    string
	Op     api.FieldOp
	Value  json.RawMessage
}

// Violation 是一条不变量违规。Conflict 非 nil 时附带冲突明细（conflict 类）。
type Violation struct {
	NodeID   string
	Path     string
	Code     string
	Reason   api.Reason
	Conflict *api.Conflict
	Msg      string
}

// 违规码（与前端预检 reason 同族，服务端为权威）。
const (
	codeSlotShape            = "slot_shape"
	codeSlotKindNotAccepted  = "slot_kind_not_accepted"
	codeRoleNotAllowed       = "role_not_allowed"
	codeSourceTypeNotAllowed = "source_type_not_allowed"
	codeAssetNotAllowed      = "asset_not_allowed"
	codeLiteralRequiresText  = "literal_requires_text"
	codeSlotLimitReached     = "slot_limit_reached"
	codeSelfLoop             = "self_loop"
	codeTargetMissing        = "target_missing_or_deleted"
	codeOfferedKindUnknown   = "offered_kind_unknown"
	codeDuplicateSource      = "duplicate_source"
	codeCycle                = "cycle"
	codeScopeConflict        = "scope_conflict"
)

// Check 按「快照 + 本命令写后态」求值；返回空切片表示全部通过。
func Check(env Env, pending []Pending) []Violation {
	st := buildState(env)
	for _, p := range pending {
		applyPending(st, p)
	}
	var out []Violation
	out = append(out, checkRefSlots(st, pending)...)
	out = append(out, checkGraph(st)...)
	out = append(out, checkScopes(st, pending)...)
	return out
}

// state 是写后态：节点行 + 字段行（扁平路径 → 值）。
type state struct {
	nodes  map[string]api.NodeRecord
	fields map[string]map[string]json.RawMessage
}

func buildState(env Env) *state {
	st := &state{
		nodes:  map[string]api.NodeRecord{},
		fields: map[string]map[string]json.RawMessage{},
	}
	for id, n := range env.Nodes {
		st.nodes[id] = n
	}
	for id, rows := range env.Fields {
		m := map[string]json.RawMessage{}
		for path, r := range rows {
			m[path] = r.Value
		}
		st.fields[id] = m
	}
	return st
}

// applyPending 把一条待判动作并入写后态：unset 清空字段，set 覆盖；新节点登记入节点表。
func applyPending(st *state, p Pending) {
	decl, ok := node.FieldOf(p.Type, p.Key)
	if !ok {
		return
	}
	if _, ok := st.nodes[p.NodeID]; !ok {
		st.nodes[p.NodeID] = api.NodeRecord{ID: p.NodeID, Type: p.Type}
	}
	if st.fields[p.NodeID] == nil {
		st.fields[p.NodeID] = map[string]json.RawMessage{}
	}
	if p.Op.IsUnset() {
		delete(st.fields[p.NodeID], decl.Path)
		return
	}
	st.fields[p.NodeID][decl.Path] = p.Value
}

// checkRefSlots 对本次写入的 RefSlot 字段做声明合同校验。
func checkRefSlots(st *state, pending []Pending) []Violation {
	var out []Violation
	for _, p := range pending {
		decl, ok := node.FieldOf(p.Type, p.Key)
		if !ok || decl.Ref == nil || decl.Ref.Kind != node.RefSlot {
			continue
		}
		if p.Op.IsUnset() {
			continue
		}
		slots, err := slot.ParseSlots(p.Value)
		if err != nil {
			out = append(out, violation(p.NodeID, node.KeyReferences, codeSlotShape, api.ReasonInvalidCommand, nil, err.Error()))
			continue
		}
		ref := decl.Ref
		if ref.Max > 0 && len(slots) > ref.Max {
			out = append(out, violation(p.NodeID, node.KeyReferences, codeSlotLimitReached, api.ReasonInvalidCommand, nil,
				fmt.Sprintf("槽位数 %d 超过上限 %d", len(slots), ref.Max)))
		}
		for id, s := range slots {
			if !contains(ref.Accept, s.Kind) {
				out = append(out, violation(p.NodeID, node.KeyReferences, codeSlotKindNotAccepted, api.ReasonInvalidCommand, nil,
					fmt.Sprintf("槽位 %q 的 Kind %q 不被该类型接受", id, s.Kind)))
			}
			if len(ref.Roles) > 0 && !contains(ref.Roles, s.Role) {
				out = append(out, violation(p.NodeID, node.KeyReferences, codeRoleNotAllowed, api.ReasonInvalidCommand, nil,
					fmt.Sprintf("槽位 %q 的角色 %q 不被允许", id, s.Role)))
			}
			if !contains(ref.Sources, string(s.Source.Type)) {
				out = append(out, violation(p.NodeID, node.KeyReferences, codeSourceTypeNotAllowed, api.ReasonInvalidCommand, nil,
					fmt.Sprintf("槽位 %q 的来源类型 %q 不被允许", id, s.Source.Type)))
				continue
			}
			if s.Source.Type == slot.SourceAsset {
				// asset 归属端口本轮未接：fail-closed 直接拒绝（债务 W-07）。
				out = append(out, violation(p.NodeID, node.KeyReferences, codeAssetNotAllowed, api.ReasonInvalidCommand, nil,
					"asset 源本轮未接入归属校验，写入拒绝"))
			}
			if s.Source.Type == slot.SourceLiteral && s.Kind != slot.KindText {
				out = append(out, violation(p.NodeID, node.KeyReferences, codeLiteralRequiresText, api.ReasonInvalidCommand, nil,
					fmt.Sprintf("literal 源仅允许用于 text 槽位，槽位 %q 是 %q", id, s.Kind)))
			}
		}
	}
	return out
}

// checkGraph 对全部节点写后态槽位做跨类型图不变量校验。
func checkGraph(st *state) []Violation {
	var out []Violation
	adj := map[string][]string{}
	for id, rows := range st.fields {
		n, ok := st.nodes[id]
		if !ok || n.Deleted {
			continue
		}
		decl, ok := node.FieldOf(n.Type, node.KeyReferences)
		if !ok || decl.Ref == nil {
			continue
		}
		raw, ok := rows[decl.Path]
		if !ok {
			continue
		}
		slots, err := slot.ParseSlots(raw)
		if err != nil {
			// 快照字段形状异常已在写入字段的合同校验里报过，这里不重复报。
			continue
		}
		dup := map[string]struct{}{}
		for _, s := range slots {
			// 合同已拒绝的 Kind 不参与图不变量判定（接受词表之外的槽位无需比 offers）。
			if !contains(decl.Ref.Accept, s.Kind) {
				continue
			}
			if s.Source.Type != slot.SourceNode {
				continue
			}
			src, ok := st.nodes[s.Source.NodeID]
			if !ok || src.Deleted {
				out = append(out, conflictViolation(id, codeTargetMissing,
					fmt.Sprintf("源节点 %s 不存在或已删除", s.Source.NodeID)))
				continue
			}
			if src.ID == id {
				out = append(out, conflictViolation(id, codeSelfLoop, "节点不得引用自身"))
				continue
			}
			offered, offeredOK := node.OfferedKind(src.Type)
			if !offeredOK || offered != s.Kind {
				// §5.3：offers 与槽位 Kind 不符属声明合同类（invalid_command），不是图冲突。
				out = append(out, violation(id, node.KeyReferences, codeOfferedKindUnknown, api.ReasonInvalidCommand, nil,
					fmt.Sprintf("源类型 %s 提供槽位 Kind %q，槽位需要 %q", src.Type, offered, s.Kind)))
			}
			key := s.Kind + "\x00" + sourceIdentity(s.Source) + "\x00" + s.Role
			if _, duped := dup[key]; duped {
				out = append(out, conflictViolation(id, codeDuplicateSource,
					fmt.Sprintf("重复来源（Kind=%s, 源=%s, Role=%s）", s.Kind, sourceIdentity(s.Source), s.Role)))
			} else {
				dup[key] = struct{}{}
			}
			adj[id] = append(adj[id], src.ID)
		}
	}
	out = append(out, detectCycles(st, adj)...)
	return out
}

// detectCycles 用 DFS 三色标记判 node 源边是否成环；回边即违规。
func detectCycles(st *state, adj map[string][]string) []Violation {
	var out []Violation
	color := map[string]int{}
	var dfs func(node string)
	dfs = func(node string) {
		color[node] = 1
		for _, src := range adj[node] {
			switch color[src] {
			case 1:
				out = append(out, conflictViolation(node, codeCycle,
					fmt.Sprintf("节点引用成环：%s → %s", node, src)))
			case 0:
				dfs(src)
			}
		}
		color[node] = 2
	}
	for id := range st.nodes {
		if color[id] == 0 {
			dfs(id)
		}
	}
	return out
}

// checkScopes 校验 RefScope（scopeId）归属目标：容器自身不带 scopeId，目标必须存在未删且是容器。
func checkScopes(st *state, pending []Pending) []Violation {
	var out []Violation
	touched := map[string]struct{}{}
	for _, p := range pending {
		touched[p.NodeID] = struct{}{}
	}
	for id := range touched {
		n, ok := st.nodes[id]
		if !ok {
			continue
		}
		decl, ok := node.FieldOf(n.Type, node.KeyScopeID)
		if !ok || decl.Ref == nil || decl.Ref.Kind != node.RefScope {
			continue
		}
		raw, ok := st.fields[id][decl.Path]
		if !ok {
			continue
		}
		var target string
		if err := json.Unmarshal(raw, &target); err != nil {
			out = append(out, scopeViolation(id, "scopeId 必须是节点 id 字符串"))
			continue
		}
		if node.IsContainer(n.Type) {
			out = append(out, scopeViolation(id, fmt.Sprintf("容器 %s 自身不得携带 scopeId（frame / submap 互斥且不嵌套）", n.Type)))
			continue
		}
		if target == "" {
			out = append(out, scopeViolation(id, "scopeId 不能是空节点 id"))
			continue
		}
		tgt, ok := st.nodes[target]
		if !ok {
			out = append(out, scopeViolation(id, fmt.Sprintf("scopeId 指向的节点 %s 不存在", target)))
			continue
		}
		if tgt.Deleted {
			out = append(out, scopeViolation(id, fmt.Sprintf("scopeId 指向的节点 %s 已删除", target)))
			continue
		}
		if !node.IsContainer(tgt.Type) {
			out = append(out, scopeViolation(id, fmt.Sprintf("scopeId 只能指向 frame / submap，%s 是 %s", target, tgt.Type)))
		}
	}
	return out
}

// sourceIdentity 取来源身份（去重键用）；node 用节点 id，asset 用资产 id，literal 用文本。
func sourceIdentity(src slot.Source) string {
	switch src.Type {
	case slot.SourceNode:
		return src.NodeID
	case slot.SourceAsset:
		return src.AssetID
	case slot.SourceLiteral:
		return src.Literal
	default:
		return ""
	}
}

func violation(nodeID, path, code string, reason api.Reason, conflict *api.Conflict, msg string) Violation {
	return Violation{NodeID: nodeID, Path: path, Code: code, Reason: reason, Conflict: conflict, Msg: msg}
}

func conflictViolation(nodeID, code, msg string) Violation {
	return Violation{
		NodeID:   nodeID,
		Path:     node.KeyReferences,
		Code:     code,
		Reason:   api.ReasonConflict,
		Conflict: &api.Conflict{Type: api.ConflictRef, NodeID: nodeID, Path: node.KeyReferences},
		Msg:      msg,
	}
}

func scopeViolation(nodeID, msg string) Violation {
	return Violation{
		NodeID:   nodeID,
		Path:     node.KeyScopeID,
		Code:     codeScopeConflict,
		Reason:   api.ReasonConflict,
		Conflict: &api.Conflict{Type: api.ConflictScope, NodeID: nodeID, Path: node.KeyScopeID},
		Msg:      msg,
	}
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
