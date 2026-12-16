// Package write 是 canvas 的写核：一条 Command = 一个 op = 一次 Apply。
//
// 它只做编排与不变量判定，不做持久化：读快照、提交事务、通知订阅都经端口。
// 字段存在性、面可写性、静态形状一律由 node 的字段声明表回答，本包不写第二份清单，
// 因此代码里不存在 "if surface == ..." 这种按面改变写语义的分支。
package write

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"bashart/backend/foundation/identity"
	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/node"
)

// maxAttempts 是提交 CAS 冲突的重试上限：冲突由"读到快照后、提交前被别人抢先"造成，
// 每次重试都会重新读快照并重新校验，不是盲目重放。同一 op 的幂等由 OpID 保证。
const maxAttempts = 5

// Deps 是写核的外部能力清单：持久化、授权、变更通知各一条能力轴。
type Deps struct {
	Store      api.Store
	Authorizer api.Authorizer
	ChangeSink api.ChangeSink
}

// Applier 是写核。它无跨请求状态：所有判定输入来自快照与命令本身。
type Applier struct {
	store      api.Store
	authorizer api.Authorizer
	sink       api.ChangeSink
}

// New 是写核唯一构造入口。缺端口即拒绝构造（fail-closed）。
func New(d Deps) (*Applier, error) {
	if d.Store == nil {
		return nil, errors.New("canvas/write: Deps.Store 未注入")
	}
	if d.Authorizer == nil {
		return nil, errors.New("canvas/write: Deps.Authorizer 未注入（授权必须 fail-closed）")
	}
	if d.ChangeSink == nil {
		return nil, errors.New("canvas/write: Deps.ChangeSink 未注入")
	}
	return &Applier{store: d.Store, authorizer: d.Authorizer, sink: d.ChangeSink}, nil
}

// Apply 应用一条命令。
//
// 顺序即语义：先做与数据无关的形状校验（省掉一次授权与读快照），再授权，
// 然后进入"读快照 → 幂等判定 → 规划 → 提交"的重试循环。
func (a *Applier) Apply(ctx context.Context, p api.Principal, cmd api.Command) (api.Receipt, error) {
	if err := ctx.Err(); err != nil {
		return api.Receipt{}, err
	}
	if err := checkShape(cmd); err != nil {
		return api.Receipt{}, err
	}
	// 幂等键认的是**意图**（面 + 新建 + 删除 + 字段写入的值），不含 baseRevision / baseVersion：
	// 后者是观测值，客户端重试时刷新基线不应变成"另一条命令"。
	body, err := bodyHash(cmd)
	if err != nil {
		return api.Receipt{}, err
	}
	if err := a.authorize(ctx, p, cmd.CanvasID); err != nil {
		return api.Receipt{}, err
	}

	for attempt := 0; attempt < maxAttempts; attempt++ {
		snap, err := a.store.Snapshot(ctx, p.UserID, cmd.CanvasID)
		if err != nil {
			if errors.Is(err, api.ErrNotFound) {
				// 写面不区分"不存在"与"无权"：统一 unauthorized，不给存在性侧信道。
				return api.Receipt{}, api.NewError(api.ReasonUnauthorized, "画布不存在或无权写 %s", cmd.CanvasID).Wrap(err)
			}
			return api.Receipt{}, fmt.Errorf("canvas/write: 读快照失败: %w", err)
		}

		rec, found, err := a.store.Command(ctx, p.UserID, cmd.CanvasID, cmd.OpID)
		if err != nil {
			if errors.Is(err, api.ErrNotFound) {
				return api.Receipt{}, api.NewError(api.ReasonUnauthorized, "画布不存在或无权写 %s", cmd.CanvasID).Wrap(err)
			}
			return api.Receipt{}, fmt.Errorf("canvas/write: 读命令日志失败: %w", err)
		}
		if found {
			if rec.BodyHash == body {
				// 幂等重放：返回原回执，不伪造新 changes、不带新时间戳。
				return rec.Receipt, nil
			}
			return api.Receipt{}, api.NewError(api.ReasonOperationIDReused, "opId %s 已被另一条命令占用", cmd.OpID)
		}

		tx, change, err := plan(snap, cmd, body)
		if err != nil {
			return api.Receipt{}, err
		}
		switch err := a.store.Commit(ctx, p.UserID, tx); {
		case err == nil:
			a.notify(ctx, change)
			return tx.Receipt, nil
		case errors.Is(err, api.ErrStaleRevision), errors.Is(err, api.ErrOpIDTaken):
			// 读快照之后画布被推进（或同 opId 被并发占用）：重读再判，不做部分应用。
			continue
		case errors.Is(err, api.ErrNotFound):
			return api.Receipt{}, api.NewError(api.ReasonUnauthorized, "画布不存在或无权写 %s", cmd.CanvasID).Wrap(err)
		default:
			return api.Receipt{}, fmt.Errorf("canvas/write: 提交失败: %w", err)
		}
	}
	return api.Receipt{}, fmt.Errorf("canvas/write: opId %s 连续 %d 次提交冲突，放弃（客户端可用同 OpID 安全重试）", cmd.OpID, maxAttempts)
}

// checkShape 是与数据无关的命令形状校验：任何一条不成立，整条命令不落库。
func checkShape(cmd api.Command) error {
	if cmd.CanvasID == "" {
		return invalid("缺少 canvasId")
	}
	if !cmd.Surface.Valid() {
		return invalid("未知操作面 %q", cmd.Surface)
	}
	if cmd.OpID == "" {
		return invalid("缺少 opId（幂等键不能为空）")
	}
	if len(cmd.Creates) == 0 && len(cmd.Deletes) == 0 && len(cmd.FieldWrites) == 0 {
		return invalid("空命令：creates / deletes / fieldWrites 至少要有一项")
	}
	seenDelete := map[string]struct{}{}
	for _, id := range cmd.Deletes {
		if id == "" {
			return invalid("删除列表含空节点 id")
		}
		if _, dup := seenDelete[id]; dup {
			return invalid("删除列表重复节点 %q", id)
		}
		seenDelete[id] = struct{}{}
	}
	for _, c := range cmd.Creates {
		if _, ok := node.Fields(c.Type); !ok {
			return api.NewError(api.ReasonNotSupported, "未声明的节点类型 %q（本批只声明 %v）", c.Type, node.Types())
		}
	}
	seenField := map[string]struct{}{}
	for _, fw := range cmd.FieldWrites {
		if fw.NodeID == "" || fw.Path == "" {
			return invalid("字段写入缺少 nodeId 或 path")
		}
		if !fw.Op.Valid() {
			return invalid("未知字段动作 %q（只有 set / unset）", fw.Op)
		}
		key := fw.NodeID + "\x00" + fw.Path
		if _, dup := seenField[key]; dup {
			return invalid("同一命令内重复写 %s/%s", fw.NodeID, fw.Path)
		}
		seenField[key] = struct{}{}
		if !fw.Op.IsUnset() && len(fw.Value) == 0 {
			return invalid("字段写入 %s/%s 缺少值（删除字段请用 unset）", fw.NodeID, fw.Path)
		}
	}
	return nil
}

// plan 把命令规划成一次事务 + 一帧变更通知。它是纯函数式的：只读快照、不改外部状态。
func plan(snap api.Snapshot, cmd api.Command, body string) (api.Tx, api.Change, error) {
	rev := snap.Canvas.Revision + 1

	nodes := make(map[string]api.NodeRecord, len(snap.Nodes))
	for _, n := range snap.Nodes {
		nodes[n.ID] = n
	}
	rows := make(map[string]map[string]api.FieldRecord, len(snap.Nodes))
	for _, f := range snap.Fields {
		m := rows[f.NodeID]
		if m == nil {
			m = map[string]api.FieldRecord{}
			rows[f.NodeID] = m
		}
		m[f.Path] = f
	}

	// 结构操作（新建 / 删除）要求客户端基线是当前版本：它们改的是"有没有这个节点"，
	// 在过期基线上执行会静默覆盖别人的结构变更。字段写入不受此限（LWW）。
	if (len(cmd.Creates) > 0 || len(cmd.Deletes) > 0) && cmd.BaseRevision != snap.Canvas.Revision {
		return api.Tx{}, api.Change{}, api.NewError(api.ReasonRevisionMismatch,
			"结构操作基线失效：命令基线 %d，画布当前 %d", cmd.BaseRevision, snap.Canvas.Revision)
	}

	var txNodes []api.NodeWrite
	var mutations []api.FieldMutation
	var changes []api.ChangeOp
	var conflicts []api.Conflict

	// 1) 新建节点：id 由服务端分配，初始字段按声明校验后直接落行。
	for _, c := range cmd.Creates {
		id, err := newNodeID()
		if err != nil {
			return api.Tx{}, api.Change{}, err
		}
		op := api.ChangeOp{Seq: rev, Type: api.ChangeNodeUpsert, NodeID: id, NodeType: c.Type, Fields: map[string]json.RawMessage{}}
		for _, key := range sortedKeys(c.Fields) {
			f, ok := node.FieldOf(c.Type, key)
			if !ok {
				return api.Tx{}, api.Change{}, invalid("节点类型 %s 没有字段 %q（写入只接受声明里的扁平 key）", c.Type, key)
			}
			if !f.WritableBy(cmd.Surface) {
				return api.Tx{}, api.Change{}, invalid("字段 %q 不属于 %s 面（声明 Writers=%v）", key, cmd.Surface, f.Writers)
			}
			if err := f.Validate(c.Fields[key]); err != nil {
				return api.Tx{}, api.Change{}, invalid("%s", err.Error())
			}
			if f.Key == node.KeyScopeID {
				target, err := scopeTarget(c.Fields[key])
				if err != nil {
					return api.Tx{}, api.Change{}, err
				}
				if err := checkScope(c.Type, target, nodes); err != nil {
					return api.Tx{}, api.Change{}, err
				}
			}
			mutations = append(mutations, api.FieldMutation{NodeID: id, Path: f.Path, Value: c.Fields[key], Version: rev})
			op.Fields[key] = c.Fields[key]
		}
		txNodes = append(txNodes, api.NodeWrite{ID: id, Type: c.Type, Version: 1})
		changes = append(changes, op)
	}

	// 2) 字段写入：LWW 覆盖，不因 baseVersion 不符被拒；被覆盖方收到事后通知。
	type nodeMutation struct {
		nodeType string
		fields   map[string]json.RawMessage
		unset    []string
	}
	var order []string
	perNode := map[string]*nodeMutation{}
	for _, fw := range cmd.FieldWrites {
		n, ok := nodes[fw.NodeID]
		if !ok {
			return api.Tx{}, api.Change{}, invalid("节点 %s 不存在（同一命令内新建的节点请用 creates.fields 给初始字段）", fw.NodeID)
		}
		if n.Deleted {
			// 已软删节点不复活：写入一律拒绝，而不是把节点悄悄恢复。
			return api.Tx{}, api.Change{}, api.NewError(api.ReasonEntityDeleted, "节点 %s 已删除", fw.NodeID)
		}
		for _, del := range cmd.Deletes {
			if del == fw.NodeID {
				return api.Tx{}, api.Change{}, invalid("同一命令既删除又写节点 %s", fw.NodeID)
			}
		}
		f, ok := node.FieldOf(n.Type, fw.Path)
		if !ok {
			return api.Tx{}, api.Change{}, invalid("节点类型 %s 没有字段 %q（写入只接受声明里的扁平 key）", n.Type, fw.Path)
		}
		if !f.WritableBy(cmd.Surface) {
			return api.Tx{}, api.Change{}, invalid("字段 %q 不属于 %s 面（声明 Writers=%v）", fw.Path, cmd.Surface, f.Writers)
		}
		if !fw.Op.IsUnset() {
			if err := f.Validate(fw.Value); err != nil {
				return api.Tx{}, api.Change{}, invalid("%s", err.Error())
			}
			if f.Key == node.KeyScopeID {
				target, err := scopeTarget(fw.Value)
				if err != nil {
					return api.Tx{}, api.Change{}, err
				}
				if err := checkScope(n.Type, target, nodes); err != nil {
					return api.Tx{}, api.Change{}, err
				}
			}
		}
		// superseded 只在两边都有基线时通知（BaseVersion=0 表示客户端未跟踪，不制造噪音）。
		if row, ok := rows[fw.NodeID][f.Path]; ok && fw.BaseVersion > 0 && row.Version > fw.BaseVersion {
			conflicts = append(conflicts, api.Conflict{
				Type:              api.ConflictSuperseded,
				NodeID:            fw.NodeID,
				Path:              fw.Path,
				ServerVersion:     row.Version,
				ClientBaseVersion: fw.BaseVersion,
			})
		}
		nm := perNode[fw.NodeID]
		if nm == nil {
			nm = &nodeMutation{nodeType: n.Type, fields: map[string]json.RawMessage{}}
			perNode[fw.NodeID] = nm
			order = append(order, fw.NodeID)
		}
		if fw.Op.IsUnset() {
			nm.unset = append(nm.unset, fw.Path)
		} else {
			nm.fields[fw.Path] = fw.Value
		}
		mutations = append(mutations, api.FieldMutation{NodeID: fw.NodeID, Path: f.Path, Unset: fw.Op.IsUnset(), Value: fw.Value, Version: rev})
	}
	for _, id := range order {
		nm := perNode[id]
		sort.Strings(nm.unset)
		txNodes = append(txNodes, api.NodeWrite{ID: id, Type: nm.nodeType, Version: nodes[id].Version + 1})
		changes = append(changes, api.ChangeOp{Seq: rev, Type: api.ChangeNodeUpsert, NodeID: id, NodeType: nm.nodeType, Fields: nm.fields, Unset: nm.unset})
	}

	// 3) 软删 + 级联一层：scopeId 指向被删容器的子节点同批软删。
	//    容器不允许嵌套，所以级联只有一层；子节点集合从**显式**删除集算，不递归。
	explicit := map[string]struct{}{}
	for _, id := range cmd.Deletes {
		n, ok := nodes[id]
		if !ok {
			return api.Tx{}, api.Change{}, api.NewError(api.ReasonEntityDeleted, "删除目标 %s 不存在", id)
		}
		if n.Deleted {
			return api.Tx{}, api.Change{}, api.NewError(api.ReasonEntityDeleted, "节点 %s 已经删除", id)
		}
		explicit[id] = struct{}{}
	}
	scopePath := node.ScopePath()
	var children []string
	if scopePath != "" {
		for _, n := range snap.Nodes {
			if n.Deleted {
				continue
			}
			if _, skip := explicit[n.ID]; skip {
				continue
			}
			row, ok := rows[n.ID][scopePath]
			if !ok {
				continue
			}
			var target string
			if err := json.Unmarshal(row.Value, &target); err != nil {
				continue
			}
			if _, hit := explicit[target]; hit {
				children = append(children, n.ID)
			}
		}
	}
	sort.Strings(children)
	for _, id := range append(append([]string{}, cmd.Deletes...), children...) {
		n := nodes[id]
		txNodes = append(txNodes, api.NodeWrite{ID: id, Type: n.Type, Version: n.Version + 1, Deleted: true})
		changes = append(changes, api.ChangeOp{Seq: rev, Type: api.ChangeNodeDelete, NodeID: id})
	}

	receipt := api.Receipt{Revision: rev, Changes: changes, Conflicts: conflicts}
	tx := api.Tx{
		CanvasID:     cmd.CanvasID,
		OpID:         cmd.OpID,
		Surface:      cmd.Surface,
		BodyHash:     body,
		BaseRevision: snap.Canvas.Revision,
		Nodes:        txNodes,
		Fields:       mutations,
		Receipt:      receipt,
	}
	change := api.Change{Cursor: api.NewCursor(rev), Revision: rev, Final: true, Surface: cmd.Surface, Ops: changes}
	return tx, change, nil
}

// checkScope 实现 frame / submap 的归属硬规则：容器自身不带 scopeId、
// scopeId 只能指向未删除的容器、不能指向普通节点（不嵌套、不互属）。
func checkScope(selfType, targetID string, nodes map[string]api.NodeRecord) error {
	if node.IsContainer(selfType) {
		return scopeConflict(selfType, "容器 %s 自身不得携带 scopeId（frame / submap 互斥且不嵌套）", selfType)
	}
	if targetID == "" {
		return scopeConflict(selfType, "scopeId 不能是空节点 id")
	}
	target, ok := nodes[targetID]
	if !ok {
		return scopeConflict(selfType, "scopeId 指向的节点 %s 不存在", targetID)
	}
	if target.Deleted {
		return scopeConflict(selfType, "scopeId 指向的节点 %s 已删除", targetID)
	}
	if !node.IsContainer(target.Type) {
		return scopeConflict(selfType, "scopeId 只能指向 frame / submap，%s 是 %s", targetID, target.Type)
	}
	return nil
}

func scopeConflict(nodeID, format string, args ...any) *api.Error {
	return api.NewError(api.ReasonConflict, format, args...).WithConflicts([]api.Conflict{{
		Type:   api.ConflictScope,
		NodeID: nodeID,
		Path:   node.KeyScopeID,
	}})
}

// scopeTarget 从字段值取节点 id。值已被声明校验为字符串，这里只做安全解包。
func scopeTarget(v json.RawMessage) (string, error) {
	var s string
	if err := json.Unmarshal(v, &s); err != nil {
		return "", invalid("scopeId 必须是节点 id 字符串: %v", err)
	}
	return s, nil
}

func (a *Applier) authorize(ctx context.Context, p api.Principal, canvasID string) error {
	req := identity.AccessRequest{
		Kind:       api.TargetCanvas,
		Capability: identity.CapWrite,
		Owners:     []string{p.UserID},
		TargetID:   canvasID,
	}
	if err := a.authorizer.Authorize(ctx, p, req); err != nil {
		return api.NewError(api.ReasonUnauthorized, "写授权判定失败（fail-closed）").Wrap(err)
	}
	return nil
}

// notify 把已提交的变更通知订阅方。
//
// 通知失败不影响写入成功：变更权威是命令日志（Store.Command / Store.History），
// 订阅方按日志与 Head 追平，sink 只负责唤醒在线订阅者。
func (a *Applier) notify(ctx context.Context, c api.Change) {
	_ = a.sink.Publish(ctx, c)
}

func invalid(format string, args ...any) *api.Error {
	return api.NewError(api.ReasonInvalidCommand, format, args...)
}

func newNodeID() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("canvas/write: 生成节点 id 失败: %w", err)
	}
	return "n_" + hex.EncodeToString(buf[:]), nil
}

// bodyHash 是命令体的规范化摘要：同一意图的不同 JSON 写法得到同一个哈希。
func bodyHash(cmd api.Command) (string, error) {
	h := sha256.New()
	write := func(parts ...string) {
		for _, p := range parts {
			h.Write([]byte(p))
			h.Write([]byte{0})
		}
	}
	write("canvas-op-v1", string(cmd.Surface))
	for _, c := range cmd.Creates {
		write("create", c.Type)
		for _, k := range sortedKeys(c.Fields) {
			canon, err := canonicalValue(c.Fields[k])
			if err != nil {
				return "", invalid("字段 %q 的值无法解析: %v", k, err)
			}
			write(k, canon)
		}
	}
	for _, id := range cmd.Deletes {
		write("delete", id)
	}
	for _, fw := range cmd.FieldWrites {
		op := string(api.FieldOpSet)
		canon := ""
		if fw.Op.IsUnset() {
			op = string(api.FieldOpUnset)
		} else {
			var err error
			if canon, err = canonicalValue(fw.Value); err != nil {
				return "", invalid("字段 %s/%s 的值无法解析: %v", fw.NodeID, fw.Path, err)
			}
		}
		write("field", fw.NodeID, fw.Path, op, canon)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// canonicalValue 归一 JSON：对象 key 排序、空白消失、数字保留字面量（UseNumber 不经过 float64）。
func canonicalValue(v json.RawMessage) (string, error) {
	dec := json.NewDecoder(bytes.NewReader(v))
	dec.UseNumber()
	var raw any
	if err := dec.Decode(&raw); err != nil {
		return "", err
	}
	out, err := json.Marshal(raw)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func sortedKeys(m map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
