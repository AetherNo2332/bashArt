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
	Tables      []TablePlan   `json:"tables,omitempty"`
	Issues      []Issue       `json:"issues,omitempty"`
	GeneratedAt time.Time     `json:"generatedAt"`
}

// Counts 汇总各阶段的规模。未测的字段保持 0，不填估算值。
type Counts struct {
	SourceTables int   `json:"sourceTables"`
	TargetTables int   `json:"targetTables"`
	CarryTables  int   `json:"carryTables"`
	NeedModel    int   `json:"needModelTables"`
	SourceRows   int64 `json:"sourceRows"`
	ImportedRows int64 `json:"importedRows"`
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
	Detail      string      `json:"detail,omitempty"`
}

// Unsupported 描述一项无法自动迁移的内容；必须有明确原因，不能静默跳过。
type Unsupported struct {
	Item   string `json:"item"`
	Reason string `json:"reason"`
}
