// 本文件拥有**字段形状与取值规则轴**：一条字段长什么样、值合不合法。
//
// Field 是字段声明的一行：扁平 key、存储路径、域、值形状、控件、候选来源、
// 默认值、读写面与参考约束。字段工厂（structural / contentField / settingField…）
// 是这张形状的唯一写法：声明表只经它们产出字段，不手写结构体字面量。
//
// 静态取值校验（Field.Validate）也归本轴：它按字段自己声明的 Kind 判值，
// 失败语义是"这一条字段的值不合法"，与"这张声明表整体不合法"（declarationguard.go）
// 是两回事。
//
// 字段 key 常量按"它命名的是哪条轴的字段"归属：
// 参考/关联字段的 key 在 reference.go，运行域产出字段的 key 在 output.go。
package node

import (
	"bytes"
	"encoding/json"
	"fmt"

	"bashart/backend/modules/canvas/api"
)

// 内容域与设定域字段的扁平暴露 key。它们是声明表里的字段名
// （写核校验与回写组装都从声明派生路径）。
const (
	// KeyPrompt 是生成提示词字段；@ 提及解析只在这类字段上发生（Field.Mentions）。
	KeyPrompt = "prompt"
	// KeyModel 是模型设定字段。
	KeyModel = "model"
	// KeyContent 是文本节点的正文字段（text 源在 refs 解析时读它）。
	KeyContent = "content"
	// KeyCount 是生成数量字段（内容域，但属于冻结提交设定的一部分，进入有序设定表）。
	KeyCount = "count"
)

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
	// Values 是静态枚举（Kind=enum 时非空）；外部候选字段必须为空。
	Values []string
	// OptionsFrom 声明候选来源：空 = 静态 Values；capability = 当前 model 能力按 key 取候选；
	// modelCatalog = 模型目录。非空时候选不进声明表（数据归外部能力包）。
	OptionsFrom OptionsSource
	// Default 是节点类型静态默认值；"" 表示无默认。
	// 默认值解析顺序（模型能力默认 → 本默认 → 空）见 canvas2/08 §3.3，由本包 Defaults 实现。
	Default string
	// Required 表示该字段在提交期必须存在；reconcile 在无默认且 Required 时记
	// missing_required（提交期硬校验仍属 generation）。
	Required bool
	// Readers 是能读到该字段的操作面：user | agent。
	Readers []api.Surface
	// Writers 是允许经 Write.Apply 写入该字段的操作面：user | program | agent。
	Writers []api.Surface
	// Mentions 标记提示词字段：写入与提交装配时按 @ 解析器校验 / 展开别名引用。
	// 只属于声明，不进前端生成物（前端预检不承担 @ 解析）。
	Mentions bool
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

// countField 是生成数量（内容域数字）：面板用「快捷胶囊 + 自定义步进」控件（对齐老生成张数选择器）。
func countField() Field {
	f := contentField(KeyCount, "content.count", KindNumber, "1")
	f.Control = ControlStepper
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

// capabilitySetting 是候选来自当前 model 能力的外部设定字段（Kind=string，无静态 values）。
// 字段自身由 canvas 声明（key / 控件形状 / 读写面），"支持哪些取值"归模型能力包下发。
func capabilitySetting(key string, control Control) Field {
	return Field{
		Key:         key,
		Path:        "settings." + key,
		Domain:      DomainSetting,
		Kind:        KindString,
		Control:     control,
		OptionsFrom: OptionsSourceCapability,
		Readers:     readAll,
		Writers:     writeAll,
	}
}

// modelSetting 是模型选择字段：候选来自 logicalmodel 公共模型目录，不写死模型清单。
func modelSetting() Field {
	f := capabilitySetting(KeyModel, ControlSelect)
	f.OptionsFrom = OptionsSourceModelCatalog
	return f
}

// ratioSetting 是比例设定：控件是比例图标网格，候选来自当前 model 能力（不在此声明比例枚举）。
func ratioSetting(def string) Field {
	f := capabilitySetting(KeyRatio, ControlRatio)
	f.Default = def
	f.Required = true
	return f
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
		// D-CANVAS-07 已定形：outputs[] 元素 schema = Output（id + assetId + version + 参数快照），写核用 ParseOutputs 严格校验。
		runtimeField(KeyOutputs, "runtime.outputs", KindJSON),
		runtimeField(KeyCurrentOutputID, "runtime.currentOutputId", KindString),
	}
}

// promptField 是提示词字段：内容域字符串，声明 Mentions（@ 别名引用在写核与提交装配时解析）。
func promptField() Field {
	f := contentField(KeyPrompt, "content.prompt", KindString, "")
	f.Mentions = true
	return f
}
