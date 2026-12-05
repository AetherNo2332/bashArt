package commands

// commands.Service.ReadEvents"改造前行为基线"特征测试（PR189 D1 / SA-9，仅新增测试，不改生产代码）。
//
// 纪律（设计文档 docs/design/canvas-command-events-public-read.md 裁决 D1-11 / 隔离 VM）：
// 本地只允许 gofmt / go build / go vet 静态检查，go test 一律在用户隔离测试 VM 执行；
// 本文件在本地不构成"测试通过"的证据。
//
// D1 显式不改动 ReadEvents 内部语义（设计文档 §1 非目标、§6 切片声明：公共读面走新增
// 文件/DTO，内部面保持）。因此本文件锁定的每一条在 D1 实施后都应原样成立；失败即意味着
// 内部读面被动过，须先裁决。
//
// 行号以基线树 HEAD 95d23e933 为准，并于 D1 合入树 HEAD 8151a5025 复核（ReadEvents/authorize
// 未变，service.go:43-61/709-732）；现状证据另见本地稿 gap-verification.md（SA-3 f 条）与
// d1-design-recon.md（SA-7 §1.1）——实施会话本地证据链稿（不入库，路径见施工台账）。
// fixture 复用同包 commandFixture/ownerContext（service_test.go:18-61、planner_test.go:18-20 的模式）。
//
// SA-9b 续派补充（同样只增不改生产代码）：新增"不存在/他人画布静默空""delete_canvas 后内部面
// 不查删除标记""restore 轮换点直接特征化"三项。其中 rotate/复活类轮换路径的批次 2 运行场景
// （跨进程一致性/缺口/分页/epoch/事务合并/越权六类）归属设计文档 §7 的隔离 VM 跨进程批次，
// 本文件只钉进程内存储/读面现状，不承担该批次义务。
//
// SA-9c 修正登记（首跑失败根因，全集/restore 两处同根——测试的事件数假设错误，非生产漂移）：
// commandFixture 的 Create+add 两步只产生 1 条命令事件。证据链：Service.Create
// （service.go:110-208）是独立路径——CreateCanvasCommandRow 建画布行、另行保存 epoch 行
// （:188-191，EventSeq 取零值）、persistCreateFieldSource/SaveCommandResources、最后写
// CanvasCreateReceipt（:205，另一张表）；全程没有任何 InsertCommandEvent 调用（基线树
// 95d23e933 同，git 历史核实非 D1 改动）。fixture 唯一事件来自 add 的 Execute：
// operationId="op"（planner_test.go:22 command() 助手，normalizedCommitOperationID 原样透传
// document_commit_plan.go:111-116），epoch 零起 + EventSeq++（document_commit.go:429-430）→
// seq=1、revision=2（隔离环境首跑中公共读面测试的事件 dump 与此吻合）。修正方式：全集测试
// 与 restore 测试在 fixture 后显式补发一条 update_node（沿用本包 edit() 助手既有风格，
// service_test.go:63-67；"edit 恰好产生 1 条事件"的既有佐证 service_test.go:105-109），
// 事件数假设与首行身份按真实行序钉住；断言目标（Receipt 全集字段存在性、旧行留存）不变。

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
)

// eventsReadBaselineFailure 断言错误是 commands 域的 *Error 且 reason/message 精确匹配。
func eventsReadBaselineFailure(t *testing.T, err error, reason, message string) {
	t.Helper()
	var failure *Error
	if !errors.As(err, &failure) {
		t.Fatalf("ReadEvents err = %v (%T), want *commands.Error", err, err)
	}
	if failure.Reason != reason || failure.Message != message {
		t.Fatalf("ReadEvents failure = {reason:%q message:%q}, want {reason:%q message:%q}", failure.Reason, failure.Message, reason, message)
	}
}

// TestBaseline_ReadEventsRejectsInvalidCursorsAndLimits 锁定参数边界：after<0、limit<1、
// limit>1000 一律 BadAuthRequest("事件游标或数量无效")，reason=invalid_operation
// （BadAuthRequest=invalid_operation，contracts.go:202-203），且事件切片为 nil。
// 来源：backend/internal/canvas/commands/service.go:710-712。
func TestBaseline_ReadEventsRejectsInvalidCursorsAndLimits(t *testing.T) {
	svc, _, _, snapshot := commandFixture(t)
	cases := []struct {
		name  string
		after int64
		limit int
	}{
		{"负游标", -1, 10},
		{"负游标且超限", -5, 5000},
		{"零限额", 0, 0},
		{"负限额", 0, -1},
		{"超上限", 0, 1001},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			events, err := svc.ReadEvents(context.Background(), ownerContext().Principal, snapshot.CanvasID, tc.after, tc.limit)
			if events != nil {
				t.Fatalf("invalid parameters returned %d receipts, want nil slice", len(events))
			}
			eventsReadBaselineFailure(t, err, "invalid_operation", "事件游标或数量无效")
		})
	}
}

// TestBaseline_ReadEventsAcceptsBoundaryCursorAndLimit 锁定边界合法值：after=0（序列起点）
// 与 limit=1000（上限）合法；游标等于最末事件 seq 时返回空页且无错误。
// 来源：service.go:710-712（1..1000 为闭区间）、repository/canvas_commands.go:128-131
// （sequence > after 的排他游标语义）。
func TestBaseline_ReadEventsAcceptsBoundaryCursorAndLimit(t *testing.T) {
	svc, _, _, snapshot := commandFixture(t)
	all, err := svc.ReadEvents(context.Background(), ownerContext().Principal, snapshot.CanvasID, 0, 1000)
	if err != nil {
		t.Fatalf("after=0/limit=1000 rejected: %v", err)
	}
	if len(all) == 0 {
		t.Fatal("fixture should have produced events (the add execution; Create writes no command event)")
	}
	tail, err := svc.ReadEvents(context.Background(), ownerContext().Principal, snapshot.CanvasID, all[len(all)-1].EventSeq, 1)
	if err != nil {
		t.Fatalf("after=last-seq/limit=1 rejected: %v", err)
	}
	if len(tail) != 0 {
		t.Fatalf("cursor beyond the newest event returned %d receipts, want empty page", len(tail))
	}
}

// TestBaseline_ReadEventsAuthorizeRejectsMissingScopeAndNonOwner 锁定默认鉴权链现状：
// 缺 canvas.read scope → permission_denied("没有画布权限")；非 owner（Principal.ID !=
// Principal.OwnerID 的默认分支拒绝）→ permission_denied("该画布未授权给当前操作者")。
// 两者都返回空结果（out 初始化为空切片）。
// 来源：service.go:43-61（scope 前置校验 :44-46、默认归属分支 :57-59）；
// identity.OwnerScopes() 含 canvas.read（identity/principal.go:12-23）。
func TestBaseline_ReadEventsAuthorizeRejectsMissingScopeAndNonOwner(t *testing.T) {
	svc, _, _, snapshot := commandFixture(t)
	missingScope := identity.Principal{ID: "owner", OwnerID: "owner", Role: "owner", Scopes: []string{"canvas.write"}}
	events, err := svc.ReadEvents(context.Background(), missingScope, snapshot.CanvasID, 0, 10)
	eventsReadBaselineFailure(t, err, "permission_denied", "没有画布权限")
	if len(events) != 0 {
		t.Fatalf("denied call returned %d receipts, want none", len(events))
	}
	nonOwner := identity.Principal{ID: "intruder", OwnerID: "owner", Role: "member", Scopes: identity.OwnerScopes()}
	events, err = svc.ReadEvents(context.Background(), nonOwner, snapshot.CanvasID, 0, 10)
	eventsReadBaselineFailure(t, err, "permission_denied", "该画布未授权给当前操作者")
	if len(events) != 0 {
		t.Fatalf("denied call returned %d receipts, want none", len(events))
	}
}

// TestBaseline_ReadEventsReturnsFullInternalReceiptSurface 锁定返回面现状：成功读取按行
// 反序列化并返回内部 Receipt 全集——protocolVersion=1、clientId/actorId 归属字段、
// inverse 与 entityVersions 均未被剥离（entityVersions 至少一条非空），事件按
// sequence 升序；首行固定为 fixture 的 add 事件（seq 1、revision 2、operationId "op"，
// Service.Create 不写命令事件——证据见文件头 SA-9c 修正登记），次行为测试内显式补发的
// update_node 事件（seq 2、revision 3）。这是"D1 内部面未变"的锚点：公共读面白名单
// 投影走新增 DTO（inverse/clientId/actorId/entityVersions/entityGenerations/
// protocolVersion 只在新公共面排除），ReadEvents 本体不得因此变化。
// 来源：service.go:709-732（逐行 Unmarshal 进 Receipt 并追加 :722-728）、contracts.go:33-48
// （内部字段全集，inverse/entityVersions 指针与无 omitempty 的 map 均随事件 JSON 落库）、
// document_commit.go:416-483（update 事件生产，每次 commit 恰 1 条）、
// service.go:110-208（Create 全程无事件写入）；
// 本地稿 d1-design-recon.md §1.1（Receipt 全集即泄露面清单）。
func TestBaseline_ReadEventsReturnsFullInternalReceiptSurface(t *testing.T) {
	svc, _, _, snapshot := commandFixture(t)
	// 首跑失败根因修正（"fixture should produce at least 2 events (create+add), got 1"）：
	// Create 不发命令事件（service.go:110-208），fixture 只留下 add 的 1 条事件；为凑足
	// "至少 2 行 + 逐行全集"的断言强度，这里显式补发一条 update_node（edit() 为包内既有
	// 助手 service_test.go:63-67，其事件行数的既有佐证 service_test.go:105-109）。
	if _, err := svc.Execute(context.Background(), ownerContext().Principal, edit(snapshot, "a", "全集特征化", "update-baseline")); err != nil {
		t.Fatal(err)
	}
	receipts, err := svc.ReadEvents(context.Background(), ownerContext().Principal, snapshot.CanvasID, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(receipts) < 2 {
		t.Fatalf("fixture add + explicit update should produce at least 2 events, got %d", len(receipts))
	}
	// 首行钉住 fixture add 事件：Create 无事件 → seq 从首条命令起 1（epoch 零起
	// service.go:188 + document_commit.go:429-430），revision = 建画布 rev1 + 1。
	if receipts[0].EventSeq != 1 || receipts[0].Revision != 2 || receipts[0].OperationID != "op" {
		t.Fatalf("first receipt = seq %d rev %d op %q, want seq 1 rev 2 op \"op\" (fixture add; Create writes no command event)", receipts[0].EventSeq, receipts[0].Revision, receipts[0].OperationID)
	}
	// 次行钉住显式 update 事件：同一 epoch 不轮换，eventSeq/revision 各 +1（每 commit 恰 1 条，
	// document_commit.go:429-430/477-483）。
	if receipts[1].EventSeq != 2 || receipts[1].Revision != 3 || receipts[1].OperationID != "update-baseline" {
		t.Fatalf("second receipt = seq %d rev %d op %q, want seq 2 rev 3 op \"update-baseline\" (explicit update_node)", receipts[1].EventSeq, receipts[1].Revision, receipts[1].OperationID)
	}
	seenEntityVersions := false
	for i, receipt := range receipts {
		if receipt.Protocol != ProtocolVersion {
			t.Fatalf("receipt %d protocolVersion = %d, want %d (内部面保留)", i, receipt.Protocol, ProtocolVersion)
		}
		if receipt.CanvasID != snapshot.CanvasID || receipt.DocumentEpoch != snapshot.DocumentEpoch {
			t.Fatalf("receipt %d identity = %q/%q, want %q/%q", i, receipt.CanvasID, receipt.DocumentEpoch, snapshot.CanvasID, snapshot.DocumentEpoch)
		}
		if receipt.OperationID == "" || receipt.ClientID != "client" || receipt.ActorID != "owner" {
			t.Fatalf("receipt %d attribution fields = op %q clientId %q actorId %q, want internal fields intact", i, receipt.OperationID, receipt.ClientID, receipt.ActorID)
		}
		if receipt.Revision < 1 || receipt.EventSeq < 1 {
			t.Fatalf("receipt %d revision/eventSeq = %d/%d, want positive watermarks", i, receipt.Revision, receipt.EventSeq)
		}
		if receipt.EntityVersions == nil {
			t.Fatalf("receipt %d entityVersions missing (内部面未剥离)", i)
		}
		if len(receipt.EntityVersions) > 0 {
			seenEntityVersions = true
		}
		if receipt.Inverse == nil {
			t.Fatalf("receipt %d inverse missing (内部面未剥离)", i)
		}
	}
	if !seenEntityVersions {
		t.Fatal("no receipt carries non-empty entityVersions")
	}
}

// TestBaseline_ReadEventsSequenceAscendingLimitPaginationEmptyTail 锁定排序与截断语义：
// 全量页按 sequence 严格升序；limit 硬截断且无总数/游标元数据（返回裸切片）；
// after 为排他游标——limit=1 逐页推进拼出的序列必须与全量页深度一致。
// 来源：service.go:709-732（无分页元数据）、repository/canvas_commands.go:128-131
// （ORDER BY sequence ASC + sequence > after + LIMIT）；本地稿 gap-verification.md f 条备注
// （跨 epoch 事件会被混排返回，D1 公共面才引入 epoch 标签——本断言不主张 epoch 过滤）。
func TestBaseline_ReadEventsSequenceAscendingLimitPaginationEmptyTail(t *testing.T) {
	svc, _, _, snapshot := commandFixture(t)
	all, err := svc.ReadEvents(context.Background(), ownerContext().Principal, snapshot.CanvasID, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) == 0 {
		t.Fatal("fixture should have produced events")
	}
	for i := 1; i < len(all); i++ {
		if all[i].EventSeq <= all[i-1].EventSeq {
			t.Fatalf("sequences not strictly ascending at %d: %v", i, []int64{all[i-1].EventSeq, all[i].EventSeq})
		}
	}
	var walked []Receipt
	cursor := int64(0)
	for {
		page, err := svc.ReadEvents(context.Background(), ownerContext().Principal, snapshot.CanvasID, cursor, 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		if len(page) != 1 {
			t.Fatalf("limit=1 returned %d receipts, want hard truncation to 1", len(page))
		}
		walked = append(walked, page[0])
		cursor = page[0].EventSeq
		if len(walked) > len(all) {
			t.Fatal("pagination did not converge")
		}
	}
	if !reflect.DeepEqual(walked, all) {
		t.Fatalf("limit=1 walk diverges from the full page:\nwalked=%+v\nall=%+v", walked, all)
	}
}

// TestBaseline_ReadEventsMissingOrForeignCanvasStaysSilentlyEmpty 锁定内部面对
// "画布不存在/画布不属于该 owner"的现状行为：ReadEvents 不走 loadCommandState（不查画布行
// 存在性、不查删除标记），authorize 通过后 CommandEvents 按 (owner_id, canvas_id) 过滤——
// 不存在的画布与他人账号的画布一律"空页 + nil error"，不产生 entity_deleted，也不跨账号
// 泄露任何事件。顺带钉住 Principal.ClientID 不参与 ReadEvents 现状鉴权的轻量事实
// （validateClient 只被 Execute/GetReceipt/RestoreVersion 等写入/回执面调用）。
// 来源：service.go:714-718（直查无状态加载）、service.go:43-61（authorize 不校验画布行）、
// repository/canvas_commands.go:128-131（owner_id 过滤）；entity_deleted("画布不存在")当前
// 只产生于写面/快照链 field_persist.go:15-17。
// 注：D1 公共读面对"不存在/已删除"的 entity_deleted 映射（events_public.go:137-146）属新增面
// 行为，由 events_public_test.go 覆盖；本文件只钉内部面 ReadEvents 现状。非 owner/缺 scope
// principal 的拒绝现状见 TestBaseline_ReadEventsAuthorizeRejectsMissingScopeAndNonOwner。
func TestBaseline_ReadEventsMissingOrForeignCanvasStaysSilentlyEmpty(t *testing.T) {
	svc, db, _, snapshot := commandFixture(t)
	ctx := context.Background()
	p := ownerContext().Principal
	events, err := svc.ReadEvents(ctx, p, "canvas-never-created", 0, 100)
	if err != nil {
		t.Fatalf("ReadEvents on a missing canvas returned err = %v, current internal surface stays silently empty", err)
	}
	if events == nil || len(events) != 0 {
		t.Fatalf("missing-canvas events = %+v (nil=%t), want empty non-nil page", events, events == nil)
	}
	if err := db.Create(&model.CanvasProject{ID: "foreign-canvas", UserID: "tenant-b", Title: "他人画布", Revision: 1}).Error; err != nil {
		t.Fatal(err)
	}
	events, err = svc.ReadEvents(ctx, p, "foreign-canvas", 0, 100)
	if err != nil || len(events) != 0 {
		t.Fatalf("foreign-owner canvas: err = %v events = %+v, want silent empty (owner_id 过滤隔离，无泄露)", err, events)
	}
	withClient := p
	withClient.ClientID = "some-other-client"
	events, err = svc.ReadEvents(ctx, withClient, snapshot.CanvasID, 0, 1000)
	if err != nil {
		t.Fatalf("ReadEvents with an unrelated Principal.ClientID returned err = %v, ClientID does not participate currently", err)
	}
	if len(events) == 0 {
		t.Fatal("ReadEvents with a foreign Principal.ClientID unexpectedly returned an empty page")
	}
}

// TestBaseline_ReadEventsAfterDeleteCanvasKeepsServingEvents 锁定命令层 delete_canvas 之后
// 内部面的现状分工：ReadSnapshot 被拒 entity_deleted("画布已删除")（loadCommandState 查
// epoch.Deleted），而 ReadEvents 不查删除标记，照常返回全部留存事件行且无错误。
// 来源：service.go:709-732（无状态加载）、field_persist.go:23-24（删除标记拒绝）；命令形态
// 沿用 service_test.go:254-263 既有先例。
// 注：D1 公共读面 deleted→entity_deleted("画布已删除")→404/reset 的映射属新增面
// （events_public.go:144-145，由 events_public_test.go 覆盖）；内部面现状保持不变。
// 仓储层 DeleteCanvasProject 路径的"删画布零清理"由 repository 基线特征测试另行锁定。
func TestBaseline_ReadEventsAfterDeleteCanvasKeepsServingEvents(t *testing.T) {
	svc, _, _, snapshot := commandFixture(t)
	ctx := context.Background()
	p := ownerContext().Principal
	current, err := svc.ReadSnapshot(ctx, p, snapshot.CanvasID)
	if err != nil {
		t.Fatal(err)
	}
	remove := edit(current, snapshot.CanvasID, "", "delete-baseline")
	remove.Operations = []Operation{{Type: "delete_canvas", ID: snapshot.CanvasID}}
	if _, err := svc.Execute(ctx, p, remove); err != nil {
		t.Fatal(err)
	}
	_, err = svc.ReadSnapshot(ctx, p, snapshot.CanvasID)
	eventsReadBaselineFailure(t, err, "entity_deleted", "画布已删除")
	events, err := svc.ReadEvents(ctx, p, snapshot.CanvasID, 0, 1000)
	if err != nil {
		t.Fatalf("ReadEvents on a command-deleted canvas returned err = %v, current internal surface does not check the delete flag", err)
	}
	if len(events) < 2 {
		t.Fatalf("ReadEvents after delete_canvas returned %d receipts, want the retained rows (fixture add + delete_canvas; Create writes no command event)", len(events))
	}
}

// TestBaseline_RestoreVersionRotatesEpochKeepingEventSequenceMonotonic 钉住 restore 轮换点
// （history.go:362）的进程内可观察现状：restore 时 epoch id 轮换（新世代 ≠ 旧世代）、
// eventSeq 跨代恒增不归零（document_commit.go:430，单次 restore 恰好 +1）、restore 事件行
// 被回填内嵌 reset 快照（history.go:377-384：emitted.Reset + UpdateCommandReceiptEvent 按
// (canvas_id, sequence) 写回）、旧世代事件行原样留存且 epoch 标签不改写。
// 调用形态沿用 TestRestoreChangesEpoch（service_test.go:194-205：原 revision+document
// 直接恢复），差别仅在先按 SA-9c 修正补发一条 update_node 凑足旧代行（见内联说明）。
// 来源：history.go:298-306（epoch/expectedRevision 前置校验）、:362（轮换）、:376-384
// （reset 回填）、document_commit.go:424-431（fullReset 与 EventSeq++）。
// 旧世代续传的拒绝先例 document_epoch_mismatch（service.go:491-493、history.go:302-303）
// 既有测试已覆盖（service_test.go:200-204、no_op_test.go:237），此处不重复；跨进程的
// restore/undo 运行场景归属隔离 VM 批次 2（设计文档 §7）。
func TestBaseline_RestoreVersionRotatesEpochKeepingEventSequenceMonotonic(t *testing.T) {
	svc, db, _, snapshot := commandFixture(t)
	ctx := context.Background()
	p := ownerContext().Principal
	// 与全集测试同根因修正（文件头 SA-9c 登记）：fixture 只产生 1 条命令事件（Create 不发
	// 事件，service.go:110-208），"旧代行留存且标签不改写"的特征化需要至少 2 条旧代行——
	// 这里显式补发一条 update_node（edit() 既有风格），再重读快照作为 restore 基线
	// （与 fixture 自身 add 后重读同形态，service_test.go:56-59）。
	if _, err := svc.Execute(ctx, p, edit(snapshot, "a", "预置旧代第二行", "pre-restore-baseline")); err != nil {
		t.Fatal(err)
	}
	fresh, err := svc.ReadSnapshot(ctx, p, snapshot.CanvasID)
	if err != nil {
		t.Fatal(err)
	}
	snapshot = fresh
	var preEpoch model.CanvasDocumentEpoch
	if err := db.Where("canvas_id = ?", snapshot.CanvasID).First(&preEpoch).Error; err != nil {
		t.Fatal(err)
	}
	preRows := []model.CanvasCommandEvent{}
	if err := db.Where("canvas_id = ?", snapshot.CanvasID).Order("sequence ASC").Find(&preRows).Error; err != nil {
		t.Fatal(err)
	}
	if len(preRows) < 2 {
		t.Fatalf("fixture pre-restore events = %d, want fixture add + explicit update (Create writes no command event)", len(preRows))
	}
	restored, err := svc.RestoreVersion(ctx, p, snapshot.CanvasID, snapshot.DocumentEpoch, "client", "restore-baseline", snapshot.Revision, snapshot.Document)
	if err != nil {
		t.Fatal(err)
	}
	if restored.DocumentEpoch == snapshot.DocumentEpoch {
		t.Fatal("restore did not rotate the epoch id (history.go:362)")
	}
	if restored.EventSeq != preEpoch.EventSeq+1 {
		t.Fatalf("restored eventSeq = %d, want %d (monotonic continuation, never reset to zero)", restored.EventSeq, preEpoch.EventSeq+1)
	}
	var postEpoch model.CanvasDocumentEpoch
	if err := db.Where("canvas_id = ?", snapshot.CanvasID).First(&postEpoch).Error; err != nil {
		t.Fatal(err)
	}
	if postEpoch.Epoch != restored.DocumentEpoch || postEpoch.EventSeq != restored.EventSeq || postEpoch.Deleted {
		t.Fatalf("epoch row after restore = %+v, want %q/%d/active", postEpoch, restored.DocumentEpoch, restored.EventSeq)
	}
	rows := []model.CanvasCommandEvent{}
	if err := db.Where("canvas_id = ?", snapshot.CanvasID).Order("sequence ASC").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(preRows)+1 {
		t.Fatalf("event rows after restore = %d, want %d (old rows retained, exactly one appended)", len(rows), len(preRows)+1)
	}
	for i, row := range rows {
		if row.Sequence != int64(i+1) {
			t.Fatalf("sequences not contiguous ascending across the rotation: %+v", rows)
		}
	}
	for i := range preRows {
		if rows[i].Epoch != preEpoch.Epoch || rows[i].EventJSON != preRows[i].EventJSON {
			t.Fatalf("pre-restore event %d was modified or relabeled", i)
		}
	}
	tail := rows[len(rows)-1]
	if tail.Epoch != restored.DocumentEpoch {
		t.Fatalf("restore event epoch label = %q, want %q", tail.Epoch, restored.DocumentEpoch)
	}
	var receipt Receipt
	if err := json.Unmarshal([]byte(tail.EventJSON), &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.Reset == nil {
		t.Fatal("restore event lacks the embedded reset snapshot backfilled per history.go:377-384")
	}
	if receipt.Reset.DocumentEpoch != restored.DocumentEpoch || receipt.Reset.EventSeq != restored.EventSeq {
		t.Fatalf("embedded reset watermarks = %q/%d, want %q/%d", receipt.Reset.DocumentEpoch, receipt.Reset.EventSeq, restored.DocumentEpoch, restored.EventSeq)
	}
}
