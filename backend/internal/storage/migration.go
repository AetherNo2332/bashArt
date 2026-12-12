package storage

import (
	"os"
	"path/filepath"
	"time"
)

const (
	// StorageMigrationMarker 记录旧数据迁移已完成；写入后不再重复扫描。
	StorageMigrationMarker       = ".storage-v2-migrated"
	StorageMigrationBackupPrefix = "open_ai_canvas-before-storage-v2-"
)

// StorageMigrationSummary 是启动迁移的可观测结果，字段保持零值可序列化。
type StorageMigrationSummary struct {
	Tasks    int
	Assets   int
	Projects int
	Backup   string
}

// StorageMigrationPlan 描述一次迁移的固定落点，执行仍由组合根完成。
type StorageMigrationPlan struct {
	MarkerPath string
	BackupDir  string
	BackupPath string
}

// MigrationSupported 只在 SQLite 历史部署上执行内存 data URL 迁移；其它数据库
// 从未写入过旧格式，强行扫描只会扩大启动风险。
func MigrationSupported(dialect string) bool {
	return dialect == "sqlite"
}

// BuildStorageMigrationPlan 生成备份与标记路径，时间戳格式与历史产物保持一致。
func BuildStorageMigrationPlan(dataDir string, now time.Time) StorageMigrationPlan {
	backupDir := filepath.Join(dataDir, "backups")
	return StorageMigrationPlan{
		MarkerPath: filepath.Join(dataDir, StorageMigrationMarker),
		BackupDir:  backupDir,
		BackupPath: filepath.Join(backupDir, StorageMigrationBackupPrefix+now.Format("20060102-150405")+".db"),
	}
}

// MigrationCompleted 报告标记文件是否存在；错误视为未完成，调用方继续迁移或失败关闭。
func MigrationCompleted(markerPath string) bool {
	_, err := os.Stat(markerPath)
	return err == nil
}
