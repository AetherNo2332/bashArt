// Package node 拥有 canvas 的节点类型与**字段声明表**——字段存在性、形状与操作面归属的唯一声明源。
//
// 下游（写核校验、读视图裁剪、agent 工具 schema、前端类型与候选枚举、默认值解析）
// 全部从这张表派生，任何一层手写字段清单都是第二份真相。
//
// 本包只依赖 api 的契约词汇（Surface）与标准库：纯值 + 纯函数，无 IO、无状态、无端口。
//
// 本文件是本子包的**导出面**：对外的包级函数都在这里，实现按能力轴分文件持有。
// 每个文件只回答"我拥有哪一条轴"：
//
//	vocabulary.go      字段词汇轴：Domain / Kind / Control / OptionsSource / RefKind
//	field.go           字段形状轴：Field、字段工厂、字段的静态取值校验
//	declarations.go    节点类型登记轴：类型 → 字段表 / 容器资格 / 可引用槽位
//	reference.go       参考关联轴：RefSpec、槽位与来源与角色词表、角色排序秩
//	output.go          运行域产出轴：Output 快照与它的严格解析
//	declarationguard.go 声明表守卫轴：Check 与这张表的自洽规则
//	capability.go      模型能力轴：Capability / OptionCapability（模型侧能力事实）
//	settings.go        设定轴：默认值解析与切模型归一（纯规则 + 对外转发）
package node

import "encoding/json"

// ---- 节点类型登记（实现见 declarations.go） ----

// Fields 返回某节点类型的字段声明表。返回的切片只读，调用方不得修改。
// 第二个返回值表示该类型是否已声明。
func Fields(nodeType string) ([]Field, bool) { return declaredFields(nodeType) }

// Types 返回已声明的节点类型（字典序）。
func Types() []string { return declaredTypes() }

// FieldOf 按扁平 key 查某节点类型的字段声明。
func FieldOf(nodeType, key string) (Field, bool) { return declaredFieldOf(nodeType, key) }

// FieldByPath 按存储路径反查字段声明（读面装配用：字段行 → 扁平 key）。
func FieldByPath(nodeType, path string) (Field, bool) { return declaredFieldByPath(nodeType, path) }

// ScopePath 返回归属字段的存储路径。它从声明表派生，不在别处再写一份字面量。
func ScopePath() string { return declaredScopePath() }

// IsContainer 报告某类型是否是归属容器（frame / submap）。
func IsContainer(nodeType string) bool { return isContainerType(nodeType) }

// CapabilityOf 返回节点类型**承载的生成能力**（image / video / audio）：
// 这个 kind 能不能被提交生成、生成哪种媒体。
//
// 判据来自声明面（该类型声明了模型选择字段），不是「作为引用源能提供什么槽位
// Kind」——后者是 OfferedKind 的事：draw 是 media.image 引用源（笔迹可被引用为
// 图像），但不承载生成提交（DEBT-CANVAS-AX-04）。
func CapabilityOf(nodeType string) (string, bool) { return nodeCapabilityOf(nodeType) }

// OfferedKind 返回某类型作为引用源能提供的槽位 Kind；第二个返回值表示是否登记。
func OfferedKind(nodeType string) (string, bool) { return offeredSlotKind(nodeType) }

// ---- 参考/关联约束（实现见 reference.go） ----

// IsSlotKind 报告 kind 是否是已声明的槽位类别。槽位 Kind 词表归 reference.go：
// 解析侧（slot）按它判定槽位对象，本域不再有第二份枚举。
func IsSlotKind(kind string) bool { return isSlotKind(kind) }

// RoleRank 返回某角色在 refs 全序里的排序秩。空串与未登记角色都是 0。
func RoleRank(role string) int { return roleRankOf(role) }

// ---- 运行域产出（实现见 output.go） ----

// ParseOutputs 严格解析 outputs[] 字段值：必须是数组，元素是只含已声明键的对象，
// id / assetId 非空、version 为正、id 不重复。返回的切片保持输入顺序。
func ParseOutputs(raw json.RawMessage) ([]Output, error) { return parseOutputs(raw) }

// ---- 声明表守卫（实现见 declarationguard.go） ----

// Check 校验声明表自身的完整性。它是声明驱动的守卫入口：
// 装配期（module.New）与架构守卫测试都调用它，任何一条不成立即拒绝启动。
func Check() error { return checkDeclarations() }

// ---- 设定字段默认值与切模型归一（纯逻辑在 settings.go，门面在此） ----

// CapabilitySettingKeys 返回参与 Defaults / ReconcileSettings 的 A 类设定键集合。
// 每次返回新切片，调用方修改不影响本包；B 类键（sizeSource/count/seed/…）不在其中。
func CapabilitySettingKeys() []string { return capabilitySettingKeys() }

// Defaults 按 08 §3.3 的唯一顺序（能力默认 → 节点静态默认 → 空）解析
// 每个 A 类设定键的默认值，只覆盖 fields 中声明过的键。
func Defaults(fields []Field, cap Capability) map[string]string { return defaults(fields, cap) }

// UnsupportedSettings 检查给定 A 类设定值是否都受当前模型能力支持；
// 返回按字段名排序的不支持项（空切片 = 全部通过）。
func UnsupportedSettings(current map[string]string, cap Capability) []UnsupportedSetting {
	return unsupportedSettings(current, cap)
}

// ReconcileSettings 按 08 §3.2 判定表做切模型归一：只处理 A 类键，
// 返回实际发生归一待写的字段与对应回执 note。纯函数，不依赖时钟与端口。
func ReconcileSettings(fields []Field, current map[string]string, cap Capability, explicit map[string]bool) (map[string]string, []Note) {
	return reconcileSettings(fields, current, cap, explicit)
}
