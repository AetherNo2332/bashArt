package studiomigration

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
)

// notPreserved 是明确不导入的结构，必须给出原因，避免「静默丢表」。
// 逐项决策依据见 docs/migrations/studio-world-model/api-data-map.md。
var notPreserved = map[string]string{
	// fork 用 cloud_agent_pi_entries 取代上游按 run 存的 JSONL 会话树；
	// 旧表内容按计划只做归档，不进入目标运行结构。
	"cloud_agent_pi_sessions":  "上游 Pi 会话表，目标用 cloud_agent_pi_entries 取代；旧内容只归档",
	"yingce_schema_migrations": "独立账本本身不是业务数据；目标按显式归属单独建账本",
	"schema_migrations":        "迁移账本本身不是业务数据；目标使用自己的账本",
}

// Plan 生成只读迁移计划：对照源库与目标库的表清单，给出每张源表的处理方式。
// 它不写任何一张表，也不修改两个库。
func Plan(source, target *gorm.DB) (Report, error) {
	report := Report{
		Phase:       PhasePlan,
		Status:      StatusFailed,
		GeneratedAt: time.Now().UTC(),
	}

	inspection, err := Inspect(source)
	report.SourceKind = inspection.Kind
	report.SourceSchema = inspection.MaxVersion
	report.Issues = inspection.Issues
	if err != nil {
		return report, err
	}

	targetVersion, err := targetSchemaVersion(target)
	if err != nil {
		return report, err
	}
	report.TargetSchema = targetVersion

	if requireErr := RequireStudioSource(inspection); requireErr != nil {
		return report, requireErr
	}

	sourceTables, err := tableRows(source)
	if err != nil {
		return report, err
	}
	targetTables, err := tableNames(target)
	if err != nil {
		return report, err
	}

	report.Counts.SourceTables = len(sourceTables)
	report.Counts.TargetTables = len(targetTables)

	names := make([]string, 0, len(sourceTables))
	for name := range sourceTables {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		rows := sourceTables[name]
		if reason, skip := notPreserved[name]; skip {
			report.Unsupported = append(report.Unsupported, Unsupported{Item: name, Reason: reason})
			continue
		}
		// SourceRows 只统计要迁移的表，不含账本等不导入的结构。
		report.Counts.SourceRows += rows
		plan := TablePlan{Table: name, Rows: rows}
		if _, ok := targetTables[name]; ok {
			plan.Disposition = DispositionCarry
			report.Counts.CarryTables++
			missing, err := requiredMissingColumns(source, target, name)
			if err != nil {
				return report, err
			}
			if len(missing) > 0 {
				plan.RequiredMissing = missing
				report.Counts.BlockedTables++
			}
		} else {
			plan.Disposition = DispositionNeedModel
			report.Counts.NeedModel++
			plan.Detail = "目标缺少该表；先移植模型与迁移再导入"
		}
		report.Tables = append(report.Tables, plan)
	}

	report.Status = StatusPassed
	return report, nil
}

// targetSchemaVersion 读目标库账本版本；没有账本时返回 0，交由调用方判断目标是否可用。
func targetSchemaVersion(target *gorm.DB) (int64, error) {
	if !target.Migrator().HasTable("schema_migrations") {
		return 0, fmt.Errorf("%w: target has no schema_migrations ledger", ErrUnsupportedSource)
	}
	entries, err := readLedger(target, "schema_migrations")
	if err != nil {
		return 0, err
	}
	return maxVersion(entries), nil
}

func tableNames(db *gorm.DB) (map[string]struct{}, error) {
	tables, err := db.Migrator().GetTables()
	if err != nil {
		return nil, fmt.Errorf("list target tables: %w", err)
	}
	names := make(map[string]struct{}, len(tables))
	for _, name := range tables {
		names[name] = struct{}{}
	}
	return names, nil
}

// tableRows 统计每张源表的行数。只读，不建索引也不改统计。
func tableRows(db *gorm.DB) (map[string]int64, error) {
	names, err := tableNames(db)
	if err != nil {
		return nil, err
	}
	counts := make(map[string]int64, len(names))
	for name := range names {
		var rows int64
		if err := db.Table(quoteIdentifier(db, name)).Count(&rows).Error; err != nil {
			return nil, fmt.Errorf("count %s: %w", name, err)
		}
		counts[name] = rows
	}
	return counts, nil
}

// quoteIdentifier 在 PostgreSQL 上给保留字表名加引号；SQLite 用反引号同样安全。
func quoteIdentifier(db *gorm.DB, name string) string {
	quoted := db.Statement.Quote(name)
	return quoted
}

// requiredMissingColumns 找出目标要求必填（NOT NULL 且无默认值）、但源表没有的列。
// 这类表无法直接搬运，必须在 plan 阶段暴露，而不是等 import 写到一半才失败。
func requiredMissingColumns(source, target *gorm.DB, table string) ([]string, error) {
	shared, err := sharedColumns(source, target, table)
	if err != nil {
		return nil, err
	}
	available := make(map[string]struct{}, len(shared))
	for _, name := range shared {
		available[strings.ToLower(name)] = struct{}{}
	}
	targetTypes, err := target.Migrator().ColumnTypes(table)
	if err != nil {
		return nil, fmt.Errorf("read target columns for %s: %w", table, err)
	}
	var missing []string
	for _, column := range targetTypes {
		if _, ok := available[strings.ToLower(column.Name())]; ok {
			continue
		}
		nullable, _ := column.Nullable()
		if nullable {
			continue
		}
		// 有默认值的必填列可以由数据库补，不算阻塞。
		// 只认 ok 标志：「默认值是空串」也是真默认值（如 NOT NULL DEFAULT ''），
		// 不能因为值是空串就当成没有默认值。
		if _, hasDefault := column.DefaultValue(); hasDefault {
			continue
		}
		missing = append(missing, column.Name())
	}
	sort.Strings(missing)
	return missing, nil
}
