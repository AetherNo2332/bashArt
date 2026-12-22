// 本文件拥有**节点类型登记轴**：有哪些节点类型，每个类型登记了什么。
//
// 三张类型级登记表都在本文件：
//   - declarations：类型 → 字段表（字段存在性的唯一真源）；
//   - containerTypes：谁能承担归属（scopeId 的目标必须是容器）；
//   - offers：谁作为引用源能提供什么槽位 Kind。
//
// 查找函数（按类型查字段、按 key/path 查字段、归属存储路径、容器资格、
// 可引用槽位、生成能力）都从这三张表派生，不在别处再写一份清单。
//
// 字段本身的形状与取值规则归 field.go；这张登记表整体是否自洽归 declarationguard.go。
package node

import "sort"

// declarations 是字段声明的唯一真源。新增节点类型 = 在这里加一张表，
// 写校验、读视图、工具 schema、前端类型与默认值解析同时生效。
// D-CANVAS-08 convert 本轮未声明；见 docs/build/canvas-node-types-batch-2026-12-15.md §10
var declarations = map[string][]Field{
	// text：正文与草稿。无设定域、无运行域字段。
	"text": append(
		[]Field{contentField("content", "content.text", KindString, "")},
		structuralNonContainer()...,
	),
	// draw：笔迹（笔画 JSON 字符串，形状由前端定义；面板不作文本编辑）。
	"draw": append(
		[]Field{
			contentOpaqueField("drawing", "content.drawing", KindString, ""),
			referencesField([]string{SlotKindMediaImage}, []string{"node", "literal"}, nil, 1),
		},
		structuralNonContainer()...,
	),
	// markdown 不是独立节点类型（用户 2026-12-15 裁决）：Markdown 源码存 `text.content`，
	// 见 docs/build/canvas-node-chrome-parity-2026-12-15.md §1。
	// frame：背板容器。自身不带 scopeId，无设定域、无运行域。
	"frame": append(
		[]Field{contentLineField("title", "content.title", KindString, "")},
		structuralContainer()...,
	),
	// submap：子画布容器。无内容域（结构字段已满足表非空），无设定域、无运行域。
	"submap": structuralContainer(),
	// image：图片节点。生成提交本批未接，只落字段与空态。
	"image": append(
		[]Field{
			promptField(),
			countField(),
			modelSetting(),
			ratioSetting("1:1"),
			capabilitySetting(KeyResolution, ControlSelect),
			capabilitySetting(KeyQuality, ControlSelect),
			settingField("size", "settings.size", KindString, ""),
			settingField("seed", "settings.seed", KindNumber, ""),
			// sizeSource 是 B 类画布标记：参考图驱动尺寸的旁路开关，不进 capability Options。
			enumSetting(KeySizeSource, "settings.sizeSource", []string{"default", "manual", "reference"}, "default"),
			referencesField([]string{SlotKindCharacter, SlotKindMediaImage, SlotKindText}, []string{"node", "literal"}, nil, 0),
		},
		append(structuralNonContainer(), runtimeFields()...)...,
	),
	// video：视频节点。
	"video": append(
		[]Field{
			promptField(),
			countField(),
			modelSetting(),
			ratioSetting("1:1"),
			capabilitySetting(KeyResolution, ControlSelect),
			capabilitySetting(KeyQuality, ControlSelect),
			settingField("seed", "settings.seed", KindNumber, ""),
			settingField("duration", "settings.duration", KindNumber, ""),
			settingField("size", "settings.size", KindString, ""),
			// sizeSource 是 B 类画布标记：参考图驱动尺寸的旁路开关，不进 capability Options。
			enumSetting(KeySizeSource, "settings.sizeSource", []string{"default", "manual", "reference"}, "default"),
			referencesField(
				[]string{SlotKindCharacter, SlotKindMediaImage, SlotKindMediaVideo, SlotKindMediaAudio, SlotKindText},
				[]string{"node", "literal"},
				[]string{"", "first_frame", "last_frame", "start_frame", "style"},
				0,
			),
		},
		append(structuralNonContainer(), runtimeFields()...)...,
	),
	// audio：音频节点。无 ratio / size（不适用）。
	"audio": append(
		[]Field{
			promptField(),
			countField(),
			modelSetting(),
			capabilitySetting(KeyVoice, ControlSelect),
			settingField("seed", "settings.seed", KindNumber, ""),
			settingField("duration", "settings.duration", KindNumber, ""),
			referencesField([]string{SlotKindCharacter, SlotKindText}, []string{"node", "literal"}, nil, 1),
		},
		append(structuralNonContainer(), runtimeFields()...)...,
	),
}

// containerTypes 是可承担归属的容器类型：一个节点的 scopeId 只能指向 frame 或 submap，
// 且容器自身不带 scopeId（canvas2/02 §4 硬规则，一次写死，不随后续批次改口径）。
//
// 容器类型的字段声明随各自批次补齐；本集合回答的是"哪种类型能当归属容器"，
// 与"该类型当前可被创建"是两件事——未声明字段的类型仍不能出现在 Creates 里。
var containerTypes = map[string]struct{}{
	"frame":  {},
	"submap": {},
}

// isContainerType 报告某类型是否是归属容器（frame / submap）。
func isContainerType(nodeType string) bool {
	_, ok := containerTypes[nodeType]
	return ok
}

// offers 是节点类型 → 它作为引用源能提供的槽位 Kind；未列出 = 不能被引用。
// frame / submap 只做结构化整理，禁止作为输入/输出，不列；convert 本轮未声明字段，不列。
var offers = map[string]string{
	"text":  SlotKindText,
	"draw":  SlotKindMediaImage,
	"image": SlotKindMediaImage,
	"video": SlotKindMediaVideo,
	"audio": SlotKindMediaAudio,
}

// offeredSlotKind 返回某类型作为引用源能提供的槽位 Kind；第二个返回值表示是否登记。
func offeredSlotKind(nodeType string) (string, bool) {
	k, ok := offers[nodeType]
	return k, ok
}

// nodeCapabilityOf 返回节点类型对应的生成能力（image / video / audio），从 offers
// 声明派生（media.image → image）；非媒体生成类型返回 false。
func nodeCapabilityOf(nodeType string) (string, bool) {
	offered, ok := offers[nodeType]
	if !ok {
		return "", false
	}
	switch {
	case offered == SlotKindMediaImage:
		return "image", true
	case offered == SlotKindMediaVideo:
		return "video", true
	case offered == SlotKindMediaAudio:
		return "audio", true
	}
	return "", false
}

// declaredFields 返回某节点类型的字段声明表。返回的切片只读，调用方不得修改。
// 第二个返回值表示该类型是否已声明。
func declaredFields(nodeType string) ([]Field, bool) {
	fs, ok := declarations[nodeType]
	return fs, ok
}

// declaredTypes 返回已声明的节点类型（字典序）。
func declaredTypes() []string {
	out := make([]string, 0, len(declarations))
	for t := range declarations {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

// declaredFieldOf 按扁平 key 查某节点类型的字段声明。
func declaredFieldOf(nodeType, key string) (Field, bool) {
	for _, f := range declarations[nodeType] {
		if f.Key == key {
			return f, true
		}
	}
	return Field{}, false
}

// declaredFieldByPath 按存储路径反查字段声明（读面装配用：字段行 → 扁平 key）。
func declaredFieldByPath(nodeType, path string) (Field, bool) {
	for _, f := range declarations[nodeType] {
		if f.Path == path {
			return f, true
		}
	}
	return Field{}, false
}

// declaredScopePath 返回归属字段的存储路径。它从声明表派生，不在别处再写一份字面量。
func declaredScopePath() string {
	var path string
	for _, fs := range declarations {
		for _, f := range fs {
			if f.Key == KeyScopeID {
				return f.Path
			}
		}
	}
	return path
}
