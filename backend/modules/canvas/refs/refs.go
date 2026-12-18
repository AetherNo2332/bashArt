// Package refs 是画布引用归一的唯一模块：槽位 / @ 别名引用 / 资产 → ref1..N。
//
// 它是画布语义的最后一站：出域只剩 foundation/submission 的 Ref（Kind/Role/Media/Label）
// 与展开后的提示词正文。本包零 IO、无状态、纯函数，只依赖 api（快照值）、node（字段声明
// 与 outputs schema）、slot（槽位值模型）与 foundation/submission（泛化合同）。
//
// 失败语义（机器可读，见 api.Subcode*）：
//   - invalid_reference：槽位 / 引用本身不合形（unsupported kind、源节点 offer 与槽位 Kind 不符、
//     文本源为空等）—— reason=invalid_command；
//   - stale_binding：引用源无法解析成具体事实（源节点已删、源节点没有 currentOutputId /
//     outputs 中找不到它、资产源未接通 W-07、空源）—— reason=conflict；
//   - mention_unresolved：提示词里的 @ 指向不存在的槽位—— reason=invalid_command。
//
// 引用唯一性 / 自连 / 成环 / offers 匹配在写入期已由 constraint 引擎判过；本包只做
// 提交期"把意图折算成具体资产事实"与 @ 展开，不重复图不变量。
package refs

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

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

// Mention 是提示词里一个已解析的 @ 提及。
type Mention struct {
	// Start / End 是命中 token（含 @）在原文中的字节范围。
	Start int
	End   int
	// SlotID 是命中的槽位 id。
	SlotID string
	// Display 是展开后方括号里显示的别名（Label，缺省用槽位 id）。
	Display string
}

// Resolve 把快照里目标节点的 references 槽位与提示词折算成 ref1..N + 展开文本。
// 目标节点不存在或已软删返回 reason=entity_deleted。
func Resolve(snap api.Snapshot, nodeID string) (Result, error) {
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

// ParseMentions 解析 text 里的所有 @ 提及。每个 @ 必须命中某个槽位的别名（Label）或
// 槽位 id（最长匹配优先）；命中不到返回 invalid_command + subcode=mention_unresolved。
// 它是独立的 @ 解析器：write 写提示词字段时调用同一函数做校验，refs 展开也走这里。
func ParseMentions(text string, slots map[string]slot.Slot) ([]Mention, error) {
	if !strings.Contains(text, "@") {
		return nil, nil
	}
	// 候选 token：Label 与槽位 id。最长匹配优先；同长时槽位 id 排序在前保证确定性。
	type candidate struct {
		token   string
		slotID  string
		display string
	}
	cands := make([]candidate, 0, len(slots)*2)
	for id, sl := range slots {
		if sl.Label != "" {
			cands = append(cands, candidate{token: sl.Label, slotID: id, display: sl.Label})
		}
		if id != "" {
			cands = append(cands, candidate{token: id, slotID: id, display: displayLabel(id, sl)})
		}
	}
	sort.Slice(cands, func(i, j int) bool {
		if len(cands[i].token) != len(cands[j].token) {
			return len(cands[i].token) > len(cands[j].token)
		}
		if cands[i].token != cands[j].token {
			return cands[i].token < cands[j].token
		}
		return cands[i].slotID < cands[j].slotID
	})

	mentions := make([]Mention, 0)
	for i := 0; i < len(text); {
		if text[i] != '@' {
			_, size := utf8.DecodeRuneInString(text[i:])
			i += size
			continue
		}
		rest := text[i+1:]
		matched := false
		for _, cand := range cands {
			if cand.token != "" && strings.HasPrefix(rest, cand.token) {
				mentions = append(mentions, Mention{
					Start: i, End: i + 1 + len(cand.token), SlotID: cand.slotID, Display: cand.display,
				})
				i = i + 1 + len(cand.token)
				matched = true
				break
			}
		}
		if !matched {
			return nil, api.NewError(api.ReasonInvalidCommand, "提示词里的 @ 无法解析到本节点的槽位（位置 %d）", i).
				WithSubcode(api.SubcodeMentionUnresolved)
		}
	}
	return mentions, nil
}

// ValidateMentions 校验 text 里每个 @ 都能解析到 slots；write 写提示词字段时调用。
func ValidateMentions(text string, slots map[string]slot.Slot) error {
	_, err := ParseMentions(text, slots)
	return err
}

// SlotsFromRaw 是给 write 核用的薄封装：把 references 字段原值解析成槽位表；
// 缺字段（raw 为空）视为没有槽位。
func SlotsFromRaw(raw json.RawMessage) (map[string]slot.Slot, error) {
	if len(raw) == 0 {
		return map[string]slot.Slot{}, nil
	}
	return slot.ParseSlots(raw)
}

// ---- 快照索引与解析 ----

type snapshotIndex struct {
	nodes  map[string]api.NodeRecord
	fields map[string]map[string]api.FieldRecord // nodeID -> path -> field
}

func newSnapshotIndex(snap api.Snapshot) *snapshotIndex {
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

// expandPrompt 展开目标节点的提示词字段（声明 Mentions 的字段）：校验收敛 @ 并替换为 [别名]。
func (idx *snapshotIndex) expandPrompt(target api.NodeRecord, slots map[string]slot.Slot, slotIndex map[string]int) (string, []submission.Part, error) {
	fields, ok := node.Fields(target.Type)
	if !ok {
		return "", nil, api.NewError(api.ReasonInvalidCommand, "未知节点类型 %q", target.Type)
	}
	var rawText string
	for _, f := range fields {
		if !f.Mentions {
			continue
		}
		row, ok := idx.field(target.ID, f.Path)
		if !ok {
			continue
		}
		var text string
		if err := json.Unmarshal(row.Value, &text); err != nil {
			return "", nil, api.NewError(api.ReasonInvalidCommand, "字段 %q 不是字符串", f.Key).
				WithSubcode(api.SubcodeMentionUnresolved).Wrap(err)
		}
		rawText = text
		break // 每类型只有一个提示词字段；多字段 Mentions 在声明 Check 里会作为契约问题暴露
	}
	mentions, err := ParseMentions(rawText, slots)
	if err != nil {
		return "", nil, err
	}
	if len(mentions) == 0 {
		if rawText == "" {
			return "", nil, nil
		}
		return rawText, []submission.Part{{Kind: submission.PartText, Text: rawText}}, nil
	}
	var b strings.Builder
	parts := make([]submission.Part, 0, len(mentions)*2+1)
	cursor := 0
	for _, m := range mentions {
		if m.Start > cursor {
			seg := rawText[cursor:m.Start]
			b.WriteString(seg)
			parts = append(parts, submission.Part{Kind: submission.PartText, Text: seg})
		}
		refIndex, ok := slotIndex[m.SlotID]
		if !ok {
			return "", nil, api.NewError(api.ReasonConflict, "槽位 %q 没有折算成引用", m.SlotID).
				WithSubcode(api.SubcodeInvalidReference)
		}
		b.WriteString("[" + m.Display + "]")
		parts = append(parts, submission.Part{Kind: submission.PartRef, RefIndex: refIndex})
		cursor = m.End
	}
	if cursor < len(rawText) {
		seg := rawText[cursor:]
		b.WriteString(seg)
		parts = append(parts, submission.Part{Kind: submission.PartText, Text: seg})
	}
	return b.String(), parts, nil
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
