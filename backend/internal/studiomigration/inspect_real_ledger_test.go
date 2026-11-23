package studiomigration

import (
	"errors"
	"testing"

	"gorm.io/gorm"
)

// 这些用例跑在真实生产副本的账本上（见 fixture_real_ledger_test.go），
// 因此「按指纹识别 Studio 来源」不是按推测形态验证，而是按真实形态验证。

func loadRealLedger(t *testing.T, db *gorm.DB) {
	t.Helper()
	createLedger(t, db, "schema_migrations")
	for _, row := range studioRealLedger {
		if err := db.Exec(
			"INSERT INTO schema_migrations (version, name, checksum) VALUES (?, ?, ?)",
			row.version, row.name, row.checksum,
		).Error; err != nil {
			t.Fatalf("insert main v%d: %v", row.version, err)
		}
	}
	createLedger(t, db, "yingce_schema_migrations")
	for _, row := range studioRealYingceLedger {
		if err := db.Exec(
			"INSERT INTO yingce_schema_migrations (version, name, checksum) VALUES (?, ?, ?)",
			row.version, row.name, row.checksum,
		).Error; err != nil {
			t.Fatalf("insert yingce v%d: %v", row.version, err)
		}
	}
}

// TestInspectAcceptsRealProductionLedger 是 P6 的门禁：真实副本的账本必须被识别为
// 可转换的 Studio 来源，且没有任何阻断问题。
func TestInspectAcceptsRealProductionLedger(t *testing.T) {
	db := newSourceDB(t, "inspect-real-ledger")
	loadRealLedger(t, db)

	report, err := Inspect(db)
	if err != nil {
		t.Fatalf("Inspect() error = %v, issues = %#v", err, report.Issues)
	}
	if report.Kind != SourceKindStudio {
		t.Fatalf("kind = %q, want %q", report.Kind, SourceKindStudio)
	}
	if !report.OK() {
		t.Fatalf("report not OK: %#v", report)
	}
	if report.EntryCount != len(studioRealLedger) {
		t.Fatalf("entry count = %d, want %d", report.EntryCount, len(studioRealLedger))
	}
	if report.MaxVersion != 110 {
		t.Fatalf("max version = %d, want 110", report.MaxVersion)
	}
	if !report.YingcePresent || report.YingceCount != len(studioRealYingceLedger) || report.YingceMax != 4 {
		t.Fatalf("yingce summary = (%v, %d, %d)", report.YingcePresent, report.YingceCount, report.YingceMax)
	}
	if err := RequireStudioSource(report); err != nil {
		t.Fatalf("RequireStudioSource() error = %v", err)
	}
}

// TestRealLedgerMatchesSignature 把代码里的指纹表与真实账本逐项对齐：
// 任何一处改名都会让来源识别静默失效，所以单独断言，而不是只依赖整体通过。
func TestRealLedgerMatchesSignature(t *testing.T) {
	byVersion := make(map[int64]string, len(studioRealLedger))
	for _, row := range studioRealLedger {
		byVersion[row.version] = row.name
	}
	for version, want := range studioSignature {
		got, ok := byVersion[version]
		if !ok {
			t.Fatalf("signature v%d (%s) is absent from the real ledger", version, want)
		}
		if got != want {
			t.Fatalf("signature v%d = %q in code, real ledger has %q", version, want, got)
		}
	}
	yingceByName := make(map[int64]string, len(studioRealYingceLedger))
	for _, row := range studioRealYingceLedger {
		yingceByName[row.version] = row.name
	}
	for version, want := range yingceExpected {
		if got := yingceByName[version]; got != want {
			t.Fatalf("yingce v%d = %q in code, real ledger has %q", version, want, got)
		}
	}
}

// TestInspectRejectsRealLedgerWithMissingYingce 验证即使主账本完全正确，
// 缺独立素材账本也必须拒绝——官方素材与角色数据无法归属。
func TestInspectRejectsRealLedgerWithMissingYingce(t *testing.T) {
	db := newSourceDB(t, "inspect-real-no-yingce")
	createLedger(t, db, "schema_migrations")
	for _, row := range studioRealLedger {
		if err := db.Exec(
			"INSERT INTO schema_migrations (version, name, checksum) VALUES (?, ?, ?)",
			row.version, row.name, row.checksum,
		).Error; err != nil {
			t.Fatalf("insert main v%d: %v", row.version, err)
		}
	}
	report, err := Inspect(db)
	if !errors.Is(err, ErrUnsupportedSource) {
		t.Fatalf("Inspect() error = %v, want ErrUnsupportedSource", err)
	}
	if !hasIssue(report, IssueMissingYingceLedger) {
		t.Fatalf("issues = %#v, want %s", report.Issues, IssueMissingYingceLedger)
	}
}

// TestInspectRejectsRealLedgerTransplantedOntoTarget 模拟最危险的一种误操作：
// 把真实 Studio 账本原样塞进目标库。v72 的名字会与目标期望冲突，必须拒绝。
func TestInspectRejectsRealLedgerTransplantedOntoTarget(t *testing.T) {
	db := newSourceDB(t, "inspect-real-transplant")
	loadRealLedger(t, db)
	// 目标程序期望 v72 = referral_center；被改写后来源既不是 Studio 也不是目标。
	if err := db.Exec("UPDATE schema_migrations SET name = ? WHERE version = ?", "referral_center", 72).Error; err != nil {
		t.Fatalf("rewrite v72: %v", err)
	}
	if err := db.Exec("UPDATE schema_migrations SET name = ? WHERE version = ?", "agent_wake_notification", 110).Error; err != nil {
		t.Fatalf("rewrite v110: %v", err)
	}

	report, err := Inspect(db)
	if !errors.Is(err, ErrUnsupportedSource) {
		t.Fatalf("Inspect() error = %v, want ErrUnsupportedSource", err)
	}
	if report.Kind == SourceKindStudio && report.OK() {
		t.Fatal("a Studio ledger with target names must not be accepted as convertible")
	}
	if len(report.Issues) == 0 {
		t.Fatal("expected issues for the transplanted ledger")
	}
}
