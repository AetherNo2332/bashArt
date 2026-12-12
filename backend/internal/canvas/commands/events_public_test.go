package commands

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// 公共读面测试（PR189 D1）：断言只走 ReadCanvasEventPage 公共出口，
// 内部 Receipt/Snapshot 字段不得出现在公共 JSON（设计 §3.4 排除清单）。

func TestCanvasEventsPublicReadQueryBounds(t *testing.T) {
	svc, _, _, snapshot := commandFixture(t)
	ctx := context.Background()
	p := ownerContext().Principal
	for _, query := range []CanvasEventQuery{
		{After: -1, Limit: 10},
		{After: 0, Limit: -1},
		{After: 0, Limit: 201},
	} {
		if _, err := svc.ReadCanvasEventPage(ctx, p, snapshot.CanvasID, query); err == nil {
			t.Fatalf("query %+v was accepted", query)
		} else {
			assertReason(t, err, "invalid_argument")
		}
	}
	if _, err := svc.ReadCanvasEventPage(ctx, p, snapshot.CanvasID, CanvasEventQuery{After: 1}); err == nil {
		t.Fatal("continuation without epoch was accepted")
	} else {
		assertReason(t, err, "canvas_events_epoch_required")
	}
	// limit 未指定（0）按默认 200 处理：拿到全部既有事件。
	defaulted, err := svc.ReadCanvasEventPage(ctx, p, snapshot.CanvasID, CanvasEventQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if int(defaulted.EventSeq) != len(defaulted.Events) || defaulted.EventSeq != snapshot.EventSeq {
		t.Fatalf("default limit did not return the full sequence: %+v", defaulted)
	}
}

func TestCanvasEventsPublicReadContiguousPagination(t *testing.T) {
	svc, db, _, snapshot := commandFixture(t)
	ctx := context.Background()
	p := ownerContext().Principal
	repo := repository.New(db)
	mid, err := svc.ReadSnapshot(ctx, p, snapshot.CanvasID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Execute(ctx, p, edit(mid, "a", "public three", "pub-ev3")); err != nil {
		t.Fatal(err)
	}
	end, err := svc.ReadSnapshot(ctx, p, snapshot.CanvasID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Execute(ctx, p, edit(end, "a", "public four", "pub-ev4")); err != nil {
		t.Fatal(err)
	}

	first, err := svc.ReadCanvasEventPage(ctx, p, snapshot.CanvasID, CanvasEventQuery{After: 0, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if first.CatchUpState != CanvasEventCatchUpContiguous || len(first.Events) != 2 {
		t.Fatalf("first page = %+v", first)
	}
	if first.Events[0].EventSeq != 1 || first.Events[1].EventSeq != 2 {
		t.Fatalf("first page sequences = %+v", first.Events)
	}
	if first.NextCursor == nil || *first.NextCursor != "2" {
		t.Fatalf("nextCursor = %v, want \"2\"", first.NextCursor)
	}
	// fixture 语义：Create 不产生命令事件，commandFixture 完成后只有 1 条
	// 事件（seq=1，OperationID=op，见 service_test.go 的 Create+Execute）；
	// 上面 pub-ev3/pub-ev4 两条之后权威水位 eventSeq=3。
	if first.DocumentEpoch != snapshot.DocumentEpoch || first.EventSeq != 3 {
		t.Fatalf("watermark = %+v", first)
	}

	second, err := svc.ReadCanvasEventPage(ctx, p, snapshot.CanvasID, CanvasEventQuery{After: 2, Epoch: first.DocumentEpoch, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	// 第一页已含 seq1/seq2；第二页（after=2）只剩 seq3=pub-ev4 一条。
	if second.CatchUpState != CanvasEventCatchUpContiguous || len(second.Events) != 1 {
		t.Fatalf("second page = %+v", second)
	}
	if second.Events[0].OperationID != "pub-ev4" {
		t.Fatalf("second page operations = %+v", second.Events)
	}
	if second.NextCursor != nil {
		t.Fatalf("nextCursor = %v, want null at authoritative watermark", *second.NextCursor)
	}
	row, err := repo.CanvasProjectForUser("owner", snapshot.CanvasID)
	if err != nil {
		t.Fatal(err)
	}
	if second.Revision != row.Revision {
		t.Fatalf("authoritative revision = %d, want %d", second.Revision, row.Revision)
	}

	// after=1 携带正确 epoch 时不触发 epoch 规则错误；epoch 与权威世代不符即 epochMismatch。
	if _, err := svc.ReadCanvasEventPage(ctx, p, snapshot.CanvasID, CanvasEventQuery{After: 2}); err == nil {
		t.Fatal("continuation without epoch was accepted")
	} else {
		assertReason(t, err, "canvas_events_epoch_required")
	}
	mismatch, err := svc.ReadCanvasEventPage(ctx, p, snapshot.CanvasID, CanvasEventQuery{After: 2, Epoch: "not-the-epoch"})
	if err != nil {
		t.Fatal(err)
	}
	if mismatch.CatchUpState != CanvasEventCatchUpEpochMismatch || len(mismatch.Events) != 0 {
		t.Fatalf("mismatch page = %+v", mismatch)
	}
	if mismatch.Events == nil {
		t.Fatal("events must serialize as an empty array, not null")
	}
	if mismatch.NextCursor != nil || mismatch.Reset == nil {
		t.Fatalf("mismatch page must carry reset and null cursor: %+v", mismatch)
	}
	if mismatch.DocumentEpoch != first.DocumentEpoch || mismatch.EventSeq != 3 || mismatch.Revision != row.Revision {
		t.Fatalf("mismatch watermark = %+v", mismatch)
	}
	want, err := repo.CanvasDocumentJSON(row)
	if err != nil {
		t.Fatal(err)
	}
	if string(mismatch.Reset.Document) != string(want) {
		t.Fatalf("reset document differs from GET /canvas-projects/:id raw JSON:\n%s\n%s", mismatch.Reset.Document, want)
	}
	if mismatch.Reset.CanvasID != snapshot.CanvasID || mismatch.Reset.DocumentEpoch != first.DocumentEpoch || mismatch.Reset.EventSeq != 3 {
		t.Fatalf("reset reference = %+v", mismatch.Reset)
	}

	// 零行且已到权威水位：contiguous、nextCursor=null、响应仍含权威水位（零行≠完成由客户端核对）。
	atWatermark, err := svc.ReadCanvasEventPage(ctx, p, snapshot.CanvasID, CanvasEventQuery{After: 3, Epoch: first.DocumentEpoch})
	if err != nil {
		t.Fatal(err)
	}
	if atWatermark.CatchUpState != CanvasEventCatchUpContiguous || len(atWatermark.Events) != 0 || atWatermark.NextCursor != nil {
		t.Fatalf("at-watermark page = %+v", atWatermark)
	}
	if atWatermark.EventSeq != 3 {
		t.Fatalf("authoritative watermark missing: %+v", atWatermark)
	}
}

func TestCanvasEventsPublicReadStripsInternalFields(t *testing.T) {
	svc, db, _, snapshot := commandFixture(t)
	ctx := context.Background()
	p := ownerContext().Principal
	repo := repository.New(db)
	// legacy 投影路径会把内部字段写进 EventJSON（canvas_command_projection.go），
	// 并可能在换代/墓碑事件内嵌完整内部快照；公共投影必须逐字段剥离。
	legacy, err := json.Marshal(map[string]any{
		"protocolVersion":   1,
		"canvasId":          snapshot.CanvasID,
		"documentEpoch":     "legacy-label",
		"operationId":       "legacy:3:3",
		"clientId":          "legacy",
		"actorId":           "owner",
		"revision":          int64(9),
		"eventSeq":          int64(3),
		"changes":           map[string]any{"entities": []any{map[string]any{"key": "node:a", "value": map[string]any{"title": "legacy write"}}}, "fields": map[string]any{}},
		"entityVersions":    map[string]int64{"node:a": 9},
		"entityGenerations": map[string]int64{"node:a": 9},
		"expectedVersions":  map[string]int64{"node:a": 8},
		"inverse":           map[string]any{"entities": []any{map[string]any{"key": "node:a", "value": map[string]any{"title": "old"}}}},
		"reset": map[string]any{
			"protocolVersion":   1,
			"canvasId":          snapshot.CanvasID,
			"documentEpoch":     "legacy-label",
			"revision":          int64(9),
			"eventSeq":          int64(3),
			"document":          map[string]any{"nodes": []any{}, "connections": []any{}},
			"entityVersions":    map[string]int64{"node:a": 9},
			"entityGenerations": map[string]int64{"node:a": 9},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.InsertCommandEvent(&model.CanvasCommandEvent{CanvasID: snapshot.CanvasID, OwnerID: "owner", Sequence: 3, Epoch: "legacy-label", OperationID: "legacy:3:3", EventJSON: string(legacy), CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	epochRow, err := repo.CommandEpoch("owner", snapshot.CanvasID)
	if err != nil {
		t.Fatal(err)
	}
	epochRow.EventSeq = 3
	if err := repo.SaveCommandEpoch(epochRow); err != nil {
		t.Fatal(err)
	}

	page, err := svc.ReadCanvasEventPage(ctx, p, snapshot.CanvasID, CanvasEventQuery{Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	// fixture 只产生 1 条事件（seq=1，Create 不产生命令事件，见
	// service_test.go）；上面注入的 legacy 事件用 seq=3，seq=2 从未写入，
	// 故页内实为 2 条。读面按行序透传（CommandEvents），追赶判定只比较
	// 本页首行 sequence 与游标（events_public.go 的 canvasEventCatchUpState），
	// 中段空洞不影响 contiguous 分类。
	if len(page.Events) != 2 {
		t.Fatalf("expected two events, got %+v", page.Events)
	}
	body, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, excluded := range []string{"inverse", "clientId", "actorId", "entityVersions", "entityGenerations", "expectedVersions", "protocolVersion"} {
		if strings.Contains(text, excluded) {
			t.Fatalf("public JSON leaks %q: %s", excluded, text)
		}
	}
	last := page.Events[1]
	if last.EventSeq != 3 || last.DocumentEpoch != "legacy-label" || last.Revision != 9 || last.OperationID != "legacy:3:3" {
		t.Fatalf("legacy event projection = %+v", last)
	}
	if last.ActorKind != "" || last.OccurredAt.IsZero() {
		t.Fatalf("legacy event attribution/time = %+v", last)
	}
	if len(last.Changes.Entities) != 1 || last.Changes.Entities[0].Key != "node:a" {
		t.Fatalf("legacy changes projection = %+v", last.Changes)
	}
	if last.Reset == nil || last.Reset.CanvasID != snapshot.CanvasID || last.Reset.DocumentEpoch != "legacy-label" || last.Reset.Revision != 9 || last.Reset.EventSeq != 3 {
		t.Fatalf("embedded reset projection = %+v", last.Reset)
	}
	var document map[string]any
	if err := json.Unmarshal(last.Reset.Document, &document); err != nil {
		t.Fatal(err)
	}
	if len(document) != 2 {
		t.Fatalf("embedded reset document must keep only the raw document, got %s", last.Reset.Document)
	}
}

func TestCanvasEventsPublicReadRejectsForeignPrincipals(t *testing.T) {
	svc, _, _, snapshot := commandFixture(t)
	ctx := context.Background()
	stranger := identity.Principal{ID: "stranger", OwnerID: "stranger", Role: "owner", Scopes: identity.OwnerScopes()}
	withoutScope := identity.Principal{ID: "owner", OwnerID: "owner", Role: "owner"}
	differentID := identity.Principal{ID: "other", OwnerID: "owner", Role: "owner", Scopes: identity.OwnerScopes()}
	for name, principal := range map[string]identity.Principal{"stranger": stranger, "without scope": withoutScope, "different id": differentID} {
		if _, err := svc.ReadCanvasEventPage(ctx, principal, snapshot.CanvasID, CanvasEventQuery{}); err == nil {
			t.Fatalf("%s was allowed to read events", name)
		} else {
			assertReason(t, err, "permission_denied")
		}
	}
}
