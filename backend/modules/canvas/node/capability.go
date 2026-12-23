// axis: canvas.node.capability | root: Capability

// canvas2 自有的模型能力值类型（08 §4.2 / §4.4）。
//
// 这些类型是端口与写核之间唯一的形状：ModelCatalog 返回 Capability，
// write/view/submission 只消费它。本包不 import generation / logicalmodel /
// provider / channeladmin，也不 import canvas 内任何兄弟包；能力事实经装配层
// 映射进来，本包只提供纯值与纯函数。
package node

// Mode 是能力的工作模式。取值由能力目录下发，本包不规定词表
// （避免在这里形成第二份"模型模式清单"）。
type Mode string

// Option 是一个枚举值连同它的展示元数据（08 §4.4）。
// Values 保留机器可读支持集，Options 供前端渲染选项：换一处不再抄一遍文案。
type Option struct {
	// Value 是机器可读的枚举值（支持集元素）。
	Value string
	// Label 是展示名。
	Label string
	// Scene 是适用场景（image / video / audio 等，由目录给出）。
	Scene string
	// Language 是展示语言标签（如 zh-CN）。
	Language string
}

// OptionCapability 是一个 A 类设定键的能力。
type OptionCapability struct {
	// Values 是枚举支持集；空 = 不限（与老项目通配语义一致）。
	Values []string
	// Options 是枚举值 + 展示元数据；可与 Values 同源，不参与 reconcile 判定。
	Options []Option
	// Min / Max / Step 是数值型设定的约束；nil = 不声明。
	Min  *float64
	Max  *float64
	Step *float64
	// Default 是该键在该模型下的默认值；"" = 无默认。
	Default string
	// Required 表示该键在提交期必须存在；无默认且 Required 时 reconcile 记 missing_required。
	Required bool
}

// InputCapability 是参考素材侧的能力约束（08 §4.2）。
// 这里只放"约束"：画布侧的 references 绑定（slots）是 B 类，不属于能力事实。
type InputCapability struct {
	// MinReferences 是最少参考素材数；0 = 不声明下限。
	MinReferences int
	// MaxReferences 是最多参考素材数；0 = 不限。
	MaxReferences int
	// MaxBytes 是单个参考素材的字节上限；0 = 不声明。
	MaxBytes int64
	// MaxDuration 是单个参考素材的时长上限（秒）；0 = 不声明。
	MaxDuration float64
	// Roles 是允许的参考角色；空 = 不限。
	Roles []string
}

// Capability 是某模型在 canvas2 的自有能力形状（08 §4.2），端口只收发它。
type Capability struct {
	// ModelID 是能力所属模型。
	ModelID string
	// Mode 是能力的工作模式（值由目录给出）。
	Mode Mode
	// Options 是按扁平设定键索引的能力；key 取 A 类键集合（见 CapabilitySettingKeys）。
	// 不存在的 key 与空 Values 都按"不限"处理。
	Options map[string]OptionCapability
	// Inputs 是参考素材侧约束。
	Inputs InputCapability
	// Operations 是支持的操作名列表。
	Operations []string
	// DefaultOperation 是缺省操作名。
	DefaultOperation string
}
