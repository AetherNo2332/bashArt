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
// 行号以基线树 HEAD 95d23e933 为准；现状证据另见本地稿 gap-verification.md（SA-3 f 条）与
// d1-design-recon.md（SA-7 §1.1）——实施会话本地证据链稿（不入库，路径见施工台账）。
// fixture 复用同包 commandFixture/ownerContext（service_test.go:18-61、planner_test.go:18-20 的模式）。

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"yingce/backend/internal/identity"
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
		t.Fatal("fixture create+add should have produced events")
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
// sequence 升序且首条为 create（seq 1）。这是"D1 内部面未变"的锚点：公共读面白名单
// 投影走新增 DTO（inverse/clientId/actorId/entityVersions/entityGenerations/
// protocolVersion 只在新公共面排除），ReadEvents 本体不得因此变化。
// 来源：service.go:709-732（逐行 Unmarshal 进 Receipt 并追加 :722-728）、contracts.go:33-48
// （内部字段全集）、document_commit.go:360-364/466-472（receipt 字段生产）；
// 本地稿 d1-design-recon.md §1.1（Receipt 全集即泄露面清单）。
func TestBaseline_ReadEventsReturnsFullInternalReceiptSurface(t *testing.T) {
	svc, _, _, snapshot := commandFixture(t)
	receipts, err := svc.ReadEvents(context.Background(), ownerContext().Principal, snapshot.CanvasID, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(receipts) < 2 {
		t.Fatalf("fixture should produce at least 2 events (create+add), got %d", len(receipts))
	}
	if receipts[0].EventSeq != 1 || receipts[0].OperationID != "create1" {
		t.Fatalf("first receipt = seq %d op %q, want seq 1 op create1 (升序首条为 create)", receipts[0].EventSeq, receipts[0].OperationID)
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
