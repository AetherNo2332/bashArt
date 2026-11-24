package database

import (
	"fmt"

	"gorm.io/gorm"
)

// RequireSchemaVersion 是启动准入：主账本与独立素材账本都必须与程序支持的版本一致。
// 两个账本分开校验，是因为它们历史上由不同的演进线维护，任何一个落后都意味着
// 当前代码会读到它不认识的表结构。
func RequireSchemaVersion(db *gorm.DB) error {
	status, err := ReadSchemaStatus(db)
	if err != nil {
		return err
	}
	if status.Current < status.Expected {
		return fmt.Errorf("数据库结构版本过旧：当前 %d，程序要求 %d，请先执行 migrate-schema up", status.Current, status.Expected)
	}
	if status.Current > status.Expected {
		return fmt.Errorf("数据库结构版本 %d 高于程序支持的 %d，拒绝使用旧程序连接新数据库", status.Current, status.Expected)
	}
	return requireYingceSchemaVersion(db)
}

// requireYingceSchemaVersion 校验独立素材账本。缺账本或版本不一致都拒绝启动：
// 官方素材与素材推荐的读写依赖这 4 步迁移建出的表与列。
func requireYingceSchemaVersion(db *gorm.DB) error {
	current, present, err := readYingceStatus(db)
	if err != nil {
		return err
	}
	expected := yingceSchemaExpectedVersion()
	if !present {
		return fmt.Errorf("数据库缺少素材账本 yingce_schema_migrations，程序要求 %d 项，请先执行 migrate-schema up", expected)
	}
	if current < expected {
		return fmt.Errorf("素材账本版本过旧：当前 %d，程序要求 %d，请先执行 migrate-schema up", current, expected)
	}
	if current > expected {
		return fmt.Errorf("素材账本版本 %d 高于程序支持的 %d，拒绝使用旧程序连接新数据库", current, expected)
	}
	return validateYingceRecords(db)
}
