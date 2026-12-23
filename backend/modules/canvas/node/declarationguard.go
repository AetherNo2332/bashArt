// axis: canvas.node.declaration-guard | root: none

// 守卫入口是 Check：装配期（module.New）与架构守卫测试都调用它，
// 任何一条不成立即拒绝启动。检查分两层：
//   - checkTable：一张字段表内部的自洽（key/path 唯一、域与形状合法、
//     控件与形状相容、外部候选不重复声明、读写面非空且合法、运行域只由 program 写、
//     结构字段默认不进 agent 面、参考约束自洽）；
//   - checkAll：整张表的交叉规则（容器类型必须有表且不得声明 scopeId、
//     非容器类型必须声明 scopeId、scopeId 存储路径唯一、offers 登记的类型必须有表）。
//
// 这条轴只回答"表本身合不合法"；单条字段的取值合法性归 field.go（Field.Validate）。
package node

import (
	"fmt"

	"bashart/backend/modules/canvas/api"
)

// checkDeclarations 校验声明表自身的完整性。它是声明驱动的守卫入口：
// 装配期（module.New）与架构守卫测试都调用它，任何一条不成立即拒绝启动。
func checkDeclarations() error {
	return checkAll(declarations)
}

// checkAll 校验一张完整的声明表（类型 → 字段表）。抽出来是为了让测试能直接喂
// 合成声明，验证"违反容器登记与字段表绑定规则必须被拒"。
//
// 交叉校验把"容器登记"和"字段表"绑死：
//  1. containerTypes 里的每个类型都必须有字段表；
//  2. 容器类型的表不得声明 scopeId；
//  3. 非容器类型的表必须声明 scopeId。
//
// isContainerType 仍以 containerTypes 为权威：不改成"没 scopeId 就是容器"，
// 否则将来任何无归属字段的新类型会被静默当成容器。
func checkAll(decls map[string][]Field) error {
	scopePaths := map[string]struct{}{}
	for nodeType, fs := range decls {
		scopePath, err := checkTable(nodeType, fs)
		if err != nil {
			return err
		}
		if scopePath != "" {
			scopePaths[scopePath] = struct{}{}
		}
	}
	// 归属字段在所有类型上必须是同一个存储路径：级联删除按它找子节点，多于一个就是两份真相。
	if len(scopePaths) > 1 {
		return fmt.Errorf("node: scopeId 的存储路径不唯一 %v", scopePaths)
	}
	for typ := range containerTypes {
		fs, ok := decls[typ]
		if !ok {
			return fmt.Errorf("node: 容器类型 %q 未登记字段表", typ)
		}
		for _, f := range fs {
			if f.Key == KeyScopeID {
				return fmt.Errorf("node/%s: 容器类型不得声明 scopeId", typ)
			}
		}
	}
	for typ, fs := range decls {
		if isContainerType(typ) {
			continue
		}
		hasScope := false
		for _, f := range fs {
			if f.Key == KeyScopeID {
				hasScope = true
				break
			}
		}
		if !hasScope {
			return fmt.Errorf("node/%s: 非容器类型必须声明 scopeId", typ)
		}
	}
	for typ, kind := range offers {
		if _, ok := decls[typ]; !ok {
			return fmt.Errorf("node: offers 登记的类型 %q 未登记字段表", typ)
		}
		if !isSlotKind(kind) {
			return fmt.Errorf("node: offers/%s 含非法槽位 Kind %q", typ, kind)
		}
	}
	// 承载生成提交的类型（声明了模型选择字段）必须在 offers 登记媒体槽位 Kind：
	// 生成能力名（image / video / audio）据此派生（见 declarations.go）。
	// 声明了模型字段却提供不了媒体能力的类型，在装配期就拒绝启动，
	// 不留到提交期才发现「这个 kind 到底能不能生成」（DEBT-CANVAS-AX-04）。
	for typ, fs := range decls {
		if !declaresModelSelection(fs) {
			continue
		}
		kind, ok := offers[typ]
		if !ok {
			return fmt.Errorf("node/%s: 承载生成提交的类型必须在 offers 登记媒体槽位 Kind", typ)
		}
		switch kind {
		case SlotKindMediaImage, SlotKindMediaVideo, SlotKindMediaAudio:
		default:
			return fmt.Errorf("node/%s: 承载生成提交的类型只能提供媒体槽位 Kind，实际 %q", typ, kind)
		}
	}
	return nil
}

// checkTable 校验一张字段表的完整性，返回该表里 scopeId 的存储路径（没有则空）。
// 抽出来是为了让测试能直接喂合成表，验证"违反声明规则必须被拒"。
func checkTable(nodeType string, fs []Field) (scopePath string, err error) {
	if nodeType == "" {
		return "", fmt.Errorf("node: 空的节点类型名")
	}
	if len(fs) == 0 {
		return "", fmt.Errorf("node/%s: 字段表不能为空", nodeType)
	}
	keys := map[string]struct{}{}
	paths := map[string]struct{}{}
	for _, f := range fs {
		if f.Key == "" || f.Path == "" {
			return "", fmt.Errorf("node/%s: 字段 key 与 path 都必须非空（key=%q path=%q）", nodeType, f.Key, f.Path)
		}
		if _, dup := keys[f.Key]; dup {
			return "", fmt.Errorf("node/%s: 字段 key %q 重复", nodeType, f.Key)
		}
		keys[f.Key] = struct{}{}
		if _, dup := paths[f.Path]; dup {
			return "", fmt.Errorf("node/%s: 存储路径 %q 被两个字段占用", nodeType, f.Path)
		}
		paths[f.Path] = struct{}{}
		if !f.Domain.Valid() {
			return "", fmt.Errorf("node/%s/%s: 非法 domain %q", nodeType, f.Key, f.Domain)
		}
		if !f.Kind.Valid() {
			return "", fmt.Errorf("node/%s/%s: 非法 kind %q", nodeType, f.Key, f.Kind)
		}
		// 控件是声明的一部分：缺失、拼错、与值形状错配都在装配期拒绝启动。
		if !f.Control.Valid() {
			return "", fmt.Errorf("node/%s/%s: 非法或缺失 control %q", nodeType, f.Key, f.Control)
		}
		if !f.OptionsFrom.Valid() {
			return "", fmt.Errorf("node/%s/%s: 非法 optionsFrom %q", nodeType, f.Key, f.OptionsFrom)
		}
		compatible := f.Control.compatibleWith(f.Kind)
		if !compatible && f.OptionsFrom != OptionsSourceStatic && f.Kind == KindString {
			// 外部候选只能落在 select / ratio 上：控件形状仍由 Control 声明。
			compatible = f.Control == ControlSelect || f.Control == ControlRatio
		}
		if !compatible {
			return "", fmt.Errorf("node/%s/%s: control %q 不能编辑 kind %q 的值", nodeType, f.Key, f.Control, f.Kind)
		}
		if f.OptionsFrom != OptionsSourceStatic {
			if f.Kind != KindString {
				return "", fmt.Errorf("node/%s/%s: optionsFrom=%q 只配 kind=string（候选由外部按 key 下发）", nodeType, f.Key, f.OptionsFrom)
			}
			if len(f.Values) > 0 {
				return "", fmt.Errorf("node/%s/%s: 外部候选字段不得再声明静态 values（第二份候选清单）", nodeType, f.Key)
			}
			if f.OptionsFrom == OptionsSourceModelCatalog && f.Control != ControlSelect {
				return "", fmt.Errorf("node/%s/%s: optionsFrom=modelCatalog 只能配 select 控件", nodeType, f.Key)
			}
		}
		if f.Kind == KindEnum {
			if len(f.Values) == 0 {
				return "", fmt.Errorf("node/%s/%s: enum 字段必须有静态枚举", nodeType, f.Key)
			}
		} else if len(f.Values) > 0 {
			return "", fmt.Errorf("node/%s/%s: 只有 enum 字段可以声明枚举值", nodeType, f.Key)
		}
		if err := checkSurfaces(nodeType, f); err != nil {
			return "", err
		}
		if f.Domain == DomainRuntime {
			// 运行域只由回写写：出现 user / agent 即声明错误。
			if len(f.Writers) != 1 || f.Writers[0] != api.SurfaceProgram {
				return "", fmt.Errorf("node/%s/%s: 运行域字段的 Writers 只能含 program，实际 %v", nodeType, f.Key, f.Writers)
			}
		}
		if f.Domain == DomainStructural {
			// 结构字段默认不进 agent 面：要进就显式改声明（本检查保证没人偷偷放宽）。
			if !sameSurfaces(f.Readers, []api.Surface{api.SurfaceUser}) {
				return "", fmt.Errorf("node/%s/%s: 结构字段默认 Readers 必须是 [user]，实际 %v", nodeType, f.Key, f.Readers)
			}
			if !sameSurfaces(f.Writers, []api.Surface{api.SurfaceUser, api.SurfaceProgram}) {
				return "", fmt.Errorf("node/%s/%s: 结构字段默认 Writers 必须是 [user program]，实际 %v", nodeType, f.Key, f.Writers)
			}
		}
		if err := checkRef(nodeType, f); err != nil {
			return "", err
		}
		if f.Key == KeyScopeID {
			scopePath = f.Path
		}
	}
	return scopePath, nil
}

func checkSurfaces(nodeType string, f Field) error {
	if len(f.Readers) == 0 {
		return fmt.Errorf("node/%s/%s: Readers 不能为空", nodeType, f.Key)
	}
	for _, s := range f.Readers {
		if s != api.SurfaceUser && s != api.SurfaceAgent {
			return fmt.Errorf("node/%s/%s: Readers 只允许 user / agent，收到 %q", nodeType, f.Key, s)
		}
	}
	if len(f.Writers) == 0 {
		return fmt.Errorf("node/%s/%s: Writers 不能为空", nodeType, f.Key)
	}
	for _, s := range f.Writers {
		if !s.Valid() {
			return fmt.Errorf("node/%s/%s: Writers 含非法面 %q", nodeType, f.Key, s)
		}
	}
	return nil
}

func sameSurfaces(got, want []api.Surface) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}
