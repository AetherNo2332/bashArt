package database

import (
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

// 真实 Studio 生产副本（2026-11-24 导出）的素材账本，逐行照抄。
// 用来保证本仓库的独立账本与真实库能一一对应，改名或改校验和都会被这里挡住。
var realYingceLedger = []struct {
	version  int64
	name     string
	checksum string
}{
	{1, "official_assets", "sha256:official-assets-v61-20261026"},
	{2, "official_asset_recommendations", "sha256:official-asset-recommendations-v62-20261027"},
	{3, "official_character_snapshots", "sha256:official-character-snapshots-v63-20261029"},
	{4, "official_recommendation_consent", "sha256:official-recommendation-consent-v64-20261031"},
}

// TestYingceLedgerMatchesRealStudioLedger 把代码里的账本声明与真实库逐行对齐。
func TestYingceLedgerMatchesRealStudioLedger(t *testing.T) {
	if len(yingceSchemaMigrations) != len(realYingceLedger) {
		t.Fatalf("yingce ledger has %d entries, real Studio ledger has %d", len(yingceSchemaMigrations), len(realYingceLedger))
	}
	for index, want := range realYingceLedger {
		got := yingceSchemaMigrations[index]
		if got.version != want.version {
			t.Fatalf("entry %d version = %d, want %d", index, got.version, want.version)
		}
		if got.name != want.name {
			t.Fatalf("entry %d name = %q, want %q", index, got.name, want.name)
		}
		if got.checksum != want.checksum {
			t.Fatalf("entry %d checksum = %q, want %q", index, got.checksum, want.checksum)
		}
	}
}

// TestMigrateSchemaCreatesYingceLedger 覆盖空库建库：素材账本与官方素材表都要建出来。
func TestMigrateSchemaCreatesYingceLedger(t *testing.T) {
	db := openStudioPortDB(t, "yingce-create")
	if err := MigrateSchema(db); err != nil {
		t.Fatalf("MigrateSchema() error = %v", err)
	}
	for _, item := range []any{
		&yingceSchemaMigration{},
		&model.OfficialAsset{},
		&model.OfficialAssetImport{},
		&model.OfficialAssetRecommendation{},
	} {
		if !db.Migrator().HasTable(item) {
			t.Fatalf("yingce migration did not create table for %T", item)
		}
	}
	current, present, err := readYingceStatus(db)
	if err != nil {
		t.Fatalf("readYingceStatus() error = %v", err)
	}
	if !present || current != yingceSchemaExpectedVersion() {
		t.Fatalf("yingce status = (%d, %v), want (%d, true)", current, present, yingceSchemaExpectedVersion())
	}
	for _, want := range realYingceLedger {
		var row yingceSchemaMigration
		if err := db.First(&row, "version = ?", want.version).Error; err != nil {
			t.Fatalf("yingce v%d not recorded: %v", want.version, err)
		}
		if row.Name != want.name || row.Checksum != want.checksum {
			t.Fatalf("yingce v%d recorded as %q/%q", want.version, row.Name, row.Checksum)
		}
	}
	if !db.Migrator().HasIndex(&model.OfficialAssetImport{}, "idx_official_asset_imports_unique") {
		t.Fatal("official asset import dedup index missing")
	}
}

// TestMigrateSchemaYingceReentry 覆盖重复执行：不重复登记、不重复建表报错。
func TestMigrateSchemaYingceReentry(t *testing.T) {
	db := openStudioPortDB(t, "yingce-reentry")
	if err := MigrateSchema(db); err != nil {
		t.Fatalf("first MigrateSchema() error = %v", err)
	}
	if err := MigrateSchema(db); err != nil {
		t.Fatalf("second MigrateSchema() error = %v", err)
	}
	var count int64
	if err := db.Model(&yingceSchemaMigration{}).Count(&count).Error; err != nil {
		t.Fatalf("count yingce migrations: %v", err)
	}
	if count != yingceSchemaExpectedVersion() {
		t.Fatalf("yingce rows = %d, want %d", count, yingceSchemaExpectedVersion())
	}
}

// TestRequireSchemaVersionRejectsMissingYingceLedger 是启动门禁：只有主账本、没有素材账本的库
// 必须被拒绝，否则官方素材相关读写会打在缺失的表上。
func TestRequireSchemaVersionRejectsMissingYingceLedger(t *testing.T) {
	db := openStudioPortDB(t, "yingce-missing")
	if err := MigrateSchema(db); err != nil {
		t.Fatalf("MigrateSchema() error = %v", err)
	}
	if err := db.Migrator().DropTable(&yingceSchemaMigration{}); err != nil {
		t.Fatalf("drop yingce ledger: %v", err)
	}
	err := RequireSchemaVersion(db)
	if err == nil {
		t.Fatal("RequireSchemaVersion() accepted a database without the yingce ledger")
	}
	if !strings.Contains(err.Error(), "yingce_schema_migrations") {
		t.Fatalf("error = %v, want it to mention yingce_schema_migrations", err)
	}
}

// TestRequireSchemaVersionRejectsTamperedYingceChecksum 验证素材账本也做校验和对齐。
func TestRequireSchemaVersionRejectsTamperedYingceChecksum(t *testing.T) {
	db := openStudioPortDB(t, "yingce-tampered")
	if err := MigrateSchema(db); err != nil {
		t.Fatalf("MigrateSchema() error = %v", err)
	}
	if err := db.Exec(
		"UPDATE yingce_schema_migrations SET checksum = ? WHERE version = ?", "sha256:tampered", 2,
	).Error; err != nil {
		t.Fatalf("tamper yingce checksum: %v", err)
	}
	err := RequireSchemaVersion(db)
	if err == nil {
		t.Fatal("RequireSchemaVersion() accepted a tampered yingce checksum")
	}
	if !strings.Contains(err.Error(), "校验和不一致") {
		t.Fatalf("error = %v, want a checksum mismatch", err)
	}
}

// TestYingceMigrationAddsColumnsToLegacyTables 模拟只跑了 v1 的旧库：v3/v4 必须把
// 角色快照与同意字段补上，而不是因为表已存在就跳过。
func TestYingceMigrationAddsColumnsToLegacyTables(t *testing.T) {
	db := openStudioPortDB(t, "yingce-columns")
	// 用旧结构建表：缺少 character_snapshot_json / consent_version / consent_at。
	for _, ddl := range []string{
		"CREATE TABLE official_assets (id text primary key, resource_id text, title text)",
		"CREATE TABLE official_asset_recommendations (id text primary key, asset_id text, title text)",
	} {
		if err := db.Exec(ddl).Error; err != nil {
			t.Fatalf("create legacy table: %v", err)
		}
	}
	if err := migrateYingceSchema(db); err != nil {
		t.Fatalf("migrateYingceSchema() error = %v", err)
	}
	for _, item := range []struct {
		model  any
		column string
	}{
		{&model.OfficialAsset{}, "CharacterSnapshotJSON"},
		{&model.OfficialAssetRecommendation{}, "ConsentVersion"},
		{&model.OfficialAssetRecommendation{}, "ConsentAt"},
	} {
		if !db.Migrator().HasColumn(item.model, item.column) {
			t.Fatalf("yingce migration did not add %s on %T", item.column, item.model)
		}
	}
}
