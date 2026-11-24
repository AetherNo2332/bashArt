package database

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	canvasdoc "yingce/backend/internal/canvas/document"
	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

const legacyCanvasPayload = `{"nodes":[{"id":"n1","type":"markdown","title":"说明","metadata":{"content":"# 标题","chartKind":"bar"}}],"connections":[]}`

func canvasNodeFixture(t *testing.T, name string) *gorm.DB {
	t.Helper()
	db := openStudioPortDB(t, name)
	if err := db.AutoMigrate(&model.CanvasProject{}, &model.CanvasSnapshot{}, &model.CloudAgentCanvasMutation{}, &model.CreationRun{}); err != nil {
		t.Fatalf("migrate canvas tables: %v", err)
	}
	return db
}

func payloadOf(t *testing.T, db *gorm.DB, table, id string) map[string]any {
	t.Helper()
	var raw string
	if err := db.Table(table).Select("payload_json").Where("id = ?", id).Row().Scan(&raw); err != nil {
		t.Fatalf("read %s payload: %v", table, err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("decode %s payload: %v", table, err)
	}
	return doc
}

func firstNode(t *testing.T, doc map[string]any) map[string]any {
	t.Helper()
	nodes, ok := doc["nodes"].([]any)
	if !ok || len(nodes) == 0 {
		t.Fatalf("document has no nodes: %v", doc["nodes"])
	}
	node, ok := nodes[0].(map[string]any)
	if !ok {
		t.Fatalf("node is %T", nodes[0])
	}
	return node
}

// TestCanvasNodeModelMigrationRewritesProject 覆盖画布本体：节点归一、版本 +1、
// payload 里的 revision 被移除、更新时间戳。
func TestCanvasNodeModelMigrationRewritesProject(t *testing.T) {
	db := canvasNodeFixture(t, "canvas-nodes-project")
	project := model.CanvasProject{ID: "c1", UserID: "u1", Title: "作品", PayloadJSON: legacyCanvasPayload, Revision: 7}
	if err := db.Create(&project).Error; err != nil {
		t.Fatalf("seed project: %v", err)
	}

	if err := migrateCanvasNodeModel(db); err != nil {
		t.Fatalf("migrateCanvasNodeModel() error = %v", err)
	}

	var after model.CanvasProject
	if err := db.First(&after, "id = ?", "c1").Error; err != nil {
		t.Fatalf("read project: %v", err)
	}
	if after.Revision != 8 {
		t.Fatalf("revision = %d, want 8", after.Revision)
	}
	doc := payloadOf(t, db, "canvas_projects", "c1")
	node := firstNode(t, doc)
	if node["type"] != "text" {
		t.Fatalf("node type = %v, want text", node["type"])
	}
	if _, exists := doc["revision"]; exists {
		t.Fatal("payload still carries revision")
	}
	if _, exists := doc["updatedAt"]; !exists {
		t.Fatal("payload updatedAt was not refreshed")
	}
	meta, _ := node["metadata"].(map[string]any)
	if meta["textFormat"] != "markdown" || meta["content"] != "# 标题" {
		t.Fatalf("metadata = %v", meta)
	}
}

// TestCanvasNodeModelMigrationRewritesSnapshot 覆盖历史快照：只改表示与字节数，
// 修订号与创建时间保留。
func TestCanvasNodeModelMigrationRewritesSnapshot(t *testing.T) {
	db := canvasNodeFixture(t, "canvas-nodes-snapshot")
	created := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	snapshot := model.CanvasSnapshot{
		ID: "s1", CanvasID: "c1", UserID: "u1", Revision: 3, Title: "快照",
		PayloadJSON: legacyCanvasPayload, PayloadBytes: len(legacyCanvasPayload),
		Reason: "manual", CreatedAt: created, ContentUpdatedAt: created,
	}
	if err := db.Create(&snapshot).Error; err != nil {
		t.Fatalf("seed snapshot: %v", err)
	}

	if err := migrateCanvasNodeModel(db); err != nil {
		t.Fatalf("migrateCanvasNodeModel() error = %v", err)
	}

	var after model.CanvasSnapshot
	if err := db.First(&after, "id = ?", "s1").Error; err != nil {
		t.Fatalf("read snapshot: %v", err)
	}
	if after.Revision != 3 {
		t.Fatalf("revision = %d, want 3 (unchanged)", after.Revision)
	}
	if !after.CreatedAt.Equal(created) {
		t.Fatalf("createdAt = %v, want %v", after.CreatedAt, created)
	}
	if after.PayloadBytes != len(after.PayloadJSON) {
		t.Fatalf("payload bytes = %d, want %d", after.PayloadBytes, len(after.PayloadJSON))
	}
	if node := firstNode(t, payloadOf(t, db, "canvas_snapshots", "s1")); node["type"] != "text" {
		t.Fatalf("node type = %v, want text", node["type"])
	}
}

// TestCanvasNodeModelMigrationIsIdempotent 覆盖重复执行：已归一的数据不再变化。
func TestCanvasNodeModelMigrationIsIdempotent(t *testing.T) {
	db := canvasNodeFixture(t, "canvas-nodes-idempotent")
	if err := db.Create(&model.CanvasProject{ID: "c1", UserID: "u1", PayloadJSON: legacyCanvasPayload, Revision: 1}).Error; err != nil {
		t.Fatalf("seed project: %v", err)
	}
	if err := migrateCanvasNodeModel(db); err != nil {
		t.Fatalf("first migrate error = %v", err)
	}
	var first model.CanvasProject
	if err := db.First(&first, "id = ?", "c1").Error; err != nil {
		t.Fatal(err)
	}
	if err := migrateCanvasNodeModel(db); err != nil {
		t.Fatalf("second migrate error = %v", err)
	}
	var second model.CanvasProject
	if err := db.First(&second, "id = ?", "c1").Error; err != nil {
		t.Fatal(err)
	}
	if second.Revision != first.Revision {
		t.Fatalf("reentry bumped revision %d -> %d", first.Revision, second.Revision)
	}
	if second.PayloadJSON != first.PayloadJSON {
		t.Fatal("reentry rewrote an already migrated payload")
	}
}

// TestCanvasNodeModelMigrationRejectsRevisionOverflow 覆盖版本号越界：
// 宁可失败也不写出无法安全递增的版本。
func TestCanvasNodeModelMigrationRejectsRevisionOverflow(t *testing.T) {
	db := canvasNodeFixture(t, "canvas-nodes-overflow")
	if err := db.Create(&model.CanvasProject{ID: "c1", UserID: "u1", PayloadJSON: legacyCanvasPayload, Revision: canvasRevisionLimit}).Error; err != nil {
		t.Fatalf("seed project: %v", err)
	}
	err := migrateCanvasNodeModel(db)
	if err == nil {
		t.Fatal("revision overflow was accepted")
	}
	if !strings.Contains(err.Error(), "安全递增范围") {
		t.Fatalf("error = %v, want a revision range complaint", err)
	}
}

// TestCanvasNodeModelMigrationSkipsEmptyDatabase 覆盖空库：没有画布数据时直接返回。
func TestCanvasNodeModelMigrationSkipsEmptyDatabase(t *testing.T) {
	db := canvasNodeFixture(t, "canvas-nodes-empty")
	if err := migrateCanvasNodeModel(db); err != nil {
		t.Fatalf("migrateCanvasNodeModel() error = %v", err)
	}
}

// TestCanvasNodeModelMigrationMapsMutationHashes 覆盖 Agent 变更记录：
// 旧哈希被映射为新哈希；没有 after 文档可证明时改为 not_undoable，而不是伪造授权。
func TestCanvasNodeModelMigrationMapsMutationHashes(t *testing.T) {
	db := canvasNodeFixture(t, "canvas-nodes-mutation")
	var before map[string]any
	if err := json.Unmarshal([]byte(legacyCanvasPayload), &before); err != nil {
		t.Fatalf("decode before: %v", err)
	}
	oldHash := canvasMigrationSnapshotHashes(before)[0]

	// 同一份前快照迁移后的新哈希，用于验证 after 映射。
	migrated, _, err := canvasdoc.Canonicalize([]byte(legacyCanvasPayload))
	if err != nil {
		t.Fatalf("canonicalize: %v", err)
	}
	var afterDoc map[string]any
	if err := json.Unmarshal(migrated, &afterDoc); err != nil {
		t.Fatalf("decode migrated: %v", err)
	}
	newHash := canvasdoc.SnapshotHash(afterDoc)

	rows := []model.CloudAgentCanvasMutation{
		{ID: "m1", UserID: "u1", CanvasID: "c1", BeforeJSON: legacyCanvasPayload, BeforeSnapshotHash: oldHash, AfterSnapshotHash: oldHash, Status: "applied"},
		{ID: "m2", UserID: "u1", CanvasID: "c1", BeforeJSON: legacyCanvasPayload, BeforeSnapshotHash: oldHash, AfterSnapshotHash: "unknown-after", Status: "applied"},
	}
	for _, row := range rows {
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed mutation %s: %v", row.ID, err)
		}
	}

	if err := migrateCanvasNodeModel(db); err != nil {
		t.Fatalf("migrateCanvasNodeModel() error = %v", err)
	}

	var m1 model.CloudAgentCanvasMutation
	if err := db.First(&m1, "id = ?", "m1").Error; err != nil {
		t.Fatal(err)
	}
	if m1.BeforeSnapshotHash != newHash {
		t.Fatalf("m1 before hash not mapped: %q", m1.BeforeSnapshotHash)
	}
	if m1.AfterSnapshotHash != newHash {
		t.Fatalf("m1 after hash not mapped: %q", m1.AfterSnapshotHash)
	}
	if m1.Status != "applied" {
		t.Fatalf("m1 status = %q, want applied (undo still authorised)", m1.Status)
	}

	var m2 model.CloudAgentCanvasMutation
	if err := db.First(&m2, "id = ?", "m2").Error; err != nil {
		t.Fatal(err)
	}
	if m2.Status != "not_undoable" {
		t.Fatalf("m2 status = %q, want not_undoable", m2.Status)
	}
	if m2.BeforeJSON == legacyCanvasPayload {
		t.Fatal("m2 before_json was not migrated")
	}
}

// TestCanvasNodeModelMigrationRejectsHashMismatch 覆盖哈希不匹配：
// 无法证明原文时拒绝迁移，且不改动任何内容。
func TestCanvasNodeModelMigrationRejectsHashMismatch(t *testing.T) {
	db := canvasNodeFixture(t, "canvas-nodes-mismatch")
	row := model.CloudAgentCanvasMutation{
		ID: "m1", UserID: "u1", CanvasID: "c1",
		BeforeJSON: legacyCanvasPayload, BeforeSnapshotHash: "deadbeef", Status: "applied",
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("seed mutation: %v", err)
	}
	err := migrateCanvasNodeModel(db)
	if err == nil {
		t.Fatal("hash mismatch was accepted")
	}
	if !strings.Contains(err.Error(), "原始哈希不匹配") {
		t.Fatalf("error = %v, want a hash mismatch complaint", err)
	}
	var after model.CloudAgentCanvasMutation
	if err := db.First(&after, "id = ?", "m1").Error; err != nil {
		t.Fatal(err)
	}
	if after.BeforeJSON != legacyCanvasPayload || after.BeforeSnapshotHash != "deadbeef" {
		t.Fatal("content was modified despite the hash mismatch")
	}
}

// TestCanvasNodeModelMigrationRewritesCreationBaseline 覆盖创作批准基线：
// 内容归一、版本 +1，其它字段不变。
func TestCanvasNodeModelMigrationRewritesCreationBaseline(t *testing.T) {
	db := canvasNodeFixture(t, "canvas-nodes-creation")
	run := model.CreationRun{ID: "r1", ApprovedCanvasJSON: legacyCanvasPayload, Revision: 4}
	if err := db.Create(&run).Error; err != nil {
		t.Fatalf("seed creation run: %v", err)
	}
	if err := migrateCanvasNodeModel(db); err != nil {
		t.Fatalf("migrateCanvasNodeModel() error = %v", err)
	}
	var after model.CreationRun
	if err := db.First(&after, "id = ?", "r1").Error; err != nil {
		t.Fatal(err)
	}
	if after.Revision != 5 {
		t.Fatalf("revision = %d, want 5", after.Revision)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(after.ApprovedCanvasJSON), &doc); err != nil {
		t.Fatalf("decode baseline: %v", err)
	}
	if node := firstNode(t, doc); node["type"] != "text" {
		t.Fatalf("node type = %v, want text", node["type"])
	}
}
