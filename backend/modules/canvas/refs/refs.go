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
//
// **本包只有一条能力轴：引用归一**——三个入口（连线 / @ 别名 / 资产绑定）折算成
// ref1..N + 展开后的提示词正文。@ 解析**不是**与它并列的第二条轴，而是这条轴的
// 一个子集：@ 别名就是槽位别名，命中区间只是归一链路上的一步；它的失败语义复用
// 归一（invalid_command + mention_unresolved），不另开子码族、不自带声明真源。
//
// 本文件是本子包的**导出面**：对外的包级函数都在这里，实现按能力轴分文件持有。
// 每个文件只回答"我拥有哪一条轴"：
//
//	normalize.go  引用归一轴：Result、快照索引、槽位 → ref1..N 的折算 / 去重 / 全序
//	mention.go    引用归一轴的 @ 解析**子集**（不是第二条轴）：Mention、@ 命中与展开
package refs

import (
	"encoding/json"

	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/slot"
)

// ---- 引用归一（实现见 normalize.go） ----

// Resolve 把快照里目标节点的 references 槽位与提示词折算成 ref1..N + 展开文本。
// 目标节点不存在或已软删返回 reason=entity_deleted。
func Resolve(snap api.Snapshot, nodeID string) (Result, error) { return normalize(snap, nodeID) }

// ---- @ 解析（引用归一轴的子集；实现见 mention.go） ----

// ParseMentions 解析 text 里的所有 @ 提及。每个 @ 必须命中某个槽位的别名（Label）或
// 槽位 id（最长匹配优先）；命中不到返回 invalid_command + subcode=mention_unresolved。
// 它是引用归一轴内的 @ 解析入口：write 写提示词字段时调用同一函数做校验，
// refs 展开也走这里。
func ParseMentions(text string, slots map[string]slot.Slot) ([]Mention, error) {
	return parseMentions(text, slots)
}

// ValidateMentions 校验 text 里每个 @ 都能解析到 slots；write 写提示词字段时调用。
func ValidateMentions(text string, slots map[string]slot.Slot) error {
	return validateMentions(text, slots)
}

// ---- 槽位取值（实现见 normalize.go） ----

// SlotsFromRaw 是给 write 核用的薄封装：把 references 字段原值解析成槽位表；
// 缺字段（raw 为空）视为没有槽位。
func SlotsFromRaw(raw json.RawMessage) (map[string]slot.Slot, error) { return slotsFromRaw(raw) }
