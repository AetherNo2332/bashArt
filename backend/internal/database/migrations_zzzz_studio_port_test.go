package database

import (
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

func openStudioPortDB(t *testing.T, name string) *gorm.DB {
	t.Helper()
	db, err := Open(Config{Driver: "sqlite", DSN: "file:" + name + "?mode=memory&cache=shared"})
	if err != nil {
		t.Fatalf("open %s: %v", name, err)
	}
	return db
}

// TestStudioPortMigrationsCreateTables 覆盖 P1 的第一条验收：空库可建库，
// 二开 5 个迁移把表、列和唯一索引都建出来，且版本号推进到最后一个二开迁移。
func TestStudioPortMigrationsCreateTables(t *testing.T) {
	db := openStudioPortDB(t, "studio-port-tables")
	if err := MigrateSchema(db); err != nil {
		t.Fatalf("MigrateSchema() error = %v", err)
	}
	status, err := ReadSchemaStatus(db)
	if err != nil {
		t.Fatalf("ReadSchemaStatus() error = %v", err)
	}
	if !status.Ready || status.Current != CurrentSchemaVersion {
		t.Fatalf("unexpected schema status: %#v", status)
	}
	if status.Current < supplierBillReconciliationMigrationVersion {
		t.Fatalf("schema version %d below last studio port migration %d", status.Current, supplierBillReconciliationMigrationVersion)
	}
	for _, item := range []any{
		&model.MembershipGrant{},
		&model.MembershipContent{},
		&model.Invitation{},
		&model.InvitationUse{},
		&model.ModerationCase{},
		&model.ModerationEvent{},
		&model.SupplierBillReconciliation{},
	} {
		if !db.Migrator().HasTable(item) {
			t.Fatalf("studio port migration did not create table for %T", item)
		}
	}
	for _, item := range []struct {
		model  any
		column string
	}{
		{&model.User{}, "PricingTier"},
		{&model.BillingOrder{}, "PricingTier"},
		{&model.Invitation{}, "PricingTier"},
		{&model.InvitationUse{}, "PricingTier"},
		{&model.Resource{}, "ModerationBlocked"},
		{&model.Resource{}, "EvidenceHeld"},
	} {
		if !db.Migrator().HasColumn(item.model, item.column) {
			t.Fatalf("studio port migration did not add column %s on %T", item.column, item.model)
		}
	}
	if !db.Migrator().HasIndex(&model.Invitation{}, "idx_invitations_code_hash") {
		t.Fatal("invitation digest unique index missing")
	}
	if !db.Migrator().HasIndex(&model.InvitationUse{}, "idx_invitation_uses_user_id") {
		t.Fatal("invitation use unique user index missing")
	}
	if !db.Migrator().HasIndex(&model.SupplierBillReconciliation{}, "idx_supplier_bill_identity") {
		t.Fatal("supplier bill reconciliation identity index missing")
	}
}

// TestStudioPortMigrationsReentry 覆盖第二条验收：迁移可以重复执行，不重复登记，
// 也不会因为表已存在而失败。
func TestStudioPortMigrationsReentry(t *testing.T) {
	db := openStudioPortDB(t, "studio-port-reentry")
	if err := MigrateSchema(db); err != nil {
		t.Fatalf("first MigrateSchema() error = %v", err)
	}
	if err := MigrateSchema(db); err != nil {
		t.Fatalf("second MigrateSchema() error = %v", err)
	}
	var recorded int64
	if err := db.Model(&schemaMigration{}).
		Where("version >= ?", studioMembershipMigrationVersion).
		Count(&recorded).Error; err != nil {
		t.Fatalf("count migrations: %v", err)
	}
	want := studioPortMigrationCount()
	if recorded != want {
		t.Fatalf("recorded studio port migrations = %d, want %d", recorded, want)
	}
	status, err := ReadSchemaStatus(db)
	if err != nil {
		t.Fatalf("ReadSchemaStatus() error = %v", err)
	}
	if !status.Ready || status.Current != CurrentSchemaVersion {
		t.Fatalf("unexpected schema status after reentry: %#v", status)
	}
}

// TestStudioSpecialInvitedPricingBackfillsStandard 用旧结构模拟升级库：历史行没有
// pricing_tier，迁移后必须归一到标准档，且不改动其他列。
func TestStudioSpecialInvitedPricingBackfillsStandard(t *testing.T) {
	db := openStudioPortDB(t, "studio-port-pricing-backfill")
	if err := db.Exec("CREATE TABLE users (id text primary key, username text)").Error; err != nil {
		t.Fatalf("create legacy users: %v", err)
	}
	if err := db.Exec("INSERT INTO users (id, username) VALUES (?, ?)", "u-legacy", "legacy").Error; err != nil {
		t.Fatalf("insert legacy user: %v", err)
	}
	if err := migrateStudioSpecialInvitedPricing(db); err != nil {
		t.Fatalf("migrateStudioSpecialInvitedPricing() error = %v", err)
	}
	var tier string
	if err := db.Table("users").Select("pricing_tier").Where("id = ?", "u-legacy").Scan(&tier).Error; err != nil {
		t.Fatalf("read backfilled tier: %v", err)
	}
	if tier != model.UserPricingTierStandard {
		t.Fatalf("backfilled tier = %q, want %q", tier, model.UserPricingTierStandard)
	}
	var username string
	if err := db.Table("users").Select("username").Where("id = ?", "u-legacy").Scan(&username).Error; err != nil {
		t.Fatalf("read username: %v", err)
	}
	if username != "legacy" {
		t.Fatalf("username changed to %q", username)
	}
	// 再跑一次必须幂等，且不把已有档位覆盖回标准档。
	if err := db.Exec("UPDATE users SET pricing_tier = ? WHERE id = ?", model.UserPricingTierSpecialInvited, "u-legacy").Error; err != nil {
		t.Fatalf("set special tier: %v", err)
	}
	if err := migrateStudioSpecialInvitedPricing(db); err != nil {
		t.Fatalf("second migrateStudioSpecialInvitedPricing() error = %v", err)
	}
	if err := db.Table("users").Select("pricing_tier").Where("id = ?", "u-legacy").Scan(&tier).Error; err != nil {
		t.Fatalf("read tier after reentry: %v", err)
	}
	if tier != model.UserPricingTierSpecialInvited {
		t.Fatalf("reentry overwrote tier to %q", tier)
	}
}

// TestStudioContentModerationKeepsExistingResources 验证给历史资源补隔离列时
// 默认不隔离，也不会丢行。
func TestStudioContentModerationKeepsExistingResources(t *testing.T) {
	db := openStudioPortDB(t, "studio-port-moderation-columns")
	if err := db.Exec("CREATE TABLE resources (id text primary key, user_id text)").Error; err != nil {
		t.Fatalf("create legacy resources: %v", err)
	}
	if err := db.Exec("INSERT INTO resources (id, user_id) VALUES (?, ?)", "r-legacy", "u-1").Error; err != nil {
		t.Fatalf("insert legacy resource: %v", err)
	}
	if err := migrateStudioContentModeration(db); err != nil {
		t.Fatalf("migrateStudioContentModeration() error = %v", err)
	}
	var blocked, held bool
	if err := db.Table("resources").
		Select("moderation_blocked, evidence_held").
		Where("id = ?", "r-legacy").
		Row().Scan(&blocked, &held); err != nil {
		t.Fatalf("read moderation columns: %v", err)
	}
	if blocked || held {
		t.Fatalf("legacy resource moderation flags = (%v, %v), want both false", blocked, held)
	}
	if !db.Migrator().HasTable(&model.ModerationCase{}) || !db.Migrator().HasTable(&model.ModerationEvent{}) {
		t.Fatal("moderation tables missing after migration")
	}
}

// migrateFixtureToVersion 把库推到 maxVersion 之前的历史状态，用于模拟「已有安装
// 升级到新版本」的路径。它直接复用生产迁移函数与账本记录，不伪造结构。
func migrateFixtureToVersion(t *testing.T, db *gorm.DB, maxVersion int64) {
	t.Helper()
	if err := db.AutoMigrate(&schemaMigration{}); err != nil {
		t.Fatalf("init migration ledger: %v", err)
	}
	plan, err := migrationsForDatabase(db)
	if err != nil {
		t.Fatalf("migrationsForDatabase() error = %v", err)
	}
	for _, item := range plan {
		if item.version > maxVersion {
			continue
		}
		if err := item.apply(db); err != nil {
			t.Fatalf("apply migration %d (%s): %v", item.version, item.name, err)
		}
		record := schemaMigration{
			Version:   item.version,
			Name:      item.name,
			Checksum:  item.checksum,
			AppliedAt: time.Now().UTC(),
		}
		if err := db.Create(&record).Error; err != nil {
			t.Fatalf("record migration %d: %v", item.version, err)
		}
	}
}

// TestStudioPortUpgradesExistingV110Database 覆盖 P1 剩余验收：已有库只追加
// v111–v115，不重跑历史迁移，并把历史计费档位归一。
func TestStudioPortUpgradesExistingV110Database(t *testing.T) {
	db := openStudioPortDB(t, "studio-port-upgrade-v110")
	migrateFixtureToVersion(t, db, 110)

	before, err := ReadSchemaStatus(db)
	if err != nil {
		t.Fatalf("ReadSchemaStatus() before upgrade error = %v", err)
	}
	if before.Current != 110 {
		t.Fatalf("fixture schema version = %d, want 110", before.Current)
	}
	if before.Ready {
		t.Fatal("fixture reports ready while the program expects a newer schema")
	}

	if err := db.Exec("INSERT INTO users (id, username, pricing_tier) VALUES (?, ?, ?)", "u-legacy", "legacy", "").Error; err != nil {
		t.Fatalf("insert legacy user: %v", err)
	}
	legacyResource := model.Resource{ID: "r-legacy", UserID: "u-legacy", Kind: "image", Status: model.ResourceStatusReady}
	if err := db.Create(&legacyResource).Error; err != nil {
		t.Fatalf("insert legacy resource: %v", err)
	}
	var recordedBefore int64
	if err := db.Model(&schemaMigration{}).Count(&recordedBefore).Error; err != nil {
		t.Fatalf("count migrations before upgrade: %v", err)
	}

	if err := MigrateSchema(db); err != nil {
		t.Fatalf("MigrateSchema() upgrade error = %v", err)
	}

	after, err := ReadSchemaStatus(db)
	if err != nil {
		t.Fatalf("ReadSchemaStatus() after upgrade error = %v", err)
	}
	if !after.Ready || after.Current != CurrentSchemaVersion {
		t.Fatalf("unexpected status after upgrade: %#v", after)
	}
	var recordedAfter int64
	if err := db.Model(&schemaMigration{}).Count(&recordedAfter).Error; err != nil {
		t.Fatalf("count migrations after upgrade: %v", err)
	}
	if want := studioPortMigrationCount(); recordedAfter-recordedBefore != want {
		t.Fatalf("upgrade recorded %d migrations, want %d", recordedAfter-recordedBefore, want)
	}
	for _, item := range studioPortMigrations {
		var applied schemaMigration
		if err := db.First(&applied, "version = ?", item.version).Error; err != nil {
			t.Fatalf("studio port migration %d not recorded: %v", item.version, err)
		}
		if applied.Name != item.name || applied.Checksum != item.checksum {
			t.Fatalf("studio port migration %d recorded as %s/%s", item.version, applied.Name, applied.Checksum)
		}
	}

	var tier string
	if err := db.Table("users").Select("pricing_tier").Where("id = ?", "u-legacy").Scan(&tier).Error; err != nil {
		t.Fatalf("read upgraded tier: %v", err)
	}
	if tier != model.UserPricingTierStandard {
		t.Fatalf("legacy user tier = %q, want %q", tier, model.UserPricingTierStandard)
	}
	var resourceCount int64
	if err := db.Model(&model.Resource{}).Where("id = ?", "r-legacy").Count(&resourceCount).Error; err != nil {
		t.Fatalf("count legacy resource: %v", err)
	}
	if resourceCount != 1 {
		t.Fatalf("legacy resource rows = %d, want 1", resourceCount)
	}
}

// TestStudioPortRejectsTamperedLedger 验证升级不会跳过校验：账本被改写时整条
// 升级事务回滚，不留下「升级到一半」的库。
func TestStudioPortRejectsTamperedLedger(t *testing.T) {
	db := openStudioPortDB(t, "studio-port-tampered")
	migrateFixtureToVersion(t, db, 110)

	if err := db.Exec("UPDATE schema_migrations SET checksum = ? WHERE version = ?", "sha256:tampered", 110).Error; err != nil {
		t.Fatalf("tamper ledger: %v", err)
	}
	err := MigrateSchema(db)
	if err == nil {
		t.Fatal("MigrateSchema() accepted a tampered ledger")
	}
	if !strings.Contains(err.Error(), "校验和不一致") {
		t.Fatalf("MigrateSchema() error = %v, want checksum mismatch", err)
	}
	// ReadSchemaStatus 只在版本与程序期望一致时才逐项校验，因此这里只断言库停
	// 在旧版本，真正的校验证据来自上面的 MigrateSchema 错误。
	status, statusErr := ReadSchemaStatus(db)
	if statusErr != nil {
		t.Fatalf("ReadSchemaStatus() error = %v", statusErr)
	}
	if status.Current != 110 {
		t.Fatalf("schema advanced to %d after a rejected upgrade, want 110", status.Current)
	}
	var recorded int64
	if err := db.Model(&schemaMigration{}).Where("version >= ?", studioMembershipMigrationVersion).Count(&recorded).Error; err != nil {
		t.Fatalf("count studio port migrations: %v", err)
	}
	if recorded != 0 {
		t.Fatalf("rejected upgrade left %d studio port migration record(s)", recorded)
	}
}

// studioPortMigrationCount 数出二开扩展段的迁移条数，避免每加一条迁移就要改断言。
func studioPortMigrationCount() int64 {
	var count int64
	for _, item := range schemaMigrations {
		if item.version >= studioMembershipMigrationVersion {
			count++
		}
	}
	return count
}
