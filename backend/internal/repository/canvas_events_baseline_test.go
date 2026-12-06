package repository

// canvas 命令事件"改造前行为基线"特征测试（PR189 D1 / SA-9，仅新增测试，不改生产代码）。
//
// 纪律（设计文档 docs/design/canvas-command-events-public-read.md 裁决 D1-11 / 隔离 VM）：
// 本地只允许 gofmt / go build / go vet 静态检查，go test 一律在用户隔离测试 VM 执行；
// 本文件在本地不构成"测试通过"的证据。
//
// 断言目标是 D1 改造前的现状行为：D1 只新增公共读面（SA-8 切片），不改变本文件锁定的
// 通知合并、事件持久化、legacy 投影内嵌字段、删画布零清理与回执回填语义。
// 若 D1 实施后本文件失败，说明写面/存储面行为漂移，须先裁决再继续，而不是顺手改断言。
//
// 现状证据索引：设计文档 §2 现状基线；本地稿 gap-verification.md（SA-3，e/f/j/k 条）与
// d1-design-recon.md（SA-7，§1.2/§2）——实施会话本地证据链稿（不入库，路径见施工台账）。
// 行号以基线树 HEAD 95d23e933 为准。

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	eventsBaselineUser   = "owner"
	eventsBaselineCanvas = "canvas"
)

// eventsBaselineDB 建独立 SQLite 库，照抄同包 repository_projects_projection_test.go:18-41
// 的 fixture 模式（Silent logger + 单连接避免嵌套保存点死锁 + 迁移全部命令表）。
func eventsBaselineDB(t *testing.T) (*gorm.DB, *Repository) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "canvas-events-baseline.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(
		&model.User{}, &model.Task{},
		&model.CanvasProject{}, &model.CanvasEditLease{}, &model.CanvasSnapshot{}, &model.CanvasSnapshotResource{},
		&model.CanvasShare{}, &model.CanvasUnitLink{},
		&model.CanvasDocumentEpoch{}, &model.CanvasEntity{}, &model.CanvasField{}, &model.CanvasEntityVersion{},
		&model.CanvasCommandReceipt{}, &model.CanvasCommandEvent{}, &model.CanvasActorHistory{},
		&model.CanvasCommandResource{}, &model.CanvasCreateReceipt{},
	); err != nil {
		t.Fatal(err)
	}
	return db, New(db)
}

// eventsBaselineSeedCanvas 按 seedProjectionCanvas 的方式种一个 rev1 画布
// （repository_projects_projection_test.go:43-52）：UpsertCanvasDocument 建分支 +
// legacy 投影产生首个换代事件（seq 1、新 epoch id）。
func eventsBaselineSeedCanvas(t *testing.T, repo *Repository) *model.CanvasProject {
	t.Helper()
	canvas := &model.CanvasProject{ID: eventsBaselineCanvas, UserID: eventsBaselineUser, Title: "分镜"}
	payload := `{"id":"canvas","title":"分镜","nodes":[{"id":"n1"}]}`
	if err := repo.UpsertCanvasDocument(canvas, decodeCanvasTestDoc(t, payload)); err != nil {
		t.Fatal(err)
	}
	if canvas.Revision != 1 {
		t.Fatalf("seed canvas revision = %d, want 1", canvas.Revision)
	}
	return canvas
}

// eventsBaselineLoad 取当前行与装配文档（后续写入的 CAS 基线）。
func eventsBaselineLoad(t *testing.T, repo *Repository) (*model.CanvasProject, map[string]any) {
	t.Helper()
	row, _, doc, err := repo.CanvasDocumentMap(eventsBaselineUser, eventsBaselineCanvas)
	if err != nil {
		t.Fatal(err)
	}
	return row, doc
}

func eventsBaselineEpoch(t *testing.T, repo *Repository) model.CanvasDocumentEpoch {
	t.Helper()
	epoch, err := repo.CommandEpoch(eventsBaselineUser, eventsBaselineCanvas)
	if err != nil {
		t.Fatal(err)
	}
	return *epoch
}

func eventsBaselineRows(t *testing.T, db *gorm.DB) []model.CanvasCommandEvent {
	t.Helper()
	rows := []model.CanvasCommandEvent{}
	if err := db.Where("canvas_id = ?", eventsBaselineCanvas).Order("sequence ASC").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	return rows
}

func eventsBaselineCountWhere(t *testing.T, db *gorm.DB, value any, query string, args ...any) int64 {
	t.Helper()
	var count int64
	tx := db.Model(value)
	if query != "" {
		tx = tx.Where(query, args...)
	}
	if err := tx.Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	return count
}

func eventsBaselineEventJSON(t *testing.T, raw string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("decode event json: %v", err)
	}
	return out
}

// TestBaseline_CanvasChangeMergeKeepsHighestRevision 锁定：同一外层事务内同一画布多次变更
// → 提交后只回放一条通知，且 revision 是本次提交产生的最高者；落库 revision 与之一致。
// 来源：backend/internal/repository/canvas_change_notifications.go:52-57（更高 revision 整体
// 替换）、:87-99（缓冲在外层事务提交成功后才回放 notifier）；生产触发路径经
// repository_assets_canvases.go:160/175 canvasRevisionChanged → RecordCanvasChange。
func TestBaseline_CanvasChangeMergeKeepsHighestRevision(t *testing.T) {
	_, repo := eventsBaselineDB(t)
	eventsBaselineSeedCanvas(t, repo)
	var captured []CanvasChange
	notified := repo.WithCanvasChangeNotifier(func(change CanvasChange) { captured = append(captured, change) })
	doc1 := map[string]any{"id": "canvas", "title": "一稿", "nodes": []any{map[string]any{"id": "n1"}}}
	doc2 := map[string]any{"id": "canvas", "title": "二稿", "nodes": []any{map[string]any{"id": "n1"}}}
	err := notified.Transaction(func(tx *Repository) error {
		current, err := tx.CanvasProjectForUser(eventsBaselineUser, eventsBaselineCanvas)
		if err != nil {
			return err
		}
		first := *current
		first.Title = "一稿"
		if err := tx.UpsertCanvasDocument(&first, doc1); err != nil {
			return err
		}
		second := first
		second.Title = "二稿"
		return tx.UpsertCanvasDocument(&second, doc2)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(captured) != 1 {
		t.Fatalf("outer commit replayed %d notifications, want exactly 1 per canvas", len(captured))
	}
	epoch := eventsBaselineEpoch(t, notified)
	if got := captured[0]; got.UserID != eventsBaselineUser || got.CanvasID != eventsBaselineCanvas {
		t.Fatalf("merged notification belongs to %q/%q, want %q/%q", got.UserID, got.CanvasID, eventsBaselineUser, eventsBaselineCanvas)
	}
	if captured[0].Revision != 3 || captured[0].Revision != epoch.EventSeq {
		t.Fatalf("merged revision = %d, want the highest produced revision 3 (epoch eventSeq %d)", captured[0].Revision, epoch.EventSeq)
	}
	if captured[0].Actor != CanvasChangeActorBrowser {
		t.Fatalf("merged actor = %q, want %q (upsert 路径归属)", captured[0].Actor, CanvasChangeActorBrowser)
	}
	stored, err := notified.CanvasProjectForUser(eventsBaselineUser, eventsBaselineCanvas)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Revision != 3 {
		t.Fatalf("stored revision = %d, want 3", stored.Revision)
	}
}

// TestBaseline_CanvasChangeSameRevisionMergesNonEmptyFields 锁定：同 revision 合并时逐字段
// "非空覆盖"——后到的非空字段覆盖，空串/零值不覆盖既有值；合并键只看 (userID, canvasID)，
// 不同画布互不合并。
// 来源：canvas_change_notifications.go:15-24（CanvasChange 结构）、:26（合并键）、:57-78
// （同 revision 字段级合并）。这里直接调用导出的 RecordCanvasChange（:36-38，与
// SaveCanvasCommandRow 内部 :324 同一入口），不经过写库以确定性地构造缓冲条目。
func TestBaseline_CanvasChangeSameRevisionMergesNonEmptyFields(t *testing.T) {
	_, repo := eventsBaselineDB(t)
	eventsBaselineSeedCanvas(t, repo)
	var captured []CanvasChange
	notified := repo.WithCanvasChangeNotifier(func(change CanvasChange) { captured = append(captured, change) })
	err := notified.Transaction(func(tx *Repository) error {
		tx.RecordCanvasChange(CanvasChange{UserID: eventsBaselineUser, CanvasID: eventsBaselineCanvas, Revision: 7, Actor: "agent", Surface: CanvasChangeSurfaceAgent, OperationID: "op-a", DocumentEpoch: "ep-1", EventSeq: 4, ChangesJSON: `{"entities":[]}`})
		tx.RecordCanvasChange(CanvasChange{UserID: eventsBaselineUser, CanvasID: eventsBaselineCanvas, Revision: 7, Actor: CanvasChangeActorBrowser, DocumentEpoch: "ep-2"})
		tx.RecordCanvasChange(CanvasChange{UserID: eventsBaselineUser, CanvasID: "other", Revision: 1})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(captured) != 2 {
		t.Fatalf("captured %d notifications, want 2 (one per canvas key)", len(captured))
	}
	var merged, other *CanvasChange
	for i := range captured {
		if captured[i].CanvasID == eventsBaselineCanvas {
			merged = &captured[i]
		} else {
			other = &captured[i]
		}
	}
	if merged == nil || other == nil || other.CanvasID != "other" || other.Revision != 1 {
		t.Fatalf("separate canvas not merged independently: %+v", captured)
	}
	want := CanvasChange{UserID: eventsBaselineUser, CanvasID: eventsBaselineCanvas, Revision: 7, Actor: CanvasChangeActorBrowser, Surface: CanvasChangeSurfaceAgent, OperationID: "op-a", DocumentEpoch: "ep-2", EventSeq: 4, ChangesJSON: `{"entities":[]}`}
	if *merged != want {
		t.Fatalf("same-revision merge = %+v, want %+v (非空覆盖/零值保留)", *merged, want)
	}
}

// TestBaseline_CanvasChangeRollbackEmitsNothing 锁定：外层事务回滚 → 缓冲丢弃、零回放，
// 且同事务内的画布写与事件一并回滚。
// 来源：canvas_change_notifications.go:94-98（err != nil 时跳过回放循环）。
func TestBaseline_CanvasChangeRollbackEmitsNothing(t *testing.T) {
	db, repo := eventsBaselineDB(t)
	eventsBaselineSeedCanvas(t, repo)
	var captured []CanvasChange
	notified := repo.WithCanvasChangeNotifier(func(change CanvasChange) { captured = append(captured, change) })
	sentinel := errors.New("outer rollback")
	err := notified.Transaction(func(tx *Repository) error {
		current, err := tx.CanvasProjectForUser(eventsBaselineUser, eventsBaselineCanvas)
		if err != nil {
			return err
		}
		first := *current
		first.Title = "回滚稿"
		doc := map[string]any{"id": "canvas", "title": "回滚稿", "nodes": []any{map[string]any{"id": "n1"}}}
		if err := tx.UpsertCanvasDocument(&first, doc); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("Transaction err = %v, want sentinel", err)
	}
	if len(captured) != 0 {
		t.Fatalf("rollback replayed %d notifications, want 0", len(captured))
	}
	stored, err := notified.CanvasProjectForUser(eventsBaselineUser, eventsBaselineCanvas)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Revision != 1 {
		t.Fatalf("stored revision = %d after rollback, want 1", stored.Revision)
	}
	if rows := eventsBaselineRows(t, db); len(rows) != 1 || rows[0].Sequence != 1 {
		t.Fatalf("events after rollback = %+v, want only the seeded seq-1 event", rows)
	}
	if epoch := eventsBaselineEpoch(t, notified); epoch.EventSeq != 1 {
		t.Fatalf("epoch eventSeq = %d after rollback, want 1", epoch.EventSeq)
	}
}

// TestBaseline_EventSequenceMonotonicAcrossProjectionWrites 锁定：经 legacy 投影路径
// （browser UpsertCanvasDocument）落库后，CanvasCommandEvent 按 (canvas_id, sequence)
// 连续递增，事件行 epoch 标签一致（无换代流程），EventJSON.eventSeq 与 sequence 列一致，
// operationId 形如 legacy:<revision>:<eventSeq>。
// 来源：canvas_command_projection.go:55（epoch.EventSeq++）、:79（op 格式）、:160（事件体
// eventSeq）、:178（落库行）；查询语义 canvas_commands.go:128-131（sequence > after 升序）。
func TestBaseline_EventSequenceMonotonicAcrossProjectionWrites(t *testing.T) {
	db, repo := eventsBaselineDB(t)
	eventsBaselineSeedCanvas(t, repo)
	for _, title := range []string{"二稿", "三稿"} {
		row, doc := eventsBaselineLoad(t, repo)
		after := *row
		after.Title = title
		doc["title"] = title
		if err := repo.UpsertCanvasDocument(&after, doc); err != nil {
			t.Fatal(err)
		}
	}
	epoch := eventsBaselineEpoch(t, repo)
	if epoch.EventSeq != 3 {
		t.Fatalf("epoch eventSeq = %d, want 3 after seed+2 writes", epoch.EventSeq)
	}
	rows := eventsBaselineRows(t, db)
	if len(rows) != 3 {
		t.Fatalf("event rows = %d, want 3", len(rows))
	}
	for i, row := range rows {
		if row.Sequence != int64(i+1) {
			t.Fatalf("sequences not contiguous ascending: %+v", rows)
		}
		if row.OwnerID != eventsBaselineUser || row.Epoch != epoch.Epoch {
			t.Fatalf("event %d owner/epoch = %q/%q, want %q/%q (no rotation in this flow)", i, row.OwnerID, row.Epoch, eventsBaselineUser, epoch.Epoch)
		}
		event := eventsBaselineEventJSON(t, row.EventJSON)
		if seq, _ := event["eventSeq"].(float64); int64(seq) != row.Sequence {
			t.Fatalf("event %d embedded eventSeq = %v, want sequence column %d", i, event["eventSeq"], row.Sequence)
		}
		if want := fmt.Sprintf("legacy:%d:%d", i+1, i+1); event["operationId"] != want {
			t.Fatalf("event %d operationId = %v, want %q", i, event["operationId"], want)
		}
	}
	tail, err := repo.CommandEvents(eventsBaselineUser, eventsBaselineCanvas, 2, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(tail) != 1 || tail[0].Sequence != 3 {
		t.Fatalf("cursor query (after=2) = %+v, want only seq 3", tail)
	}
}

// TestBaseline_EpochRotationKeepsSequenceMonotonic 锁定 fixture 可复现的 epoch 轮换路径：
// 首次删除产生墓碑事件但**不**轮换 epoch（画布行尚在删除事务内、 Deleted 判断在写入前）；
// 同 ID 复活（重新建 canvas_projects 行 + 整份保存）触发 epoch id 轮换，eventSeq 跨代恒增
// 不归零；历史事件行保留旧 epoch 标签，新事件行用新标签；墓碑与复活事件都内嵌 reset 快照。
// 来源：canvas_command_projection.go:48-56（轮换条件与 EventSeq++）、:171-173（reset 内嵌）；
// 同语义的命令侧证据 document_commit.go:369-378/424-430（本地稿 d1-design-recon.md §1.2 结论性
// 事实：eventSeq 画布内全局单调、轮换不清零）。
// 局限：commands/history.go:362 的 restore 轮换不在本包 fixture 可达（需要 commands 服务栈），
// 由 events_read_baseline/commands 侧既有测试与本文件删除复活路径共同覆盖轮换语义。
func TestBaseline_EpochRotationKeepsSequenceMonotonic(t *testing.T) {
	db, repo := eventsBaselineDB(t)
	eventsBaselineSeedCanvas(t, repo)
	first := eventsBaselineEpoch(t, repo)
	if err := repo.DeleteCanvasProject(eventsBaselineUser, eventsBaselineCanvas); err != nil {
		t.Fatal(err)
	}
	tomb := eventsBaselineEpoch(t, repo)
	if tomb.Epoch != first.Epoch || !tomb.Deleted || tomb.EventSeq != 2 {
		t.Fatalf("epoch after first delete = %+v, want same epoch %q, Deleted=true, EventSeq=2", tomb, first.Epoch)
	}
	revived := &model.CanvasProject{ID: eventsBaselineCanvas, UserID: eventsBaselineUser, Title: "复活"}
	doc := map[string]any{"id": "canvas", "title": "复活", "nodes": []any{map[string]any{"id": "n1"}}}
	if err := repo.UpsertCanvasDocument(revived, doc); err != nil {
		t.Fatal(err)
	}
	if revived.Revision != 1 {
		t.Fatalf("revived canvas revision = %d, want 1 (create branch)", revived.Revision)
	}
	third := eventsBaselineEpoch(t, repo)
	if third.Epoch == first.Epoch {
		t.Fatal("epoch id did not rotate on revival (canvas_command_projection.go:48-54)")
	}
	if third.EventSeq != 3 {
		t.Fatalf("eventSeq = %d after rotation, want monotonic continuation 3 (never reset to zero)", third.EventSeq)
	}
	if third.Deleted {
		t.Fatal("epoch still flagged deleted after revival")
	}
	rows := eventsBaselineRows(t, db)
	if len(rows) != 3 {
		t.Fatalf("event rows = %d, want 3 (seed, tombstone, revival)", len(rows))
	}
	for i, row := range rows {
		if row.Sequence != int64(i+1) {
			t.Fatalf("sequences not monotonic across rotation: %+v", rows)
		}
	}
	if rows[0].Epoch != first.Epoch || rows[1].Epoch != first.Epoch || rows[2].Epoch != third.Epoch {
		t.Fatalf("epoch labels: old rows %q/%q want %q, new row %q want %q", rows[0].Epoch, rows[1].Epoch, first.Epoch, rows[2].Epoch, third.Epoch)
	}
	tombstoneEvent := eventsBaselineEventJSON(t, rows[1].EventJSON)
	reset, ok := tombstoneEvent["reset"].(map[string]any)
	if !ok {
		t.Fatal("tombstone event lacks embedded reset snapshot (canvas_command_projection.go:171-173)")
	}
	if docMap, _ := reset["document"].(map[string]any); docMap["_deleted"] != true {
		t.Fatalf("tombstone reset document _deleted = %v, want true", docMap["_deleted"])
	}
	if reset["documentEpoch"] != first.Epoch {
		t.Fatalf("tombstone reset documentEpoch = %v, want %q", reset["documentEpoch"], first.Epoch)
	}
	revivalEvent := eventsBaselineEventJSON(t, rows[2].EventJSON)
	if revivalReset, ok := revivalEvent["reset"].(map[string]any); !ok {
		t.Fatal("revival event (newEpoch) lacks embedded reset snapshot")
	} else if revivalReset["documentEpoch"] != third.Epoch {
		t.Fatalf("revival reset documentEpoch = %v, want %q", revivalReset["documentEpoch"], third.Epoch)
	}
}

// TestBaseline_LegacyProjectionEventEmbedsInternalFields 锁定 legacy 投影事件 JSON 的存储现状形状：
// clientId="legacy"、actorId=画布所有者、entityVersions/entityGenerations/protocolVersion 内嵌，
// operationId=legacy:<revision>:<eventSeq>；换代（首个投影）事件内嵌完整 reset 快照（固定 8 键），
// 同代事件不内嵌 reset；Agent 全量写经投影时归属字段被覆写为 actorKind=agent、
// clientId=agent:<runID>、actorId=agent.UserID。
// 来源：canvas_command_projection.go:158（快照结构）、:160（事件体）、:161-170（agent 覆写）、
// :171-173（reset 条件内嵌）、:79（op 格式）。D1 公共投影将剥离这些字段（设计文档 §3.4 排除清单），
// 本测试保证"存储现状不变"：D1 不得回头改写既有事件行或其内嵌形状。
func TestBaseline_LegacyProjectionEventEmbedsInternalFields(t *testing.T) {
	db, repo := eventsBaselineDB(t)
	eventsBaselineSeedCanvas(t, repo)
	epoch := eventsBaselineEpoch(t, repo)
	row, doc := eventsBaselineLoad(t, repo)
	browser := *row
	browser.Title = "浏览器稿"
	doc["title"] = "浏览器稿"
	if err := repo.UpsertCanvasDocument(&browser, doc); err != nil {
		t.Fatal(err)
	}
	agentRow, oldDoc := eventsBaselineLoad(t, repo)
	agentAfter := *agentRow
	newDoc := maps.Clone(oldDoc)
	newDoc["title"] = "Agent 稿"
	actor := AgentActor{RunID: "run-1", UserID: eventsBaselineUser}
	if err := repo.SaveAgentCanvasDocument(agentRow, &agentAfter, oldDoc, newDoc, actor, nil); err != nil {
		t.Fatal(err)
	}
	if agentAfter.Revision != 3 {
		t.Fatalf("agent write revision = %d, want 3", agentAfter.Revision)
	}
	rows := eventsBaselineRows(t, db)
	if len(rows) != 3 {
		t.Fatalf("event rows = %d, want 3", len(rows))
	}
	seedEvent := eventsBaselineEventJSON(t, rows[0].EventJSON)
	if seedEvent["protocolVersion"] != float64(1) || seedEvent["canvasId"] != eventsBaselineCanvas {
		t.Fatalf("seed event header = %v/%v, want protocolVersion 1 / canvasId %q", seedEvent["protocolVersion"], seedEvent["canvasId"], eventsBaselineCanvas)
	}
	if seedEvent["clientId"] != "legacy" || seedEvent["actorId"] != eventsBaselineUser {
		t.Fatalf("seed event clientId/actorId = %v/%v, want legacy/%s (canvas_command_projection.go:160)", seedEvent["clientId"], seedEvent["actorId"], eventsBaselineUser)
	}
	if seedEvent["operationId"] != "legacy:1:1" || seedEvent["revision"] != float64(1) || seedEvent["eventSeq"] != float64(1) || seedEvent["documentEpoch"] != epoch.Epoch {
		t.Fatalf("seed event identity = op %v rev %v seq %v epoch %v, want legacy:1:1/1/1/%q", seedEvent["operationId"], seedEvent["revision"], seedEvent["eventSeq"], seedEvent["documentEpoch"], epoch.Epoch)
	}
	if versions, ok := seedEvent["entityVersions"].(map[string]any); !ok || len(versions) == 0 {
		t.Fatalf("seed event entityVersions = %v, want non-empty map", seedEvent["entityVersions"])
	}
	if generations, ok := seedEvent["entityGenerations"].(map[string]any); !ok || len(generations) == 0 {
		t.Fatalf("seed event entityGenerations = %v, want non-empty map", seedEvent["entityGenerations"])
	}
	reset, ok := seedEvent["reset"].(map[string]any)
	if !ok {
		t.Fatal("first-generation (newEpoch) event lacks embedded reset snapshot")
	}
	for _, key := range []string{"protocolVersion", "canvasId", "documentEpoch", "revision", "eventSeq", "document", "entityVersions", "entityGenerations"} {
		if _, exists := reset[key]; !exists {
			t.Fatalf("reset snapshot missing key %q (canvas_command_projection.go:158)", key)
		}
	}
	if len(reset) != 8 {
		t.Fatalf("reset snapshot has %d keys, want exactly the 8 snapshot keys: %+v", len(reset), reset)
	}
	if docMap, _ := reset["document"].(map[string]any); docMap["title"] != "分镜" {
		t.Fatalf("reset document title = %v, want 分镜 (raw next doc, not assembled)", docMap["title"])
	}
	browserEvent := eventsBaselineEventJSON(t, rows[1].EventJSON)
	if raw, exists := browserEvent["reset"]; exists {
		t.Fatalf("same-generation event embeds reset (%v), want none (canvas_command_projection.go:171 guard)", raw)
	}
	if browserEvent["operationId"] != "legacy:2:2" || browserEvent["clientId"] != "legacy" {
		t.Fatalf("browser event identity = op %v clientId %v, want legacy:2:2/legacy", browserEvent["operationId"], browserEvent["clientId"])
	}
	agentEvent := eventsBaselineEventJSON(t, rows[2].EventJSON)
	if agentEvent["actorKind"] != "agent" || agentEvent["clientId"] != "agent:run-1" || agentEvent["actorId"] != eventsBaselineUser {
		t.Fatalf("agent event attribution = kind %v clientId %v actorId %v, want agent/agent:run-1/%s (canvas_command_projection.go:161-170)", agentEvent["actorKind"], agentEvent["clientId"], agentEvent["actorId"], eventsBaselineUser)
	}
	if agentEvent["operationId"] != "legacy:3:3" || agentEvent["protocolVersion"] != float64(1) {
		t.Fatalf("agent event identity = op %v protocol %v, want legacy:3:3/1", agentEvent["operationId"], agentEvent["protocolVersion"])
	}
	if _, ok := agentEvent["entityVersions"].(map[string]any); !ok {
		t.Fatalf("agent event entityVersions = %v, want map", agentEvent["entityVersions"])
	}
	if _, ok := agentEvent["entityGenerations"].(map[string]any); !ok {
		t.Fatalf("agent event entityGenerations = %v, want map", agentEvent["entityGenerations"])
	}
	if _, exists := agentEvent["reset"]; exists {
		t.Fatal("agent same-generation event unexpectedly embeds reset")
	}
}

// TestBaseline_SaveCanvasCommandRowPersistsEventAndNotifiesSurface 锁定写核路径：
// SaveCanvasCommandRow 在同一事务内 CAS bump revision、按 (canvas_id, epoch.eventSeq) 落库事件、
// 并把 Actor/Surface/OperationID/DocumentEpoch/EventSeq/ChangesJSON 全量带入 post-commit 通知；
// epoch 行推进是调用方（命令层）的职责，写核本身不写 epoch 行。事件归属校验失败
// （CanvasID/OwnerID 与画布不一致）→ 整体事务回滚：revision 不变、无事件、无通知。
// 来源：canvas_commands.go:279-349（写核）、:324-334（通知载荷）、:335-342（归属校验）、
// :311-319（CAS）。
func TestBaseline_SaveCanvasCommandRowPersistsEventAndNotifiesSurface(t *testing.T) {
	db, repo := eventsBaselineDB(t)
	eventsBaselineSeedCanvas(t, repo)
	var captured []CanvasChange
	notified := repo.WithCanvasChangeNotifier(func(change CanvasChange) { captured = append(captured, change) })
	row, doc := eventsBaselineLoad(t, repo)
	epoch := eventsBaselineEpoch(t, notified)
	nextSeq := epoch.EventSeq + 1
	eventJSON := `{"operationId":"op-1","eventSeq":2,"marker":"write-core"}`
	changesJSON := `{"entities":[{"key":"node:n1"}]}`
	nextEpoch := model.CanvasDocumentEpoch{CanvasID: eventsBaselineCanvas, OwnerID: eventsBaselineUser, Epoch: epoch.Epoch, EventSeq: nextSeq}
	before := *row
	after := *row
	if err := notified.SaveCanvasCommandRow(CanvasRowWrite{
		Before: &before, After: &after, BeforeDoc: doc, AfterDoc: doc,
		LeaseHolder: LeaseHolder{Kind: LeaseHolderAgent},
		Surface:     CanvasChangeSurfaceProgram, ChangeActor: CanvasChangeActorAgent, OperationID: "op-1",
		Epoch: &nextEpoch, ChangesJSON: changesJSON,
		Events: []model.CanvasCommandEvent{{CanvasID: eventsBaselineCanvas, OwnerID: eventsBaselineUser, Sequence: nextSeq, Epoch: epoch.Epoch, OperationID: "op-1", EventJSON: eventJSON, CreatedAt: time.Now()}},
	}); err != nil {
		t.Fatal(err)
	}
	if after.Revision != 2 {
		t.Fatalf("after.Revision = %d, want 2 (CAS bump 回写)", after.Revision)
	}
	wantChange := CanvasChange{UserID: eventsBaselineUser, CanvasID: eventsBaselineCanvas, Revision: 2, Actor: CanvasChangeActorAgent, Surface: CanvasChangeSurfaceProgram, OperationID: "op-1", DocumentEpoch: epoch.Epoch, EventSeq: nextSeq, ChangesJSON: changesJSON}
	if len(captured) != 1 || captured[0] != wantChange {
		t.Fatalf("notification = %+v, want exactly [%+v]", captured, wantChange)
	}
	rows := eventsBaselineRows(t, db)
	if len(rows) != 2 {
		t.Fatalf("event rows = %d, want 2 (seed + write-core)", len(rows))
	}
	written := rows[1]
	if written.Sequence != nextSeq || written.Epoch != epoch.Epoch || written.OperationID != "op-1" || written.EventJSON != eventJSON {
		t.Fatalf("write-core event row = %+v, want seq %d epoch %q op op-1 eventJSON verbatim", written, nextSeq, epoch.Epoch)
	}
	if stored := eventsBaselineEpoch(t, notified); stored.EventSeq != 1 {
		t.Fatalf("epoch row eventSeq = %d, want 1 (写核不推进 epoch 行，推进属调用方)", stored.EventSeq)
	}
	current, err := notified.CanvasProjectForUser(eventsBaselineUser, eventsBaselineCanvas)
	if err != nil {
		t.Fatal(err)
	}
	staleCopy := *current
	badAfter := *current
	if err := notified.SaveCanvasCommandRow(CanvasRowWrite{
		Before: &staleCopy, After: &badAfter, BeforeDoc: doc, AfterDoc: doc,
		LeaseHolder: LeaseHolder{Kind: LeaseHolderAgent},
		OperationID: "op-2",
		Epoch:       &nextEpoch,
		Events:      []model.CanvasCommandEvent{{CanvasID: eventsBaselineCanvas, OwnerID: "intruder", Sequence: nextSeq + 1, Epoch: epoch.Epoch, OperationID: "op-2", EventJSON: "{}", CreatedAt: time.Now()}},
	}); err == nil || !strings.Contains(err.Error(), "does not belong to the written canvas") {
		t.Fatalf("foreign-attribution event err = %v, want ownership rejection", err)
	}
	stored, err := notified.CanvasProjectForUser(eventsBaselineUser, eventsBaselineCanvas)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Revision != 2 || len(eventsBaselineRows(t, db)) != 2 || len(captured) != 1 {
		t.Fatalf("rejected write leaked state: revision %d, rows %d, notifications %d", stored.Revision, len(eventsBaselineRows(t, db)), len(captured))
	}
}

// TestBaseline_DeleteCanvasProjectZeroCleanup 锁定删画布生命周期（零清理特征）：
// DeleteCanvasProject 追加墓碑事件（内嵌 reset 快照 document._deleted=true）、置 epoch 行
// Deleted=true（首次删除不轮换 epoch id）、删除本体/编辑租约/快照/分享/单元链接、清空任务的
// 归属 ID（任务本体保留），但**不删除**既有事件/回执/历史/实体版本行——事件表只有 update
// 无 delete（本地稿 d1-design-recon.md §2 逐条证据；gap-verification.md j 条）。
// 来源：repository_assets_canvases.go:179-238（:201-208 墓碑投影、:209-223 关联删除、
// :224-231 任务清归属、:232 删本体）；canvas_command_projection.go:48-56/171-173。
// 事件与 epoch 行留存使得"删后按新画布语义不可读、历史行仍在库"成为 D1 追赶分类的既定事实。
func TestBaseline_DeleteCanvasProjectZeroCleanup(t *testing.T) {
	db, repo := eventsBaselineDB(t)
	eventsBaselineSeedCanvas(t, repo)
	epoch := eventsBaselineEpoch(t, repo)
	now := time.Now().UTC()
	if err := db.Create(&model.CanvasEditLease{UserID: eventsBaselineUser, CanvasID: eventsBaselineCanvas, NodeID: "n1", SessionID: "sess", Token: "tok", ExpiresAt: now.Add(-time.Hour)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.CanvasSnapshot{ID: "snap-1", CanvasID: eventsBaselineCanvas, UserID: eventsBaselineUser, Revision: 1, Title: "快照", PayloadJSON: "{}", Reason: "test", CreatedAt: now}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.CanvasShare{ID: "share-1", UserID: eventsBaselineUser, ProjectID: eventsBaselineCanvas, TokenHash: "hash", Enabled: true, CreatedAt: now}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.CanvasUnitLink{ID: "link-1", ProjectID: "proj", CanvasID: eventsBaselineCanvas, UnitID: "unit", Role: "primary", CreatedAt: now}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Task{ID: "task-1", UserID: eventsBaselineUser, ProjectID: eventsBaselineCanvas, CanvasID: eventsBaselineCanvas}).Error; err != nil {
		t.Fatal(err)
	}
	receiptKey := model.CanvasCommandReceipt{OwnerID: eventsBaselineUser, CanvasID: eventsBaselineCanvas, Epoch: epoch.Epoch, ActorID: "actor-x", ClientID: "client-x", OperationID: "op-x", CanonicalJSON: "{}", ReceiptJSON: "{}", CreatedAt: now}
	if err := repo.InsertCommandReceipt(&receiptKey); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveActorHistory(&model.CanvasActorHistory{ID: "hist-1", CanvasID: eventsBaselineCanvas, Epoch: epoch.Epoch, OwnerID: eventsBaselineUser, ActorID: "actor-x", ClientID: "client-x", OperationID: "op-x", Sequence: 1, State: "applied", ForwardJSON: "{}", InverseJSON: "{}", ExpectedVersionsJSON: "{}", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	preRows := eventsBaselineRows(t, db)
	if len(preRows) != 1 {
		t.Fatalf("seed event rows = %d, want 1", len(preRows))
	}
	seedJSON := preRows[0].EventJSON
	versionsBefore := eventsBaselineCountWhere(t, db, &model.CanvasEntityVersion{}, "canvas_id = ?", eventsBaselineCanvas)
	if versionsBefore == 0 {
		t.Fatal("seed produced no entity version rows")
	}
	if err := repo.DeleteCanvasProject(eventsBaselineUser, eventsBaselineCanvas); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CanvasProjectForUser(eventsBaselineUser, eventsBaselineCanvas); !repo.IsMissing(err) {
		t.Fatalf("canvas row lookup err = %v, want record-not-found (本体已删除)", err)
	}
	rows := eventsBaselineRows(t, db)
	if len(rows) != 2 {
		t.Fatalf("event rows after delete = %d, want 2 (零清理：只追加墓碑，不删除历史)", len(rows))
	}
	if rows[0].EventJSON != seedJSON {
		t.Fatal("pre-existing event row was modified or deleted")
	}
	tombstone := eventsBaselineEventJSON(t, rows[1].EventJSON)
	if rows[1].Epoch != epoch.Epoch {
		t.Fatalf("tombstone written under epoch %q, want unchanged %q (首次删除不轮换)", rows[1].Epoch, epoch.Epoch)
	}
	reset, ok := tombstone["reset"].(map[string]any)
	if !ok {
		t.Fatal("tombstone event lacks embedded reset snapshot")
	}
	if docMap, _ := reset["document"].(map[string]any); docMap["_deleted"] != true {
		t.Fatalf("tombstone reset document _deleted = %v, want true", docMap["_deleted"])
	}
	if tombstone["revision"] != float64(2) || tombstone["eventSeq"] != float64(2) {
		t.Fatalf("tombstone revision/eventSeq = %v/%v, want 2/2 (tombstone.Revision++ 后投影)", tombstone["revision"], tombstone["eventSeq"])
	}
	current := eventsBaselineEpoch(t, repo)
	if !current.Deleted || current.EventSeq != 2 || current.Epoch != epoch.Epoch {
		t.Fatalf("epoch row after delete = %+v, want Deleted=true EventSeq=2 epoch unchanged", current)
	}
	if n := eventsBaselineCountWhere(t, db, &model.CanvasEditLease{}, "user_id = ? AND canvas_id = ?", eventsBaselineUser, eventsBaselineCanvas); n != 0 {
		t.Fatalf("edit leases after delete = %d, want 0", n)
	}
	if n := eventsBaselineCountWhere(t, db, &model.CanvasSnapshot{}, "user_id = ? AND canvas_id = ?", eventsBaselineUser, eventsBaselineCanvas); n != 0 {
		t.Fatalf("snapshots after delete = %d, want 0", n)
	}
	if n := eventsBaselineCountWhere(t, db, &model.CanvasShare{}, "user_id = ? AND project_id = ?", eventsBaselineUser, eventsBaselineCanvas); n != 0 {
		t.Fatalf("shares after delete = %d, want 0", n)
	}
	if n := eventsBaselineCountWhere(t, db, &model.CanvasUnitLink{}, "canvas_id = ?", eventsBaselineCanvas); n != 0 {
		t.Fatalf("unit links after delete = %d, want 0", n)
	}
	var task model.Task
	if err := db.First(&task, "id = ?", "task-1").Error; err != nil {
		t.Fatalf("task row should survive with cleared ownership: %v", err)
	}
	if task.ProjectID != "" || task.CanvasID != "" {
		t.Fatalf("task ownership not cleared: project_id %q canvas_id %q", task.ProjectID, task.CanvasID)
	}
	if kept, err := repo.CommandReceipt(receiptKey); err != nil || kept.ReceiptJSON != "{}" {
		t.Fatalf("receipt after delete = %+v (err %v), want surviving untouched row", kept, err)
	}
	if n := eventsBaselineCountWhere(t, db, &model.CanvasActorHistory{}, "canvas_id = ?", eventsBaselineCanvas); n != 1 {
		t.Fatalf("actor history rows after delete = %d, want 1 (零清理)", n)
	}
	if n := eventsBaselineCountWhere(t, db, &model.CanvasDocumentEpoch{}, "canvas_id = ?", eventsBaselineCanvas); n != 1 {
		t.Fatalf("epoch rows after delete = %d, want 1 (零清理)", n)
	}
	if versionsAfter := eventsBaselineCountWhere(t, db, &model.CanvasEntityVersion{}, "canvas_id = ?", eventsBaselineCanvas); versionsAfter < versionsBefore {
		t.Fatalf("entity version rows shrank from %d to %d (零清理：删除只追加)", versionsBefore, versionsAfter)
	}
}

// TestBaseline_UpdateCommandReceiptEventTouchesPayloadOnly 锁定 restore 回填原语：
// UpdateCommandReceiptEvent 是两条彼此独立的 UPDATE（canvas_commands.go:419-424）——
// 语句一按六列键 (owner_id, canvas_id, epoch, actor_id, client_id, operation_id) 更新
// receipt 行的 receipt_json（:420）；语句二只按 (canvas_id, sequence) 更新事件行的
// event_json、不带 owner/epoch/receipt 键条件（:423）。除这两列外，其余列（含
// canonical_json、事件 sequence/epoch/operation_id、CreatedAt）与其余行全部不变。
// 键不匹配的 no-op 只落在语句一：0 行匹配时 gorm Update 不报错（函数不检查
// RowsAffected）→ receipt_json 不变；语句二与 receipt 键解耦，给定的
// (canvas_id, sequence) 命中时 event_json 照常覆写——"整调用静默 no-op"不是现状语义。
// restore 回填的上游用法见 commands/history.go:376-384（换代后把内嵌 reset 的回执写回
// 原事件行；本地稿 d1-design-recon.md §1.2-3）。
// 来源：canvas_commands.go:419-424。首跑失败（隔离测试环境：键不匹配调用无错误、receipt
// 列断言通过、event_json 被覆写）与上述判定一致；旧版断言误把"键不匹配"钉成整调用 no-op，
// 属测试构造错误而非生产语义漂移——D1 未触碰该函数（git diff 基线树..当前 HEAD --
// canvas_commands.go 为空）。
func TestBaseline_UpdateCommandReceiptEventTouchesPayloadOnly(t *testing.T) {
	db, repo := eventsBaselineDB(t)
	eventsBaselineSeedCanvas(t, repo)
	epoch := eventsBaselineEpoch(t, repo)
	now := time.Now()
	receiptKey := model.CanvasCommandReceipt{OwnerID: eventsBaselineUser, CanvasID: eventsBaselineCanvas, Epoch: epoch.Epoch, ActorID: "actor-1", ClientID: "client-1", OperationID: "op-1", CanonicalJSON: `{"canonical":true}`, ReceiptJSON: `{"receipt":"before"}`, CreatedAt: now}
	if err := repo.InsertCommandReceipt(&receiptKey); err != nil {
		t.Fatal(err)
	}
	target := model.CanvasCommandEvent{CanvasID: eventsBaselineCanvas, Sequence: epoch.EventSeq + 5, OwnerID: eventsBaselineUser, Epoch: epoch.Epoch, OperationID: "op-1", EventJSON: `{"event":"before"}`, CreatedAt: now}
	sentryOtherCanvas := model.CanvasCommandEvent{CanvasID: "other-canvas", Sequence: epoch.EventSeq + 5, OwnerID: eventsBaselineUser, Epoch: "other-epoch", OperationID: "op-1", EventJSON: `{"event":"sentinel-other"}`, CreatedAt: now}
	sentryOtherSequence := model.CanvasCommandEvent{CanvasID: eventsBaselineCanvas, Sequence: epoch.EventSeq + 11, OwnerID: eventsBaselineUser, Epoch: epoch.Epoch, OperationID: "op-1", EventJSON: `{"event":"sentinel-same"}`, CreatedAt: now}
	for _, row := range []model.CanvasCommandEvent{target, sentryOtherCanvas, sentryOtherSequence} {
		inserted := row
		if err := repo.InsertCommandEvent(&inserted); err != nil {
			t.Fatal(err)
		}
	}
	encoded := `{"event":"after","reset":{"documentEpoch":"rotated"}}`
	if err := repo.UpdateCommandReceiptEvent(receiptKey, encoded, target.Sequence); err != nil {
		t.Fatal(err)
	}
	receipt, err := repo.CommandReceipt(receiptKey)
	if err != nil {
		t.Fatal(err)
	}
	if receipt.ReceiptJSON != encoded {
		t.Fatalf("receipt_json = %q, want backfilled %q", receipt.ReceiptJSON, encoded)
	}
	if receipt.CanonicalJSON != `{"canonical":true}` {
		t.Fatalf("canonical_json = %q, want untouched", receipt.CanonicalJSON)
	}
	if receipt.OwnerID != receiptKey.OwnerID || receipt.CanvasID != receiptKey.CanvasID || receipt.Epoch != receiptKey.Epoch || receipt.ActorID != receiptKey.ActorID || receipt.ClientID != receiptKey.ClientID || receipt.OperationID != receiptKey.OperationID {
		t.Fatalf("receipt identity columns drifted: %+v", receipt)
	}
	var event model.CanvasCommandEvent
	if err := db.First(&event, "canvas_id = ? AND sequence = ?", eventsBaselineCanvas, target.Sequence).Error; err != nil {
		t.Fatal(err)
	}
	if event.EventJSON != encoded {
		t.Fatalf("event_json = %q, want backfilled %q", event.EventJSON, encoded)
	}
	if event.OwnerID != eventsBaselineUser || event.Epoch != epoch.Epoch || event.OperationID != "op-1" || event.Sequence != target.Sequence {
		t.Fatalf("event identity columns drifted: %+v", event)
	}
	var otherCanvas model.CanvasCommandEvent
	if err := db.First(&otherCanvas, "canvas_id = ? AND sequence = ?", "other-canvas", target.Sequence).Error; err != nil {
		t.Fatal(err)
	}
	if otherCanvas.EventJSON != `{"event":"sentinel-other"}` {
		t.Fatalf("cross-canvas sentineled event was modified: %q", otherCanvas.EventJSON)
	}
	var otherSequence model.CanvasCommandEvent
	if err := db.First(&otherSequence, "canvas_id = ? AND sequence = ?", eventsBaselineCanvas, target.Sequence+6).Error; err != nil {
		t.Fatal(err)
	}

	if otherSequence.EventJSON != `{"event":"sentinel-same"}` {
		t.Fatalf("same-canvas other-sequence event was modified: %q", otherSequence.EventJSON)
	}
	if n := eventsBaselineCountWhere(t, db, &model.CanvasCommandEvent{}, ""); n != 4 {
		t.Fatalf("event row count = %d, want 4 (seed + target + two sentinels; 只 update，无插入/删除)", n)
	}
	if n := eventsBaselineCountWhere(t, db, &model.CanvasCommandReceipt{}, ""); n != 1 {
		t.Fatalf("receipt row count = %d, want 1", n)
	}
	// 键不匹配调用的真实语义（首跑修正）：两条语句对 0 行匹配均无错误（不检查 RowsAffected）——
	// no-op 只落在 receipt 列；event 列只按 (canvas_id, sequence) 定界（canvas_commands.go:420/:423），
	// target.Sequence 命中 → event_json 被覆写为本次传入值，与 receipt 键是否匹配无关。
	missing := receiptKey
	missing.OperationID = "no-such-op"
	if err := repo.UpdateCommandReceiptEvent(missing, `{"event":"nope"}`, target.Sequence); err != nil {
		t.Fatalf("unmatched key err = %v, current semantics are nil error on both statements (0 行匹配不报错、不检查 RowsAffected)", err)
	}
	receipt, err = repo.CommandReceipt(receiptKey)
	if err != nil {
		t.Fatal(err)
	}
	if receipt.ReceiptJSON != encoded {
		t.Fatalf("unmatched-key call modified receipt_json: %q (六列键 0 行匹配应 no-op，canvas_commands.go:420)", receipt.ReceiptJSON)
	}
	if err := db.First(&event, "canvas_id = ? AND sequence = ?", eventsBaselineCanvas, target.Sequence).Error; err != nil {
		t.Fatal(err)
	}
	if event.EventJSON != `{"event":"nope"}` {
		t.Fatalf("event_json after unmatched-key call = %q, want %q (event 语句独立于 receipt 键、按 (canvas_id, sequence) 覆写，canvas_commands.go:423)", event.EventJSON, `{"event":"nope"}`)
	}
	if err := db.First(&otherCanvas, "canvas_id = ? AND sequence = ?", "other-canvas", target.Sequence).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&otherSequence, "canvas_id = ? AND sequence = ?", eventsBaselineCanvas, target.Sequence+6).Error; err != nil {
		t.Fatal(err)
	}
	if otherCanvas.EventJSON != `{"event":"sentinel-other"}` || otherSequence.EventJSON != `{"event":"sentinel-same"}` {
		t.Fatalf("unmatched-key call escaped the (canvas_id, sequence) scope: cross-canvas %q same-canvas %q", otherCanvas.EventJSON, otherSequence.EventJSON)
	}
}
