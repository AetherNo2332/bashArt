// axis: canvas.node.vocabulary | root: Domain

// Domain（归属域）/ Kind（值形状）/ Control（编辑控件）/ OptionsSource（候选来源）/
// RefKind（参考字段的判别位）是字段声明表的五支词汇：它们是同一个联合里的平行成员，
// 声明表、字段工厂与守卫规则都从这里取值。
// 任何一层另写一份枚举，就是第二份词表（前端按 key 字面量猜控件即此类事故）。
//
// 词表只回答"形状"，不回答"有哪些字段"：
// 具体字段的形状与工厂归 field.go，节点类型的登记归 declarations.go，
// 参考/关联约束的记录归 reference.go，本包的对外导出面归 node.go。
package node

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
	// ControlSelect 是从候选里选一个：静态枚举（Kind=enum）或外部候选（Kind=string + OptionsFrom）。
	ControlSelect Control = "select"
	// ControlRatio 是比例选择：把 `a:b` 候选画成等比矩形按钮网格（对齐老 ImageSizePicker 宽高比）。
	ControlRatio Control = "ratio"
	// ControlStepper 是「快捷胶囊 + 自定义步进」的整数选择（生成张数这类小范围计数）。
	ControlStepper Control = "stepper"
	// ControlSwitch 是布尔开关。
	ControlSwitch Control = "switch"
	// ControlNone 表示"不在面板里编辑"：运行域回写、笔迹、归属事实。
	ControlNone Control = "none"
)

// Valid 报告 control 是否是已声明的控件形状。
func (c Control) Valid() bool {
	switch c {
	case ControlText, ControlLongText, ControlNumber, ControlSelect, ControlRatio, ControlStepper, ControlSwitch, ControlNone:
		return true
	}
	return false
}

// compatibleWith 报告该控件能否编辑某种值形状（静态枚举路径）。
//
// 相容表是硬规则（装配期拒绝启动）：控件与值形状错配会让面板写出非法值——
// 例如 select 绑 status(string) 只能提交枚举外的字符串，switch 绑 number 会写布尔。
// ControlNone 不挑 kind：它表达"不编辑"，与值形状无关。
//
// 外部候选（OptionsFrom != ""）的 select/ratio 编辑 KindString，由 checkTable 单独放行，
// 这里保持静态枚举的严格口径。
func (c Control) compatibleWith(k Kind) bool {
	switch c {
	case ControlText, ControlLongText:
		return k == KindString
	case ControlNumber, ControlStepper:
		return k == KindNumber
	case ControlSelect, ControlRatio:
		return k == KindEnum
	case ControlSwitch:
		return k == KindBool
	case ControlNone:
		return true
	}
	return false
}

// OptionsSource 声明字段候选来自哪里。空串 = 静态枚举（Kind=enum + Values）；
// 非空 = 外部数据（Kind=string，候选不进 canvas 声明表）。
//
// 能力事实（模型支持哪些 ratio / resolution / quality / voice、目录里有哪些 model）
// 属于 logicalmodel / channel 等外部能力包，canvas 只声明"字段要编辑、候选从哪来"，
// 不维护第二份候选清单。
type OptionsSource string

const (
	// OptionsSourceStatic 是静态枚举（声明表 Values → Kind=enum），也是零值。
	OptionsSourceStatic OptionsSource = ""
	// OptionsSourceCapability 是当前节点所选 model 的能力候选（按字段 key 取 capability Options）。
	OptionsSourceCapability OptionsSource = "capability"
	// OptionsSourceModelCatalog 是模型目录候选（logicalmodel 公共目录）。
	OptionsSourceModelCatalog OptionsSource = "modelCatalog"
)

// Valid 报告候选来源是否是已声明的取值。
func (s OptionsSource) Valid() bool {
	switch s {
	case OptionsSourceStatic, OptionsSourceCapability, OptionsSourceModelCatalog:
		return true
	}
	return false
}

// RefKind 区分一条参考/关联字段是输入槽位还是归属关联字段。
type RefKind string

const (
	// RefSlot 是参考槽位字段：暴露 key references → 存储 slots，承接节点 / 文本等输入。
	RefSlot RefKind = "slot"
	// RefScope 是归属关联字段（scopeId）：目标必须是 frame / submap 容器。
	RefScope RefKind = "scope"
)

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
