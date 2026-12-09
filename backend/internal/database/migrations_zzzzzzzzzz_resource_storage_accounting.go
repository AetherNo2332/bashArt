package database

import (
	"fmt"

	"gorm.io/gorm"

	"yingce/backend/internal/model"
)

const resourceStorageAccountingMigrationVersion int64 = 119

// CurrentSchemaVersion is the latest supported database schema.
const CurrentSchemaVersion int64 = resourceStorageAccountingMigrationVersion

func init() {
	schemaMigrations = append(schemaMigrations, migration{
		version:  resourceStorageAccountingMigrationVersion,
		name:     "resource_storage_accounting",
		checksum: "sha256:resource-storage-accounting-v119-20261208",
		apply:    migrateResourceStorageAccounting,
	})
}

func migrateResourceStorageAccounting(tx *gorm.DB) error {
	for _, field := range []string{"StoredBytes", "IngestMode"} {
		if !tx.Migrator().HasColumn(&model.Resource{}, field) {
			if err := tx.Migrator().AddColumn(&model.Resource{}, field); err != nil {
				return fmt.Errorf("add resources.%s: %w", field, err)
			}
		}
	}
	// Legacy ingestion wrote originals through the store path. A key and a known
	// provider (including empty for legacy local) are enough to keep charging an
	// existing ready row without probing storage or requiring current credentials.
	if err := tx.Exec(`
		UPDATE resources
		SET ingest_mode = ?, stored_bytes = CASE
			WHEN status = ? AND TRIM(COALESCE(object_key, '')) <> '' AND size > 0
				AND LOWER(TRIM(COALESCE(provider, ''))) IN ('', 'local', 'aliyun', 'tencent', 'qiniu', 'volcengine', 's3')
			THEN size ELSE 0 END
		WHERE COALESCE(ingest_mode, '') = ''
	`, model.ResourceIngestModeStore, model.ResourceStatusReady).Error; err != nil {
		return fmt.Errorf("backfill resource storage accounting: %w", err)
	}
	return tx.Exec(`UPDATE resources SET stored_bytes = 0 WHERE ingest_mode = ? AND stored_bytes <> 0`, model.ResourceIngestModeDirect).Error
}
