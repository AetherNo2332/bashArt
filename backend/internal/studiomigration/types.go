package studiomigration

import "time"

// 报告的字段名是执行补充固定的对外合同，改动会破坏调用方解析，因此集中定义在这里。
// 报告只包含结构元数据与计数，不含连接串、凭据、用户内容或支付敏感信息。

// Phase 标识迁移阶段。
type Phase string

const (
	PhaseInspect Phase = "inspect"
	PhasePlan    Phase = "plan"
	PhaseImport  Phase = "import"
	PhaseVerify  Phase = "verify"
)

// Status 是阶段结论。只有 StatusPassed 表示该阶段可继续。
type Status string

const (
	StatusPassed Status = "passed"
	StatusFailed Status = "failed"
)

// Report 是所有阶段共用的 JSON 报告外壳。
type Report struct {
	SourceKind      SourceKind `json:"sourceKind"`
	SourceSchema    int64      `json:"sourceSchema"`
	TargetSchema    int64      `json:"targetSchema"`
	Phase           Phase      `json:"phase"`
	Status          Status     `json:"status"`
	Counts          Counts     `json:"counts"`
	ReferenceErrors []string   `json:"referenceErrors"`
	FinancialErrors []string   `json:"financialErrors"`
	// CountErrors 记录行数或主键身份不一致；verify 判定失败时会同时有内容。
	CountErrors []string      `json:"countErrors"`
	Unsupported []Unsupported `json:"unsupportedItems"`
	// Secrets 汇总源库里用设置密钥加密的字段数量。迁移**不**搬运 `.settings-key`，
	// 执行者必须自己同步该密钥；否则目标端读到密文会把相关能力判定为不可用。
	Secrets     *SecretScan `json:"secrets,omitempty"`
	Tables      []TablePlan `json:"tables,omitempty"`
	Issues      []Issue     `json:"issues,omitempty"`
	GeneratedAt time.Time   `json:"generatedAt"`
}

// Counts 汇总各阶段的规模。未测的字段保持 0，不填估算值。
type Counts struct {
	SourceTables int   `json:"sourceTables"`
	TargetTables int   `json:"targetTables"`
	CarryTables  int   `json:"carryTables"`
	NeedModel    int   `json:"needModelTables"`
	SourceRows   int64 `json:"sourceRows"`
	ImportedRows int64 `json:"importedRows"`
	// BlockedTables 统计有必填列源库给不出的表数；非 0 时 import 在写任何数据前拒绝。
	BlockedTables int `json:"blockedTables"`
}

// Disposition 说明一张源表在目标库里的处理方式。
type Disposition string

const (
	// DispositionCarry 表示目标已有同名表，可直接按列映射导入。
	DispositionCarry Disposition = "carry"
	// DispositionNeedModel 表示目标没有该表，必须先移植模型与迁移。
	DispositionNeedModel Disposition = "need_model"
)

// TablePlan 是单张源表的处理计划。
type TablePlan struct {
	Table       string      `json:"table"`
	Rows        int64       `json:"rows"`
	TargetRows  int64       `json:"targetRows,omitempty"`
	Disposition Disposition `json:"disposition"`
	// RequiredMissing 列出目标要求必填、但源表给不出的列；非空时 import 会直接拒绝。
	RequiredMissing []string `json:"requiredMissing,omitempty"`
	Detail          string   `json:"detail,omitempty"`
}

// Unsupported 描述一项无法自动迁移的内容；必须有明确原因，不能静默跳过。
type Unsupported struct {
	Item   string `json:"item"`
	Reason string `json:"reason"`
}

// SecretScan 统计需要源设置密钥才能解密的字段。
// 只统计"有没有、有多少"，不读取、不导出任何明文或密文内容。
type SecretScan struct {
	Settings int `json:"settings"`
	Channels int `json:"channels"`
	// KeyFileCopied 恒为 false：工具不搬运密钥文件，这是刻意的安全边界。
	KeyFileCopied bool   `json:"keyFileCopied"`
	Note          string `json:"note"`
}
