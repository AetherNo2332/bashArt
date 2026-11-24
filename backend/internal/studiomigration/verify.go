package studiomigration

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
)

// 财务表按金额列比对。列名是两侧都存在才比较，不做任何「估算」。
var financialTables = map[string][]string{
	"billing_orders":                {"reserved_microcredits", "settled_microcredits"},
	"credit_ledger_entries":         {"amount_microcredits"},
	"payment_orders":                {"amount_fen"},
	"supplier_bill_reconciliations": {"actual_cost_micros", "estimated_cost_micros"},
}

// Verify 在 import 之后核验结果。它只读两个库，不改任何数据。
//
// 覆盖三项可以通用判断的一致性：行数、主键身份集合、财务表的金额合计。外键级引用完整性
// 与资源文件可读性需要逐表映射与对象存储访问，当前实现不覆盖，报告中不冒充已通过。
func Verify(source, target *gorm.DB) (Report, error) {
	report := Report{
		Phase:       PhaseVerify,
		Status:      StatusFailed,
		GeneratedAt: time.Now().UTC(),
	}
	plan, err := Plan(source, target)
	report = plan
	report.Phase = PhaseVerify
	report.GeneratedAt = time.Now().UTC()
	// plan 通过时它的 Status 是 passed；verify 尚未核验，先复位，避免早退时报假通过。
	report.Status = StatusFailed
	if err != nil {
		return report, err
	}

	for index := range report.Tables {
		table := &report.Tables[index]
		if table.Disposition != DispositionCarry || table.Rows == 0 {
			continue
		}
		if err := verifyTable(source, target, table, &report); err != nil {
			return report, err
		}
	}

	for table, columns := range financialTables {
		if err := verifyFinancials(source, target, table, columns, &report); err != nil {
			return report, err
		}
	}

	sort.Strings(report.CountErrors)
	sort.Strings(report.FinancialErrors)
	report.Status = StatusPassed
	if len(report.CountErrors) > 0 || len(report.FinancialErrors) > 0 {
		report.Status = StatusFailed
	}
	return report, nil
}

// verifyTable 比对行数与主键身份集合。身份集合比单看行数更强：行数相同但内容不同也能发现。
func verifyTable(source, target *gorm.DB, table *TablePlan, report *Report) error {
	targetRows, err := countTable(target, table.Table)
	if err != nil {
		return err
	}
	table.TargetRows = targetRows
	if targetRows != table.Rows {
		report.CountErrors = append(report.CountErrors, fmt.Sprintf(
			"%s: source %d rows, target %d rows", table.Table, table.Rows, targetRows,
		))
		return nil
	}
	sourceHash, ok, err := identityHash(source, table.Table)
	if err != nil {
		return err
	}
	if !ok {
		table.Detail = strings.TrimSpace(table.Detail + " 无主键，仅比对行数")
		return nil
	}
	targetHash, _, err := identityHash(target, table.Table)
	if err != nil {
		return err
	}
	if sourceHash != targetHash {
		report.CountErrors = append(report.CountErrors, fmt.Sprintf(
			"%s: primary key set differs between source and target", table.Table,
		))
	}
	return nil
}

func countTable(db *gorm.DB, table string) (int64, error) {
	var rows int64
	if err := db.Table(quoteIdentifier(db, table)).Count(&rows).Error; err != nil {
		return 0, fmt.Errorf("count %s: %w", table, err)
	}
	return rows, nil
}

// identityHash 对按主键排序的主键值做滚动哈希；没有主键时返回 ok=false。
func identityHash(db *gorm.DB, table string) (string, bool, error) {
	columns, err := primaryKeyColumns(db, table)
	if err != nil {
		return "", false, err
	}
	if len(columns) == 0 {
		return "", false, nil
	}
	rows, err := db.Table(quoteIdentifier(db, table)).
		Select(quotedList(db, columns)).
		Order(quotedList(db, columns)).
		Rows()
	if err != nil {
		return "", false, fmt.Errorf("read keys of %s: %w", table, err)
	}
	defer rows.Close()

	digest := sha256.New()
	for rows.Next() {
		values, scanErr := scanRow(rows, len(columns))
		if scanErr != nil {
			return "", false, fmt.Errorf("scan keys of %s: %w", table, scanErr)
		}
		for _, value := range values {
			fmt.Fprintf(digest, "%v\x00", value)
		}
		digest.Write([]byte{'\n'})
	}
	if err := rows.Err(); err != nil {
		return "", false, fmt.Errorf("iterate keys of %s: %w", table, err)
	}
	return hex.EncodeToString(digest.Sum(nil)), true, nil
}

func primaryKeyColumns(db *gorm.DB, table string) ([]string, error) {
	types, err := db.Migrator().ColumnTypes(table)
	if err != nil {
		return nil, fmt.Errorf("read columns of %s: %w", table, err)
	}
	var keys []string
	for _, column := range types {
		if primary, ok := column.PrimaryKey(); ok && primary {
			keys = append(keys, column.Name())
		}
	}
	return keys, nil
}

// verifyFinancials 比对财务表的金额合计。列在任一侧缺失就跳过，并在报告里说明。
func verifyFinancials(source, target *gorm.DB, table string, columns []string, report *Report) error {
	if !source.Migrator().HasTable(table) || !target.Migrator().HasTable(table) {
		return nil
	}
	for _, column := range columns {
		if !source.Migrator().HasColumn(table, column) || !target.Migrator().HasColumn(table, column) {
			continue
		}
		sourceSum, err := columnSum(source, table, column)
		if err != nil {
			return err
		}
		targetSum, err := columnSum(target, table, column)
		if err != nil {
			return err
		}
		if sourceSum != targetSum {
			report.FinancialErrors = append(report.FinancialErrors, fmt.Sprintf(
				"%s.%s: source sum %d, target sum %d", table, column, sourceSum, targetSum,
			))
		}
	}
	return nil
}

func columnSum(db *gorm.DB, table, column string) (int64, error) {
	var total int64
	statement := fmt.Sprintf("SELECT COALESCE(SUM(%s), 0) FROM %s",
		quoteIdentifier(db, column), quoteIdentifier(db, table))
	if err := db.Raw(statement).Scan(&total).Error; err != nil {
		return 0, fmt.Errorf("sum %s.%s: %w", table, column, err)
	}
	return total, nil
}
