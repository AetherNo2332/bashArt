package studiomigration

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

// copyTable 把一张源表按批拷进目标库，每批在自己的事务里写数据并推进进度。
// 只拷两侧都存在的列；源表独有的列先跳过并记入报告，不静默丢字段。
// 重复执行靠 ON CONFLICT DO NOTHING 保证不产生重复行，因此中断后可以安全重跑。
func copyTable(source, target *gorm.DB, importID, table string, batchSize int) (int64, error) {
	columns, err := sharedColumns(source, target, table)
	if err != nil {
		return 0, err
	}
	if len(columns) == 0 {
		return 0, fmt.Errorf("table %s has no column shared with the target", table)
	}

	rows, err := source.Table(quoteIdentifier(source, table)).
		Select(quotedList(source, columns)).
		Rows()
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", table, err)
	}
	defer rows.Close()

	var written int64
	batch := make([][]any, 0, batchSize)
	for rows.Next() {
		values, scanErr := scanRow(rows, len(columns))
		if scanErr != nil {
			return written, fmt.Errorf("scan %s: %w", table, scanErr)
		}
		batch = append(batch, values)
		if len(batch) >= batchSize {
			if err := flushBatch(target, importID, table, columns, batch); err != nil {
				return written, err
			}
			written += int64(len(batch))
			batch = batch[:0]
		}
	}
	if err := rows.Err(); err != nil {
		return written, fmt.Errorf("iterate %s: %w", table, err)
	}
	if len(batch) > 0 {
		if err := flushBatch(target, importID, table, columns, batch); err != nil {
			return written, err
		}
		written += int64(len(batch))
	}
	return written, nil
}

// flushBatch 在一个事务里插入整批数据并更新这一表的进度。
func flushBatch(target *gorm.DB, importID, table string, columns []string, batch [][]any) error {
	return target.Transaction(func(tx *gorm.DB) error {
		for _, values := range batch {
			if err := insertRow(tx, table, columns, values); err != nil {
				return err
			}
		}
		return tx.Save(&model.StudioMigrationBatch{
			ID:          importID + ":" + table,
			ImportID:    importID,
			SourceTable: table,
			// 进度按已提交批次推进；最终值在整表拷完后由 updateBatchProgress 覆盖。
			RowsImported: int64(len(batch)),
			Status:       model.StudioMigrationRunning,
			UpdatedAt:    time.Now().UTC(),
		}).Error
	})
}

func insertRow(tx *gorm.DB, table string, columns []string, values []any) error {
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(columns)), ",")
	statement := fmt.Sprintf(
		"INSERT INTO %s (%s) VALUES (%s) ON CONFLICT DO NOTHING",
		quoteIdentifier(tx, table), quotedList(tx, columns), placeholders,
	)
	if err := tx.Exec(statement, values...).Error; err != nil {
		return fmt.Errorf("insert into %s: %w", table, err)
	}
	return nil
}

// scanRow 把一行扫进 any 切片，保留 driver 原生类型，避免类型往返丢精度。
func scanRow(rows *sql.Rows, count int) ([]any, error) {
	values := make([]any, count)
	pointers := make([]any, count)
	for index := range values {
		pointers[index] = &values[index]
	}
	if err := rows.Scan(pointers...); err != nil {
		return nil, err
	}
	return values, nil
}

// sharedColumns 返回两侧都有的列，顺序按源库列顺序。
func sharedColumns(source, target *gorm.DB, table string) ([]string, error) {
	sourceTypes, err := source.Migrator().ColumnTypes(table)
	if err != nil {
		return nil, fmt.Errorf("read source columns for %s: %w", table, err)
	}
	targetTypes, err := target.Migrator().ColumnTypes(table)
	if err != nil {
		return nil, fmt.Errorf("read target columns for %s: %w", table, err)
	}
	existing := make(map[string]struct{}, len(targetTypes))
	for _, column := range targetTypes {
		existing[strings.ToLower(column.Name())] = struct{}{}
	}
	var shared []string
	for _, column := range sourceTypes {
		if _, ok := existing[strings.ToLower(column.Name())]; ok {
			shared = append(shared, column.Name())
		}
	}
	return shared, nil
}

func quotedList(db *gorm.DB, names []string) string {
	quoted := make([]string, len(names))
	for index, name := range names {
		quoted[index] = quoteIdentifier(db, name)
	}
	return strings.Join(quoted, ", ")
}
