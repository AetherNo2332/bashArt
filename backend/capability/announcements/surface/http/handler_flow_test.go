package http_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"bashart/backend/capability/announcements"
	"bashart/backend/capability/announcements/api"
	announcementsstore "bashart/backend/capability/announcements/store"
	announcementshttp "bashart/backend/capability/announcements/surface/http"
	"bashart/backend/foundation/audit"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
	"bashart/backend/migrations"
)

// flowAudit is a no-op audit sink: these tests only exercise the announcement
// and banner write CAS over the real SQLite store and HTTP surface.
type flowAudit struct{}

func (flowAudit) AppendTx(context.Context, tx.Tx, audit.Entry) error { return nil }

func newAnnouncementsSQLiteFlow(t *testing.T) *announcementshttp.Handler {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(context.Background(), db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	handle, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatalf("sqldb open: %v", err)
	}
	store, err := announcementsstore.New(announcementsstore.Deps{DB: handle})
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	nextID := 0
	now := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	module, err := announcements.New(announcements.Deps{
		Announcements: store,
		Banners:       store,
		Audit:         flowAudit{},
		Now:           func() time.Time { return now },
		NewID: func() (string, error) {
			nextID++
			return fmt.Sprintf("id-%d", nextID), nil
		},
	})
	if err != nil {
		t.Fatalf("module: %v", err)
	}
	handler, err := announcementshttp.New(announcementshttp.Deps{
		Announcements:      module,
		AnnouncementReader: module,
		Banners:            module,
		BannerReader:       module,
		UserID:             func(*http.Request) (string, bool) { return "user-1", true },
		AdminActor:         func(*http.Request) (string, error) { return "admin-1", nil },
	})
	if err != nil {
		t.Fatalf("handler: %v", err)
	}
	return handler
}

func serveAnnouncementsFlow(
	handler *announcementshttp.Handler,
	method, path, body string,
) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func decodeAnnouncementFlow[T any](t *testing.T, recorder *httptest.ResponseRecorder, wantStatus int) T {
	t.Helper()
	if recorder.Code != wantStatus {
		t.Fatalf("status = %d, want %d (body=%s)", recorder.Code, wantStatus, recorder.Body.String())
	}
	var out T
	if err := json.Unmarshal(recorder.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode response: %v (body=%s)", err, recorder.Body.String())
	}
	return out
}

func TestAnnouncementHTTPCompareAndSwapFlow(t *testing.T) {
	handler := newAnnouncementsSQLiteFlow(t)
	created := decodeAnnouncementFlow[api.Announcement](t, serveAnnouncementsFlow(handler,
		http.MethodPost, "/admin/announcements",
		`{"title":"初始公告","content":"内容","level":"info"}`), http.StatusCreated)
	if created.ID == "" || created.Revision != 1 {
		t.Fatalf("created = %+v", created)
	}
	annPath := "/admin/announcements/" + created.ID

	first := decodeAnnouncementFlow[api.Announcement](t, serveAnnouncementsFlow(handler,
		http.MethodPatch, annPath, `{"title":"第一次更新","expected_revision":1}`), http.StatusOK)
	if first.Title != "第一次更新" || first.Revision != 2 {
		t.Fatalf("first update = %+v", first)
	}

	stale := serveAnnouncementsFlow(handler, http.MethodPatch, annPath,
		`{"title":"旧版本覆盖","expected_revision":1}`)
	if stale.Code != http.StatusConflict {
		t.Fatalf("stale update status = %d, want 409 (body=%s)", stale.Code, stale.Body.String())
	}
	if !strings.Contains(stale.Body.String(), `"code":"announcements.conflict"`) {
		t.Fatalf("stale update body = %s", stale.Body.String())
	}
	page := decodeAnnouncementFlow[api.AdminAnnouncementPage](t, serveAnnouncementsFlow(handler,
		http.MethodGet, "/admin/announcements?page=1&page_size=20", ""), http.StatusOK)
	if len(page.Items) != 1 || page.Items[0].Title != "第一次更新" || page.Items[0].Revision != 2 {
		t.Fatalf("stale update overwrote winner: %+v", page.Items)
	}

	staleClose := serveAnnouncementsFlow(handler, http.MethodPost, annPath+"/close", `{"expected_revision":1}`)
	if staleClose.Code != http.StatusConflict {
		t.Fatalf("stale close status = %d, want 409 (body=%s)", staleClose.Code, staleClose.Body.String())
	}
	page = decodeAnnouncementFlow[api.AdminAnnouncementPage](t, serveAnnouncementsFlow(handler,
		http.MethodGet, "/admin/announcements?page=1&page_size=20", ""), http.StatusOK)
	if page.Items[0].Status != api.StatusActive || page.Items[0].Revision != 2 {
		t.Fatalf("stale close mutated row: %+v", page.Items[0])
	}

	closed := decodeAnnouncementFlow[api.Announcement](t, serveAnnouncementsFlow(handler,
		http.MethodPost, annPath+"/close", `{"expected_revision":2}`), http.StatusOK)
	if closed.Status != api.StatusClosed || closed.Revision != 3 {
		t.Fatalf("closed = %+v", closed)
	}
	again := decodeAnnouncementFlow[api.Announcement](t, serveAnnouncementsFlow(handler,
		http.MethodPost, annPath+"/close", `{"expected_revision":3}`), http.StatusOK)
	if again.Revision != 3 || again.Status != api.StatusClosed {
		t.Fatalf("idempotent close = %+v, want revision 3", again)
	}
	staleAfterClose := serveAnnouncementsFlow(handler, http.MethodPost, annPath+"/close", `{"expected_revision":2}`)
	if staleAfterClose.Code != http.StatusConflict {
		t.Fatalf("stale close after close status = %d, want 409", staleAfterClose.Code)
	}
}

func TestBannerHTTPCompareAndSwapFlow(t *testing.T) {
	handler := newAnnouncementsSQLiteFlow(t)
	created := decodeAnnouncementFlow[api.BannerAnnouncement](t, serveAnnouncementsFlow(handler,
		http.MethodPost, "/admin/banner-announcements",
		`{"title":"初始横幅","notice_type":"notice","status":"active","sort_order":1}`), http.StatusCreated)
	if created.ID == "" || created.Revision != 1 {
		t.Fatalf("created banner = %+v", created)
	}
	bannerPath := "/admin/banner-announcements/" + created.ID

	first := decodeAnnouncementFlow[api.BannerAnnouncement](t, serveAnnouncementsFlow(handler,
		http.MethodPut, bannerPath, `{"title":"第一次更新","expected_revision":1}`), http.StatusOK)
	if first.Title != "第一次更新" || first.Revision != 2 {
		t.Fatalf("first banner update = %+v", first)
	}

	stale := serveAnnouncementsFlow(handler, http.MethodPut, bannerPath,
		`{"title":"旧版本覆盖","expected_revision":1}`)
	if stale.Code != http.StatusConflict {
		t.Fatalf("stale banner update status = %d, want 409 (body=%s)", stale.Code, stale.Body.String())
	}
	if !strings.Contains(stale.Body.String(), `"code":"announcements.conflict"`) {
		t.Fatalf("stale banner update body = %s", stale.Body.String())
	}
	page := decodeAnnouncementFlow[api.AdminBannerPage](t, serveAnnouncementsFlow(handler,
		http.MethodGet, "/admin/banner-announcements?page=1&page_size=20", ""), http.StatusOK)
	if len(page.Items) != 1 || page.Items[0].Title != "第一次更新" || page.Items[0].Revision != 2 {
		t.Fatalf("stale banner update overwrote winner: %+v", page.Items)
	}
}
