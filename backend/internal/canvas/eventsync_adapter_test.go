package canvas

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/eventsync"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type canvasEventSyncFixture struct {
	log  *CanvasEventSyncLog
	repo *repository.Repository
	db   *gorm.DB
}

func newCanvasEventSyncFixture(t *testing.T) canvasEventSyncFixture {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "eventsync-adapter.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	migrateCanvasServiceTestTables(t, db)
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	repo := repository.New(db)
	return canvasEventSyncFixture{log: NewCanvasEventSyncLog(repo), repo: repo, db: db}
}

func (f canvasEventSyncFixture) seedCanvas(t *testing.T, ownerID, canvasID, epoch string, headSeq int64) {
	t.Helper()
	now := time.Now().UTC()
	if err := f.db.Create(&model.CanvasProject{
		ID: canvasID, UserID: ownerID, Revision: 1, CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Create(&model.CanvasDocumentEpoch{
		CanvasID: canvasID, OwnerID: ownerID, Epoch: epoch, EventSeq: headSeq, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
}

func (f canvasEventSyncFixture) seedEvent(t *testing.T, ownerID, canvasID, epoch string, seq, revision int64, actorKind string) {
	t.Helper()
	receipt := commands.Receipt{
		CanvasWatermark: commands.NewCanvasWatermark(canvasID, epoch, revision, seq),
		OperationID:     fmt.Sprintf("op-%d", seq),
		ClientID:        "client-secret",
		ActorID:         "actor-secret",
		ActorKind:       actorKind,
		Changes:         commands.ChangeSet{Entities: []commands.EntityChange{}},
		EntityVersions:  map[string]int64{"node-1": 1},
		Inverse:         &commands.ChangeSet{Entities: []commands.EntityChange{}},
	}
	raw, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.Create(&model.CanvasCommandEvent{
		CanvasID: canvasID, Sequence: seq, OwnerID: ownerID, Epoch: epoch,
		OperationID: receipt.OperationID, EventJSON: string(raw), CreatedAt: time.Now().UTC(),
	}).Error; err != nil {
		t.Fatal(err)
	}
}

func TestCanvasEventSyncReadAfterMapsContinuousPage(t *testing.T) {
	f := newCanvasEventSyncFixture(t)
	f.seedCanvas(t, "owner", "canvas-1", "epoch-1", 3)
	f.seedEvent(t, "owner", "canvas-1", "epoch-1", 1, 10, "agent")
	f.seedEvent(t, "owner", "canvas-1", "epoch-1", 2, 11, "")
	f.seedEvent(t, "owner", "canvas-1", "epoch-1", 3, 12, "")

	page, err := f.log.ReadAfter(context.Background(), eventsync.ReadQuery{
		Key:   ScopeKeyForCanvas("owner", "canvas-1", "epoch-1"),
		Epoch: "epoch-1",
		Limit: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Events) != 3 {
		t.Fatalf("events len = %d, want 3", len(page.Events))
	}
	for i, event := range page.Events {
		wantSeq := int64(i + 1)
		if event.Seq != wantSeq || event.ID != fmt.Sprintf("op-%d", wantSeq) {
			t.Fatalf("event[%d] = %+v, want seq=%d", i, event, wantSeq)
		}
		if event.Type != canvasEventSyncType || event.Revision != wantSeq+9 {
			t.Fatalf("event[%d] type/revision = %q/%d", i, event.Type, event.Revision)
		}
		if event.Scope.User != "owner" || event.Scope.Domain != canvasEventSyncScope ||
			event.Scope.ID != "canvas-1" || event.Scope.Epoch != "epoch-1" {
			t.Fatalf("event[%d] scope = %+v", i, event.Scope)
		}
		// 公共白名单投影：写面字段不得穿透到门面 payload。
		raw := string(event.Payload)
		for _, forbidden := range []string{"clientId", "actorId", "inverse", "entityVersions", "protocolVersion"} {
			if strings.Contains(raw, forbidden) {
				t.Fatalf("payload leaked %q: %s", forbidden, raw)
			}
		}
		var projected commands.CanvasEvent
		if err := json.Unmarshal(event.Payload, &projected); err != nil {
			t.Fatal(err)
		}
		if projected.OperationID != event.ID || projected.EventSeq != event.Seq {
			t.Fatalf("payload watermark drift: %+v", projected)
		}
	}
	if page.Watermark.HeadSeq != 3 || page.Watermark.EarliestSeq != 1 ||
		page.Watermark.ClaimedSeq != 0 || page.Watermark.Revision != 1 ||
		page.Watermark.Epoch != "epoch-1" || page.Watermark.Gap {
		t.Fatalf("watermark = %+v", page.Watermark)
	}
	if page.CatchUp != eventsync.CatchUpContiguous || page.HasMore || page.NextCursor != "" {
		t.Fatalf("page = %+v", page)
	}
	if eventsync.HasGap("", page.Watermark) || !eventsync.CaughtUp("epoch-1", "3", page.Watermark) {
		t.Fatal("S1 gap/caught-up semantics disagree with mapped watermark")
	}
}

func TestCanvasEventSyncCursorContinuation(t *testing.T) {
	f := newCanvasEventSyncFixture(t)
	f.seedCanvas(t, "owner", "canvas-1", "epoch-1", 3)
	f.seedEvent(t, "owner", "canvas-1", "epoch-1", 1, 10, "")
	f.seedEvent(t, "owner", "canvas-1", "epoch-1", 2, 11, "")
	f.seedEvent(t, "owner", "canvas-1", "epoch-1", 3, 12, "")
	key := ScopeKeyForCanvas("owner", "canvas-1", "epoch-1")

	first, err := f.log.ReadAfter(context.Background(), eventsync.ReadQuery{Key: key, Epoch: "epoch-1", Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Events) != 2 || first.Events[0].Seq != 1 || first.Events[1].Seq != 2 {
		t.Fatalf("first page = %+v", first.Events)
	}
	if !first.HasMore || first.NextCursor != "2" {
		t.Fatalf("first page cursor = %q, hasMore=%v", first.NextCursor, first.HasMore)
	}

	second, err := f.log.ReadAfter(context.Background(), eventsync.ReadQuery{Key: key, After: first.NextCursor, Epoch: "epoch-1", Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Events) != 1 || second.Events[0].Seq != 3 {
		t.Fatalf("second page = %+v", second.Events)
	}
	if second.HasMore || second.NextCursor != "" || second.CatchUp != eventsync.CatchUpContiguous {
		t.Fatalf("second page tail = %+v", second)
	}
	if second.Watermark.ClaimedSeq != 2 || second.Watermark.EarliestSeq != 1 {
		t.Fatalf("second watermark = %+v", second.Watermark)
	}
}

func TestCanvasEventSyncGapNeverReturnsHalfPage(t *testing.T) {
	t.Run("hole between cursor and first row", func(t *testing.T) {
		f := newCanvasEventSyncFixture(t)
		f.seedCanvas(t, "owner", "canvas-1", "epoch-1", 5)
		f.seedEvent(t, "owner", "canvas-1", "epoch-1", 1, 10, "")
		f.seedEvent(t, "owner", "canvas-1", "epoch-1", 2, 11, "")
		f.seedEvent(t, "owner", "canvas-1", "epoch-1", 5, 12, "")

		page, err := f.log.ReadAfter(context.Background(), eventsync.ReadQuery{
			Key: ScopeKeyForCanvas("owner", "canvas-1", "epoch-1"), After: "2", Epoch: "epoch-1", Limit: 10,
		})
		if err != nil {
			t.Fatal(err)
		}
		if page.CatchUp != eventsync.CatchUpMissingOrStale || !page.Watermark.Gap {
			t.Fatalf("gap page = %+v", page)
		}
		if len(page.Events) != 0 || page.HasMore || page.NextCursor != "" {
			t.Fatalf("gap page returned half page: %+v", page)
		}
		if !eventsync.HasGap("2", page.Watermark) || eventsync.CaughtUp("epoch-1", "2", page.Watermark) {
			t.Fatal("S1 must report gap and refuse caught-up")
		}
	})

	t.Run("no rows but authority head advanced", func(t *testing.T) {
		f := newCanvasEventSyncFixture(t)
		f.seedCanvas(t, "owner", "canvas-1", "epoch-1", 3)
		f.seedEvent(t, "owner", "canvas-1", "epoch-1", 1, 10, "")
		f.seedEvent(t, "owner", "canvas-1", "epoch-1", 2, 11, "")

		page, err := f.log.ReadAfter(context.Background(), eventsync.ReadQuery{
			Key: ScopeKeyForCanvas("owner", "canvas-1", "epoch-1"), After: "2", Epoch: "epoch-1", Limit: 10,
		})
		if err != nil {
			t.Fatal(err)
		}
		if page.CatchUp != eventsync.CatchUpMissingOrStale || !page.Watermark.Gap || len(page.Events) != 0 {
			t.Fatalf("zero-row gap page = %+v", page)
		}
	})
}

func TestCanvasEventSyncEpochMismatch(t *testing.T) {
	f := newCanvasEventSyncFixture(t)
	f.seedCanvas(t, "owner", "canvas-1", "epoch-1", 2)
	f.seedEvent(t, "owner", "canvas-1", "epoch-1", 1, 10, "")
	f.seedEvent(t, "owner", "canvas-1", "epoch-1", 2, 11, "")

	page, err := f.log.ReadAfter(context.Background(), eventsync.ReadQuery{
		Key: ScopeKeyForCanvas("owner", "canvas-1", "stale"), Epoch: "stale", After: "2",
	})
	if err != nil {
		t.Fatal(err)
	}
	if page.CatchUp != eventsync.CatchUpEpochMismatch || len(page.Events) != 0 || page.NextCursor != "" {
		t.Fatalf("epoch mismatch page = %+v", page)
	}
	if page.Watermark.Epoch != "epoch-1" || page.Watermark.HeadSeq != 2 {
		t.Fatalf("epoch mismatch watermark = %+v", page.Watermark)
	}
}

func TestCanvasEventSyncHeadSnapshotAndScopeGuards(t *testing.T) {
	f := newCanvasEventSyncFixture(t)
	f.seedCanvas(t, "owner", "canvas-1", "epoch-1", 3)
	f.seedEvent(t, "owner", "canvas-1", "epoch-1", 1, 10, "")
	f.seedEvent(t, "owner", "canvas-1", "epoch-1", 2, 11, "")
	f.seedEvent(t, "owner", "canvas-1", "epoch-1", 3, 12, "")

	head, err := f.log.Head(context.Background(), ScopeKeyForCanvas("owner", "canvas-1", ""))
	if err != nil {
		t.Fatal(err)
	}
	if head.HeadSeq != 3 || head.EarliestSeq != 1 || head.Epoch != "epoch-1" || head.Gap {
		t.Fatalf("head = %+v", head)
	}
	// ClaimedSeq 只是消费端自称位点，Head 没有 cursor，必须恒为 0。
	if head.ClaimedSeq != 0 {
		t.Fatalf("head must not invent a claimed cursor: %+v", head)
	}

	if _, err := f.log.Snapshot(context.Background(), eventsync.SnapshotQuery{Key: ScopeKeyForCanvas("owner", "canvas-1", "")}); !errors.Is(err, ErrCanvasEventSnapshotUnsupported) {
		t.Fatalf("snapshot error = %v, want not-supported", err)
	}
	if _, err := f.log.ReadAfter(context.Background(), eventsync.ReadQuery{Key: eventsync.ScopeKey("garbage")}); !errors.Is(err, ErrCanvasEventScope) {
		t.Fatalf("invalid scope error = %v", err)
	}
	if _, err := f.log.ReadAfter(context.Background(), eventsync.ReadQuery{Key: ScopeKeyForCanvas("intruder", "canvas-1", "epoch-1")}); err == nil {
		t.Fatal("cross-owner scope must not read the canvas")
	}
}

// 四要素：canvasId 由 ScopeKey 承载，其余三要素必须取自权威行与世代行，
// 不得从事件行反推。Revision 与 GET 画布/公共读面同源（canvas_projects）。
func TestCanvasEventSyncWatermarkCarriesRevisionAndClaimedSeq(t *testing.T) {
	f := newCanvasEventSyncFixture(t)
	f.seedCanvas(t, "owner", "canvas-1", "epoch-1", 3)
	f.seedEvent(t, "owner", "canvas-1", "epoch-1", 1, 10, "")
	f.seedEvent(t, "owner", "canvas-1", "epoch-1", 2, 11, "")
	f.seedEvent(t, "owner", "canvas-1", "epoch-1", 3, 12, "")

	const canvasRevision int64 = 7
	if err := f.db.Model(&model.CanvasProject{}).Where("id = ?", "canvas-1").
		Update("revision", canvasRevision).Error; err != nil {
		t.Fatal(err)
	}

	head, err := f.log.Head(context.Background(), ScopeKeyForCanvas("owner", "canvas-1", ""))
	if err != nil {
		t.Fatal(err)
	}
	if head.Revision != canvasRevision || head.HeadSeq != 3 || head.Epoch != "epoch-1" {
		t.Fatalf("head four elements = %+v", head)
	}
	if head.ClaimedSeq != 0 {
		t.Fatalf("head must not claim a cursor: %+v", head)
	}

	page, err := f.log.ReadAfter(context.Background(), eventsync.ReadQuery{
		Key: ScopeKeyForCanvas("owner", "canvas-1", "epoch-1"), After: "2", Epoch: "epoch-1", Limit: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if page.Watermark.Revision != canvasRevision || page.Watermark.Epoch != "epoch-1" {
		t.Fatalf("page watermark must mirror the authoritative row: %+v", page.Watermark)
	}
	if page.Watermark.ClaimedSeq != 2 {
		t.Fatalf("ReadAfter must echo the requested cursor as claimed seq: %+v", page.Watermark)
	}
	// ClaimedSeq 不参与追平判定：请求游标 2 落后 head 3 时仍不得算追平。
	if eventsync.CaughtUp("epoch-1", eventsync.Cursor("2"), page.Watermark) {
		t.Fatal("claimed seq must not be treated as confirmed progress")
	}
}

func TestCanvasEventSyncDeletedCanvas(t *testing.T) {
	f := newCanvasEventSyncFixture(t)
	f.seedCanvas(t, "owner", "canvas-1", "epoch-1", 1)
	f.seedEvent(t, "owner", "canvas-1", "epoch-1", 1, 10, "")
	if err := f.db.Model(&model.CanvasDocumentEpoch{}).Where("canvas_id = ?", "canvas-1").Update("deleted", true).Error; err != nil {
		t.Fatal(err)
	}

	if _, err := f.log.ReadAfter(context.Background(), eventsync.ReadQuery{Key: ScopeKeyForCanvas("owner", "canvas-1", "")}); !errors.Is(err, ErrCanvasEventDeleted) {
		t.Fatalf("read deleted canvas error = %v", err)
	}
	if _, err := f.log.Head(context.Background(), ScopeKeyForCanvas("owner", "canvas-1", "")); !errors.Is(err, ErrCanvasEventDeleted) {
		t.Fatalf("head deleted canvas error = %v", err)
	}
}

// 世代硬规则：after>0 的续传必须能确定世代，与公共读面
// validateCanvasEventQuery 的 canvas_events_epoch_required 同源。
func TestCanvasEventSyncResumeRequiresEpoch(t *testing.T) {
	f := newCanvasEventSyncFixture(t)
	f.seedCanvas(t, "owner", "canvas-1", "epoch-1", 3)
	f.seedEvent(t, "owner", "canvas-1", "epoch-1", 1, 10, "")
	f.seedEvent(t, "owner", "canvas-1", "epoch-1", 2, 11, "")
	f.seedEvent(t, "owner", "canvas-1", "epoch-1", 3, 12, "")

	// q.Epoch 与 ScopeKey epoch 皆空：硬拒绝，不得退化为"不校验世代"。
	page, err := f.log.ReadAfter(context.Background(), eventsync.ReadQuery{
		Key: ScopeKeyForCanvas("owner", "canvas-1", ""), After: "2", Limit: 10,
	})
	if !errors.Is(err, ErrCanvasEventEpochRequired) {
		t.Fatalf("resume without epoch error = %v, want ErrCanvasEventEpochRequired", err)
	}
	if len(page.Events) != 0 || page.NextCursor != "" {
		t.Fatalf("rejected resume must not return a page: %+v", page)
	}

	// 世代由 ScopeKey 提供同样合法：规则是"必须能确定世代"，不是"必须写在 q.Epoch"。
	fromKey, err := f.log.ReadAfter(context.Background(), eventsync.ReadQuery{
		Key: ScopeKeyForCanvas("owner", "canvas-1", "epoch-1"), After: "2", Limit: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(fromKey.Events) != 1 || fromKey.Events[0].Seq != 3 || fromKey.CatchUp != eventsync.CatchUpContiguous {
		t.Fatalf("scope-carried epoch page = %+v", fromKey)
	}

	// after==0 的冷启动不要求世代，与公共读面一致。
	boot, err := f.log.ReadAfter(context.Background(), eventsync.ReadQuery{
		Key: ScopeKeyForCanvas("owner", "canvas-1", ""), Limit: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(boot.Events) != 3 || boot.CatchUp != eventsync.CatchUpContiguous {
		t.Fatalf("bootstrap page = %+v", boot)
	}
}
