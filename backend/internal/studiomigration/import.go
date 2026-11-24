package studiomigration

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

// ImportOptions 控制一次导入。ImportID 是这次导入的稳定身份：同一个 ID 可以续跑，
// 换一个 ID 就是另一次导入，非空目标库不允许这样重来。
type ImportOptions struct {
	ImportID  string
	BatchSize int
	// ExpectedTargetSchema 由调用方给出目标程序支持的结构版本；不匹配时拒绝导入，
	// 避免往半迁移的库写数据。
	ExpectedTargetSchema int64
}

const defaultImportBatchSize = 500

// targetSeededTables 是目标迁移自己会写入种子行的表。它们在新库上必然非空，
// 不能按「目标必须为空」处理；导入改为靠 ON CONFLICT DO NOTHING 与种子行合并。
var targetSeededTables = map[string]string{
	// v123 写入 builtin-github / builtin-feishu 两个模板，源库可能已有同名或自定义模板。
	"mcp_server_templates": "目标迁移内置 MCP 目录模板",
	// 目标迁移预置了 7 个来源前缀的序列行（值全为 0），源库同名行的值才是真实计数。
	"id_sequences": "目标迁移预置了 ID 序列行",
	// 技能库默认分类与单例设置；实测真实 Studio 库与目标种子内容完全一致。
	"skill_curation_roots":    "目标迁移预置了技能库默认分类",
	"skill_curation_settings": "目标迁移预置了技能库单例设置",
}

// archiveOnImport 是「历史数据」表：导入后统一标记为已归档。
//
// cloud_agent_executions 在 fork 里是运行时表，所有调度/恢复/准入查询都带 engine = 'pi'，
// 导入行的 engine 为 NULL 所以不会被重新领取——这一点是安全的。但 Agent 会话列表查询
// 不带 engine 过滤，如果不归档，Studio 时代的 114 条运行会混进当前会话历史。
// 归档后它们仍然可查（审计用途），但不会被当成当前工作。
var archiveOnImport = map[string]string{
	"cloud_agent_executions": "archived_at",
}

// counterTables 是自增序列表：同名行必须取「较大值」，不能因为目标已有种子行就丢弃源值。
// 否则迁移后计数回退，新建记录会与既有 ID 冲突。
var counterTables = map[string]struct {
	key   string
	value string
}{
	"id_sequences": {key: "name", value: "value"},
}

// ErrTargetNotEmpty 表示目标库已有业务数据且不是同一次导入，import 拒绝执行。
var ErrTargetNotEmpty = errors.New("studiomigration: target already holds business data")

// Import 按 plan 的结论把源库数据写入目标库。
//
// 只导入 plan 判为 carry 的表（目标已有同名表）。任何 need_model 表只要有数据就整体失败，
// 不做「先导一部分」的静默降级。每批数据与它的进度记录在同一事务提交，因此中断后可以用
// 同一个 ImportID 续跑；重复执行靠 ON CONFLICT DO NOTHING 保证不产生重复行。
func Import(source, target *gorm.DB, options ImportOptions) (Report, error) {
	report := Report{
		Phase:       PhaseImport,
		Status:      StatusFailed,
		GeneratedAt: time.Now().UTC(),
	}
	importID := options.ImportID
	if importID == "" {
		return report, errors.New("import requires a non-empty ImportID")
	}
	batchSize := options.BatchSize
	if batchSize <= 0 {
		batchSize = defaultImportBatchSize
	}

	plan, err := Plan(source, target)
	report = plan
	report.Phase = PhaseImport
	report.GeneratedAt = time.Now().UTC()
	// plan 通过时它的 Status 是 passed；import 尚未执行，先复位，避免早退时报假通过。
	report.Status = StatusFailed
	if err != nil {
		return report, err
	}
	if options.ExpectedTargetSchema != 0 && plan.TargetSchema != options.ExpectedTargetSchema {
		return report, fmt.Errorf(
			"target schema %d does not match program schema %d; run migrate-schema up first",
			plan.TargetSchema, options.ExpectedTargetSchema,
		)
	}

	if err := refuseUnimportableRows(plan); err != nil {
		return report, err
	}
	if err := refuseMissingRequired(plan); err != nil {
		return report, err
	}

	carry, err := carryTables(plan)
	if err != nil {
		return report, err
	}
	if err := claimTarget(target, importID, plan, carry); err != nil {
		return report, err
	}

	// 目标库的外键要求父表先导入；按字母序会把子表排到父表前面。
	for _, item := range orderByDependencies(target, carry) {
		written, copyErr := copyTable(source, target, importID, item.Table, batchSize)
		if copyErr != nil {
			markRunFailed(target, importID, copyErr)
			return report, copyErr
		}
		if err := reconcileCounters(source, target, item.Table); err != nil {
			markRunFailed(target, importID, err)
			return report, err
		}
		if err := archiveImportedRows(target, item.Table); err != nil {
			markRunFailed(target, importID, err)
			return report, err
		}
		if err := updateBatchProgress(target, importID, item.Table, written); err != nil {
			markRunFailed(target, importID, err)
			return report, err
		}
		report.Counts.ImportedRows += written
	}

	if err := finishRun(target, importID, plan); err != nil {
		return report, err
	}
	report.Status = StatusPassed
	return report, nil
}

// refuseUnimportableRows 在写任何数据前把「目标还缺表但源库有数据」的情况拦下来。
func refuseUnimportableRows(plan Report) error {
	var blocking []Unsupported
	for _, table := range plan.Tables {
		if table.Disposition == DispositionNeedModel && table.Rows > 0 {
			blocking = append(blocking, Unsupported{
				Item:   table.Table,
				Reason: fmt.Sprintf("目标缺少该表，源库有 %d 行；先移植模型与迁移", table.Rows),
			})
		}
	}
	if len(blocking) > 0 {
		return fmt.Errorf(
			"%w: %d table(s) need a model before import (%s)",
			ErrTargetNotEmpty, len(blocking), blocking[0].Item,
		)
	}
	return nil
}

func carryTables(plan Report) ([]TablePlan, error) {
	var carry []TablePlan
	for _, table := range plan.Tables {
		if table.Disposition == DispositionCarry && table.Rows > 0 {
			carry = append(carry, table)
		}
	}
	sort.Slice(carry, func(i, j int) bool { return carry[i].Table < carry[j].Table })
	return carry, nil
}

// claimTarget 决定这次 import 是新建、续跑还是拒绝。
func claimTarget(target *gorm.DB, importID string, plan Report, carry []TablePlan) error {
	var runs []model.StudioMigrationRun
	if err := target.Find(&runs).Error; err != nil {
		return fmt.Errorf("read migration runs: %w", err)
	}
	for _, run := range runs {
		if run.ImportID != importID {
			return fmt.Errorf("%w: target is owned by import %s", ErrTargetNotEmpty, run.ImportID)
		}
	}
	if len(runs) == 0 {
		if err := requireEmptyTables(target, carry); err != nil {
			return err
		}
	}
	run := model.StudioMigrationRun{
		ImportID:     importID,
		SourceKind:   string(plan.SourceKind),
		SourceSchema: plan.SourceSchema,
		TargetSchema: plan.TargetSchema,
		Status:       model.StudioMigrationRunning,
		StartedAt:    time.Now().UTC(),
		UpdatedAt:    time.Now().UTC(),
	}
	return target.Save(&run).Error
}

// requireEmptyTables 保证非空目标库不会被第二次导入覆盖。
func requireEmptyTables(target *gorm.DB, carry []TablePlan) error {
	for _, table := range carry {
		if _, seeded := targetSeededTables[table.Table]; seeded {
			continue
		}
		var rows int64
		if err := target.Table(quoteIdentifier(target, table.Table)).Count(&rows).Error; err != nil {
			return fmt.Errorf("count target %s: %w", table.Table, err)
		}
		if rows > 0 {
			return fmt.Errorf("%w: target table %s already has %d rows", ErrTargetNotEmpty, table.Table, rows)
		}
	}
	return nil
}

func finishRun(target *gorm.DB, importID string, plan Report) error {
	return target.Model(&model.StudioMigrationRun{}).
		Where("import_id = ?", importID).
		Updates(map[string]any{
			"status":        model.StudioMigrationCompleted,
			"rows_imported": plan.Counts.SourceRows,
			"updated_at":    time.Now().UTC(),
			"last_error":    "",
		}).Error
}

func markRunFailed(target *gorm.DB, importID string, cause error) {
	_ = target.Model(&model.StudioMigrationRun{}).
		Where("import_id = ?", importID).
		Updates(map[string]any{
			"status":     model.StudioMigrationFailed,
			"last_error": cause.Error(),
			"updated_at": time.Now().UTC(),
		}).Error
}

func updateBatchProgress(target *gorm.DB, importID, table string, rows int64) error {
	return target.Save(&model.StudioMigrationBatch{
		ID:           importID + ":" + table,
		ImportID:     importID,
		SourceTable:  table,
		RowsImported: rows,
		Status:       model.StudioMigrationCompleted,
		UpdatedAt:    time.Now().UTC(),
	}).Error
}

// refuseMissingRequired 在写任何数据前拦下「目标必填列源库给不出」的表。
// 这些表即使强行写也会在第一条记录上失败，提前拒绝能保证目标库不被写一半。
func refuseMissingRequired(plan Report) error {
	for _, table := range plan.Tables {
		if len(table.RequiredMissing) == 0 {
			continue
		}
		return fmt.Errorf(
			"%w: %s requires %s but the source does not provide %s",
			ErrTargetNotEmpty, table.Table, strings.Join(table.RequiredMissing, ", "),
			plural(len(table.RequiredMissing), "it", "them"),
		)
	}
	return nil
}

func plural(count int, one, many string) string {
	if count == 1 {
		return one
	}
	return many
}

// reconcileCounters 合并自增序列：拷贝用的是 ON CONFLICT DO NOTHING，
// 目标迁移预置的种子行（值 0）会赢过源库真实计数。这里改成「取较大值」，
// 否则迁移后计数回退，新建记录会与既有 ID 冲突。
func reconcileCounters(source, target *gorm.DB, table string) error {
	policy, ok := counterTables[table]
	if !ok {
		return nil
	}
	sourceRows, err := source.Table(quoteIdentifier(source, table)).
		Select(quotedList(source, []string{policy.key, policy.value})).Rows()
	if err != nil {
		return fmt.Errorf("read source %s counters: %w", table, err)
	}
	type counter struct {
		key   string
		value int64
	}
	var counters []counter
	for sourceRows.Next() {
		var key string
		var value int64
		if err := sourceRows.Scan(&key, &value); err != nil {
			sourceRows.Close()
			return fmt.Errorf("scan source %s counters: %w", table, err)
		}
		counters = append(counters, counter{key: key, value: value})
	}
	sourceRows.Close()
	if err := sourceRows.Err(); err != nil {
		return err
	}
	for _, item := range counters {
		// 只在源值更大时上调，绝不把计数改小。
		if err := target.Table(quoteIdentifier(target, table)).
			Where(quoteIdentifier(target, policy.key)+" = ? AND "+quoteIdentifier(target, policy.value)+" < ?", item.key, item.value).
			UpdateColumn(policy.value, item.value).Error; err != nil {
			return fmt.Errorf("reconcile %s counter %q: %w", table, item.key, err)
		}
	}
	return nil
}

// archiveImportedRows 把历史运行时表里导入的行标记为已归档。
// 只更新尚未归档的行，重复执行不会改动归档时间。
func archiveImportedRows(target *gorm.DB, table string) error {
	column, ok := archiveOnImport[table]
	if !ok {
		return nil
	}
	if err := target.Table(quoteIdentifier(target, table)).
		Where(quoteIdentifier(target, column)+" IS NULL").
		UpdateColumn(column, time.Now().UTC()).Error; err != nil {
		return fmt.Errorf("archive imported rows of %s: %w", table, err)
	}
	return nil
}
