// axis: canvas.refs.normalize | root: Result

// Result 是折算结果（refs 列表 + 展开后的提示词正文 + 结构化片段）；snapshotIndex
// 是快照索引（节点 / 字段行 / 槽位表）；resolveSlot 把一条槽位折算成具体媒体事实
// （连同来源标识，供去重与排序）；nodeCurrentMedia 把源节点的 currentOutputId 折算成
// 具体 asset + version。
//
// 这条轴的全序（roleRank → label → kind → 来源标识 → version）与去重键
// （Kind + 来源身份 + Role）都在这里；全序第一键 roleRank 由 node 声明轴给出，
// 本文件不另立排序口径。
//
// @ 解析不是另一条轴：它是这条轴的子集，住在 mention.go。
package refs

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"bashart/backend/foundation/submission"
	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/node"
	"bashart/backend/modules/canvas/slot"
)

// Result 是一个节点的引用归一结果。
type Result struct {
	// Refs 是 ref1..N：Index 连续（1..N），全序确定（roleRank → label → kind → 来源 → version）。
	Refs []submission.Ref
	// Text 是展开后的提示词正文：@别名 替换为 [别名]。
	Text string
	// Parts 是展开后的结构化片段（文本段 + 引用占位，RefIndex 指向 Refs 的 Index）。
	Parts []submission.Part
}

// normalize 把快照里目标节点的 references 槽位与提示词折算成 ref1..N + 展开文本。
// 目标节点不存在或已软删返回 reason=entity_deleted。
func normalize(snap api.CanvasSnapshot, nodeID string) (Result, error) {
	index := newSnapshotIndex(snap)
	target, ok := index.node(nodeID)
	if !ok || target.Deleted {
		return Result{}, api.NewError(api.ReasonEntityDeleted, "目标节点 %q 不存在或已删除", nodeID)
	}

	slots, err := index.slotsOf(target)
	if err != nil {
		return Result{}, api.NewError(api.ReasonInvalidCommand, "节点 %q 的 references 不合形", nodeID).
			WithSubcode(api.SubcodeInvalidReference).Wrap(err)
	}

	// 逐槽位折算成具体事实；按槽位 id 排序保证遍历顺序稳定（最终全序仍由 sortRefs 决定）。
	slotIDs := make([]string, 0, len(slots))
	for id := range slots {
		slotIDs = append(slotIDs, id)
	}
	sort.Strings(slotIDs)

	type resolvedSlot struct {
		slotID    string
		sl        slot.Slot
		ref       submission.Ref
		sourceKey string
	}
	resolved := make([]resolvedSlot, 0, len(slots))
	for _, id := range slotIDs {
		sl := slots[id]
		r, sourceKey, err := index.resolveSlot(sl)
		if err != nil {
			return Result{}, err
		}
		r.Role = sl.Role
		r.Label = displayLabel(id, sl)
		resolved = append(resolved, resolvedSlot{slotID: id, sl: sl, ref: r, sourceKey: sourceKey})
	}

	// 去重键 = (Kind, 来源身份, Role)。同一来源同一角色只留一条；不同角色各自保留。
	deduped := make([]resolvedSlot, 0, len(resolved))
	seenKey := make(map[string]int, len(resolved)) // dedupe key -> deduped index
	for _, item := range resolved {
		key := dedupeKey(item.ref, item.sourceKey)
		if _, dup := seenKey[key]; dup {
			continue
		}
		seenKey[key] = len(deduped)
		deduped = append(deduped, item)
	}

	// 全序确定：roleRank → label → kind → 来源标识 → version。
	sort.SliceStable(deduped, func(i, j int) bool {
		a, b := deduped[i], deduped[j]
		if ra, rb := node.RoleRank(a.ref.Role), node.RoleRank(b.ref.Role); ra != rb {
			return ra < rb
		}
		if a.ref.Label != b.ref.Label {
			return a.ref.Label < b.ref.Label
		}
		if a.ref.Kind != b.ref.Kind {
			return a.ref.Kind < b.ref.Kind
		}
		if a.sourceKey != b.sourceKey {
			return a.sourceKey < b.sourceKey
		}
		return a.ref.Media.Version < b.ref.Media.Version
	})

	refs := make([]submission.Ref, 0, len(deduped))
	// 槽位 id → ref 序号：经去重后的对应关系（同一 ref 的多个槽位指向同一序号）。
	slotIndex := make(map[string]int, len(resolved))
	indexByKey := make(map[string]int, len(deduped))
	for i, item := range deduped {
		refs = append(refs, submission.Ref{
			Index: i + 1,
			Kind:  item.ref.Kind,
			Role:  item.ref.Role,
			Media: item.ref.Media,
			Label: item.ref.Label,
		})
		indexByKey[dedupeKey(item.ref, item.sourceKey)] = i + 1
	}
	for _, item := range resolved {
		slotIndex[item.slotID] = indexByKey[dedupeKey(item.ref, item.sourceKey)]
	}

	text, parts, err := index.expandPrompt(target, slots, slotIndex)
	if err != nil {
		return Result{}, err
	}
	return Result{Refs: refs, Text: text, Parts: parts}, nil
}

// ---- 快照索引与解析 ----

type snapshotIndex struct {
	nodes  map[string]api.NodeRecord
	fields map[string]map[string]api.FieldRecord // nodeID -> path -> field
}

func newSnapshotIndex(snap api.CanvasSnapshot) *snapshotIndex {
	idx := &snapshotIndex{
		nodes:  make(map[string]api.NodeRecord, len(snap.Nodes)),
		fields: make(map[string]map[string]api.FieldRecord, len(snap.Nodes)),
	}
	for _, n := range snap.Nodes {
		idx.nodes[n.ID] = n
	}
	for _, f := range snap.Fields {
		byPath := idx.fields[f.NodeID]
		if byPath == nil {
			byPath = make(map[string]api.FieldRecord)
			idx.fields[f.NodeID] = byPath
		}
		byPath[f.Path] = f
	}
	return idx
}

func (idx *snapshotIndex) node(id string) (api.NodeRecord, bool) {
	n, ok := idx.nodes[id]
	return n, ok
}

func (idx *snapshotIndex) field(nodeID, path string) (api.FieldRecord, bool) {
	byPath := idx.fields[nodeID]
	if byPath == nil {
		return api.FieldRecord{}, false
	}
	f, ok := byPath[path]
	return f, ok
}

func (idx *snapshotIndex) slotsOf(target api.NodeRecord) (map[string]slot.Slot, error) {
	decl, ok := node.FieldOf(target.Type, node.KeyReferences)
	if !ok {
		return map[string]slot.Slot{}, nil
	}
	row, ok := idx.field(target.ID, decl.Path)
	if !ok {
		return map[string]slot.Slot{}, nil
	}
	return slot.ParseSlots(row.Value)
}

// resolveSlot 把一条槽位折算成具体媒体事实 + 来源标识（去重与排序用）。
func (idx *snapshotIndex) resolveSlot(sl slot.Slot) (submission.Ref, string, error) {
	switch sl.Source.Type {
	case slot.SourceLiteral:
		if sl.Kind != slot.KindText {
			return submission.Ref{}, "", api.NewError(api.ReasonInvalidCommand,
				"literal 来源只允许用于 text 槽位（槽位 Kind=%q）", sl.Kind).WithSubcode(api.SubcodeInvalidReference)
		}
		return submission.Ref{Kind: submission.RefText, Media: submission.Media{Text: sl.Source.Literal}},
			"literal:" + sl.Source.Literal, nil

	case slot.SourceAsset:
		// W-07：asset 源本轮 fail-closed（写入侧已拒；存量脏数据也不静默丢弃）。
		return submission.Ref{}, "", api.NewError(api.ReasonConflict,
			"资产源 %s@v%d 暂不可解析（assets 端口未接通，W-07）", sl.Source.AssetID, sl.Source.AssetVersion).
			WithSubcode(api.SubcodeStaleBinding)

	case slot.SourceEmpty:
		return submission.Ref{}, "", api.NewError(api.ReasonConflict, "槽位来源已失效（empty）").
			WithSubcode(api.SubcodeStaleBinding)

	case slot.SourceNode:
		src, ok := idx.node(sl.Source.NodeID)
		if !ok || src.Deleted {
			return submission.Ref{}, "", api.NewError(api.ReasonConflict, "引用源节点 %q 不存在或已删除", sl.Source.NodeID).
				WithSubcode(api.SubcodeStaleBinding)
		}
		offered, ok := node.OfferedKind(src.Type)
		if !ok {
			return submission.Ref{}, "", api.NewError(api.ReasonInvalidCommand, "源节点类型 %q 不提供任何引用 Kind", src.Type).
				WithSubcode(api.SubcodeInvalidReference)
		}
		if offered != sl.Kind {
			return submission.Ref{}, "", api.NewError(api.ReasonInvalidCommand,
				"源节点 %q（%s）提供 %q，与槽位 Kind %q 不符", src.ID, src.Type, offered, sl.Kind).
				WithSubcode(api.SubcodeInvalidReference)
		}
		switch offered {
		case slot.KindText:
			decl, ok := node.FieldOf(src.Type, node.KeyContent)
			if !ok {
				return submission.Ref{}, "", api.NewError(api.ReasonInvalidCommand, "文本节点 %q 缺少 content 字段声明", src.ID).
					WithSubcode(api.SubcodeInvalidReference)
			}
			row, ok := idx.field(src.ID, decl.Path)
			if !ok {
				return submission.Ref{}, "", api.NewError(api.ReasonConflict, "文本节点 %q 缺少 content", src.ID).
					WithSubcode(api.SubcodeStaleBinding)
			}
			var content string
			if err := json.Unmarshal(row.Value, &content); err != nil {
				return submission.Ref{}, "", api.NewError(api.ReasonInvalidCommand, "文本节点 %q 的 content 不是字符串", src.ID).
					WithSubcode(api.SubcodeInvalidReference)
			}
			if strings.TrimSpace(content) == "" {
				return submission.Ref{}, "", api.NewError(api.ReasonInvalidCommand, "文本节点 %q 的 content 为空", src.ID).
					WithSubcode(api.SubcodeInvalidReference)
			}
			return submission.Ref{Kind: submission.RefText, Media: submission.Media{Text: content}},
				"node:" + src.ID, nil
		case "media.image", "media.video", "media.audio":
			kind, ok := refKindOf(offered)
			if !ok {
				return submission.Ref{}, "", api.NewError(api.ReasonInvalidCommand, "槽位 Kind %q 不受支持", offered).
					WithSubcode(api.SubcodeInvalidReference)
			}
			media, err := idx.nodeCurrentMedia(src)
			if err != nil {
				return submission.Ref{}, "", err
			}
			return submission.Ref{Kind: kind, Media: media}, "node:" + src.ID, nil
		case "character":
			return submission.Ref{}, "", api.NewError(api.ReasonInvalidCommand,
				"character 引用暂无可用来源（W-07）").WithSubcode(api.SubcodeInvalidReference)
		default:
			return submission.Ref{}, "", api.NewError(api.ReasonInvalidCommand, "槽位 Kind %q 不受支持", offered).
				WithSubcode(api.SubcodeInvalidReference)
		}
	default:
		return submission.Ref{}, "", api.NewError(api.ReasonInvalidCommand, "未知槽位来源类型 %q", sl.Source.Type).
			WithSubcode(api.SubcodeInvalidReference)
	}
}

// nodeCurrentMedia 把源节点当时的 currentOutputId 折算成具体 asset + version。
func (idx *snapshotIndex) nodeCurrentMedia(src api.NodeRecord) (submission.Media, error) {
	pointerDecl, ok := node.FieldOf(src.Type, node.KeyCurrentOutputID)
	if !ok {
		return submission.Media{}, api.NewError(api.ReasonConflict, "源节点 %q（%s）没有 currentOutputId 字段", src.ID, src.Type).
			WithSubcode(api.SubcodeStaleBinding)
	}
	pointerRow, ok := idx.field(src.ID, pointerDecl.Path)
	if !ok {
		return submission.Media{}, api.NewError(api.ReasonConflict, "源节点 %q 还没有当前产出", src.ID).
			WithSubcode(api.SubcodeStaleBinding)
	}
	var current string
	if err := json.Unmarshal(pointerRow.Value, &current); err != nil || strings.TrimSpace(current) == "" {
		return submission.Media{}, api.NewError(api.ReasonConflict, "源节点 %q 的 currentOutputId 不可用", src.ID).
			WithSubcode(api.SubcodeStaleBinding)
	}
	outputsDecl, ok := node.FieldOf(src.Type, node.KeyOutputs)
	if !ok {
		return submission.Media{}, api.NewError(api.ReasonConflict, "源节点 %q（%s）没有 outputs 字段", src.ID, src.Type).
			WithSubcode(api.SubcodeStaleBinding)
	}
	outputsRow, ok := idx.field(src.ID, outputsDecl.Path)
	if !ok {
		return submission.Media{}, api.NewError(api.ReasonConflict, "源节点 %q 缺少 outputs", src.ID).
			WithSubcode(api.SubcodeStaleBinding)
	}
	outputs, err := node.ParseOutputs(outputsRow.Value)
	if err != nil {
		return submission.Media{}, api.NewError(api.ReasonConflict, "源节点 %q 的 outputs 不合形: %v", src.ID, err).
			WithSubcode(api.SubcodeStaleBinding)
	}
	for _, o := range outputs {
		if o.ID == current {
			return submission.Media{AssetID: o.AssetID, Version: o.Version, URL: o.URL}, nil
		}
	}
	return submission.Media{}, api.NewError(api.ReasonConflict, "源节点 %q 的 currentOutputId %q 不在 outputs 中", src.ID, current).
		WithSubcode(api.SubcodeStaleBinding)
}

func refKindOf(offered string) (submission.RefKind, bool) {
	switch offered {
	case "media.image":
		return submission.RefImage, true
	case "media.video":
		return submission.RefVideo, true
	case "media.audio":
		return submission.RefAudio, true
	case slot.KindText:
		return submission.RefText, true
	}
	return "", false
}

func displayLabel(slotID string, sl slot.Slot) string {
	if sl.Label != "" {
		return sl.Label
	}
	return slotID
}

func dedupeKey(ref submission.Ref, sourceKey string) string {
	return fmt.Sprintf("%s|%s|%s|%s|%d", ref.Kind, sourceKey, ref.Role, ref.Media.AssetID, ref.Media.Version)
}

// slotsFromRaw 把 references 字段原值解析成槽位表（导出面见 refs.go）：
// 缺字段（raw 为空）视为没有槽位。
func slotsFromRaw(raw json.RawMessage) (map[string]slot.Slot, error) {
	if len(raw) == 0 {
		return map[string]slot.Slot{}, nil
	}
	return slot.ParseSlots(raw)
}
