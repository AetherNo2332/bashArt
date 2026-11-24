package studiomigration

import (
	"errors"
	"fmt"
	"strings"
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

// TestPlanReportsRequiredColumnsSourceLacks 验证 plan 在 dry run 阶段就暴露
// 「目标必填列源库给不出」，而不是等 import 写到一半才失败。
func TestPlanReportsRequiredColumnsSourceLacks(t *testing.T) {
	source := importSourceFixture(t, "required-source")
	target := importTargetFixture(t, "required-target")
	// 目标多出两个必填列，源库没有：一个 NOT NULL 无默认值，一个 NOT NULL 有默认值。
	if err := target.Exec("ALTER TABLE users ADD COLUMN must_fill text NOT NULL DEFAULT ''").Error; err != nil {
		t.Fatalf("add defaulted column: %v", err)
	}
	if err := target.Exec("CREATE TABLE required_only (id text primary key, must_fill text NOT NULL)").Error; err != nil {
		t.Fatalf("create required table: %v", err)
	}
	if err := source.Exec("CREATE TABLE required_only (id text primary key)").Error; err != nil {
		t.Fatalf("create source table: %v", err)
	}
	if err := source.Exec("INSERT INTO required_only (id) VALUES (?)", "r-1").Error; err != nil {
		t.Fatalf("seed required_only: %v", err)
	}

	report, err := Plan(source, target)
	if err != nil {
		t.Fatalf("Plan() error = %v", err)
	}
	entry, ok := planEntry(report, "required_only")
	if !ok {
		t.Fatal("required_only missing from plan")
	}
	if len(entry.RequiredMissing) != 1 || entry.RequiredMissing[0] != "must_fill" {
		t.Fatalf("requiredMissing = %v, want [must_fill]", entry.RequiredMissing)
	}
	if report.Counts.BlockedTables != 1 {
		t.Fatalf("blockedTables = %d, want 1", report.Counts.BlockedTables)
	}
	// 有默认值的必填列不算阻塞。
	users, ok := planEntry(report, "users")
	if !ok {
		t.Fatal("users missing from plan")
	}
	if len(users.RequiredMissing) != 0 {
		t.Fatalf("users requiredMissing = %v, want empty (column has a default)", users.RequiredMissing)
	}
}

// TestImportRefusesBeforeWritingWhenRequiredMissing 验证 import 在写任何数据前拒绝，
// 且目标库不被占用、不留部分数据。
func TestImportRefusesBeforeWritingWhenRequiredMissing(t *testing.T) {
	source := importSourceFixture(t, "required-import-source")
	target := importTargetFixture(t, "required-import-target")
	if err := target.Exec("CREATE TABLE required_only (id text primary key, must_fill text NOT NULL)").Error; err != nil {
		t.Fatalf("create required table: %v", err)
	}
	if err := source.Exec("CREATE TABLE required_only (id text primary key)").Error; err != nil {
		t.Fatalf("create source table: %v", err)
	}
	if err := source.Exec("INSERT INTO required_only (id) VALUES (?)", "r-1").Error; err != nil {
		t.Fatalf("seed required_only: %v", err)
	}

	_, err := Import(source, target, ImportOptions{ImportID: "run-required", ExpectedTargetSchema: 117})
	if err == nil {
		t.Fatal("Import() accepted a table whose required columns the source lacks")
	}
	if !strings.Contains(err.Error(), "required_only") || !strings.Contains(err.Error(), "must_fill") {
		t.Fatalf("error = %v, want it to name the table and column", err)
	}
	if got := countRows(t, target, "users"); got != 0 {
		t.Fatalf("target users rows = %d, want 0 (no partial write)", got)
	}
	var runs int64
	if err := target.Model(&model.StudioMigrationRun{}).Count(&runs).Error; err != nil {
		t.Fatalf("count runs: %v", err)
	}
	if runs != 0 {
		t.Fatalf("run records = %d, want 0 (target must stay unclaimed)", runs)
	}
}

// TestImportMergesTargetSeededTable 验证目标迁移自带种子行的表不按「必须为空」处理：
// 导入与种子行合并，靠 ON CONFLICT DO NOTHING 不产生重复。
func TestImportMergesTargetSeededTable(t *testing.T) {
	source := importSourceFixture(t, "seeded-source")
	target := importTargetFixture(t, "seeded-target")
	if err := target.Exec("CREATE TABLE mcp_server_templates (id text primary key, definition text not null, published integer not null default 0)").Error; err != nil {
		t.Fatalf("create target templates: %v", err)
	}
	// 目标迁移自带的种子行。
	if err := target.Exec("INSERT INTO mcp_server_templates (id, definition, published) VALUES (?, ?, ?)", "builtin-github", "{}", 1).Error; err != nil {
		t.Fatalf("seed target template: %v", err)
	}
	if err := source.Exec("CREATE TABLE mcp_server_templates (id text primary key, definition text not null)").Error; err != nil {
		t.Fatalf("create source templates: %v", err)
	}
	// 源库既有同名种子行，也有自定义模板。
	for _, id := range []string{"builtin-github", "custom-1"} {
		if err := source.Exec("INSERT INTO mcp_server_templates (id, definition) VALUES (?, ?)", id, "{}").Error; err != nil {
			t.Fatalf("seed source template %s: %v", id, err)
		}
	}

	if _, err := Import(source, target, ImportOptions{ImportID: "run-seeded", ExpectedTargetSchema: 117}); err != nil {
		t.Fatalf("Import() error = %v", err)
	}
	var count int64
	if err := target.Model(&model.SiteTrafficEvent{}).Count(&count).Error; err != nil {
		_ = count
	}
	var templates int64
	if err := target.Table("mcp_server_templates").Count(&templates).Error; err != nil {
		t.Fatalf("count templates: %v", err)
	}
	if templates != 2 {
		t.Fatalf("templates = %d, want 2 (seed row kept once + custom row)", templates)
	}
	report, err := Verify(source, target)
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	if report.Status != StatusPassed {
		t.Fatalf("verify status = %q, errors = %v", report.Status, report.CountErrors)
	}
}

// TestVerifyFlagsSourceKeysMissingFromSeededTarget 验证子集判定仍能发现缺失：
// 源库有、目标没有的主键必须报出来，而不是因为「目标有种子行」就放过。
func TestVerifyFlagsSourceKeysMissingFromSeededTarget(t *testing.T) {
	source := importSourceFixture(t, "seeded-miss-source")
	target := importTargetFixture(t, "seeded-miss-target")
	if err := target.Exec("CREATE TABLE mcp_server_templates (id text primary key, definition text not null)").Error; err != nil {
		t.Fatalf("create target templates: %v", err)
	}
	// 目标行数与源库相同，但键集合不同：只有子集判定能发现，单看行数会漏。
	for _, id := range []string{"builtin-github", "custom-2"} {
		if err := target.Exec("INSERT INTO mcp_server_templates (id, definition) VALUES (?, ?)", id, "{}").Error; err != nil {
			t.Fatalf("seed target template %s: %v", id, err)
		}
	}
	if err := source.Exec("CREATE TABLE mcp_server_templates (id text primary key, definition text not null)").Error; err != nil {
		t.Fatalf("create source templates: %v", err)
	}
	for _, id := range []string{"builtin-github", "custom-1"} {
		if err := source.Exec("INSERT INTO mcp_server_templates (id, definition) VALUES (?, ?)", id, "{}").Error; err != nil {
			t.Fatalf("seed source template %s: %v", id, err)
		}
	}
	report, err := Verify(source, target)
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	if report.Status != StatusFailed {
		t.Fatalf("status = %q, want failed", report.Status)
	}
	found := false
	for _, message := range report.CountErrors {
		if strings.Contains(message, "mcp_server_templates") && strings.Contains(message, "absent from target") {
			found = true
		}
	}
	if !found {
		t.Fatalf("countErrors = %v, want a missing-key finding for mcp_server_templates", report.CountErrors)
	}
}

// TestImportReconcilesCounters 验证自增序列表取较大值：
// 目标迁移预置的种子行（值 0）不能把源库真实计数盖掉，否则迁移后 ID 会冲突。
func TestImportReconcilesCounters(t *testing.T) {
	source := importSourceFixture(t, "counter-source")
	target := importTargetFixture(t, "counter-target")
	for _, db := range []*gorm.DB{source, target} {
		if err := db.Exec("CREATE TABLE id_sequences (name text primary key, value integer not null default 0)").Error; err != nil {
			t.Fatalf("create id_sequences: %v", err)
		}
	}
	// 目标种子：全为 0；另有一条比源库更大的值，必须保留。
	seed := []struct {
		name  string
		value int
	}{{"id:ATTEMPT", 0}, {"id:CHANNEL", 0}, {"id:BIGGER", 500}}
	for _, row := range seed {
		if err := target.Exec("INSERT INTO id_sequences (name, value) VALUES (?, ?)", row.name, row.value).Error; err != nil {
			t.Fatalf("seed target: %v", err)
		}
	}
	sourceRows := []struct {
		name  string
		value int
	}{{"id:ATTEMPT", 1029}, {"id:CHANNEL", 19}, {"id:BIGGER", 7}}
	for _, row := range sourceRows {
		if err := source.Exec("INSERT INTO id_sequences (name, value) VALUES (?, ?)", row.name, row.value).Error; err != nil {
			t.Fatalf("seed source: %v", err)
		}
	}

	if _, err := Import(source, target, ImportOptions{ImportID: "run-counter", ExpectedTargetSchema: 117}); err != nil {
		t.Fatalf("Import() error = %v", err)
	}
	want := map[string]int64{"id:ATTEMPT": 1029, "id:CHANNEL": 19, "id:BIGGER": 500}
	for name, expected := range want {
		var got int64
		if err := target.Table("id_sequences").Select("value").Where("name = ?", name).Scan(&got).Error; err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if got != expected {
			t.Fatalf("%s = %d, want %d", name, got, expected)
		}
	}
	report, err := Verify(source, target)
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	if report.Status != StatusPassed {
		t.Fatalf("verify status = %q, errors = %v", report.Status, report.CountErrors)
	}
}

// TestOrderByDependenciesPutsParentsFirst 验证外键排序：子表不能排在父表前面。
func TestOrderByDependenciesPutsParentsFirst(t *testing.T) {
	db := newSourceDB(t, "order-dependencies")
	for _, ddl := range []string{
		"CREATE TABLE z_parent (id text primary key)",
		"CREATE TABLE a_child (id text primary key, parent_id text references z_parent(id))",
	} {
		if err := db.Exec(ddl).Error; err != nil {
			t.Fatalf("create table: %v", err)
		}
	}
	tables := []TablePlan{{Table: "a_child"}, {Table: "z_parent"}}
	ordered := orderByDependencies(db, tables)
	if len(ordered) != 2 {
		t.Fatalf("ordered length = %d, want 2", len(ordered))
	}
	if ordered[0].Table != "z_parent" {
		t.Fatalf("first table = %q, want z_parent (parent before child)", ordered[0].Table)
	}
}

// TestOrderByDependenciesKeepsAlphabeticalWithoutEdges 验证无外键时保持字母序。
func TestOrderByDependenciesKeepsAlphabeticalWithoutEdges(t *testing.T) {
	db := newSourceDB(t, "order-no-edges")
	for _, ddl := range []string{
		"CREATE TABLE alpha (id text primary key)",
		"CREATE TABLE beta (id text primary key)",
	} {
		if err := db.Exec(ddl).Error; err != nil {
			t.Fatalf("create table: %v", err)
		}
	}
	tables := []TablePlan{{Table: "alpha"}, {Table: "beta"}}
	ordered := orderByDependencies(db, tables)
	if ordered[0].Table != "alpha" || ordered[1].Table != "beta" {
		t.Fatalf("order = %v, want alphabetical", []string{ordered[0].Table, ordered[1].Table})
	}
}

// TestImportArchivesRuntimeRows 验证历史运行时表在导入后被归档：
// 保留可查（审计），但不会被当成当前工作。
func TestImportArchivesRuntimeRows(t *testing.T) {
	source := importSourceFixture(t, "archive-source")
	target := importTargetFixture(t, "archive-target")
	for _, db := range []*gorm.DB{source, target} {
		if err := db.Exec("CREATE TABLE cloud_agent_executions (id text primary key, user_id text, status text, archived_at datetime)").Error; err != nil {
			t.Fatalf("create executions: %v", err)
		}
	}
	for index := 0; index < 3; index++ {
		if err := source.Exec("INSERT INTO cloud_agent_executions (id, user_id, status) VALUES (?, ?, ?)",
			"run-"+string(rune('a'+index)), "u-1", "completed").Error; err != nil {
			t.Fatalf("seed source execution: %v", err)
		}
	}

	if _, err := Import(source, target, ImportOptions{ImportID: "run-archive", ExpectedTargetSchema: 117}); err != nil {
		t.Fatalf("Import() error = %v", err)
	}
	var total, archived int64
	if err := target.Table("cloud_agent_executions").Count(&total).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if err := target.Table("cloud_agent_executions").Where("archived_at IS NOT NULL").Count(&archived).Error; err != nil {
		t.Fatalf("count archived: %v", err)
	}
	if total != 3 || archived != 3 {
		t.Fatalf("rows = %d, archived = %d, want 3 and 3", total, archived)
	}
	// 状态本身不能被改写。
	var status string
	if err := target.Table("cloud_agent_executions").Select("status").Where("id = ?", "run-a").Scan(&status).Error; err != nil {
		t.Fatalf("read status: %v", err)
	}
	if status != "completed" {
		t.Fatalf("status = %q, want completed (archive must not rewrite history)", status)
	}
}
