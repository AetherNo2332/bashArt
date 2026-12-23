// axis: canvas.slot.source-type | root: SourceType

// 一个槽位的来源属于哪一类。
//
// SourceType 是这条轴的唯一词汇：node / asset / literal / empty 是同一个联合里的
// 平行成员，属同一条轴（不是一个轴四个）。取值集合到此为止：解析侧按符号引用它，
// 不在本包另写一份枚举（两份互不派生的枚举就是第二份词表）。
//
// 来源记录的形状与严格解析归 slot.go（槽位记录轴）；本文件只声明取值集合。
package slot

// SourceType 是槽位来源类别。
type SourceType string

const (
	// SourceNode 引用同一画布内的节点。
	SourceNode SourceType = "node"
	// SourceAsset 引用账号资产（钉住版本）。
	SourceAsset SourceType = "asset"
	// SourceLiteral 内联文本（仅允许用于 Kind=text 槽位）。
	SourceLiteral SourceType = "literal"
	// SourceEmpty 源已失效（节点被删等）：不携带额外来源字段。
	SourceEmpty SourceType = "empty"
)
