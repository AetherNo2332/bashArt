// axis: canvas.write | root: Applier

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
	"strings"

	"bashart/backend/foundation/identity"
	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/constraint"
	"bashart/backend/modules/canvas/node"
	"bashart/backend/modules/canvas/refs"
	"bashart/backend/modules/canvas/slot"
)

// maxAttempts 是提交 CAS 冲突的重试上限：冲突由"读到快照后、提交前被别人抢先"造成，
// 每次重试都会重新读快照并重新校验，不是盲目重放。同一 op 的幂等由 OpID 保证。
const maxAttempts = 5

// ---- 运行域产出字段的写规则（实现见 runtime.go） ----

// AppendOutputs 把一批新产出追加到既有 outputs[] 上：合并 + 去重 + 顺序保持。
// 去重键是产出自身的 (taskId, assetId)：既有产出优先，同一批里的重复资源只留第一条。
// 返回值 = 既有产出 ++ 本批实际新增（既有顺序在前，新增按批内顺序在后）。
// 纯函数：无 IO、无时钟、无端口。
func AppendOutputs(existing []node.Output, added []node.Output) []node.Output {
	return appendOutputs(existing, added)
}

// OutputID 是产出条目的 ID 铸造规则：out_<taskID>_<n>（n 从 1 起）。
// n 是产出在任务终态资源列表里的序号（被跳过的资源也占号），所以重放时 ID 稳定不变。
func OutputID(taskID string, n int) string { return outputID(taskID, n) }

// Deps 是写核的外部能力清单：持久化、授权、变更通知、模型能力目录各一条能力轴。
type Deps struct {
	Store      api.Store
	Authorizer api.Authorizer
	ChangeSink api.ChangeSink
	Catalog    api.ModelCatalog
}

// Applier 是写核。它无跨请求状态：所有判定输入来自快照与命令本身。
type Applier struct {
	store      api.Store
	authorizer api.Authorizer
	sink       api.ChangeSink
	catalog    api.ModelCatalog
}

// unavailableCatalog 是缺 Catalog 时的恒失败兜底：任何能力解析都返回 ErrCapabilityUnavailable，
// 让切模型命令 fail-closed（reason=capability_unavailable），而不是静默放行未判定的草稿值。
// 它不是"降级实现"——无 model 变更的命令根本不会碰它，行为不变。
type unavailableCatalog struct{}

func (unavailableCatalog) Capabilities(ctx context.Context, modelID string) (api.ModelCapability, error) {
	return api.ModelCapability{}, api.ErrCapabilityUnavailable
}

// New 是写核唯一构造入口。持久 / 授权 / 通知端口缺一即拒绝构造（fail-closed）。
// Catalog 允许缺省（兼容尚未接入生成能力的构造点），缺省时用恒失败兜底：
// 仅当命令触发切模型归一才失败，不带 model 变更的写入行为完全不变。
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
	catalog := d.Catalog
	if catalog == nil {
		catalog = unavailableCatalog{}
	}
	return &Applier{store: d.Store, authorizer: d.Authorizer, sink: d.ChangeSink, catalog: catalog}, nil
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

		// 能力解析放在幂等判定之后：同 opId 重放直接返回原回执，不因目录临时不可用
		// 而把已应用的命令变成失败。caps 以 nodeID 为键：每个节点按自己的当前/目标模型
		// 取能力（同命令多节点切不同模型时互不串用）。未涉及 A 类设定或模型变更的节点不在表内。
		caps, err := a.resolveCapabilities(ctx, snap, cmd)
		if err != nil {
			return api.Receipt{}, err
		}

		tx, change, err := plan(snap, cmd, body, caps)
		if err != nil {
			return api.Receipt{}, err
		}
		switch err := a.store.Commit(ctx, p.UserID, tx); {
		case err == nil:
			a.notify(ctx, cmd.CanvasID, change)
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
// caps 以 nodeID 为键：切模型节点用于校验/保留设定值，普通写 A 类字段的节点用于校验显式值。
func plan(snap api.CanvasSnapshot, cmd api.Command, body string, caps map[string]*node.Capability) (api.Tx, api.Change, error) {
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

	type validCreate struct {
		id     string
		typ    string
		fields map[string]json.RawMessage
	}
	type validWrite struct {
		fw       api.FieldWrite
		nodeType string
	}

	var creates []validCreate
	var writes []validWrite

	// 1) 静态校验 + 服务端分配 id；初始字段按声明校验（存在性 / 面归属 / 类型）。
	for _, c := range cmd.Creates {
		id, err := newNodeID()
		if err != nil {
			return api.Tx{}, api.Change{}, err
		}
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
		}
		creates = append(creates, validCreate{id: id, typ: c.Type, fields: c.Fields})
	}

	// 2) 字段写入静态校验（存在性 / 面归属 / 类型）；LWW 覆盖与 superseded 通知在组装阶段算。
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
		}
		writes = append(writes, validWrite{fw: fw, nodeType: n.Type})
	}

	// Non-nil empty slices keep the wire JSON shaped as [] instead of null.
	conflicts := make([]api.Conflict, 0)

	// 2.4) 模型能力校验（唯一真源 = logicalmodel 发布能力）：
	//   - 切模型：当前节点 A 类设定（含本命令显式值）必须都被新模型支持；任一不支持返回
	//     unsupported_value，整条命令拒绝、旧模型与旧值保持原样；支持的值不重写（字节不变）。
	//   - 普通写 A 类字段：显式写入值必须被当前节点所选模型支持；节点没有 model 时不判。
	//     能力不可解析（目录缺失/模型未登记/规格损坏）一律 capability_unavailable（fail-closed）。
	aKeys := node.CapabilitySettingKeys()
	isA := func(k string) bool {
		for _, x := range aKeys {
			if x == k {
				return true
			}
		}
		return false
	}
	modelNodes := map[string]struct{}{}
	for _, fw := range cmd.FieldWrites {
		if fw.Path == node.KeyModel && !fw.Op.IsUnset() {
			modelNodes[fw.NodeID] = struct{}{}
		}
	}
	for nodeID, cap := range caps {
		n, ok := nodes[nodeID]
		if !ok || n.Deleted || cap == nil {
			continue
		}
		if _, switching := modelNodes[nodeID]; switching {
			current := map[string]string{}
			// 当前字段行：存储路径按声明反查成扁平 key，只收 A 类键与 sizeSource 旁路开关。
			for path, row := range rows[nodeID] {
				f, ok := node.FieldByPath(n.Type, path)
				if !ok || (!isA(f.Key) && f.Key != node.KeySizeSource) {
					continue
				}
				if s, ok := settingString(row.Value); ok {
					current[f.Key] = s
				}
			}
			// 叠加本命令显式写入：set 覆盖、unset 删除。
			for _, fw := range cmd.FieldWrites {
				if fw.NodeID != nodeID || (!isA(fw.Path) && fw.Path != node.KeySizeSource) {
					continue
				}
				if fw.Op.IsUnset() {
					delete(current, fw.Path)
					continue
				}
				if s, ok := settingString(fw.Value); ok {
					current[fw.Path] = s
				}
			}
			if bad := node.UnsupportedSettings(current, *cap); len(bad) > 0 {
				return api.Tx{}, api.Change{}, unsupportedValueError(*cap, bad)
			}
			continue
		}
		// 普通字段写入：只校验本命令显式给出的 A 类值，不重新判定历史其它设定值。
		explicitValues := map[string]string{}
		for _, fw := range cmd.FieldWrites {
			if fw.NodeID != nodeID || !isA(fw.Path) || fw.Op.IsUnset() {
				continue
			}
			if s, ok := settingString(fw.Value); ok {
				explicitValues[fw.Path] = s
			}
		}
		if len(explicitValues) == 0 {
			continue
		}
		if src, ok := settingValueFromRows(rows[nodeID], n.Type, node.KeySizeSource); ok {
			explicitValues[node.KeySizeSource] = src
		}
		for _, fw := range cmd.FieldWrites {
			if fw.NodeID == nodeID && fw.Path == node.KeySizeSource && !fw.Op.IsUnset() {
				if s, ok := settingString(fw.Value); ok {
					explicitValues[node.KeySizeSource] = s
				}
			}
		}
		if bad := node.UnsupportedSettings(explicitValues, *cap); len(bad) > 0 {
			return api.Tx{}, api.Change{}, unsupportedValueError(*cap, bad)
		}
	}

	// 2.5) 运行域规则：outputs[] 形状、currentOutputId 指向与其改指向 CAS。
	//     CAS 不一致只跳过该指针写入（同命令里的 outputs 追加照常），并回报 pointer_cas。
	cmdFieldsByNode := make(map[string]map[string]int, len(writes))
	for i, w := range writes {
		byKey := cmdFieldsByNode[w.fw.NodeID]
		if byKey == nil {
			byKey = map[string]int{}
			cmdFieldsByNode[w.fw.NodeID] = byKey
		}
		byKey[w.fw.Path] = i
	}
	casSkip := map[int]bool{}
	// postField 给出某字段在本命令写后的原值（命令内写入优先，其次已存行）。
	postField := func(nodeID, nodeType, key string) (json.RawMessage, bool) {
		if idx, touched := cmdFieldsByNode[nodeID][key]; touched && !casSkip[idx] {
			if writes[idx].fw.Op.IsUnset() {
				return nil, false
			}
			return writes[idx].fw.Value, true
		}
		decl, ok := node.FieldOf(nodeType, key)
		if !ok {
			return nil, false
		}
		if row, ok := rows[nodeID][decl.Path]; ok {
			return row.Value, true
		}
		return nil, false
	}
	for nodeID, byKey := range cmdFieldsByNode {
		nodeType := nodes[nodeID].Type
		if idx, touched := byKey[node.KeyOutputs]; touched && !writes[idx].fw.Op.IsUnset() {
			if err := checkOutputsValue(writes[idx].fw.Value); err != nil {
				return api.Tx{}, api.Change{}, err
			}
		}
		if idx, touched := byKey[node.KeyCurrentOutputID]; touched {
			fw := writes[idx].fw
			decl, _ := node.FieldOf(nodeType, node.KeyCurrentOutputID)
			existing, hasExisting := rows[nodeID][decl.Path]
			if pointerNeedsCAS(existing.Value, hasExisting, fw.Op.IsUnset(), fw.Value) &&
				!casAllows(fw.BaseVersion, existing.Version) {
				casSkip[idx] = true
				conflicts = append(conflicts, api.Conflict{
					Type: api.ConflictPointerCAS, NodeID: nodeID, Path: node.KeyCurrentOutputID,
					ServerVersion: existing.Version, ClientBaseVersion: fw.BaseVersion,
				})
			} else if !fw.Op.IsUnset() {
				rawOutputs, hasOutputs := postField(nodeID, nodeType, node.KeyOutputs)
				if err := checkPointerTarget(rawOutputs, hasOutputs, fw.Value); err != nil {
					return api.Tx{}, api.Change{}, err
				}
			}
		} else if _, outputsTouched := byKey[node.KeyOutputs]; outputsTouched {
			// outputs 被改写而指针没动：现存指针必须仍能指向写后 outputs[] 里的条目。
			if rawPtr, hasPtr := postField(nodeID, nodeType, node.KeyCurrentOutputID); hasPtr {
				if ptr, ok := stringValue(rawPtr); ok && strings.TrimSpace(ptr) != "" {
					rawOutputs, hasOutputs := postField(nodeID, nodeType, node.KeyOutputs)
					if err := checkPointerTarget(rawOutputs, hasOutputs, rawPtr); err != nil {
						return api.Tx{}, api.Change{}, err
					}
				}
			}
		}
	}

	// 2.6) 提示词 @ 别名引用校验：写入涉及提示词或槽位时，写后态里每个 @ 都必须能解析。
	//      @ 解析器唯一实现在 refs（与提交装配共用），违规复用 invalid_command + 子码。
	validateMentions := func(promptRaw, refsRaw json.RawMessage, hasPrompt, hasRefs bool) error {
		if !hasPrompt {
			return nil
		}
		text, _ := stringValue(promptRaw)
		if !strings.Contains(text, "@") {
			return nil
		}
		var slots map[string]slot.Slot
		if hasRefs {
			parsed, err := refs.SlotsFromRaw(refsRaw)
			if err != nil {
				return nil // 槽位形状问题由 constraint / 声明校验回报，这里不重复报第二份错误
			}
			slots = parsed
		} else {
			slots = map[string]slot.Slot{}
		}
		return refs.ValidateMentions(text, slots)
	}
	promptKey, refsKey := node.KeyPrompt, node.KeyReferences
	for _, c := range creates {
		hasPrompt := c.fields[promptKey] != nil
		_, hasRefs := c.fields[refsKey]
		if !hasPrompt && !hasRefs {
			continue
		}
		// 新建节点给的是初始完整字段：提示词与槽位都以本批字段为准（缺省视为空）。
		if err := validateMentions(c.fields[promptKey], c.fields[refsKey], true, hasRefs); err != nil {
			return api.Tx{}, api.Change{}, err
		}
	}
	for nodeID, byKey := range cmdFieldsByNode {
		_, promptTouched := byKey[promptKey]
		_, refsTouched := byKey[refsKey]
		if !promptTouched && !refsTouched {
			continue
		}
		nodeType := nodes[nodeID].Type
		promptRaw, hasPrompt := postField(nodeID, nodeType, promptKey)
		refsRaw, hasRefs := postField(nodeID, nodeType, refsKey)
		if err := validateMentions(promptRaw, refsRaw, hasPrompt || promptTouched, hasRefs); err != nil {
			return api.Tx{}, api.Change{}, err
		}
	}

	// 3) 约束引擎：按「快照 + 本命令写后态」批量求值参考/关联不变量；
	//    违规整条命令拒绝、不落库。声明合同类返回 invalid_command，图/归属类返回 conflict。
	pending := make([]constraint.Pending, 0, len(creates)+len(writes))
	for _, c := range creates {
		for _, key := range sortedKeys(c.fields) {
			pending = append(pending, constraint.Pending{
				NodeID: c.id, Type: c.typ, Key: key, Op: api.FieldOpSet, Value: c.fields[key],
			})
		}
	}
	for i, w := range writes {
		if casSkip[i] {
			continue
		}
		pending = append(pending, constraint.Pending{
			NodeID: w.fw.NodeID, Type: w.nodeType, Key: w.fw.Path, Op: w.fw.Op, Value: w.fw.Value,
		})
	}
	if violations := constraint.Check(constraint.Env{Nodes: nodes, Fields: rows}, pending); len(violations) > 0 {
		return api.Tx{}, api.Change{}, violationsError(violations)
	}

	var txNodes []api.NodeWrite
	var mutations []api.FieldMutation
	// Non-nil empty slices keep the wire JSON shaped as [] instead of null.
	changes := make([]api.ChangeOp, 0, len(creates)+len(cmd.Deletes)+len(writes))

	// 4) 组装新建节点的事务与变更通知。
	for _, c := range creates {
		op := api.ChangeOp{Seq: rev, Type: api.ChangeNodeUpsert, NodeID: c.id, NodeType: c.typ, Fields: map[string]json.RawMessage{}}
		for _, key := range sortedKeys(c.fields) {
			f, _ := node.FieldOf(c.typ, key)
			mutations = append(mutations, api.FieldMutation{NodeID: c.id, Path: f.Path, Value: c.fields[key], Version: rev})
			op.Fields[key] = c.fields[key]
		}
		txNodes = append(txNodes, api.NodeWrite{ID: c.id, Type: c.typ, Version: 1})
		changes = append(changes, op)
	}

	// 5) 组装字段写入事务与变更通知：LWW 覆盖，不因 baseVersion 不符被拒；被覆盖方收到事后通知。
	type nodeMutation struct {
		nodeType string
		fields   map[string]json.RawMessage
		unset    []string
	}
	var order []string
	perNode := map[string]*nodeMutation{}
	for i, w := range writes {
		if casSkip[i] {
			continue
		}
		fw := w.fw
		decl, _ := node.FieldOf(w.nodeType, fw.Path)
		// superseded 只在两边都有基线时通知（BaseVersion=0 表示客户端未跟踪，不制造噪音）。
		if row, ok := rows[fw.NodeID][decl.Path]; ok && fw.BaseVersion > 0 && row.Version > fw.BaseVersion {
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
			nm = &nodeMutation{nodeType: w.nodeType, fields: map[string]json.RawMessage{}}
			perNode[fw.NodeID] = nm
			order = append(order, fw.NodeID)
		}
		if fw.Op.IsUnset() {
			nm.unset = append(nm.unset, fw.Path)
		} else {
			nm.fields[fw.Path] = fw.Value
		}
		mutations = append(mutations, api.FieldMutation{NodeID: fw.NodeID, Path: decl.Path, Unset: fw.Op.IsUnset(), Value: fw.Value, Version: rev})
	}
	for _, id := range order {
		nm := perNode[id]
		sort.Strings(nm.unset)
		op := api.ChangeOp{Seq: rev, Type: api.ChangeNodeUpsert, NodeID: id, NodeType: nm.nodeType, Fields: nm.fields, Unset: nm.unset}
		txNodes = append(txNodes, api.NodeWrite{ID: id, Type: nm.nodeType, Version: nodes[id].Version + 1})
		changes = append(changes, op)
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

// violationsError 把引擎违规汇总成分类错误：含任一 conflict 类违规即归 conflict，
// 其余按 invalid_command；冲突明细原样挂到错误上。
func violationsError(violations []constraint.Violation) *api.Error {
	var conflicts []api.Conflict
	reason := api.ReasonInvalidCommand
	for _, v := range violations {
		if v.Reason == api.ReasonConflict {
			reason = api.ReasonConflict
		}
		if v.Conflict != nil {
			conflicts = append(conflicts, *v.Conflict)
		}
	}
	msg := violations[0].Msg
	if len(violations) > 1 {
		msg = fmt.Sprintf("%d 条约束违规：%s", len(violations), msg)
	}
	return api.NewError(reason, "%s", msg).WithConflicts(conflicts)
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
func (a *Applier) notify(ctx context.Context, canvasID string, c api.Change) {
	_ = a.sink.Publish(ctx, canvasID, c)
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

// resolveCapabilities 为需要能力判定的节点解析当前/目标模型能力（唯一真源 = ModelCatalog）：
//   - FieldWrite 设置 model 的节点：按命令里的目标模型解析（切模型校验）；
//   - 普通写 A 类字段的节点：按节点当前已保存的 model 解析（显式值校验）；无 model 则跳过。
//
// 同一模型引用只调用一次目录；目录不可用 / 查不到 / 规格损坏时 fail-closed 返回 capability_unavailable。
func (a *Applier) resolveCapabilities(ctx context.Context, snap api.CanvasSnapshot, cmd api.Command) (map[string]*node.Capability, error) {
	aKeys := node.CapabilitySettingKeys()
	isA := func(k string) bool {
		for _, x := range aKeys {
			if x == k {
				return true
			}
		}
		return false
	}
	nodes := make(map[string]api.NodeRecord, len(snap.Nodes))
	for _, n := range snap.Nodes {
		nodes[n.ID] = n
	}
	rowsByNode := make(map[string]map[string]api.FieldRecord, len(snap.Fields))
	for _, row := range snap.Fields {
		m := rowsByNode[row.NodeID]
		if m == nil {
			m = map[string]api.FieldRecord{}
			rowsByNode[row.NodeID] = m
		}
		m[row.Path] = row
	}

	modelRefs := map[string]string{}
	needCurrent := map[string]struct{}{}
	for _, fw := range cmd.FieldWrites {
		n, ok := nodes[fw.NodeID]
		if !ok || n.Deleted {
			continue
		}
		decl, ok := node.FieldOf(n.Type, fw.Path)
		if !ok || !decl.WritableBy(cmd.Surface) {
			continue // 静态校验错误留给 plan 统一报 invalid_command
		}
		if !fw.Op.IsUnset() {
			if err := decl.Validate(fw.Value); err != nil {
				continue
			}
		}
		if fw.Path == node.KeyModel {
			if fw.Op.IsUnset() {
				continue
			}
			if s, ok := settingString(fw.Value); ok && strings.TrimSpace(s) != "" {
				modelRefs[fw.NodeID] = strings.TrimSpace(s)
			}
			continue
		}
		if isA(fw.Path) && !fw.Op.IsUnset() {
			needCurrent[fw.NodeID] = struct{}{}
		}
	}
	for nodeID := range needCurrent {
		if _, ok := modelRefs[nodeID]; ok {
			continue
		}
		n, ok := nodes[nodeID]
		if !ok {
			continue
		}
		if s, ok := settingValueFromRows(rowsByNode[nodeID], n.Type, node.KeyModel); ok {
			if ref := strings.TrimSpace(s); ref != "" {
				modelRefs[nodeID] = ref
			}
		}
	}
	if len(modelRefs) == 0 {
		return nil, nil
	}

	byRef := map[string]*node.Capability{}
	out := make(map[string]*node.Capability, len(modelRefs))
	for nodeID, ref := range modelRefs {
		cap, ok := byRef[ref]
		if !ok {
			mc, err := a.catalog.Capabilities(ctx, ref)
			if err != nil {
				return nil, api.NewError(api.ReasonCapabilityUnavailable, "capability unavailable for model %s", ref).Wrap(err)
			}
			translated := translateModelCapability(mc)
			cap = &translated
			byRef[ref] = cap
		}
		out[nodeID] = cap
	}
	return out, nil
}

// settingValueFromRows 读取某节点已保存的扁平设定字符串值；缺失或类型不符返回 false。
func settingValueFromRows(rows map[string]api.FieldRecord, nodeType, key string) (string, bool) {
	decl, ok := node.FieldOf(nodeType, key)
	if !ok {
		return "", false
	}
	row, ok := rows[decl.Path]
	if !ok {
		return "", false
	}
	return settingString(row.Value)
}

// unsupportedValueError 构造 unsupported_value 分类错误，列出所有不被当前模型支持的设定。
func unsupportedValueError(cap node.Capability, bad []node.UnsupportedSetting) error {
	parts := make([]string, 0, len(bad))
	for _, item := range bad {
		parts = append(parts, item.Field+"="+item.Value)
	}
	return api.NewError(api.ReasonUnsupportedValue, "模型 %s 不支持设定值 %s", cap.ModelID, strings.Join(parts, ", "))
}

// translateModelCapability 把 api 的同形 DTO 翻译成 node 自有类型（08 §4.1）。
// 它是两种形状之间唯一的翻译点，只搬值、不重算任何能力规则。
func translateModelCapability(mc api.ModelCapability) node.Capability {
	cap := node.Capability{
		ModelID: mc.ModelID,
		Mode:    node.Mode(mc.Mode),
		Options: make(map[string]node.OptionCapability, len(mc.Options)),
		Inputs: node.InputCapability{
			MinReferences: mc.Inputs.MinReferences,
			MaxReferences: mc.Inputs.MaxReferences,
			MaxBytes:      mc.Inputs.MaxBytes,
			MaxDuration:   mc.Inputs.MaxDuration,
			Roles:         append([]string(nil), mc.Inputs.Roles...),
		},
		Operations:       append([]string(nil), mc.Operations...),
		DefaultOperation: mc.DefaultOperation,
	}
	for k, oc := range mc.Options {
		noc := node.OptionCapability{
			Values:   append([]string(nil), oc.Values...),
			Min:      oc.Min,
			Max:      oc.Max,
			Step:     oc.Step,
			Default:  oc.Default,
			Required: oc.Required,
		}
		for _, opt := range oc.Options {
			noc.Options = append(noc.Options, node.Option{
				Value: opt.Value, Label: opt.Label, Scene: opt.Scene, Language: opt.Language,
			})
		}
		cap.Options[k] = noc
	}
	return cap
}

// settingString 把设定字段的 JSON 值读成归一可比的字符串：字符串取原值，
// 数字取字面量（duration 等数字键参与 A 类归一），其余形状不纳入 current。
func settingString(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 {
		return "", false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return "", false
	}
	switch x := v.(type) {
	case string:
		return x, true
	case json.Number:
		return string(x), true
	default:
		return "", false
	}
}

// sortedStringKeys 返回键的字典序切片，保证归一写入与 notes 顺序稳定（幂等）。
func sortedStringKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
