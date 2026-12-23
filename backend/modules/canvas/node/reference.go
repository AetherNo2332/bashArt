// axis: canvas.node.reference | root: RefSpec

// RefSpec 是这条约束的记录（槽位还是归属关联、接受什么槽位 Kind、
// 允许什么来源类型与角色、上限、是否必须指向容器）；它的判别位 RefKind
// 与其它字段词汇一样是联合里的平行成员，归属 vocabulary.go。
// 本文件同时持有三条取值词表：槽位 Kind（SlotKind* 常量）、来源类型、角色；
// 其中**槽位 Kind 词表是全域唯一真源**——解析侧（slot）按符号引用它，
// 不在别处再写一份枚举（两份互不派生的枚举就是第二份词表）。
// roleRank 是角色的声明排序秩（refs 全序的第一键）。
//
// 约束自身的自洽校验（checkRef）也在本轴：它问的是"这条引用约束本身说不说得通"，
// 与"整张声明表合不合法"（declarationguard.go）是两回事。
package node

import "fmt"

// KeyScopeID 是归属字段的扁平 key。scopeId 的存储路径由声明表给出（见 ScopePath），
// 代码不得另写路径字面量。
const KeyScopeID = "scopeId"

// KeyReferences 是参考/关联槽位字段的扁平暴露 key；存储路径为 slots（见 RefSlot）。
const KeyReferences = "references"

// 槽位 Kind 词表：RefSlot.Accept 的合法取值，也是运行时槽位对象 kind 的合法取值
// （scope 槽位已禁止实现，不开放）。
//
// 这是**全域唯一真源**：声明侧（RefSpec.Accept / offers）与解析侧（slot.ParseSlot）
// 都按符号引用本表，任何一处另写一份枚举就是第二份词表。
const (
	// SlotKindMediaImage 是图片类槽位。
	SlotKindMediaImage = "media.image"
	// SlotKindMediaVideo 是视频类槽位。
	SlotKindMediaVideo = "media.video"
	// SlotKindMediaAudio 是音频类槽位。
	SlotKindMediaAudio = "media.audio"
	// SlotKindCharacter 是角色类槽位。
	SlotKindCharacter = "character"
	// SlotKindText 是文本类槽位（literal 源只允许用于该 Kind）。
	SlotKindText = "text"
)

// isSlotKind 报告 kind 是否是已声明的槽位类别（导出面见 node.go 的 IsSlotKind）。
func isSlotKind(kind string) bool {
	switch kind {
	case SlotKindMediaImage, SlotKindMediaVideo, SlotKindMediaAudio, SlotKindCharacter, SlotKindText:
		return true
	}
	return false
}

// Source.Type 词表（RefSlot.Sources 的合法取值；本轮声明实际只给 node / literal）。
var sourceTypes = map[string]struct{}{
	"node":    {},
	"asset":   {},
	"literal": {},
}

// Role 词表（RefSlot.Roles 的合法取值；空串表示无角色）。
var roleValues = map[string]struct{}{
	"":            {},
	"first_frame": {},
	"last_frame":  {},
	"start_frame": {},
	"style":       {},
}

// RoleRank 是 role 的声明排序秩：refs 的全序第一键（小在前）。表是唯一真源，
// 未登记的角色统一排 0（按 label 等后续键决胜）。
var roleRank = map[string]int{
	"":            0,
	"style":       40,
	"first_frame": 10,
	"last_frame":  20,
	"start_frame": 30,
}

// roleRankOf 返回某角色在 refs 全序里的排序秩。空串与未登记角色都是 0。
func roleRankOf(role string) int {
	return roleRank[role]
}

// RefSpec 是字段上的参考/关联约束；nil 表示普通值字段，求值引擎跳过。
type RefSpec struct {
	// Kind 是参考字段类型：输入槽位或归属关联。
	Kind RefKind
	// Accept 仅 RefSlot：槽位可接受的 Kind（取值见本轴的槽位 Kind 词表）。
	Accept []string
	// Sources 仅 RefSlot：允许的 Source.Type（node / asset / literal）；空 = 不限。
	Sources []string
	// Roles 仅 RefSlot：允许的 Role（"" 表示无角色）；空 = 不限。
	Roles []string
	// Max 仅 RefSlot：槽位数上限；0 = 不限。
	Max int
	// ContainerTarget 仅 RefScope：归属目标必须是 frame / submap 容器。
	ContainerTarget bool
}

// checkRef 校验字段上的参考/关联约束自身自洽（词表、Kind 搭配、字段形状）。
func checkRef(nodeType string, f Field) error {
	ref := f.Ref
	if ref == nil {
		return nil
	}
	if ref.Max < 0 {
		return fmt.Errorf("node/%s/%s: Ref.Max 不能为负数，实际 %d", nodeType, f.Key, ref.Max)
	}
	switch ref.Kind {
	case RefSlot:
		if f.Kind != KindJSON {
			return fmt.Errorf("node/%s/%s: RefSlot 字段 Kind 必须是 json，实际 %q", nodeType, f.Key, f.Kind)
		}
		if ref.ContainerTarget {
			return fmt.Errorf("node/%s/%s: ContainerTarget 只能配 RefScope", nodeType, f.Key)
		}
		for _, kind := range ref.Accept {
			if !isSlotKind(kind) {
				return fmt.Errorf("node/%s/%s: Accept 含非法槽位 Kind %q（scope 槽位已禁止）", nodeType, f.Key, kind)
			}
		}
	case RefScope:
		if !ref.ContainerTarget {
			return fmt.Errorf("node/%s/%s: RefScope 必须配 ContainerTarget", nodeType, f.Key)
		}
	default:
		return fmt.Errorf("node/%s/%s: 非法 RefKind %q", nodeType, f.Key, ref.Kind)
	}
	for _, src := range ref.Sources {
		if _, ok := sourceTypes[src]; !ok {
			return fmt.Errorf("node/%s/%s: Sources 含非法来源类型 %q", nodeType, f.Key, src)
		}
	}
	for _, role := range ref.Roles {
		if _, ok := roleValues[role]; !ok {
			return fmt.Errorf("node/%s/%s: Roles 含非法角色 %q", nodeType, f.Key, role)
		}
	}
	return nil
}
