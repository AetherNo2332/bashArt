package database

import (
	"errors"
	"fmt"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

// 独立素材账本。上游 v1.8.6 用 yingce_schema_migrations 单列官方素材与素材推荐的演进，
// 不占用主 schema_migrations 的版本号。本仓库沿用同一张表名与同样的 4 步语义，
// 已应用的真实 Studio 库可以原样对应，不需要改名或合并账本。
//
// 迁移内容用 AutoMigrate 表达「当前结构」，因此新库由 v1 一次建全，v3/v4 对旧库补列、
// 对新库是空操作——这与上游行为一致，重复执行稳定。

// YingceSchemaMigration 是二开独立账本的迁移（与主账本同形但互不干扰）。
type YingceSchemaMigration schemaMigration

func (YingceSchemaMigration) TableName() string { return "yingce_schema_migrations" }

var yingceSchemaMigrations = []migration{
	{
		version:  1,
		name:     "official_assets",
		checksum: "sha256:official-assets-v61-20261026",
		apply: func(tx *gorm.DB) error {
			return tx.AutoMigrate(&model.OfficialAsset{}, &model.OfficialAssetImport{})
		},
	},
	{
		version:  2,
		name:     "official_asset_recommendations",
		checksum: "sha256:official-asset-recommendations-v62-20261027",
		apply: func(tx *gorm.DB) error {
			return tx.AutoMigrate(&model.OfficialAssetRecommendation{})
		},
	},
	{
		version:  3,
		name:     "official_character_snapshots",
		checksum: "sha256:official-character-snapshots-v63-20261029",
		apply: func(tx *gorm.DB) error {
			// 角色快照落在两张表上：素材侧保存定义快照，推荐侧允许管理员复核时改写。
			return tx.AutoMigrate(&model.OfficialAssetRecommendation{}, &model.OfficialAsset{})
		},
	},
	{
		version:  4,
		name:     "official_recommendation_consent",
		checksum: "sha256:official-recommendation-consent-v64-20261031",
		apply: func(tx *gorm.DB) error {
			return tx.AutoMigrate(&model.OfficialAssetRecommendation{})
		},
	},
}

// migrateYingceSchema 在同一个事务里推进独立素材账本，并校验已应用记录的名称与校验和。
// 它假定主账本事务已经开始；失败会让整个迁移回滚。
func migrateYingceSchema(tx *gorm.DB) error {
	if err := tx.AutoMigrate(&YingceSchemaMigration{}); err != nil {
		return fmt.Errorf("初始化素材账本：%w", err)
	}
	for _, item := range yingceSchemaMigrations {
		var applied YingceSchemaMigration
		err := tx.First(&applied, "version = ?", item.version).Error
		if err == nil {
			if err := validateMigrationRecord(schemaMigration(applied), item); err != nil {
				return err
			}
			continue
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("读取素材迁移 %d：%w", item.version, err)
		}
		if err := item.apply(tx); err != nil {
			return fmt.Errorf("执行素材迁移 %d（%s）：%w", item.version, item.name, err)
		}
		record := YingceSchemaMigration{
			Version:   item.version,
			Name:      item.name,
			Checksum:  item.checksum,
			AppliedAt: time.Now().UTC(),
		}
		if err := tx.Create(&record).Error; err != nil {
			return fmt.Errorf("记录素材迁移 %d：%w", item.version, err)
		}
	}
	return nil
}

// readYingceStatus 汇总独立素材账本的当前版本；账本不存在时返回 0 与 false。
func readYingceStatus(db *gorm.DB) (int64, bool, error) {
	if !db.Migrator().HasTable(&YingceSchemaMigration{}) {
		return 0, false, nil
	}
	var current int64
	if err := db.Model(&YingceSchemaMigration{}).
		Select("COALESCE(MAX(version), 0)").
		Scan(&current).Error; err != nil {
		return 0, true, fmt.Errorf("读取素材账本版本：%w", err)
	}
	return current, true, nil
}

// validateYingceRecords 逐项校验素材账本；记录缺失或对不上都返回错误。
func validateYingceRecords(db *gorm.DB) error {
	if !db.Migrator().HasTable(&YingceSchemaMigration{}) {
		return errors.New("数据库缺少素材账本 yingce_schema_migrations，请先执行 migrate-schema up")
	}
	for _, item := range yingceSchemaMigrations {
		var applied YingceSchemaMigration
		if err := db.First(&applied, "version = ?", item.version).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return fmt.Errorf("数据库缺少素材迁移记录 %d（%s）", item.version, item.name)
			}
			return fmt.Errorf("读取素材迁移 %d：%w", item.version, err)
		}
		if err := validateMigrationRecord(schemaMigration(applied), item); err != nil {
			return err
		}
	}
	return nil
}

func yingceSchemaExpectedVersion() int64 { return int64(len(yingceSchemaMigrations)) }

// YingceSchemaExpectedVersion 是对外可读的素材账本期望项数，供健康检查与监控展示。
func YingceSchemaExpectedVersion() int64 { return yingceSchemaExpectedVersion() }

// YingceSchemaStatus 是独立素材账本对外可见的状态，供健康检查与监控使用。
//
// 与主账本分开上报：主账本就绪不代表素材账本就绪，反之亦然；运维需要能分别看到两边。
type YingceSchemaStatus struct {
	Current  int64 `json:"current"`
	Expected int64 `json:"expected"`
	Ready    bool  `json:"ready"`
}

// ReadYingceSchemaStatus 读取素材账本状态。账本缺失时返回 present=false 且 Ready=false，
// 而不是报错——健康检查要能回答「现在什么状态」，不是「为什么读不到」。
func ReadYingceSchemaStatus(db *gorm.DB) (YingceSchemaStatus, error) {
	status := YingceSchemaStatus{Expected: yingceSchemaExpectedVersion()}
	current, present, err := readYingceStatus(db)
	if err != nil {
		return status, err
	}
	if !present {
		return status, nil
	}
	status.Current = current
	status.Ready = current == status.Expected
	return status, nil
}
