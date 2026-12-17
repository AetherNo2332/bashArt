// Package node 拥有 canvas 的节点类型与**字段声明表**——字段存在性、形状与操作面归属的唯一声明源。
//
// 下游（写核校验、读视图裁剪、agent 工具 schema、前端类型与候选枚举、默认值解析）
// 全部从这张表派生，任何一层手写字段清单都是第二份真相。
//
// 本包只依赖 api 的契约词汇（Surface）与标准库：纯值 + 纯函数，无 IO、无状态、无端口。
package node

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"

	"bashart/backend/modules/canvas/api"
)

// Domain 是字段所属的域。读视图按它分组摆放，写校验按它判运行态归属。
type Domain string

const (
	// DomainStructural 是结构域：几何、锁定、归属。
	DomainStructural Domain = "structural"
	// DomainContent 是内容域：正文、提示词草稿、计数、笔迹、转换参数。
	DomainContent Domain = "content"
	// DomainSetting 是设定域：生成参数，可反复编辑的持久属性。
	DomainSetting Domain = "setting"
	// DomainRuntime 是运行域：任务回写的结果与状态，只由 program 面写。
	DomainRuntime Domain = "runtime"
)

// Valid 报告域是否是已声明的域。
func (d Domain) Valid() bool {
	switch d {
	case DomainStructural, DomainContent, DomainSetting, DomainRuntime:
		return true
	}
	return false
}

// Kind 是字段值的静态形状。写入期只做静态校验（类型与静态枚举）；
// 模型能力校验属提交期，由 generation 硬判定，不在这里。
type Kind string

const (
	// KindString 是字符串。
	KindString Kind = "string"
	// KindNumber 是数字。
	KindNumber Kind = "number"
	// KindBool 是布尔。
	KindBool Kind = "bool"
	// KindEnum 是取 Values 之一的字符串。
	KindEnum Kind = "enum"
	// KindJSON 是任意合法 JSON 值（数组 / 对象 / 数字 / 字符串 / 布尔）。
	// null 不被接受：删除字段只能走 unset，不做"写 null 等于删除"的隐式语义。
	KindJSON Kind = "json"
)

// Valid 报告 kind 是否是已声明的形状。
func (k Kind) Valid() bool {
	switch k {
	case KindString, KindNumber, KindBool, KindEnum, KindJSON:
		return true
	}
	return false
}

// Control 是字段在设置面板里的**编辑控件形状**，与 Kind（值形状）并列、同属声明。
//
// 为什么进声明：面板"长什么样、用什么控件编辑"若由前端按 key 字面量判断，
// 就是第二份字段清单（新增字段要改两处，改漏一处静默退化成文本框）。
// 声明驱动后，后端加字段 = 面板自动出现对应控件；前端只按 control 分派。
type Control string

const (
	// ControlText 是单行文本输入。
	ControlText Control = "text"
	// ControlLongText 是多行文本（正文、提示词）。
	ControlLongText Control = "longtext"
	// ControlNumber 是数字输入；单位与步进不进声明（属呈现细节）。
	ControlNumber Control = "number"
	// ControlSelect 是从静态枚举里选一个。
	ControlSelect Control = "select"
	// ControlSwitch 是布尔开关。
	ControlSwitch Control = "switch"
	// ControlNone 表示"不在面板里编辑"：运行域回写、笔迹、归属事实。
	ControlNone Control = "none"
)

// Valid 报告 control 是否是已声明的控件形状。
func (c Control) Valid() bool {
	switch c {
	case ControlText, ControlLongText, ControlNumber, ControlSelect, ControlSwitch, ControlNone:
		return true
	}
	return false
}

// compatibleWith 报告该控件能否编辑某种值形状。
//
// 相容表是硬规则（装配期拒绝启动）：控件与值形状错配会让面板写出非法值——
// 例如 select 绑 status(string) 只能提交枚举外的字符串，switch 绑 number 会写布尔。
// ControlNone 不挑 kind：它表达"不编辑"，与值形状无关。
func (c Control) compatibleWith(k Kind) bool {
	switch c {
	case ControlText, ControlLongText:
		return k == KindString
	case ControlNumber:
		return k == KindNumber
	case ControlSelect:
		return k == KindEnum
	case ControlSwitch:
		return k == KindBool
	case ControlNone:
		return true
	}
	return false
}

// defaultControl 给出"按值形状默认用什么控件"。只在构造声明时使用；
// 需要偏离默认的字段（正文 longtext、笔迹 none、归属 none）在声明处显式指定。
func defaultControl(k Kind) Control {
	switch k {
	case KindString:
		return ControlText
	case KindNumber:
		return ControlNumber
	case KindBool:
		return ControlSwitch
	case KindEnum:
		return ControlSelect
	case KindJSON:
		return ControlNone
	}
	return ControlNone
}

// KeyScopeID 是归属字段的扁平 key。scopeId 的存储路径由声明表给出（见 ScopePath），
// 代码不得另写路径字面量。
const KeyScopeID = "scopeId"

// KeyReferences 是参考/关联槽位字段的扁平暴露 key；存储路径为 slots（见 RefSlot）。
const KeyReferences = "references"

// RefKind 区分一条参考/关联字段是输入槽位还是归属关联字段。
type RefKind string

const (
	// RefSlot 是参考槽位字段：暴露 key references → 存储 slots，承接节点 / 文本等输入。
	RefSlot RefKind = "slot"
	// RefScope 是归属关联字段（scopeId）：目标必须是 frame / submap 容器。
	RefScope RefKind = "scope"
)

// 槽位 Kind 词表（RefSlot.Accept 的合法取值；scope 槽位已禁止实现，不开放）。
var slotKinds = map[string]struct{}{
	"media.image": {},
	"media.video": {},
	"media.audio": {},
	"character":   {},
	"text":        {},
}

// Source.Type 词表（RefSlot.Sources 的合法取值；本轮声明实际只给 node / literal）。
var sourceTypes = map[string]struct{}{
	"node":    {},
	"asset":   {},
	"literal": {},
}

// Role 词表（RefSlot.Roles 的合法取值；空串表示无角色）。
var roleValues = map[string]struct{}{
	"":               {},
	"first_frame":    {},
	"last_frame":     {},
	"start_frame":    {},
	"style":          {},
}

// RefSpec 是字段上的参考/关联约束；nil 表示普通值字段，求值引擎跳过。
type RefSpec struct {
	// Kind 是参考字段类型：输入槽位或归属关联。
	Kind RefKind
	// Accept 仅 RefSlot：槽位可接受的 Kind（media.image / media.video / media.audio / character / text）。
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

// Field 是一条字段声明。每个节点类型一张表，本表是字段归属与暴露面的唯一声明源。
type Field struct {
	// Key 是扁平暴露 key："content" / "x"。Command.Path 只接受它。
	Key string
	// Path 是存储路径："content.text" / "geometry.x"。只存在于本包，不出域。
	Path string
	// Domain 决定读视图里的摆放位置与运行域归属。
	Domain Domain
	// Kind 是静态形状。
	Kind Kind
	// Control 是设置面板里的编辑控件形状（与 Kind 相容，见 compatibleWith）。
	Control Control
	// Values 是静态枚举（Kind=enum 时非空）。
	Values []string
	// Default 是节点类型静态默认值；"" 表示无默认。
	// 默认值解析顺序（模型能力默认 → 本默认 → 必填报错）见 canvas2/08 §3.3，本批不做 reconcile。
	Default string
	// Required 表示该字段在提交期必须存在（本批不判，提交期校验属 generation）。
	Required bool
	// Readers 是能读到该字段的操作面：user | agent。
	Readers []api.Surface
	// Writers 是允许经 Write.Apply 写入该字段的操作面：user | program | agent。
	Writers []api.Surface
	// Ref 非 nil 即参考/关联字段，写入期由 constraint 引擎按它求值。
	Ref *RefSpec
}

// ReadableBy 报告该字段是否出现在某操作面的读视图里。
func (f Field) ReadableBy(s api.Surface) bool { return containsSurface(f.Readers, s) }

// WritableBy 报告该字段是否属于某操作面的写入合同。
//
// 注意：声明面不是权限。Writers 只回答"这个字段属于哪个操作面"，
// "这个主体能不能写这块画布"由 api.Authorizer 判。
func (f Field) WritableBy(s api.Surface) bool { return containsSurface(f.Writers, s) }

// Validate 按声明做静态校验：形状（string / number / bool / enum）与枚举取值。
// 空值、null、数组、对象一律不合法——删除字段只能走 unset，不做"写 null 等于删除"的隐式语义。
func (f Field) Validate(v json.RawMessage) error {
	if len(v) == 0 {
		return fmt.Errorf("字段 %q 缺少值（删除字段请用 unset）", f.Key)
	}
	if !json.Valid(v) {
		return fmt.Errorf("字段 %q 的值不是合法 JSON", f.Key)
	}
	dec := json.NewDecoder(bytes.NewReader(v))
	dec.UseNumber()
	var raw any
	if err := dec.Decode(&raw); err != nil {
		return fmt.Errorf("字段 %q 的值无法解析: %w", f.Key, err)
	}
	switch f.Kind {
	case KindString:
		if _, ok := raw.(string); !ok {
			return fmt.Errorf("字段 %q 需要字符串，收到 %s", f.Key, jsonShape(raw))
		}
		return nil
	case KindNumber:
		if _, ok := raw.(json.Number); !ok {
			return fmt.Errorf("字段 %q 需要数字，收到 %s", f.Key, jsonShape(raw))
		}
		return nil
	case KindBool:
		if _, ok := raw.(bool); !ok {
			return fmt.Errorf("字段 %q 需要布尔，收到 %s", f.Key, jsonShape(raw))
		}
		return nil
	case KindEnum:
		s, ok := raw.(string)
		if !ok {
			return fmt.Errorf("字段 %q 需要枚举字符串，收到 %s", f.Key, jsonShape(raw))
		}
		for _, allowed := range f.Values {
			if s == allowed {
				return nil
			}
		}
		return fmt.Errorf("字段 %q 的取值 %q 不在枚举 %v 内", f.Key, s, f.Values)
	case KindJSON:
		if raw == nil {
			return fmt.Errorf("字段 %q 不接受 null（删除字段请用 unset）", f.Key)
		}
		return nil
	default:
		return fmt.Errorf("字段 %q 声明的 kind %q 非法", f.Key, f.Kind)
	}
}

func jsonShape(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case json.Number:
		return "number"
	case bool:
		return "bool"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	default:
		return fmt.Sprintf("%T", v)
	}
}

// Fields 返回某节点类型的字段声明表。返回的切片只读，调用方不得修改。
// 第二个返回值表示该类型是否已声明。
func Fields(nodeType string) ([]Field, bool) {
	fs, ok := declarations[nodeType]
	return fs, ok
}

// Types 返回已声明的节点类型（字典序）。
func Types() []string {
	out := make([]string, 0, len(declarations))
	for t := range declarations {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

// FieldOf 按扁平 key 查某节点类型的字段声明。
func FieldOf(nodeType, key string) (Field, bool) {
	for _, f := range declarations[nodeType] {
		if f.Key == key {
			return f, true
		}
	}
	return Field{}, false
}

// FieldByPath 按存储路径反查字段声明（读面装配用：字段行 → 扁平 key）。
func FieldByPath(nodeType, path string) (Field, bool) {
	for _, f := range declarations[nodeType] {
		if f.Path == path {
			return f, true
		}
	}
	return Field{}, false
}

// ScopePath 返回归属字段的存储路径。它从声明表派生，不在别处再写一份字面量。
func ScopePath() string {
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

// containerTypes 是可承担归属的容器类型：一个节点的 scopeId 只能指向 frame 或 submap，
// 且容器自身不带 scopeId（canvas2/02 §4 硬规则，一次写死，不随后续批次改口径）。
//
// 容器类型的字段声明随各自批次补齐；本集合回答的是"哪种类型能当归属容器"，
// 与"该类型当前可被创建"是两件事——未声明字段的类型仍不能出现在 Creates 里。
var containerTypes = map[string]struct{}{
	"frame":  {},
	"submap": {},
}

// IsContainer 报告某类型是否是归属容器（frame / submap）。
func IsContainer(nodeType string) bool {
	_, ok := containerTypes[nodeType]
	return ok
}

// offers 是节点类型 → 它作为引用源能提供的槽位 Kind；未列出 = 不能被引用。
// frame / submap 只做结构化整理，禁止作为输入/输出，不列；convert 本轮未声明字段，不列。
var offers = map[string]string{
	"text":  "text",
	"draw":  "media.image",
	"image": "media.image",
	"video": "media.video",
	"audio": "media.audio",
}

// OfferedKind 返回某类型作为引用源能提供的槽位 Kind；第二个返回值表示是否登记。
func OfferedKind(nodeType string) (string, bool) {
	k, ok := offers[nodeType]
	return k, ok
}

func containsSurface(list []api.Surface, s api.Surface) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// readAll 是读面全集（含全量字段）。
var readAll = []api.Surface{api.SurfaceUser, api.SurfaceAgent}

// writeAll 是写面全集。
var writeAll = []api.Surface{api.SurfaceUser, api.SurfaceProgram, api.SurfaceAgent}

// 结构字段的默认归属：前端能拖拽、回写能落位；agent 默认既看不到也改不了，
// 需要时在该字段声明里显式加 agent（工具 schema 与写校验同批生效）。
func structural(key, path string, kind Kind) Field {
	return Field{
		Key:     key,
		Path:    path,
		Domain:  DomainStructural,
		Kind:    kind,
		Control: defaultControl(kind),
		Readers: []api.Surface{api.SurfaceUser},
		Writers: []api.Surface{api.SurfaceUser, api.SurfaceProgram},
	}
}

// structuralOpaque 是结构域里**不在面板编辑**的字段（归属事实，唯一真源在后端）。
func structuralOpaque(key, path string, kind Kind) Field {
	f := structural(key, path, kind)
	f.Control = ControlNone
	return f
}

// contentField 是内容域字段：人与 Agent 都能读、能起草（审批环节归 agent 侧）。
// 字符串按"正文/提示词"处理，默认多行编辑；单行与不可编辑的偏离用下面两个变体。
func contentField(key, path string, kind Kind, def string) Field {
	control := defaultControl(kind)
	if kind == KindString {
		control = ControlLongText
	}
	return Field{
		Key:     key,
		Path:    path,
		Domain:  DomainContent,
		Kind:    kind,
		Control: control,
		Default: def,
		Readers: readAll,
		Writers: writeAll,
	}
}

// contentLineField 是内容域的单行文本（标题这类短字段）。
func contentLineField(key, path string, kind Kind, def string) Field {
	f := contentField(key, path, kind, def)
	f.Control = ControlText
	return f
}

// contentOpaqueField 是内容域但**不在面板以文本编辑**的字段（笔迹由画布专用编辑器写）。
func contentOpaqueField(key, path string, kind Kind, def string) Field {
	f := contentField(key, path, kind, def)
	f.Control = ControlNone
	return f
}

// referencesField 是参考/关联槽位字段：暴露 key references → 存储 slots；
// Kind=json、Control=none，不由普通设置面板编辑。槽位内部四字段不进本表（见 slot 包）。
func referencesField(accept, sources, roles []string, max int) Field {
	return Field{
		Key:     KeyReferences,
		Path:    "slots",
		Domain:  DomainContent,
		Kind:    KindJSON,
		Control: ControlNone,
		Readers: readAll,
		Writers: writeAll,
		Ref: &RefSpec{
			Kind:            RefSlot,
			Accept:          accept,
			Sources:         sources,
			Roles:           roles,
			Max:             max,
			ContainerTarget: false,
		},
	}
}

// settingField 是设定域字段：生成参数，可反复编辑的持久属性。
func settingField(key, path string, kind Kind, def string) Field {
	return Field{
		Key:     key,
		Path:    path,
		Domain:  DomainSetting,
		Kind:    kind,
		Control: defaultControl(kind),
		Default: def,
		Readers: readAll,
		Writers: writeAll,
	}
}

// enumSetting 是带静态枚举的设定域字段。
func enumSetting(key, path string, values []string, def string) Field {
	return Field{
		Key:      key,
		Path:     path,
		Domain:   DomainSetting,
		Kind:     KindEnum,
		Control:  ControlSelect,
		Values:   values,
		Default:  def,
		Required: true,
		Readers:  readAll,
		Writers:  writeAll,
	}
}

// runtimeField 是运行域字段：只由 program 面回写，人 / Agent 只读，面板一律不编辑。
func runtimeField(key, path string, kind Kind) Field {
	return Field{
		Key:     key,
		Path:    path,
		Domain:  DomainRuntime,
		Kind:    kind,
		Control: ControlNone,
		Readers: readAll,
		Writers: []api.Surface{api.SurfaceProgram},
	}
}

// ratioValues 是画面比例的静态枚举（模型能力枚举不在此声明）。
var ratioValues = []string{"1:1", "16:9", "9:16", "4:3", "3:4"}

// structuralNonContainer 是非容器类型的结构字段（含 scopeId）。
func structuralNonContainer() []Field {
	return []Field{
		structural("x", "geometry.x", KindNumber),
		structural("y", "geometry.y", KindNumber),
		structural("width", "geometry.width", KindNumber),
		structural("height", "geometry.height", KindNumber),
		structural("locked", "structural.locked", KindBool),
		// 归属不在面板编辑：scopeId 的唯一真源在后端（面板写归属会绕过容器归属校验）。
		scopeIDField(),
	}
}

// scopeIDField 是归属关联字段：目标必须是 frame / submap 容器（RefScope）。
func scopeIDField() Field {
	f := structuralOpaque(KeyScopeID, "structural.scopeId", KindString)
	f.Ref = &RefSpec{Kind: RefScope, ContainerTarget: true}
	return f
}

// structuralContainer 是容器类型的结构字段：容器自身不带 scopeId，归属由子节点持有。
func structuralContainer() []Field {
	return []Field{
		structural("x", "geometry.x", KindNumber),
		structural("y", "geometry.y", KindNumber),
		structural("width", "geometry.width", KindNumber),
		structural("height", "geometry.height", KindNumber),
		structural("locked", "structural.locked", KindBool),
	}
}

// runtimeFields 是 image / video / audio 共用的运行域字段。
func runtimeFields() []Field {
	return []Field{
		runtimeField("status", "runtime.status", KindString),
		runtimeField("progress", "runtime.progress", KindNumber),
		runtimeField("error", "runtime.error", KindString),
		runtimeField("lastTaskId", "runtime.lastTaskId", KindString),
		// D-CANVAS-07 outputs[] 元素 schema 未定，kind=json 只保证合法 JSON 且非 null；见 docs/build/canvas-node-types-batch-2026-12-15.md §10
		runtimeField("outputs", "runtime.outputs", KindJSON),
		runtimeField("currentOutputId", "runtime.currentOutputId", KindString),
	}
}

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
			referencesField([]string{"media.image"}, []string{"node", "literal"}, nil, 1),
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
			contentField("prompt", "content.prompt", KindString, ""),
			contentField("count", "content.count", KindNumber, "1"),
			settingField("model", "settings.model", KindString, ""),
			enumSetting("ratio", "settings.ratio", ratioValues, "1:1"),
			settingField("size", "settings.size", KindString, ""),
			settingField("seed", "settings.seed", KindNumber, ""),
			referencesField([]string{"character", "media.image", "text"}, []string{"node", "literal"}, nil, 0),
		},
		append(structuralNonContainer(), runtimeFields()...)...,
	),
	// video：视频节点。
	"video": append(
		[]Field{
			contentField("prompt", "content.prompt", KindString, ""),
			contentField("count", "content.count", KindNumber, "1"),
			settingField("model", "settings.model", KindString, ""),
			enumSetting("ratio", "settings.ratio", ratioValues, "1:1"),
			settingField("seed", "settings.seed", KindNumber, ""),
			settingField("duration", "settings.duration", KindNumber, ""),
			settingField("size", "settings.size", KindString, ""),
			referencesField(
				[]string{"character", "media.image", "media.video", "media.audio", "text"},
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
			contentField("prompt", "content.prompt", KindString, ""),
			contentField("count", "content.count", KindNumber, "1"),
			settingField("model", "settings.model", KindString, ""),
			settingField("seed", "settings.seed", KindNumber, ""),
			settingField("duration", "settings.duration", KindNumber, ""),
			referencesField([]string{"character", "text"}, []string{"node", "literal"}, nil, 1),
		},
		append(structuralNonContainer(), runtimeFields()...)...,
	),
}

// Check 校验声明表自身的完整性。它是声明驱动的守卫入口：
// 装配期（module.New）与架构守卫测试都调用它，任何一条不成立即拒绝启动。
func Check() error {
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
// IsContainer 仍以 containerTypes 为权威：不改成"没 scopeId 就是容器"，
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
		if IsContainer(typ) {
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
		if _, ok := slotKinds[kind]; !ok {
			return fmt.Errorf("node: offers/%s 含非法槽位 Kind %q", typ, kind)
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
		if !f.Control.compatibleWith(f.Kind) {
			return "", fmt.Errorf("node/%s/%s: control %q 不能编辑 kind %q 的值", nodeType, f.Key, f.Control, f.Kind)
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
			if _, ok := slotKinds[kind]; !ok {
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
