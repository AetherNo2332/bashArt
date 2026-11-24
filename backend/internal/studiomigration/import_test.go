package studiomigration

import (
	"errors"
	"fmt"
	"testing"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

// importTargetFixture 建一个带 v117 进度表与部分业务表的目标库，模拟 migrate-schema 跑完的目标。
func importTargetFixture(t *testing.T, name string) *gorm.DB {
	t.Helper()
	db := newSourceDB(t, name)
	createLedger(t, db, "schema_migrations")
	for _, row := range []struct {
		version int64
		name    string
	}{{1, "baseline_gorm_schema"}, {72, "referral_center"}, {110, "agent_wake_notification"}, {117, "studio_migration_progress"}} {
		if err := db.Exec(
			"INSERT INTO schema_migrations (version, name, checksum) VALUES (?, ?, ?)",
			row.version, row.name, "sha256:target",
		).Error; err != nil {
			t.Fatalf("seed target ledger v%d: %v", row.version, err)
		}
	}
	if err := db.AutoMigrate(&model.StudioMigrationRun{}, &model.StudioMigrationBatch{}); err != nil {
		t.Fatalf("migrate progress tables: %v", err)
	}
	for _, ddl := range []string{
		"CREATE TABLE users (id text primary key, username text, note text)",
		"CREATE TABLE canvas_projects (id text primary key, name text)",
	} {
		if err := db.Exec(ddl).Error; err != nil {
			t.Fatalf("create target table: %v", err)
		}
	}
	return db
}

// importSourceFixture 建一个带真实账本与可导入业务表的源库。
func importSourceFixture(t *testing.T, name string) *gorm.DB {
	t.Helper()
	db := newSourceDB(t, name)
	loadRealLedger(t, db)
	if err := db.Exec("CREATE TABLE users (id text primary key, username text, studio_only text)").Error; err != nil {
		t.Fatalf("create source users: %v", err)
	}
	if err := db.Exec("CREATE TABLE canvas_projects (id text primary key, name text)").Error; err != nil {
		t.Fatalf("create source canvas_projects: %v", err)
	}
	for index := 0; index < 7; index++ {
		if err := db.Exec(
			"INSERT INTO users (id, username, studio_only) VALUES (?, ?, ?)",
			fmt.Sprintf("u-%d", index), fmt.Sprintf("name-%d", index), "x",
		).Error; err != nil {
			t.Fatalf("seed users: %v", err)
		}
	}
	for index := 0; index < 3; index++ {
		if err := db.Exec("INSERT INTO canvas_projects (id, name) VALUES (?, ?)",
			fmt.Sprintf("c-%d", index), fmt.Sprintf("proj-%d", index)).Error; err != nil {
			t.Fatalf("seed canvas_projects: %v", err)
		}
	}
	return db
}

func countRows(t *testing.T, db *gorm.DB, table string) int64 {
	t.Helper()
	var rows int64
	if err := db.Table(quoteIdentifier(db, table)).Count(&rows).Error; err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return rows
}

func TestImportCopiesCarryTables(t *testing.T) {
	source := importSourceFixture(t, "import-copy-source")
	target := importTargetFixture(t, "import-copy-target")

	report, err := Import(source, target, ImportOptions{ImportID: "run-1", BatchSize: 3, ExpectedTargetSchema: 117})
	if err != nil {
		t.Fatalf("Import() error = %v", err)
	}
	if report.Status != StatusPassed || report.Phase != PhaseImport {
		t.Fatalf("report = %#v", report)
	}
	if got := countRows(t, target, "users"); got != 7 {
		t.Fatalf("target users rows = %d, want 7", got)
	}
	if got := countRows(t, target, "canvas_projects"); got != 3 {
		t.Fatalf("target canvas_projects rows = %d, want 3", got)
	}
	// 源表独有列不导入，目标列保持可空。
	var note any
	if err := target.Table("users").Select("note").Where("id = ?", "u-0").Row().Scan(&note); err != nil {
		t.Fatalf("read note: %v", err)
	}
	if note != nil {
		t.Fatalf("note = %v, want NULL for a column the source does not have", note)
	}

	var run model.StudioMigrationRun
	if err := target.First(&run, "import_id = ?", "run-1").Error; err != nil {
		t.Fatalf("read run: %v", err)
	}
	if run.Status != model.StudioMigrationCompleted {
		t.Fatalf("run status = %q, want completed", run.Status)
	}
	var batches []model.StudioMigrationBatch
	if err := target.Find(&batches).Error; err != nil {
		t.Fatalf("read batches: %v", err)
	}
	if len(batches) != 2 {
		t.Fatalf("batch rows = %d, want 2", len(batches))
	}
}

// TestImportIsIdempotentOnRerun 验证同一个 ImportID 重跑不产生重复行。
func TestImportIsIdempotentOnRerun(t *testing.T) {
	source := importSourceFixture(t, "import-rerun-source")
	target := importTargetFixture(t, "import-rerun-target")

	for attempt := 0; attempt < 2; attempt++ {
		if _, err := Import(source, target, ImportOptions{ImportID: "run-1", BatchSize: 2, ExpectedTargetSchema: 117}); err != nil {
			t.Fatalf("Import() attempt %d error = %v", attempt, err)
		}
	}
	if got := countRows(t, target, "users"); got != 7 {
		t.Fatalf("target users rows = %d after rerun, want 7", got)
	}
	if got := countRows(t, target, "canvas_projects"); got != 3 {
		t.Fatalf("target canvas_projects rows = %d after rerun, want 3", got)
	}
}

// TestImportRefusesForeignImportID 验证目标库已被别的导入占用时拒绝再来一次。
func TestImportRefusesForeignImportID(t *testing.T) {
	source := importSourceFixture(t, "import-foreign-source")
	target := importTargetFixture(t, "import-foreign-target")

	if _, err := Import(source, target, ImportOptions{ImportID: "run-1", ExpectedTargetSchema: 117}); err != nil {
		t.Fatalf("first Import() error = %v", err)
	}
	_, err := Import(source, target, ImportOptions{ImportID: "run-2", ExpectedTargetSchema: 117})
	if !errors.Is(err, ErrTargetNotEmpty) {
		t.Fatalf("second Import() error = %v, want ErrTargetNotEmpty", err)
	}
}

// TestImportRefusesNonEmptyTarget 验证第一次导入前目标库已有业务数据时拒绝写入。
func TestImportRefusesNonEmptyTarget(t *testing.T) {
	source := importSourceFixture(t, "import-nonempty-source")
	target := importTargetFixture(t, "import-nonempty-target")
	if err := target.Exec("INSERT INTO users (id, username) VALUES (?, ?)", "existing", "existing").Error; err != nil {
		t.Fatalf("seed target user: %v", err)
	}
	_, err := Import(source, target, ImportOptions{ImportID: "run-1", ExpectedTargetSchema: 117})
	if !errors.Is(err, ErrTargetNotEmpty) {
		t.Fatalf("Import() error = %v, want ErrTargetNotEmpty", err)
	}
	if got := countRows(t, target, "users"); got != 1 {
		t.Fatalf("target users rows = %d, want the pre-existing 1", got)
	}
}

// TestImportRefusesTableNeedingModel 验证目标缺表且源库有数据时整体失败，不导一半。
func TestImportRefusesTableNeedingModel(t *testing.T) {
	source := importSourceFixture(t, "import-needmodel-source")
	if err := source.Exec("CREATE TABLE official_assets (id text primary key)").Error; err != nil {
		t.Fatalf("create source official_assets: %v", err)
	}
	if err := source.Exec("INSERT INTO official_assets (id) VALUES (?)", "a-1").Error; err != nil {
		t.Fatalf("seed official_assets: %v", err)
	}
	target := importTargetFixture(t, "import-needmodel-target")

	_, err := Import(source, target, ImportOptions{ImportID: "run-1", ExpectedTargetSchema: 117})
	if err == nil {
		t.Fatal("Import() accepted a source with an unmodelled table")
	}
	if got := countRows(t, target, "users"); got != 0 {
		t.Fatalf("failed import still wrote %d user rows", got)
	}
}

// TestImportRejectsSchemaMismatch 验证目标结构版本不符时拒绝，避免往半迁移的库写数据。
func TestImportRejectsSchemaMismatch(t *testing.T) {
	source := importSourceFixture(t, "import-schema-source")
	target := importTargetFixture(t, "import-schema-target")
	_, err := Import(source, target, ImportOptions{ImportID: "run-1", ExpectedTargetSchema: 999})
	if err == nil {
		t.Fatal("Import() accepted a mismatched target schema")
	}
	if got := countRows(t, target, "users"); got != 0 {
		t.Fatalf("mismatched import still wrote %d user rows", got)
	}
}

// TestImportRejectsNonStudioSource 验证来源不对时连目标都不碰。
func TestImportRejectsNonStudioSource(t *testing.T) {
	worldModel := newSourceDB(t, "import-wm-source")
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
	target := importTargetFixture(t, "import-wm-target")
	if _, err := Import(worldModel, target, ImportOptions{ImportID: "run-1", ExpectedTargetSchema: 117}); !errors.Is(err, ErrUnsupportedSource) {
		t.Fatalf("Import() error = %v, want ErrUnsupportedSource", err)
	}
}
