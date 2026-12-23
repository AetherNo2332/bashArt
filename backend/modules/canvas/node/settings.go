// axis: canvas.node.settings | root: UnsupportedSetting

// 设定字段的默认值解析与切模型归一规则（08 §3.2 / §3.3 / §4.2）。
//
// 两个函数都是纯函数：无 IO、无状态、无 context 依赖；输入字段值与能力，
// 输出待写字段与回执 note。写核在 settings.model 变更时编排它们，
// 本包不认识端口，也不 import 任何能力包或 canvas 兄弟包。
package node

import "sort"

// A 类设定键与旁路开关的扁平 key。A 类键才参与 Defaults / ReconcileSettings；
// B 类键（sizeSource / count / seed / prompt / 几何 / 运行态 / 绑定 slots 等）
// 一律不进这两个函数的输出（见 debt-rulings-2026-12-21 §3.1）。
const (
	KeyRatio      = "ratio"
	KeySize       = "size"
	KeyDuration   = "duration"
	KeyResolution = "resolution"
	KeyQuality    = "quality"
	KeyVoice      = "voice"
	KeyMaxOutputs = "maxOutputs"

	// KeySizeSource 是 B 类旁路开关：值为 reference 时跳过尺寸键的归一。
	// 它本身不是能力维度，不进 CapabilitySettingKeys，也不进 writes / notes。
	KeySizeSource = "sizeSource"
)

// sizeSourceReference 是跳过尺寸归一的唯一取值（08 §3.2 最后一行）。
const sizeSourceReference = "reference"

// 保留值：让模型决定，画布不把它改成具体值（08 §3.2 第二行）。
const (
	autoValue = "auto"
	anyValue  = "any"
)

// Note 是旧版能力归一产生的回执说明（保留给纯函数历史口径；写核在
// 2026-12-21 之后改为严格校验：不支持的值直接 unsupported_value，不再静默回退）。
// 不从 api 的 reason 枚举 import，避免把 wire reason 下沉进 node。
type Note struct {
	// Reason 是机器可读原因：NoteReasonCapabilityReconcile / NoteReasonMissingRequired。
	Reason string
	// Field 是被处理的 A 类扁平键。
	Field string
	// From 是归一前的值。
	From string
	// To 是归一后的值（missing_required 时为空）。
	To string
}

// note reason 的取值。写核把它们直接喂进回执 changes[] / notes[]。
const (
	// NoteReasonCapabilityReconcile 表示一次"不支持 → 默认值"的回退。
	NoteReasonCapabilityReconcile = "capability_reconcile"
	// NoteReasonMissingRequired 表示无默认且 Required → 清空。
	NoteReasonMissingRequired = "missing_required"
)

// capabilitySettingKeys 返回 A 类设定键集合（每次返回新切片，调用方改它不影响本包）。
// 这是集合的唯一真源：isCapabilitySettingKey 也从它派生，不在别处散落 key 清单。
func capabilitySettingKeys() []string {
	return []string{
		KeyRatio,
		KeySize,
		KeyDuration,
		KeyResolution,
		KeyQuality,
		KeyVoice,
		KeyMaxOutputs,
		KeyReferences,
	}
}

// isCapabilitySettingKey 报告 k 是否属于 A 类设定键。
func isCapabilitySettingKey(k string) bool {
	for _, key := range capabilitySettingKeys() {
		if k == key {
			return true
		}
	}
	return false
}

// isDimensionKey 报告 k 是否是"尺寸"键：sizeSource=reference 时跳过它们。
func isDimensionKey(k string) bool {
	return k == KeySize || k == KeyRatio
}

// defaults 按 08 §3.3 的唯一顺序解析每个 A 类设定键的默认值：
//
//	cap.Options[k].Default → field.Default → ""
//
// 只对 fields 中声明的 A 类键产出条目；未声明的键、model（触发键）、
// 以及 count / seed / sizeSource 等 B 类键都不进结果。
func defaults(fields []Field, cap Capability) map[string]string {
	out := make(map[string]string)
	for _, f := range fields {
		if !isCapabilitySettingKey(f.Key) {
			continue
		}
		def := f.Default
		if oc, ok := cap.Options[f.Key]; ok && oc.Default != "" {
			def = oc.Default
		}
		out[f.Key] = def
	}
	return out
}

// UnsupportedSetting 是一个不在当前模型能力支持集内的 A 类设定值。
// 写核据此返回 unsupported_value（整条命令拒绝，不静默回退或覆盖）。
type UnsupportedSetting struct {
	Field string
	Value string
}

// unsupportedSettings 按当前模型能力检查 A 类设定值：空 / auto / any 哨兵保留，
// 能力未声明该维度或 Values 为空表示不限，其余必须在 Values 内。
// sizeSource=reference 时尺寸键（size / ratio）跳过——尺寸由参考图规则决定。
func unsupportedSettings(current map[string]string, cap Capability) []UnsupportedSetting {
	if len(current) == 0 {
		return nil
	}
	skipDimensions := current[KeySizeSource] == sizeSourceReference
	keys := make([]string, 0, len(current))
	for k := range current {
		if isCapabilitySettingKey(k) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var out []UnsupportedSetting
	for _, k := range keys {
		v := current[k]
		if v == "" || v == autoValue || v == anyValue {
			continue
		}
		if skipDimensions && isDimensionKey(k) {
			continue
		}
		oc, has := cap.Options[k]
		if !has || len(oc.Values) == 0 {
			continue
		}
		supported := false
		for _, sv := range oc.Values {
			if v == sv {
				supported = true
				break
			}
		}
		if !supported {
			out = append(out, UnsupportedSetting{Field: k, Value: v})
		}
	}
	return out
}

// reconcileSettings 按 08 §3.2 判定表做切模型归一。
//
// current 是"当前字段值 + 本命令显式写入值"的合成快照；explicit 标出本请求
// 显式给出的 A 类键。fields 提供节点静态默认与 Required。
//
// 返回值：
//   - writes 只含**实际发生归一**的 A 类键（不支持 → 默认值，或无默认且
//     Required → 清空）。保留、显式值、auto/any、sizeSource=reference
//     跳过的尺寸键都不进 writes；写核按 notes 同事务应用即可。
//   - notes 与 writes 一一对应，供回执标注 reason。
//
// 判定顺序（每个 current 中声明过的 A 类键 k，v = current[k]）：
//  1. explicit[k] 为真 → 以显式值为准，只做支持校验（写核静态校验承担），不回退；
//  2. v 为 "" / auto / any → 保留；
//  3. sizeSource=reference 且 k 是 size/ratio → 跳过；
//  4. cap.Options[k] 不存在或 Values 为空 → 不限 → 原样保留（字节不变）；
//  5. v ∈ Values → 原样保留（字节不变）；
//  6. v ∉ Values → 替换为 default(k,M2)（§3.3 同序）；无默认且 Required → 清空并记 missing_required。
//
// 幂等：同一输入必产同一输出；键按字典序处理，notes 顺序稳定，不依赖时钟。
func reconcileSettings(fields []Field, current map[string]string, cap Capability, explicit map[string]bool) (writes map[string]string, notes []Note) {
	writes = make(map[string]string)
	if len(current) == 0 {
		return writes, nil
	}

	declared := make(map[string]Field, len(fields))
	for _, f := range fields {
		declared[f.Key] = f
	}

	keys := make([]string, 0, len(current))
	for k := range current {
		if isCapabilitySettingKey(k) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)

	skipDimensions := current[KeySizeSource] == sizeSourceReference
	for _, k := range keys {
		v := current[k]

		// 1. 显式值优先：不回退、不记 note。支持与否由写核静态校验（§3.4）判定。
		if explicit[k] {
			continue
		}
		// 2. "让模型决定"的哨兵值：原样保留。
		if v == "" || v == autoValue || v == anyValue {
			continue
		}
		// 3. 参考图驱动尺寸：尺寸由参考图规则重算，本规则跳过。
		if skipDimensions && isDimensionKey(k) {
			continue
		}

		oc, has := cap.Options[k]
		// 4. 能力未知 / Values 空 = 不限：全部保留。
		if !has || len(oc.Values) == 0 {
			continue
		}
		// 5. 支持 → 原样保留（字节不变）。
		supported := false
		for _, sv := range oc.Values {
			if v == sv {
				supported = true
				break
			}
		}
		if supported {
			continue
		}

		// 6. 不支持 → 回退默认（能力默认 → 节点静态默认 → ""）。
		def := oc.Default
		if def == "" {
			if f, ok := declared[k]; ok {
				def = f.Default
			}
		}
		if def == "" {
			if f, ok := declared[k]; ok && f.Required {
				writes[k] = ""
				notes = append(notes, Note{Reason: NoteReasonMissingRequired, Field: k, From: v, To: ""})
				continue
			}
		}
		writes[k] = def
		notes = append(notes, Note{Reason: NoteReasonCapabilityReconcile, Field: k, From: v, To: def})
	}
	return writes, notes
}
