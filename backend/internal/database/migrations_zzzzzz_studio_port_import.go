package database

import (
	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

// 旧 Studio 数据导入需要一张持久的运行记录与按表进度，否则中断后无法判断该续跑还是重跑。
// 这两张表只由 migrate-studio 维护，不参与业务请求。
const studioMigrationProgressVersion int64 = 117

func init() {
	schemaMigrations = append(schemaMigrations, migration{
		version:  studioMigrationProgressVersion,
		name:     "studio_migration_progress",
		checksum: "sha256:studio-migration-progress-v117-20261124",
		apply: func(tx *gorm.DB) error {
			return tx.AutoMigrate(&model.StudioMigrationRun{}, &model.StudioMigrationBatch{})
		},
	})
}
