package node

import (
	"strings"
	"testing"
)

// 本文件测**参考/关联约束轴**：RefSpec 的形状、词表边界、角色排序与约束自洽。
// 被测规则实现在 reference.go。

func TestReferencesRefDeclared(t *testing.T) {
	for _, typ := range []string{"draw", "image", "video", "audio"} {
		f, ok := FieldOf(typ, "references")
		if !ok {
			t.Errorf("%s 缺 references 字段", typ)
			continue
		}
		if f.Ref == nil || f.Ref.Kind != RefSlot {
			t.Errorf("%s references 未声明 RefSlot", typ)
		}
	}
	// text 无槽位字段。
	if _, ok := FieldOf("text", "references"); ok {
		t.Error("text 不得声明 references 槽位")
	}
	// scopeId 是 RefScope 且 ContainerTarget。
	scope, ok := FieldOf("text", KeyScopeID)
	if !ok || scope.Ref == nil || scope.Ref.Kind != RefScope || !scope.Ref.ContainerTarget {
		t.Errorf("scopeId 未声明 RefScope/ContainerTarget: %+v", scope.Ref)
	}
}

// TestRefSpecShape 固定两条参考字段的约束形状：槽位字段是 json + 可接受 Kind，
// 归属字段是 string + 必须指向容器。约束形状变了，写核的求值前提就变了。
func TestRefSpecShape(t *testing.T) {
	slot, ok := FieldOf("image", KeyReferences)
	if !ok {
		t.Fatal("image 缺 references 字段")
	}
	if slot.Kind != KindJSON {
		t.Errorf("references kind = %q，期望 json", slot.Kind)
	}
	if slot.Ref.Kind != RefSlot || slot.Ref.ContainerTarget {
		t.Errorf("references ref = %+v，期望 RefSlot 且不带 ContainerTarget", slot.Ref)
	}
	if slot.Ref.Max < 0 {
		t.Errorf("references Max = %d，不得为负", slot.Ref.Max)
	}
	for _, accept := range slot.Ref.Accept {
		if !isSlotKind(accept) {
			t.Errorf("references Accept 含未登记槽位 Kind %q", accept)
		}
	}
	for _, src := range slot.Ref.Sources {
		if _, ok := sourceTypes[src]; !ok {
			t.Errorf("references Sources 含未登记来源 %q", src)
		}
	}
	for _, role := range slot.Ref.Roles {
		if _, ok := roleValues[role]; !ok {
			t.Errorf("references Roles 含未登记角色 %q", role)
		}
	}

	scope, ok := FieldOf("image", KeyScopeID)
	if !ok {
		t.Fatal("image 缺 scopeId 字段")
	}
	if scope.Kind != KindString {
		t.Errorf("scopeId kind = %q，期望 string", scope.Kind)
	}
	if scope.Ref.Kind != RefScope || !scope.Ref.ContainerTarget {
		t.Errorf("scopeId ref = %+v，期望 RefScope + ContainerTarget", scope.Ref)
	}
}

// TestSlotKindVocabulary 固定槽位 Kind 词表：已声明的五类逐项合法，
// 词表外的取值一律非法（含已禁止实现的 scope 槽位）。
//
// 词表是全域唯一真源（解析侧 slot 按同一份取值判定），所以这里按符号引用
// 常量，不复写取值——复写就变成第二份词表。
func TestSlotKindVocabulary(t *testing.T) {
	for _, kind := range []string{
		SlotKindMediaImage,
		SlotKindMediaVideo,
		SlotKindMediaAudio,
		SlotKindCharacter,
		SlotKindText,
	} {
		if !isSlotKind(kind) {
			t.Errorf("已声明的槽位 Kind %q 被判非法", kind)
		}
	}
	for _, kind := range []string{"", "blob", "scope", "media"} {
		if isSlotKind(kind) {
			t.Errorf("未登记的槽位 Kind %q 被判合法", kind)
		}
	}
}

// TestRoleRank 固定角色的声明排序秩：refs 全序的第一键（小在前）。
// 未登记角色与空串都是 0（按 label 等后续键决胜）。
func TestRoleRank(t *testing.T) {
	want := map[string]int{
		"":            0,
		"style":       40,
		"first_frame": 10,
		"last_frame":  20,
		"start_frame": 30,
	}
	for role, rank := range want {
		if got := RoleRank(role); got != rank {
			t.Errorf("RoleRank(%q) = %d，期望 %d", role, got, rank)
		}
	}
	// 未登记角色排 0。
	if got := RoleRank("not_registered"); got != 0 {
		t.Errorf("RoleRank(未登记) = %d，期望 0", got)
	}
	// 秩必须互不相同（否则全序退化成不稳定排序）。
	seen := map[int]string{}
	for role := range want {
		rank := RoleRank(role)
		if other, dup := seen[rank]; dup {
			t.Errorf("角色 %q 与 %q 的排序秩相同（%d）", role, other, rank)
		}
		seen[rank] = role
	}
}

// TestCheckRefRejectsInvalidSpec 固定参考约束的自洽规则：
// 词表外的 Kind / 来源 / 角色、负上限、Kind 与 ContainerTarget 的搭配都要被拒。
func TestCheckRefRejectsInvalidSpec(t *testing.T) {
	base := Field{Key: "references", Path: "slots", Domain: DomainContent, Kind: KindJSON, Control: ControlNone}
	cases := []struct {
		name string
		kind Kind
		ref  *RefSpec
		want string
	}{
		{"负上限", KindJSON, &RefSpec{Kind: RefSlot, Max: -1}, "Ref.Max 不能为负数"},
		{"RefSlot 字段不是 json", KindString, &RefSpec{Kind: RefSlot}, "RefSlot 字段 Kind 必须是 json"},
		{"ContainerTarget 配 RefSlot", KindJSON, &RefSpec{Kind: RefSlot, ContainerTarget: true}, "ContainerTarget 只能配 RefScope"},
		{"非法 Accept Kind", KindJSON, &RefSpec{Kind: RefSlot, Accept: []string{"blob"}}, "含非法槽位 Kind"},
		{"非法来源", KindJSON, &RefSpec{Kind: RefSlot, Sources: []string{"http"}}, "含非法来源类型"},
		{"非法角色", KindJSON, &RefSpec{Kind: RefSlot, Roles: []string{"bad_role"}}, "含非法角色"},
		{"RefScope 缺 ContainerTarget", KindJSON, &RefSpec{Kind: RefScope}, "RefScope 必须配 ContainerTarget"},
		{"非法 RefKind", KindJSON, &RefSpec{Kind: "bogus"}, "非法 RefKind"},
	}
	for _, c := range cases {
		f := base
		f.Kind = c.kind
		f.Ref = c.ref
		err := checkRef("image", f)
		if err == nil {
			t.Fatalf("%s: 期望被拒，实际通过", c.name)
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%s: 错误 %q 未包含 %q", c.name, err.Error(), c.want)
		}
	}

	// 主路径：合法约束通过；无约束的普通字段直接跳过。
	ok := base
	ok.Ref = &RefSpec{Kind: RefSlot, Accept: []string{"media.image"}, Sources: []string{"node"}, Roles: []string{"style"}, Max: 1}
	if err := checkRef("image", ok); err != nil {
		t.Fatalf("合法参考约束被拒: %v", err)
	}
	if err := checkRef("image", base); err != nil {
		t.Fatalf("无参考约束的字段被拒: %v", err)
	}
}
