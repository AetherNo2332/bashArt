// 本文件承载**引用归一轴的 @ 解析子集**——**不是**与引用归一并列的第二条能力轴。
//
// @ 别名就是槽位别名：命中区间只是归一链路上的一步（槽位 → ref1..N → 展开正文），
// 失败语义也复用归一（invalid_command + mention_unresolved），不另开子码族；
// 槽位与别名的真源仍在 node 声明 + slot 值模型，本文件不自带声明真源。
//
// 拆文件只为一轴一文件（一个文件只回答"我拥有哪一条轴"）：归一本身在 normalize.go，
// 对外导出面在 refs.go。
package refs

import (
	"encoding/json"
	"sort"
	"strings"
	"unicode/utf8"

	"bashart/backend/foundation/submission"
	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/node"
	"bashart/backend/modules/canvas/slot"
)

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

// parseMentions 解析 text 里的所有 @ 提及。每个 @ 必须命中某个槽位的别名（Label）或
// 槽位 id（最长匹配优先）；命中不到返回 invalid_command + subcode=mention_unresolved。
func parseMentions(text string, slots map[string]slot.Slot) ([]Mention, error) {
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

// validateMentions 校验 text 里每个 @ 都能解析到 slots。
func validateMentions(text string, slots map[string]slot.Slot) error {
	_, err := parseMentions(text, slots)
	return err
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
	mentions, err := parseMentions(rawText, slots)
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
