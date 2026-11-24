package studiomigration

import (
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"
)

// sourceFixture 建一个带真实 Studio 账本的源库，外加若干业务表与行。
func sourceFixture(t *testing.T, name string) *gorm.DB {
	t.Helper()
	db := newSourceDB(t, name)
	loadRealLedger(t, db)
	// 目标已有的表：应判为 carry。
	for _, ddl := range []string{
		"CREATE TABLE users (id text primary key)",
		"CREATE TABLE canvas_projects (id text primary key)",
		// 目标缺少的表：应判为 need_model。
		"CREATE TABLE official_assets (id text primary key)",
		// 明确不导入的表：应进 unsupported。
		"CREATE TABLE cloud_agent_pi_sessions (id text primary key)",
	} {
		if err := db.Exec(ddl).Error; err != nil {
			t.Fatalf("create source table: %v", err)
		}
	}
	for i := 0; i < 3; i++ {
		if err := db.Exec("INSERT INTO users (id) VALUES (?)", fmt.Sprintf("u-%d", i)).Error; err != nil {
			t.Fatalf("seed users: %v", err)
		}
	}
	for i := 0; i < 2; i++ {
		if err := db.Exec("INSERT INTO canvas_projects (id) VALUES (?)", fmt.Sprintf("c-%d", i)).Error; err != nil {
			t.Fatalf("seed canvas_projects: %v", err)
		}
	}
	if err := db.Exec("INSERT INTO official_assets (id) VALUES (?)", "a").Error; err != nil {
		t.Fatalf("seed official_assets: %v", err)
	}
	if err := db.Exec("INSERT INTO cloud_agent_pi_sessions (id) VALUES (?)", "p").Error; err != nil {
		t.Fatalf("seed pi sessions: %v", err)
	}
	return db
}

// targetFixture 建一个带目标账本与部分同名表的目标库。
func targetFixture(t *testing.T, name string) *gorm.DB {
	t.Helper()
	db := newSourceDB(t, name)
	createLedger(t, db, "schema_migrations")
	for _, row := range []struct {
		version int64
		name    string
	}{
		{1, "baseline_gorm_schema"},
		{72, "referral_center"},
		{110, "agent_wake_notification"},
		{116, "studio_membership_purchase_columns"},
	} {
		if err := db.Exec(
			"INSERT INTO schema_migrations (version, name, checksum) VALUES (?, ?, ?)",
			row.version, row.name, "sha256:target",
		).Error; err != nil {
			t.Fatalf("seed target ledger v%d: %v", row.version, err)
		}
	}
	for _, ddl := range []string{
		"CREATE TABLE users (id text primary key)",
		"CREATE TABLE canvas_projects (id text primary key)",
	} {
		if err := db.Exec(ddl).Error; err != nil {
			t.Fatalf("create target table: %v", err)
		}
	}
	return db
}

func planEntry(report Report, table string) (TablePlan, bool) {
	for _, item := range report.Tables {
		if item.Table == table {
			return item, true
		}
	}
	return TablePlan{}, false
}

func unsupportedReason(report Report, item string) (string, bool) {
	for _, entry := range report.Unsupported {
		if entry.Item == item {
			return entry.Reason, true
		}
	}
	return "", false
}

func TestPlanClassifiesSourceTables(t *testing.T) {
	source := sourceFixture(t, "plan-source")
	target := targetFixture(t, "plan-target")

	report, err := Plan(source, target)
	if err != nil {
		t.Fatalf("Plan() error = %v", err)
	}
	if report.Status != StatusPassed {
		t.Fatalf("status = %q, want passed", report.Status)
	}
	if report.Phase != PhasePlan {
		t.Fatalf("phase = %q, want plan", report.Phase)
	}
	if report.SourceKind != SourceKindStudio {
		t.Fatalf("source kind = %q, want studio", report.SourceKind)
	}
	if report.SourceSchema != 110 {
		t.Fatalf("source schema = %d, want 110", report.SourceSchema)
	}
	if report.TargetSchema != 116 {
		t.Fatalf("target schema = %d, want 116", report.TargetSchema)
	}

	for _, want := range []struct {
		table       string
		rows        int64
		disposition Disposition
	}{
		{"users", 3, DispositionCarry},
		{"canvas_projects", 2, DispositionCarry},
		{"official_assets", 1, DispositionNeedModel},
	} {
		entry, ok := planEntry(report, want.table)
		if !ok {
			t.Fatalf("%s missing from plan", want.table)
		}
		if entry.Disposition != want.disposition {
			t.Fatalf("%s disposition = %q, want %q", want.table, entry.Disposition, want.disposition)
		}
		if entry.Rows != want.rows {
			t.Fatalf("%s rows = %d, want %d", want.table, entry.Rows, want.rows)
		}
	}

	if report.Counts.CarryTables != 2 || report.Counts.NeedModel != 1 {
		t.Fatalf("counts = %#v", report.Counts)
	}
	if reason, ok := unsupportedReason(report, "cloud_agent_pi_sessions"); !ok || reason == "" {
		t.Fatalf("cloud_agent_pi_sessions unsupported entry = %q, %v", reason, ok)
	}
	if _, ok := planEntry(report, "schema_migrations"); ok {
		t.Fatal("migration ledger must not appear as a data table")
	}
}

// TestPlanIsReadOnly 验证 plan 不改两个库：行数、表清单、账本在前后必须一致。
func TestPlanIsReadOnly(t *testing.T) {
	source := sourceFixture(t, "plan-readonly-source")
	target := targetFixture(t, "plan-readonly-target")

	before, err := tableRows(source)
	if err != nil {
		t.Fatalf("tableRows(source) error = %v", err)
	}
	beforeTarget, err := tableRows(target)
	if err != nil {
		t.Fatalf("tableRows(target) error = %v", err)
	}

	if _, err := Plan(source, target); err != nil {
		t.Fatalf("Plan() error = %v", err)
	}

	after, err := tableRows(source)
	if err != nil {
		t.Fatalf("tableRows(source) after error = %v", err)
	}
	if len(after) != len(before) {
		t.Fatalf("source table count changed: %d -> %d", len(before), len(after))
	}
	for table, rows := range before {
		if after[table] != rows {
			t.Fatalf("source table %s rows changed: %d -> %d", table, rows, after[table])
		}
	}
	afterTarget, err := tableRows(target)
	if err != nil {
		t.Fatalf("tableRows(target) after error = %v", err)
	}
	if len(afterTarget) != len(beforeTarget) {
		t.Fatalf("target table count changed: %d -> %d", len(beforeTarget), len(afterTarget))
	}
}

// TestPlanRefusesNonStudioSource 验证目标形态或未知形态的源库不能进入 plan。
func TestPlanRefusesNonStudioSource(t *testing.T) {
	target := targetFixture(t, "plan-refuse-target")

	worldModel := newSourceDB(t, "plan-refuse-world-model")
	createLedger(t, worldModel, "schema_migrations")
	for _, row := range []struct {
		version int64
		name    string
	}{{72, "referral_center"}, {86, "drama_cast_voice_looks"}, {110, "agent_wake_notification"}} {
		if err := worldModel.Exec(
			"INSERT INTO schema_migrations (version, name, checksum) VALUES (?, ?, ?)",
			row.version, row.name, "sha256:x",
		).Error; err != nil {
			t.Fatalf("seed world-model ledger: %v", err)
		}
	}
	if _, err := Plan(worldModel, target); !errors.Is(err, ErrUnsupportedSource) {
		t.Fatalf("Plan(world-model) error = %v, want ErrUnsupportedSource", err)
	}

	unknown := newSourceDB(t, "plan-refuse-unknown")
	createLedger(t, unknown, "schema_migrations")
	if err := unknown.Exec(
		"INSERT INTO schema_migrations (version, name, checksum) VALUES (?, ?, ?)", 1, "something_else", "sha256:x",
	).Error; err != nil {
		t.Fatalf("seed unknown ledger: %v", err)
	}
	if _, err := Plan(unknown, target); !errors.Is(err, ErrUnsupportedSource) {
		t.Fatalf("Plan(unknown) error = %v, want ErrUnsupportedSource", err)
	}
}

// TestPlanRequiresTargetLedger 验证目标库没有账本时直接失败，而不是给出「全部 need_model」
// 这种看起来成功、实际不可用的计划。
func TestPlanRequiresTargetLedger(t *testing.T) {
	source := sourceFixture(t, "plan-no-target-ledger")
	bare := newSourceDB(t, "plan-bare-target")
	if err := bare.Exec("CREATE TABLE users (id text primary key)").Error; err != nil {
		t.Fatalf("create bare target table: %v", err)
	}
	if _, err := Plan(source, bare); !errors.Is(err, ErrUnsupportedSource) {
		t.Fatalf("Plan() error = %v, want ErrUnsupportedSource", err)
	}
}
