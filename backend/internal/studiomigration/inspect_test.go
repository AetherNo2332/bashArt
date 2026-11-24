package studiomigration

import (
	"errors"
	"fmt"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func newSourceDB(t *testing.T, name string) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", name)
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open %s: %v", name, err)
	}
	return db
}

func createLedger(t *testing.T, db *gorm.DB, table string) {
	t.Helper()
	ddl := fmt.Sprintf("CREATE TABLE %s (version integer primary key, name text not null, checksum text not null, applied_at datetime)", table)
	if err := db.Exec(ddl).Error; err != nil {
		t.Fatalf("create %s: %v", table, err)
	}
}

func insertEntries(t *testing.T, db *gorm.DB, table string, entries map[int64]string) {
	t.Helper()
	for version, name := range entries {
		if err := db.Exec(
			fmt.Sprintf("INSERT INTO %s (version, name, checksum) VALUES (?, ?, ?)", table),
			version, name, fmt.Sprintf("sha256:%s", name),
		).Error; err != nil {
			t.Fatalf("insert %s v%d: %v", table, version, err)
		}
	}
}

func studioLedger() map[int64]string {
	return map[int64]string{
		72:  "studio_membership",
		73:  "studio_invitations",
		74:  "studio_special_invited_pricing",
		75:  "studio_content_moderation",
		82:  "supplier_bill_reconciliation",
		110: "image_usage_billing",
	}
}

func studioYingceLedger() map[int64]string {
	return map[int64]string{
		1: "official_assets",
		2: "official_asset_recommendations",
		3: "official_character_snapshots",
		4: "official_recommendation_consent",
	}
}

func TestInspectAcceptsStudioLedger(t *testing.T) {
	db := newSourceDB(t, "inspect-studio")
	createLedger(t, db, "schema_migrations")
	insertEntries(t, db, "schema_migrations", studioLedger())
	createLedger(t, db, "yingce_schema_migrations")
	insertEntries(t, db, "yingce_schema_migrations", studioYingceLedger())

	report, err := Inspect(db)
	if err != nil {
		t.Fatalf("Inspect() error = %v, issues = %v", err, report.Issues)
	}
	if report.Kind != SourceKindStudio {
		t.Fatalf("kind = %q, want %q", report.Kind, SourceKindStudio)
	}
	if !report.OK() {
		t.Fatalf("report not OK: %#v", report)
	}
	if report.MaxVersion != 110 || report.YingceMax != 4 || !report.YingcePresent {
		t.Fatalf("unexpected report: %#v", report)
	}
	if err := RequireStudioSource(report); err != nil {
		t.Fatalf("RequireStudioSource() error = %v", err)
	}
}

func TestInspectRejectsWorldModelLedger(t *testing.T) {
	db := newSourceDB(t, "inspect-world-model")
	createLedger(t, db, "schema_migrations")
	insertEntries(t, db, "schema_migrations", map[int64]string{
		72:  "referral_center",
		86:  "drama_cast_voice_looks",
		110: "agent_wake_notification",
	})

	report, err := Inspect(db)
	if !errors.Is(err, ErrUnsupportedSource) {
		t.Fatalf("Inspect() error = %v, want ErrUnsupportedSource", err)
	}
	if report.Kind != SourceKindWorldModel {
		t.Fatalf("kind = %q, want %q", report.Kind, SourceKindWorldModel)
	}
	if err := RequireStudioSource(report); err == nil {
		t.Fatal("RequireStudioSource() accepted a world-model database")
	}
}

// TestInspectRejectsSameVersionDifferentHistory 是计划 §6 第 1 类失败的直接用例：
// 最大版本同为 110，但账本内容属于另一条历史，必须拒绝而不是按版本号放行。
func TestInspectRejectsSameVersionDifferentHistory(t *testing.T) {
	db := newSourceDB(t, "inspect-same-version")
	createLedger(t, db, "schema_migrations")
	insertEntries(t, db, "schema_migrations", map[int64]string{
		72:  "referral_center",
		73:  "drama_episode_source_format",
		110: "image_usage_billing",
	})

	report, err := Inspect(db)
	if !errors.Is(err, ErrUnsupportedSource) {
		t.Fatalf("Inspect() error = %v, want ErrUnsupportedSource", err)
	}
	if report.Kind != SourceKindUnknown {
		t.Fatalf("kind = %q, want %q", report.Kind, SourceKindUnknown)
	}
	if report.MaxVersion != 110 {
		t.Fatalf("max version = %d, want 110", report.MaxVersion)
	}
	if len(report.Issues) == 0 {
		t.Fatal("expected an issue for an unrecognised ledger")
	}
}

func TestInspectRejectsMissingYingceLedger(t *testing.T) {
	db := newSourceDB(t, "inspect-no-yingce")
	createLedger(t, db, "schema_migrations")
	insertEntries(t, db, "schema_migrations", studioLedger())

	report, err := Inspect(db)
	if !errors.Is(err, ErrUnsupportedSource) {
		t.Fatalf("Inspect() error = %v, want ErrUnsupportedSource", err)
	}
	if report.YingcePresent {
		t.Fatal("report claims the yingce ledger exists")
	}
	if !hasIssue(report, IssueMissingYingceLedger) {
		t.Fatalf("issues = %#v, want %s", report.Issues, IssueMissingYingceLedger)
	}
}

func TestInspectRejectsMissingLedger(t *testing.T) {
	db := newSourceDB(t, "inspect-empty")
	report, err := Inspect(db)
	if !errors.Is(err, ErrUnsupportedSource) {
		t.Fatalf("Inspect() error = %v, want ErrUnsupportedSource", err)
	}
	if !hasIssue(report, IssueMissingLedger) {
		t.Fatalf("issues = %#v, want %s", report.Issues, IssueMissingLedger)
	}
}

func TestInspectRejectsUnexpectedStudioMigration(t *testing.T) {
	db := newSourceDB(t, "inspect-wrong-name")
	createLedger(t, db, "schema_migrations")
	entries := studioLedger()
	entries[82] = "supplier_bill_reconciliation_legacy"
	insertEntries(t, db, "schema_migrations", entries)
	createLedger(t, db, "yingce_schema_migrations")
	insertEntries(t, db, "yingce_schema_migrations", studioYingceLedger())

	report, err := Inspect(db)
	if !errors.Is(err, ErrUnsupportedSource) {
		t.Fatalf("Inspect() error = %v, want ErrUnsupportedSource", err)
	}
	if !hasIssue(report, IssueUnexpectedMigration) {
		t.Fatalf("issues = %#v, want %s", report.Issues, IssueUnexpectedMigration)
	}
}

func TestInspectRejectsIncompleteStudioLedger(t *testing.T) {
	db := newSourceDB(t, "inspect-incomplete")
	createLedger(t, db, "schema_migrations")
	entries := studioLedger()
	delete(entries, 110)
	insertEntries(t, db, "schema_migrations", entries)
	createLedger(t, db, "yingce_schema_migrations")
	insertEntries(t, db, "yingce_schema_migrations", studioYingceLedger())

	report, err := Inspect(db)
	if !errors.Is(err, ErrUnsupportedSource) {
		t.Fatalf("Inspect() error = %v, want ErrUnsupportedSource", err)
	}
	if !hasIssue(report, IssueIncompleteLedger) {
		t.Fatalf("issues = %#v, want %s", report.Issues, IssueIncompleteLedger)
	}
}

func hasIssue(report SourceReport, code string) bool {
	for _, issue := range report.Issues {
		if issue.Code == code {
			return true
		}
	}
	return false
}

// 迁移不搬运设置密钥，必须让执行者在 inspect 阶段就看到有多少字段依赖它。
func TestInspectCountsEncryptedSecrets(t *testing.T) {
	db := newSourceDB(t, "inspect-secrets")
	createLedger(t, db, "schema_migrations")
	insertEntries(t, db, "schema_migrations", studioLedger())
	createLedger(t, db, "yingce_schema_migrations")
	insertEntries(t, db, "yingce_schema_migrations", studioYingceLedger())
	if err := db.Exec("CREATE TABLE IF NOT EXISTS system_settings (key text primary key, value_json text)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE IF NOT EXISTS model_channels (id text primary key, api_key text, secret_key text, deleted_at timestamp)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO system_settings (key, value_json) VALUES ('email', '{\"password\":\"enc:v1:abc\"}')").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO system_settings (key, value_json) VALUES ('oss', '{\"secret\":\"plain\"}')").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO model_channels (id, api_key, secret_key) VALUES ('c1', 'enc:v1:x', 'enc:v1:y')").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO model_channels (id, api_key, secret_key) VALUES ('c2', 'plain', '')").Error; err != nil {
		t.Fatal(err)
	}
	report, err := Inspect(db)
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if report.Secrets.Settings != 1 {
		t.Fatalf("settings secrets = %d, want 1", report.Secrets.Settings)
	}
	if report.Secrets.Channels != 1 {
		t.Fatalf("channel secrets = %d, want 1", report.Secrets.Channels)
	}
	if report.Secrets.KeyFileCopied {
		t.Fatal("工具不应声称搬运了密钥文件")
	}
	if report.Secrets.Note == "" {
		t.Fatal("缺少处置说明")
	}
}
