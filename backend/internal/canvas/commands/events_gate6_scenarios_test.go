package commands

// 画布命令事件公共读面的 D1 门禁六类场景测试（PR189 D1 批次 2a / SA-10，仅新增测试文件，
// 不改生产代码与既有测试）。规格来源：docs/design/canvas-command-events-public-read.md
// §3 端点合同/§3.5 catchUpState 四值/§5 裁决，docs/design/pr189-implementation-contract.md
// §6 读与恢复合同要点/§8.1 覆盖清单；D1 门禁点名六类（合同 §9.1 D1 行）：一致性、缺口、
// 分页、epoch、事务合并、越权。门禁类 → 测试映射（文件内按此顺序）：
//
//	一致性/事务合并  TestGate6_ConsistencyCommitAgreesWatermarkAndWalk（正向提交+分页遍历）
//	一致性(回滚)     TestGate6_ConsistencyRollbackLeavesNoTrace
//	事务合并(缺口1)  TestGate6_TxnMergeSingleNotificationHidesNoEvents
//	缺口+分页        TestGate6_GapInjectedSequenceHoleClassifiesMissingOrStale（分页全量遍历在 Walk 测试内）
//	epoch            TestGate6_EpochRestoreRotationForcesResetReference
//	越权             TestGate6_AuthzTenantScopeAndDeletedCanvasRejections
//	投影覆盖         TestGate6_ProjectionChangesCoverActualWriteScope
//	事务一致性补充   TestGate6_TxnConcurrentWritersKeepSequenceMonotonic
//
// 执行纪律（裁决 D1-11）：本文件只在隔离 VM 跑 go test，本地仅 gofmt/go build/go vet 静态
// 检查，不构成"测试通过"证据。fixture 复用同包 commandFixture/ownerContext/edit（service_test.go、
// planner_test.go 既有模式）；事件语义基线：Create 不产生命令事件，fixture 唯一事件来自
// add 的 Execute（seq=1、revision=2、operationId "op"，events_read_baseline_test.go 头部
// SA-9c 修正登记）。行号引用以当前工作树为准。
//
// SA-10b 修正登记（首跑失败根因，证据 batch-2a R-B2A（隔离 VM 首跑））：越权场景的第二用户种子缺
// username，与共享 fixture 的 owner 空 username 行撞 users.username uniqueIndex
// （model/models_identity.go:7）→ UNIQUE constraint failed。修法：按包内先例给 tenant-b
// 唯一非空 username/email（handler/canvas_history_test.go:34-35、
// handler/shortplay_assets_routes_test.go:42-43 形态）；owner 由共享 fixture 建立、其空
// username 行全库唯一不触约束，且共享 fixture 不在本文件触碰范围，故不动；断言逻辑零改动。

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// ---- 共享助手（gate6 前缀，避免与既有测试符号冲突） ----

func gate6Page(t *testing.T, svc *Service, p identity.Principal, canvasID string, query CanvasEventQuery) CanvasEventPage {
	t.Helper()
	page, err := svc.ReadCanvasEventPage(context.Background(), p, canvasID, query)
	if err != nil {
		t.Fatalf("ReadCanvasEventPage(%+v) on %s failed: %v", query, canvasID, err)
	}
	return page
}

func gate6Failure(t *testing.T, err error, reason, message string) {
	t.Helper()
	var typed *Error
	if !errors.As(err, &typed) {
		t.Fatalf("err = %v (%T), want *Error reason %q", err, err, reason)
	}
	if typed.Reason != reason || typed.Message != message {
		t.Fatalf("failure = {reason:%q message:%q}, want {reason:%q message:%q}", typed.Reason, typed.Message, reason, message)
	}
}

// gate6Execute 以当前快照为基线执行一条命令（读快照→组装→提交），返回写核回执。
func gate6Execute(t *testing.T, svc *Service, canvasID, operationID string, ops ...Operation) Receipt {
	t.Helper()
	current, err := svc.ReadSnapshot(context.Background(), ownerContext().Principal, canvasID)
	if err != nil {
		t.Fatal(err)
	}
	req := command(ops...)
	req.CanvasID, req.DocumentEpoch, req.BaseRevision, req.OperationID = current.CanvasID, current.DocumentEpoch, current.Revision, operationID
	receipt, err := svc.Execute(context.Background(), ownerContext().Principal, req)
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

// gate6Edit 是 gate6Execute 的常用形态：update_node 改字段（service_test.go:63-67 edit 助手）。
func gate6Edit(t *testing.T, svc *Service, canvasID, nodeID, content, operationID string) Receipt {
	t.Helper()
	return gate6Execute(t, svc, canvasID, operationID, Operation{Type: "update_node", ID: nodeID, Patch: map[string]any{"content": content}})
}

// gate6SingleEvent 读取 cursor 之后恰好一条的公共事件（用于逐操作核对 changes）。
func gate6SingleEvent(t *testing.T, svc *Service, p identity.Principal, canvasID, epoch string, after int64) CanvasEvent {
	t.Helper()
	page := gate6Page(t, svc, p, canvasID, CanvasEventQuery{After: after, Epoch: epoch})
	if page.CatchUpState != CanvasEventCatchUpContiguous || len(page.Events) != 1 {
		t.Fatalf("cursor %d expected exactly one contiguous event, got %+v", after, page)
	}
	return page.Events[0]
}

func gate6EventRows(t *testing.T, db *gorm.DB, canvasID string) []model.CanvasCommandEvent {
	t.Helper()
	rows := []model.CanvasCommandEvent{}
	if err := db.Where("canvas_id = ?", canvasID).Order("sequence ASC").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	return rows
}

// gate6WalkSeqs 从游标 0 起以 limit=1 逐页走完序列：每页必须 contiguous、恰好一行、
// sequence 无缝衔接 cursor+1；nextCursor 归 null 即达权威水位。返回走过的全部序列。
func gate6WalkSeqs(t *testing.T, svc *Service, p identity.Principal, canvasID string) []int64 {
	t.Helper()
	walked := []int64{}
	epoch := ""
	for cursor := int64(0); cursor <= 10000; {
		page := gate6Page(t, svc, p, canvasID, CanvasEventQuery{After: cursor, Epoch: epoch, Limit: 1})
		if epoch == "" {
			epoch = page.DocumentEpoch
		}
		if page.CatchUpState != CanvasEventCatchUpContiguous {
			t.Fatalf("walk hit %q at cursor %d", page.CatchUpState, cursor)
		}
		if len(page.Events) == 0 {
			if page.NextCursor != nil {
				t.Fatalf("zero-row page carries cursor %q", *page.NextCursor)
			}
			return walked
		}
		event := page.Events[0]
		if event.EventSeq != cursor+1 {
			t.Fatalf("walk gap: cursor %d returned %d", cursor, event.EventSeq)
		}
		walked = append(walked, event.EventSeq)
		if page.NextCursor == nil {
			if event.EventSeq != page.EventSeq {
				t.Fatalf("final page stopped at %d before watermark %d", event.EventSeq, page.EventSeq)
			}
			return walked
		}
		cursor = event.EventSeq
	}
	t.Fatal("walk did not converge")
	return nil
}

// TestGate6_ConsistencyCommitAgreesWatermarkAndWalk 门禁类：一致性/事务合并（正向提交）+
// 分页（连续页、nextCursor 归 null、终点零行仍含权威水位四要素，合同 §6-5 零行≠完成）。
// 断言：每次提交后「事件行数 = 最大 sequence = 权威水位 eventSeq」「页面 revision = 画布行
// revision = 写核回执 revision」；limit=1 遍历拼出 1..N 各恰一次。
func TestGate6_ConsistencyCommitAgreesWatermarkAndWalk(t *testing.T) {
	svc, db, _, snap := commandFixture(t)
	p := ownerContext().Principal
	repo := repository.New(db)
	first := gate6Edit(t, svc, snap.CanvasID, "a", "一致性一稿", "gate6-cons-1")
	second := gate6Edit(t, svc, snap.CanvasID, "b", "一致性二稿", "gate6-cons-2")
	page := gate6Page(t, svc, p, snap.CanvasID, CanvasEventQuery{})
	rows := gate6EventRows(t, db, snap.CanvasID)
	epochRow, err := repo.CommandEpoch("owner", snap.CanvasID)
	if err != nil {
		t.Fatal(err)
	}
	canvasRow, err := repo.CanvasProjectForUser("owner", snap.CanvasID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[2].Sequence != 3 || epochRow.EventSeq != 3 {
		t.Fatalf("commit agreement broken: rows=%d maxSeq=%d watermark=%d", len(rows), rows[len(rows)-1].Sequence, epochRow.EventSeq)
	}
	if page.CanvasID != snap.CanvasID || page.DocumentEpoch != snap.DocumentEpoch || page.EventSeq != epochRow.EventSeq ||
		page.Revision != canvasRow.Revision || page.Revision != second.Revision {
		t.Fatalf("page watermark = %+v, want canvas/epoch/authoritative agreement (rev %d seq %d)", page, second.Revision, second.EventSeq)
	}
	if first.Revision != 3 || first.EventSeq != 2 || second.Revision != 4 || second.EventSeq != 3 {
		t.Fatalf("receipt watermarks = %+v / %+v, want seq2/rev3 then seq3/rev4", first, second)
	}
	operations := []string{}
	for _, event := range page.Events {
		operations = append(operations, event.OperationID)
	}
	if !reflect.DeepEqual(operations, []string{"op", "gate6-cons-1", "gate6-cons-2"}) {
		t.Fatalf("page operations = %v, want fixture add plus the two explicit edits", operations)
	}
	if walked := gate6WalkSeqs(t, svc, p, snap.CanvasID); !reflect.DeepEqual(walked, []int64{1, 2, 3}) {
		t.Fatalf("walk = %v, want [1 2 3] (each exactly once, ending at the watermark)", walked)
	}
	end := gate6Page(t, svc, p, snap.CanvasID, CanvasEventQuery{After: 3, Epoch: page.DocumentEpoch})
	if end.CatchUpState != CanvasEventCatchUpContiguous || len(end.Events) != 0 || end.NextCursor != nil ||
		end.EventSeq != 3 || end.Revision != canvasRow.Revision || end.DocumentEpoch != page.DocumentEpoch || end.DocumentEpoch == "" {
		t.Fatalf("eat-watermark zero-row page = %+v, want contiguous + null cursor + full authoritative watermark", end)
	}
}

// TestGate6_ConsistencyRollbackLeavesNoTrace 门禁类：一致性/事务合并（回滚零残留）。
// 故障注入沿用 service_test.go:68-90 先例（trigger 中止回执写）；persist 中回执写先于事件
// 落库（service.go:636-642），中止即整事务回滚。通知缓冲仅在外层提交成功后回放
// （canvas_change_notifications.go:87-99），故回滚零回放。断言：事件行/epoch 水位/画布行/
// 历史行零残留，公共读面响应与故障前逐字节一致（canonical 序列化对比）。
func TestGate6_ConsistencyRollbackLeavesNoTrace(t *testing.T) {
	svc, db, _, snap := commandFixture(t)
	ctx, p := context.Background(), ownerContext().Principal
	repo := repository.New(db)
	var captured []repository.CanvasChange
	svc = NewService(repo.WithCanvasChangeNotifier(func(change repository.CanvasChange) { captured = append(captured, change) }), svc.options)
	prePage := gate6Page(t, svc, p, snap.CanvasID, CanvasEventQuery{})
	preSnapshot, err := svc.ReadSnapshot(ctx, p, snap.CanvasID)
	if err != nil {
		t.Fatal(err)
	}
	preCanvas, err := repo.CanvasProjectForUser("owner", snap.CanvasID)
	if err != nil {
		t.Fatal(err)
	}
	var preHistory int64
	if err := db.Model(&model.CanvasActorHistory{}).Where("canvas_id = ?", snap.CanvasID).Count(&preHistory).Error; err != nil {
		t.Fatal(err)
	}
	if preHistory != 1 {
		t.Fatalf("fixture history baseline = %d, want 1 (initial snapshot from Create)", preHistory)
	}
	if err := db.Exec(`CREATE TRIGGER fail_gate6_receipts BEFORE INSERT ON canvas_command_receipts BEGIN SELECT RAISE(ABORT, 'receipt unavailable'); END;`).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Execute(ctx, p, edit(preSnapshot, "a", "回滚稿", "gate6-rollback")); err == nil {
		t.Fatal("write inside the aborted transaction was acknowledged")
	}
	if len(captured) != 0 {
		t.Fatalf("rollback replayed %d notifications, want 0", len(captured))
	}
	if rows := gate6EventRows(t, db, snap.CanvasID); len(rows) != 1 || rows[0].Sequence != 1 {
		t.Fatalf("event rows after rollback = %+v, want only the fixture seq-1 row", rows)
	}
	epochRow, err := repo.CommandEpoch("owner", snap.CanvasID)
	if err != nil {
		t.Fatal(err)
	}
	if epochRow.EventSeq != 1 {
		t.Fatalf("epoch watermark after rollback = %d, want 1", epochRow.EventSeq)
	}
	canvasRow, err := repo.CanvasProjectForUser("owner", snap.CanvasID)
	if err != nil {
		t.Fatal(err)
	}
	if canvasRow.Revision != preCanvas.Revision {
		t.Fatalf("canvas revision after rollback = %d, want %d", canvasRow.Revision, preCanvas.Revision)
	}
	var postHistory int64
	if err := db.Model(&model.CanvasActorHistory{}).Where("canvas_id = ?", snap.CanvasID).Count(&postHistory).Error; err != nil {
		t.Fatal(err)
	}
	if postHistory != preHistory {
		t.Fatalf("history rows after rollback = %d, want %d", postHistory, preHistory)
	}
	postPage := gate6Page(t, svc, p, snap.CanvasID, CanvasEventQuery{})
	before, _ := canonical(prePage)
	after, _ := canonical(postPage)
	if string(before) != string(after) {
		t.Fatalf("public page changed after rollback:\n%s\n%s", before, after)
	}
}

// TestGate6_TxnMergeSingleNotificationHidesNoEvents 门禁类：事务合并（合同 §5 缺口 1 的
// 针对性断言：「单条通知不能当作覆盖全部中间变化的证据」）。构造：同一外层事务内两次写核
// 落库（SaveCanvasCommandRow 每写一条事件行；写核不推进 epoch 行、推进属调用方，
// canvas_commands.go:277-279 注释与 :320-334，repository 基线测试 :519-521 同钉）。通知
// 缓冲按 (userID,canvasID) 合并且更高 revision 整体替换（canvas_change_notifications.go:52-57）
// → 提交只回放一条最高 revision 通知。断言：该通知不携带中间变更，但事件行逐条落库、
// 公共读面按游标仍发现全部中间行（事件行不受通知合并影响）。
func TestGate6_TxnMergeSingleNotificationHidesNoEvents(t *testing.T) {
	svc, db, _, snap := commandFixture(t)
	p := ownerContext().Principal
	var captured []repository.CanvasChange
	notified := repository.New(db).WithCanvasChangeNotifier(func(change repository.CanvasChange) { captured = append(captured, change) })
	steps := []struct{ operationID, content string }{
		{"gate6-merge-1", "合并草案一"},
		{"gate6-merge-2", "合并草案二"},
	}
	err := notified.Transaction(func(tx *repository.Repository) error {
		for _, step := range steps {
			current, err := tx.CanvasProjectForUser("owner", snap.CanvasID)
			if err != nil {
				return err
			}
			epochRow, err := tx.CommandEpoch("owner", snap.CanvasID)
			if err != nil {
				return err
			}
			next := *epochRow
			next.EventSeq++
			if err := tx.SaveCommandEpoch(&next); err != nil {
				return err
			}
			after := *current
			after.Revision, after.Title = current.Revision+1, step.content
			changes := ChangeSet{Entities: []EntityChange{{Key: "node:a", Value: map[string]any{"id": "a", "metadata": map[string]any{"content": step.content}}}}}
			changelog, err := canonical(changes)
			if err != nil {
				return err
			}
			body, err := canonical(Receipt{Protocol: ProtocolVersion, CanvasID: snap.CanvasID, DocumentEpoch: next.Epoch,
				OperationID: step.operationID, ClientID: "client", ActorID: "owner",
				Revision: after.Revision, EventSeq: next.EventSeq, Changes: changes, EntityVersions: map[string]int64{}})
			if err != nil {
				return err
			}
			if err := tx.SaveCanvasCommandRow(repository.CanvasRowWrite{
				Before: current, After: &after,
				LeaseHolder: repository.LeaseHolder{Kind: repository.LeaseHolderAgent},
				Surface:     repository.CanvasChangeSurfaceProgram, ChangeActor: repository.CanvasChangeActorAgent,
				OperationID: step.operationID, Epoch: &next, ChangesJSON: string(changelog),
				Events: []model.CanvasCommandEvent{{CanvasID: snap.CanvasID, Sequence: next.EventSeq, OwnerID: "owner",
					Epoch: next.Epoch, OperationID: step.operationID, EventJSON: string(body), CreatedAt: time.Now()}},
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(captured) != 1 {
		t.Fatalf("outer commit replayed %d notifications, want exactly 1 (merged per canvas)", len(captured))
	}
	merged := captured[0]
	if merged.UserID != "owner" || merged.CanvasID != snap.CanvasID || merged.Revision != 4 || merged.EventSeq != 3 ||
		merged.OperationID != "gate6-merge-2" || strings.Contains(merged.ChangesJSON, "合并草案一") {
		t.Fatalf("merged notification = %+v, want owner/canvas rev4 seq3 op gate6-merge-2 without the intermediate change", merged)
	}
	page := gate6Page(t, svc, p, snap.CanvasID, CanvasEventQuery{Limit: 200})
	if page.CatchUpState != CanvasEventCatchUpContiguous || len(page.Events) != 3 || page.NextCursor != nil ||
		page.EventSeq != 3 || page.Revision != 4 || page.DocumentEpoch != snap.DocumentEpoch {
		t.Fatalf("page after merged commit = %+v, want contiguous 3 events at watermark seq3/rev4", page)
	}
	if page.Events[1].EventSeq != 2 || page.Events[1].Revision != 3 || page.Events[1].OperationID != "gate6-merge-1" ||
		page.Events[2].OperationID != "gate6-merge-2" || page.Events[2].DocumentEpoch != snap.DocumentEpoch {
		t.Fatalf("intermediate rows missing from the public page: %+v", page.Events)
	}
	rows := gate6EventRows(t, db, snap.CanvasID)
	if len(rows) != 3 {
		t.Fatalf("event rows = %d, want 3 (notification merge never drops rows)", len(rows))
	}
	for i, row := range rows {
		if row.Sequence != int64(i+1) || row.Epoch != snap.DocumentEpoch {
			t.Fatalf("event row %d = %+v, want contiguous seq under the same epoch", i, row)
		}
	}
}

// TestGate6_GapInjectedSequenceHoleClassifiesMissingOrStale 门禁类：缺口。注入手法沿用
// events_public_test.go:191-201 先例（直接 InsertCommandEvent + 调整 epoch 行水位）制造
// sequence 空洞。断言（设计 §3.5 / events_public.go:169-206）：游标落入空洞下界
// （rows[0].Sequence > after+1）或零行但越过水位（watermark.EventSeq > after 且无行）→
// missingOrStale + events 空（非 nil）+ 不给半页投影（nextCursor null）+ reset 必含且
// document 与 CanvasDocumentJSON 同源（裁决 D1-6）。对照：达水位的零行是 contiguous
// （见 Walk 测试终点），零行分类完全取决于水位核对（合同 §6-5）。
func TestGate6_GapInjectedSequenceHoleClassifiesMissingOrStale(t *testing.T) {
	svc, db, _, snap := commandFixture(t)
	p := ownerContext().Principal
	repo := repository.New(db)
	body, err := canonical(Receipt{Protocol: ProtocolVersion, CanvasID: snap.CanvasID, DocumentEpoch: snap.DocumentEpoch,
		OperationID: "gate6-hole", ClientID: "client", ActorID: "owner", Revision: 3, EventSeq: 3,
		Changes:        ChangeSet{Entities: []EntityChange{{Key: "node:a", Value: map[string]any{"id": "a", "metadata": map[string]any{"content": "空洞后的写"}}}}},
		EntityVersions: map[string]int64{}})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.InsertCommandEvent(&model.CanvasCommandEvent{CanvasID: snap.CanvasID, Sequence: 3, OwnerID: "owner",
		Epoch: snap.DocumentEpoch, OperationID: "gate6-hole", EventJSON: string(body), CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	epochRow, err := repo.CommandEpoch("owner", snap.CanvasID)
	if err != nil {
		t.Fatal(err)
	}
	epochRow.EventSeq = 3
	if err := repo.SaveCommandEpoch(epochRow); err != nil {
		t.Fatal(err)
	}
	canvasRow, err := repo.CanvasProjectForUser("owner", snap.CanvasID)
	if err != nil {
		t.Fatal(err)
	}
	wantDoc, err := repo.CanvasDocumentJSON(canvasRow)
	if err != nil {
		t.Fatal(err)
	}
	page := gate6Page(t, svc, p, snap.CanvasID, CanvasEventQuery{After: 1, Epoch: snap.DocumentEpoch})
	if page.CatchUpState != CanvasEventCatchUpMissingOrStale || len(page.Events) != 0 || page.Events == nil || page.NextCursor != nil {
		t.Fatalf("hole page = %+v, want missingOrStale + empty non-nil events + null cursor (no half page)", page)
	}
	if page.EventSeq != 3 || page.Revision != canvasRow.Revision || page.DocumentEpoch != snap.DocumentEpoch {
		t.Fatalf("hole page watermark = %+v, want authoritative seq3/rev of the stored canvas row", page)
	}
	if page.Reset == nil || page.Reset.CanvasID != snap.CanvasID || page.Reset.DocumentEpoch != snap.DocumentEpoch ||
		page.Reset.EventSeq != 3 || page.Reset.Revision != canvasRow.Revision || string(page.Reset.Document) != string(wantDoc) {
		t.Fatalf("hole reset = %+v vs CanvasDocumentJSON %s, want same-source authoritative reference", page.Reset, wantDoc)
	}
	// 零行空洞：全新 fixture 直接把水位推到 5（无对应事件行），游标 4 → 零行但越过水位。
	// 对照：达水位的零行是 contiguous（见 Walk 测试终点），零行分类完全取决于水位核对
	// （合同 §6-5 零行≠完成；events_public.go:199-200）。reset 参照同样必含且同源。
	svc2, db2, _, snap2 := commandFixture(t)
	repo2 := repository.New(db2)
	epochRow2, err := repo2.CommandEpoch("owner", snap2.CanvasID)
	if err != nil {
		t.Fatal(err)
	}
	epochRow2.EventSeq = 5
	if err := repo2.SaveCommandEpoch(epochRow2); err != nil {
		t.Fatal(err)
	}
	empty := gate6Page(t, svc2, p, snap2.CanvasID, CanvasEventQuery{After: 4, Epoch: snap2.DocumentEpoch})
	if empty.CatchUpState != CanvasEventCatchUpMissingOrStale || len(empty.Events) != 0 || empty.Events == nil ||
		empty.NextCursor != nil || empty.EventSeq != 5 || empty.DocumentEpoch != snap2.DocumentEpoch {
		t.Fatalf("zero-row hole page = %+v, want missingOrStale at watermark seq5 with empty non-nil events", empty)
	}
	canvasRow2, err := repo2.CanvasProjectForUser("owner", snap2.CanvasID)
	if err != nil {
		t.Fatal(err)
	}
	wantDoc2, err := repo2.CanvasDocumentJSON(canvasRow2)
	if err != nil {
		t.Fatal(err)
	}
	if empty.Reset == nil || empty.Reset.CanvasID != snap2.CanvasID || empty.Reset.DocumentEpoch != snap2.DocumentEpoch ||
		empty.Reset.EventSeq != 5 || empty.Reset.Revision != canvasRow2.Revision || string(empty.Reset.Document) != string(wantDoc2) {
		t.Fatalf("zero-row hole reset = %+v vs CanvasDocumentJSON %s, want same-source authoritative reference", empty.Reset, wantDoc2)
	}
}

// TestGate6_EpochRestoreRotationForcesResetReference 门禁类：epoch（经 RestoreVersion 触发
// 轮换，fixture 可行性由 events_read_baseline_test.go:328-403 已证）。断言：带旧 epoch 续传
// → epochMismatch + events 空 + nextCursor null + reset 权威参照（顶层四要素=新权威值，
// reset.document 与 CanvasDocumentJSON 同源，裁决 D1-6）；after>0 缺 epoch →
// invalid_argument(reason=canvas_events_epoch_required，裁决 D1-3/合同 §4-4)；after=0 显式带
// 错误世代同样 epochMismatch（设计 §3.2）；新 epoch 续传 → contiguous 且换代事件自带公共
// 投影后的内嵌 reset（document 与恢复文档一致，事件内嵌快照的内部字段已剥离）。
func TestGate6_EpochRestoreRotationForcesResetReference(t *testing.T) {
	svc, db, _, snap := commandFixture(t)
	ctx, p := context.Background(), ownerContext().Principal
	repo := repository.New(db)
	gate6Edit(t, svc, snap.CanvasID, "a", "换代前稿", "gate6-pre-restore")
	fresh, err := svc.ReadSnapshot(ctx, p, snap.CanvasID)
	if err != nil {
		t.Fatal(err)
	}
	oldEpoch := fresh.DocumentEpoch
	restored, err := svc.RestoreVersion(ctx, p, snap.CanvasID, oldEpoch, "client", "gate6-restore", fresh.Revision, fresh.Document)
	if err != nil {
		t.Fatal(err)
	}
	if restored.DocumentEpoch == oldEpoch {
		t.Fatal("restore did not rotate the epoch")
	}
	page := gate6Page(t, svc, p, snap.CanvasID, CanvasEventQuery{After: 1, Epoch: oldEpoch})
	if page.CatchUpState != CanvasEventCatchUpEpochMismatch || len(page.Events) != 0 || page.NextCursor != nil || page.Reset == nil {
		t.Fatalf("stale-epoch continuation = %+v, want epochMismatch + empty events + reset", page)
	}
	if page.DocumentEpoch != restored.DocumentEpoch || page.EventSeq != restored.EventSeq || page.Revision != restored.Revision {
		t.Fatalf("mismatch page top-level watermark = %+v, want the new authoritative values %+v", page, restored)
	}
	canvasRow, err := repo.CanvasProjectForUser("owner", snap.CanvasID)
	if err != nil {
		t.Fatal(err)
	}
	wantDoc, err := repo.CanvasDocumentJSON(canvasRow)
	if err != nil {
		t.Fatal(err)
	}
	if page.Reset.CanvasID != snap.CanvasID || page.Reset.DocumentEpoch != restored.DocumentEpoch ||
		page.Reset.EventSeq != restored.EventSeq || page.Reset.Revision != restored.Revision || string(page.Reset.Document) != string(wantDoc) {
		t.Fatalf("mismatch reset = %+v vs CanvasDocumentJSON %s, want same-source authoritative reference", page.Reset, wantDoc)
	}
	if _, err := svc.ReadCanvasEventPage(ctx, p, snap.CanvasID, CanvasEventQuery{After: 1}); err == nil {
		t.Fatal("continuation without epoch was accepted")
	} else {
		assertReason(t, err, "canvas_events_epoch_required")
	}
	stale, err := svc.ReadCanvasEventPage(ctx, p, snap.CanvasID, CanvasEventQuery{After: 0, Epoch: oldEpoch})
	if err != nil || stale.CatchUpState != CanvasEventCatchUpEpochMismatch || stale.Reset == nil || len(stale.Events) != 0 {
		t.Fatalf("after=0 with an explicitly stale epoch = %+v %v, want epochMismatch + reset", stale, err)
	}
	last := gate6SingleEvent(t, svc, p, snap.CanvasID, restored.DocumentEpoch, 2)
	if last.EventSeq != restored.EventSeq || last.Revision != restored.Revision || last.OperationID != "gate6-restore" ||
		last.DocumentEpoch != restored.DocumentEpoch || last.ActorKind != ActorKindAgent {
		t.Fatalf("rotation event projection = %+v, want the restore row under the new epoch", last)
	}
	restoredDoc, err := canonical(restored.Document)
	if err != nil {
		t.Fatal(err)
	}
	if last.Reset == nil || last.Reset.DocumentEpoch != restored.DocumentEpoch || last.Reset.EventSeq != restored.EventSeq ||
		string(last.Reset.Document) != string(restoredDoc) {
		t.Fatalf("embedded reset projection = %+v, want public DTO carrying the restored document", last.Reset)
	}
}

// TestGate6_AuthzTenantScopeAndDeletedCanvasRejections 门禁类：越权（场景级复验，authorize
// 语义如实钉）。事实链：默认 authorize 只查主体自洽与账号有效（service.go:43-61），不校验
// 画布归属；跨账号隔离由 owner_id 过滤的画布查询承担（repository_assets_canvases.go:97-103），
// 行缺失映射 entity_deleted("画布不存在")（events_public.go:137-141，app 桥映射 404），与
// 从未创建的画布不可区分——无存在性侧信道、无事件泄露。
func TestGate6_AuthzTenantScopeAndDeletedCanvasRejections(t *testing.T) {
	svc, db, _, snap := commandFixture(t)
	ctx := context.Background()
	owner := ownerContext().Principal
	// SA-10b 修正（batch-2a R-B2A 首跑根因）：username 带 uniqueIndex
	// （model/models_identity.go:7），共享 fixture 的 owner 已是空 username 行
	// （service_test.go:43），第二用户必须给唯一非空值；形态照包内第二用户先例
	// （handler/canvas_history_test.go:34-35 的 Username=ID、shortplay_assets_routes_test.go:42-43
	// 的 example.invalid 邮箱）。owner 行不动（共享 fixture 不在本文件范围，单空值不触约束）。
	if err := db.Create(&model.User{ID: "tenant-b", Username: "tenant-b", Email: "tenant-b@example.invalid", Role: model.UserRoleUser, Status: model.UserStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	tenantB := identity.Principal{ID: "tenant-b", OwnerID: "tenant-b", Role: "owner", Scopes: identity.OwnerScopes()}
	if _, err := svc.ReadCanvasEventPage(ctx, tenantB, snap.CanvasID, CanvasEventQuery{Limit: 50}); err == nil {
		t.Fatal("seeded second user read the first user's canvas")
	} else {
		gate6Failure(t, err, "entity_deleted", "画布不存在")
	}
	created, err := svc.Create(ctx, tenantB, CreateCanvasRequest{OperationID: "gate6-create-b", ClientID: "client", Title: "tenant-b 画布"})
	if err != nil {
		t.Fatal(err)
	}
	mine := gate6Page(t, svc, tenantB, created.CanvasID, CanvasEventQuery{Limit: 50})
	if mine.CatchUpState != CanvasEventCatchUpContiguous || len(mine.Events) != 0 || mine.NextCursor != nil ||
		mine.CanvasID != created.CanvasID || mine.DocumentEpoch != created.DocumentEpoch || mine.Revision != 1 || mine.EventSeq != 0 {
		t.Fatalf("tenant-b own empty-canvas page = %+v, want zero-row contiguous page with the full watermark", mine)
	}
	cases := []struct {
		name             string
		principal        identity.Principal
		canvasID, reason string
	}{
		{"缺 canvas.read scope", identity.Principal{ID: "owner", OwnerID: "owner", Role: "owner", Scopes: []string{"canvas.write"}}, snap.CanvasID, "permission_denied"},
		{"非所有者主体", identity.Principal{ID: "other-actor", OwnerID: "owner", Role: "owner", Scopes: identity.OwnerScopes()}, snap.CanvasID, "permission_denied"},
		{"画布不存在", owner, "canvas-never-created", "entity_deleted"},
	}
	for _, tc := range cases {
		if _, err := svc.ReadCanvasEventPage(ctx, tc.principal, tc.canvasID, CanvasEventQuery{}); err == nil {
			t.Fatalf("%s was allowed to read events", tc.name)
		} else {
			assertReason(t, err, tc.reason)
		}
	}
	current, err := svc.ReadSnapshot(ctx, owner, snap.CanvasID)
	if err != nil {
		t.Fatal(err)
	}
	remove := edit(current, snap.CanvasID, "", "gate6-delete-canvas")
	remove.Operations = []Operation{{Type: "delete_canvas", ID: snap.CanvasID}}
	if _, err := svc.Execute(ctx, owner, remove); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReadCanvasEventPage(ctx, owner, snap.CanvasID, CanvasEventQuery{}); err == nil {
		t.Fatal("deleted canvas still served its event page")
	} else {
		gate6Failure(t, err, "entity_deleted", "画布已删除")
	}
}

// TestGate6_ProjectionChangesCoverActualWriteScope 门禁类：投影覆盖。增节点/改字段/删节点/
// 调顺序各一操作：公共事件 changes 与写核 Receipt.Changes DeepEqual（同源——events_public.go
// 直接取存储回执的 Changes，不重新 diff/shrink/covers，合同 §4-2），并按 Diff 真实产出钉显式
// 形态（planner.go:263-310：实体项按 after 文档迭代、删除项 Delete 标记、顺序变化产出
// NodeOrder 全序列、未变则 nil；update 落在节点整值上，planner.go:276-278；reorder 只动顺序，
// upstream_pure.go:404-410 + :2858-2876 全 ID 校验）。actorKind 为 "agent"（命令层写全部来自
// Agent 运行/任务，service.go:680-681 注释 + persist 置位 service.go:631；裁决 D1-12 二值语义）。
func TestGate6_ProjectionChangesCoverActualWriteScope(t *testing.T) {
	svc, _, _, snap := commandFixture(t)
	p := ownerContext().Principal
	epoch := snap.DocumentEpoch
	addReceipt := gate6Execute(t, svc, snap.CanvasID, "gate6-proj-add", Operation{Type: "add_node", ID: "c", NodeType: "text", X: num(2000), Y: num(0)})
	add := gate6SingleEvent(t, svc, p, snap.CanvasID, epoch, addReceipt.EventSeq-1)
	if add.EventSeq != 2 || add.OperationID != "gate6-proj-add" || add.Revision != addReceipt.Revision || add.ActorKind != ActorKindAgent || add.OccurredAt.IsZero() {
		t.Fatalf("add event projection = %+v (receipt %+v)", add, addReceipt)
	}
	if len(add.Changes.Entities) != 1 || add.Changes.Entities[0].Key != "node:c" || add.Changes.Entities[0].Delete ||
		text(add.Changes.Entities[0].Value["id"]) != "c" {
		t.Fatalf("add changes = %+v, want the single new node entity", add.Changes)
	}
	if !reflect.DeepEqual(add.Changes.NodeOrder, []string{"a", "b", "c"}) {
		t.Fatalf("add NodeOrder = %v, want [a b c]", add.Changes.NodeOrder)
	}
	if !reflect.DeepEqual(add.Changes, addReceipt.Changes) {
		t.Fatalf("add changes diverge from the write core receipt:\npublic=%+v\nreceipt=%+v", add.Changes, addReceipt.Changes)
	}

	updateReceipt := gate6Execute(t, svc, snap.CanvasID, "gate6-proj-update", Operation{Type: "update_node", ID: "a", Patch: map[string]any{"content": "投影覆盖正文"}})
	update := gate6SingleEvent(t, svc, p, snap.CanvasID, epoch, updateReceipt.EventSeq-1)
	if len(update.Changes.Entities) != 1 || update.Changes.Entities[0].Key != "node:a" || update.Changes.Entities[0].Delete || update.Changes.NodeOrder != nil {
		t.Fatalf("update changes = %+v, want the touched node entity only, order untouched", update.Changes)
	}
	metadata, _ := update.Changes.Entities[0].Value["metadata"].(map[string]any)
	if text(metadata["content"]) != "投影覆盖正文" {
		t.Fatalf("update entity value = %+v, want the patched content inside the node value", update.Changes.Entities[0].Value)
	}
	if !reflect.DeepEqual(update.Changes, updateReceipt.Changes) {
		t.Fatalf("update changes diverge from the write core receipt:\npublic=%+v\nreceipt=%+v", update.Changes, updateReceipt.Changes)
	}

	deleteReceipt := gate6Execute(t, svc, snap.CanvasID, "gate6-proj-delete", Operation{Type: "delete_node", ID: "b"})
	deleted := gate6SingleEvent(t, svc, p, snap.CanvasID, epoch, deleteReceipt.EventSeq-1)
	if len(deleted.Changes.Entities) != 1 || deleted.Changes.Entities[0].Key != "node:b" || !deleted.Changes.Entities[0].Delete ||
		deleted.Changes.Entities[0].Value != nil {
		t.Fatalf("delete changes = %+v, want a single tombstone entity entry", deleted.Changes)
	}
	if !reflect.DeepEqual(deleted.Changes.NodeOrder, []string{"a", "c"}) {
		t.Fatalf("delete NodeOrder = %v, want [a c]", deleted.Changes.NodeOrder)
	}
	if !reflect.DeepEqual(deleted.Changes, deleteReceipt.Changes) {
		t.Fatalf("delete changes diverge from the write core receipt:\npublic=%+v\nreceipt=%+v", deleted.Changes, deleteReceipt.Changes)
	}

	reorderReceipt := gate6Execute(t, svc, snap.CanvasID, "gate6-proj-reorder", Operation{Type: "reorder_nodes", ID: snap.CanvasID, NodeIDs: []string{"c", "a"}})
	reorder := gate6SingleEvent(t, svc, p, snap.CanvasID, epoch, reorderReceipt.EventSeq-1)
	if len(reorder.Changes.Entities) != 0 {
		t.Fatalf("reorder changes carry entity entries: %+v, want order-only (nodes are byte-identical)", reorder.Changes)
	}
	if !reflect.DeepEqual(reorder.Changes.NodeOrder, []string{"c", "a"}) {
		t.Fatalf("reorder NodeOrder = %v, want [c a]", reorder.Changes.NodeOrder)
	}
	if !reflect.DeepEqual(reorder.Changes, reorderReceipt.Changes) {
		t.Fatalf("reorder changes diverge from the write core receipt:\npublic=%+v\nreceipt=%+v", reorder.Changes, reorderReceipt.Changes)
	}
}

// TestGate6_TxnConcurrentWritersKeepSequenceMonotonic 门禁类：事务一致性补充（异事务两写）。
// 两个 Service 实例（同库）先后写同画布：持有旧快照的写者被 BaseRevision CAS 闭环拒绝
// （checkVersions service.go:408-411，先例 service_test.go:135-147）——不产生脏事件行、不留
// 回执；重读后再写成功。断言：事件行 1..3 连续无丢行且同 epoch、权威水位与画布 revision
// 单调一致、公共遍历完整发现全部行。同事务多变更的合并形态见 TestGate6_TxnMerge…；真并发
// 客户端/PG 行锁/Redis 故障丢最后通知等运行态场景归属隔离 VM 批次 2b（设计 §7）。
func TestGate6_TxnConcurrentWritersKeepSequenceMonotonic(t *testing.T) {
	svc, db, _, snap := commandFixture(t)
	ctx, p := context.Background(), ownerContext().Principal
	writerB := NewService(repository.New(db), ServiceOptions{})
	first := gate6Edit(t, svc, snap.CanvasID, "a", "写者甲稿", "gate6-writer-a")
	if _, err := writerB.Execute(ctx, p, edit(snap, "b", "写者乙早稿", "gate6-writer-b-stale")); err == nil {
		t.Fatal("a stale writer was acknowledged")
	} else {
		assertReason(t, err, "revision_conflict")
	}
	mid, err := writerB.ReadSnapshot(ctx, p, snap.CanvasID)
	if err != nil {
		t.Fatal(err)
	}
	second, err := writerB.Execute(ctx, p, edit(mid, "b", "写者乙稿", "gate6-writer-b"))
	if err != nil {
		t.Fatal(err)
	}
	if first.EventSeq >= second.EventSeq || first.Revision >= second.Revision {
		t.Fatalf("writer watermarks not monotonic: %+v / %+v", first, second)
	}
	var staleReceipts int64
	if err := db.Model(&model.CanvasCommandReceipt{}).Where("operation_id = ?", "gate6-writer-b-stale").Count(&staleReceipts).Error; err != nil {
		t.Fatal(err)
	}
	if staleReceipts != 0 {
		t.Fatalf("stale writer left %d receipts", staleReceipts)
	}
	rows := gate6EventRows(t, db, snap.CanvasID)
	if len(rows) != 3 || rows[1].OperationID != "gate6-writer-a" || rows[2].OperationID != "gate6-writer-b" {
		t.Fatalf("event rows = %+v, want fixture + both accepted writers in sequence", rows)
	}
	for i, row := range rows {
		if row.Sequence != int64(i+1) || row.Epoch != snap.DocumentEpoch {
			t.Fatalf("event row %d = %+v, want contiguous seq under the same epoch", i, row)
		}
	}
	repo := repository.New(db)
	epochRow, err := repo.CommandEpoch("owner", snap.CanvasID)
	if err != nil {
		t.Fatal(err)
	}
	canvasRow, err := repo.CanvasProjectForUser("owner", snap.CanvasID)
	if err != nil {
		t.Fatal(err)
	}
	if epochRow.EventSeq != 3 || canvasRow.Revision != 4 {
		t.Fatalf("authoritative watermarks = seq %d rev %d, want 3/4", epochRow.EventSeq, canvasRow.Revision)
	}
	if walked := gate6WalkSeqs(t, svc, p, snap.CanvasID); !reflect.DeepEqual(walked, []int64{1, 2, 3}) {
		t.Fatalf("walk after two writers = %v, want [1 2 3]", walked)
	}
}
