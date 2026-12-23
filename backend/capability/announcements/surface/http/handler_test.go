package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/announcements/api"
)

// fakeAnnouncementsAdmin lets each test install only the write it exercises;
// the remaining contract methods are inert.
type fakeAnnouncementsAdmin struct {
	updateAnnouncement func(ctx context.Context, actor, id string, in api.UpdateAnnouncementInput) (api.Announcement, error)
	closeAnnouncement  func(ctx context.Context, actor, id string, expectedRevision int64) (api.Announcement, error)
	updateBanner       func(ctx context.Context, actor, id string, in api.UpdateBannerInput) (api.BannerAnnouncement, error)
}

func (f *fakeAnnouncementsAdmin) CreateAnnouncement(context.Context, string, api.CreateAnnouncementInput) (api.Announcement, error) {
	return api.Announcement{}, errors.New("unexpected CreateAnnouncement")
}

func (f *fakeAnnouncementsAdmin) UpdateAnnouncement(ctx context.Context, actor, id string, in api.UpdateAnnouncementInput) (api.Announcement, error) {
	if f.updateAnnouncement == nil {
		return api.Announcement{}, errors.New("unexpected UpdateAnnouncement")
	}
	return f.updateAnnouncement(ctx, actor, id, in)
}

func (f *fakeAnnouncementsAdmin) CloseAnnouncement(ctx context.Context, actor, id string, expectedRevision int64) (api.Announcement, error) {
	if f.closeAnnouncement == nil {
		return api.Announcement{}, errors.New("unexpected CloseAnnouncement")
	}
	return f.closeAnnouncement(ctx, actor, id, expectedRevision)
}

func (f *fakeAnnouncementsAdmin) PageAnnouncements(context.Context, api.AdminAnnouncementQuery) (api.AdminAnnouncementPage, error) {
	return api.AdminAnnouncementPage{}, nil
}

func (f *fakeAnnouncementsAdmin) Feed(context.Context, string) (api.AnnouncementFeed, error) {
	return api.AnnouncementFeed{}, nil
}

func (f *fakeAnnouncementsAdmin) MarkRead(context.Context, string, []string) error { return nil }

func (f *fakeAnnouncementsAdmin) CreateBanner(context.Context, string, api.CreateBannerInput) (api.BannerAnnouncement, error) {
	return api.BannerAnnouncement{}, errors.New("unexpected CreateBanner")
}

func (f *fakeAnnouncementsAdmin) UpdateBanner(ctx context.Context, actor, id string, in api.UpdateBannerInput) (api.BannerAnnouncement, error) {
	if f.updateBanner == nil {
		return api.BannerAnnouncement{}, errors.New("unexpected UpdateBanner")
	}
	return f.updateBanner(ctx, actor, id, in)
}

func (f *fakeAnnouncementsAdmin) DeleteBanner(context.Context, string, string) error { return nil }

func (f *fakeAnnouncementsAdmin) PageBanners(context.Context, api.AdminBannerQuery) (api.AdminBannerPage, error) {
	return api.AdminBannerPage{}, nil
}

func (f *fakeAnnouncementsAdmin) ActiveBanners(context.Context) ([]api.BannerAnnouncement, error) {
	return nil, nil
}

func newAnnouncementsTestHandler(t *testing.T, admin *fakeAnnouncementsAdmin) *Handler {
	t.Helper()
	handler, err := New(Deps{
		Announcements:      admin,
		AnnouncementReader: admin,
		Banners:            admin,
		BannerReader:       admin,
		UserID:             func(*http.Request) (string, bool) { return "user-1", true },
		AdminActor:         func(*http.Request) (string, error) { return "admin-1", nil },
	})
	if err != nil {
		t.Fatalf("new handler: %v", err)
	}
	return handler
}

func serveAnnouncementRequest(handler *Handler, method, path, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestAdminAnnouncementUpdateForwardsExpectedRevision(t *testing.T) {
	admin := &fakeAnnouncementsAdmin{
		updateAnnouncement: func(_ context.Context, actor, id string, in api.UpdateAnnouncementInput) (api.Announcement, error) {
			if actor != "admin-1" || id != "a1" {
				t.Fatalf("actor=%q id=%q", actor, id)
			}
			if in.ExpectedRevision != 3 {
				t.Fatalf("expected revision forwarded = %d, want 3", in.ExpectedRevision)
			}
			if in.Title == nil || *in.Title != "新标题" {
				t.Fatalf("title forwarded = %v", in.Title)
			}
			return api.Announcement{ID: id, Title: "新标题", Status: api.StatusActive, Revision: 4}, nil
		},
	}
	handler := newAnnouncementsTestHandler(t, admin)
	recorder := serveAnnouncementRequest(handler, http.MethodPatch, "/admin/announcements/a1",
		`{"title":"新标题","expected_revision":3}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	var updated api.Announcement
	if err := json.Unmarshal(recorder.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Revision != 4 {
		t.Fatalf("updated revision = %d, want 4", updated.Revision)
	}
}

func TestAdminAnnouncementCloseForwardsExpectedRevision(t *testing.T) {
	closedAt := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	admin := &fakeAnnouncementsAdmin{
		closeAnnouncement: func(_ context.Context, actor, id string, expectedRevision int64) (api.Announcement, error) {
			if actor != "admin-1" || id != "a1" || expectedRevision != 4 {
				t.Fatalf("close actor=%q id=%q expected=%d", actor, id, expectedRevision)
			}
			return api.Announcement{ID: id, Status: api.StatusClosed, Revision: 5, ClosedAt: &closedAt}, nil
		},
	}
	handler := newAnnouncementsTestHandler(t, admin)
	recorder := serveAnnouncementRequest(handler, http.MethodPost, "/admin/announcements/a1/close",
		`{"expected_revision":4}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	var closed api.Announcement
	if err := json.Unmarshal(recorder.Body.Bytes(), &closed); err != nil {
		t.Fatal(err)
	}
	if closed.Status != api.StatusClosed || closed.Revision != 5 {
		t.Fatalf("closed = %+v", closed)
	}
}

func TestAdminBannerUpdateForwardsExpectedRevision(t *testing.T) {
	admin := &fakeAnnouncementsAdmin{
		updateBanner: func(_ context.Context, actor, id string, in api.UpdateBannerInput) (api.BannerAnnouncement, error) {
			if actor != "admin-1" || id != "b1" {
				t.Fatalf("actor=%q id=%q", actor, id)
			}
			if in.ExpectedRevision != 2 {
				t.Fatalf("expected revision forwarded = %d, want 2", in.ExpectedRevision)
			}
			return api.BannerAnnouncement{ID: id, Title: "新横幅", Status: api.BannerActive, Revision: 3}, nil
		},
	}
	handler := newAnnouncementsTestHandler(t, admin)
	recorder := serveAnnouncementRequest(handler, http.MethodPut, "/admin/banner-announcements/b1",
		`{"title":"新横幅","expected_revision":2}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	var updated api.BannerAnnouncement
	if err := json.Unmarshal(recorder.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Revision != 3 {
		t.Fatalf("updated banner revision = %d, want 3", updated.Revision)
	}
}

func TestAnnouncementWritesRejectMissingOrInvalidExpectedRevision(t *testing.T) {
	admin := &fakeAnnouncementsAdmin{
		updateAnnouncement: func(context.Context, string, string, api.UpdateAnnouncementInput) (api.Announcement, error) {
			t.Fatal("UpdateAnnouncement reached with an invalid expected_revision")
			return api.Announcement{}, nil
		},
		closeAnnouncement: func(context.Context, string, string, int64) (api.Announcement, error) {
			t.Fatal("CloseAnnouncement reached with an invalid expected_revision")
			return api.Announcement{}, nil
		},
		updateBanner: func(context.Context, string, string, api.UpdateBannerInput) (api.BannerAnnouncement, error) {
			t.Fatal("UpdateBanner reached with an invalid expected_revision")
			return api.BannerAnnouncement{}, nil
		},
	}
	handler := newAnnouncementsTestHandler(t, admin)
	cases := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPatch, "/admin/announcements/a1", `{"title":"新标题"}`},
		{http.MethodPatch, "/admin/announcements/a1", `{"title":"新标题","expected_revision":0}`},
		{http.MethodPatch, "/admin/announcements/a1", `{"title":"新标题","expected_revision":-1}`},
		{http.MethodPost, "/admin/announcements/a1/close", `{}`},
		{http.MethodPost, "/admin/announcements/a1/close", `{"expected_revision":0}`},
		{http.MethodPut, "/admin/banner-announcements/b1", `{"title":"新横幅"}`},
		{http.MethodPut, "/admin/banner-announcements/b1", `{"title":"新横幅","expected_revision":-2}`},
	}
	for _, tc := range cases {
		recorder := serveAnnouncementRequest(handler, tc.method, tc.path, tc.body)
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("%s %s body=%s: status = %d, want 400", tc.method, tc.path, tc.body, recorder.Code)
		}
		if !strings.Contains(recorder.Body.String(), `"code":"announcements.revision"`) {
			t.Fatalf("%s %s body=%s: response = %s", tc.method, tc.path, tc.body, recorder.Body.String())
		}
	}
}

func TestAnnouncementWritesMapRevisionConflictTo409(t *testing.T) {
	admin := &fakeAnnouncementsAdmin{
		updateAnnouncement: func(context.Context, string, string, api.UpdateAnnouncementInput) (api.Announcement, error) {
			return api.Announcement{}, api.ErrRevisionConflict
		},
		closeAnnouncement: func(context.Context, string, string, int64) (api.Announcement, error) {
			return api.Announcement{}, api.ErrRevisionConflict
		},
		updateBanner: func(context.Context, string, string, api.UpdateBannerInput) (api.BannerAnnouncement, error) {
			return api.BannerAnnouncement{}, api.ErrRevisionConflict
		},
	}
	handler := newAnnouncementsTestHandler(t, admin)
	cases := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPatch, "/admin/announcements/a1", `{"title":"新标题","expected_revision":1}`},
		{http.MethodPost, "/admin/announcements/a1/close", `{"expected_revision":1}`},
		{http.MethodPut, "/admin/banner-announcements/b1", `{"title":"新横幅","expected_revision":1}`},
	}
	for _, tc := range cases {
		recorder := serveAnnouncementRequest(handler, tc.method, tc.path, tc.body)
		if recorder.Code != http.StatusConflict {
			t.Fatalf("%s %s: status = %d, want 409 (body=%s)", tc.method, tc.path, recorder.Code, recorder.Body.String())
		}
		body := recorder.Body.String()
		if !strings.Contains(body, `"code":"announcements.conflict"`) || !strings.Contains(body, "revision is stale") {
			t.Fatalf("%s %s: response = %s", tc.method, tc.path, body)
		}
	}
}

func TestAnnouncementWritesMapNotFoundTo404(t *testing.T) {
	admin := &fakeAnnouncementsAdmin{
		updateAnnouncement: func(context.Context, string, string, api.UpdateAnnouncementInput) (api.Announcement, error) {
			return api.Announcement{}, api.ErrNotFound
		},
		closeAnnouncement: func(context.Context, string, string, int64) (api.Announcement, error) {
			return api.Announcement{}, api.ErrNotFound
		},
		updateBanner: func(context.Context, string, string, api.UpdateBannerInput) (api.BannerAnnouncement, error) {
			return api.BannerAnnouncement{}, api.ErrNotFound
		},
	}
	handler := newAnnouncementsTestHandler(t, admin)
	cases := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPatch, "/admin/announcements/missing", `{"title":"新标题","expected_revision":1}`},
		{http.MethodPost, "/admin/announcements/missing/close", `{"expected_revision":1}`},
		{http.MethodPut, "/admin/banner-announcements/missing", `{"title":"新横幅","expected_revision":1}`},
	}
	for _, tc := range cases {
		recorder := serveAnnouncementRequest(handler, tc.method, tc.path, tc.body)
		if recorder.Code != http.StatusNotFound {
			t.Fatalf("%s %s: status = %d, want 404 (body=%s)", tc.method, tc.path, recorder.Code, recorder.Body.String())
		}
	}
}
