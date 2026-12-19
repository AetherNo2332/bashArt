package banner

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/announcements/api"
	"bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

type fakeSink struct{ entries []audit.Entry }

func (f *fakeSink) AppendTx(_ context.Context, _ tx.Tx, entry audit.Entry) error {
	f.entries = append(f.entries, entry)
	return nil
}

type fakeBannerStore struct {
	banners map[string]api.BannerAnnouncement
}

func newFakeBannerStore() *fakeBannerStore {
	return &fakeBannerStore{banners: map[string]api.BannerAnnouncement{}}
}

func (s *fakeBannerStore) CreateBanner(_ context.Context, banner api.BannerAnnouncement, then func(tx.Tx) error) (api.BannerAnnouncement, error) {
	s.banners[banner.ID] = banner
	if then != nil {
		if err := then(nil); err != nil {
			return api.BannerAnnouncement{}, err
		}
	}
	return banner, nil
}

func (s *fakeBannerStore) UpdateBanner(_ context.Context, banner api.BannerAnnouncement, then func(tx.Tx) error) (api.BannerAnnouncement, error) {
	s.banners[banner.ID] = banner
	if then != nil {
		if err := then(nil); err != nil {
			return api.BannerAnnouncement{}, err
		}
	}
	return banner, nil
}

func (s *fakeBannerStore) DeleteBanner(_ context.Context, id string, then func(tx.Tx) error) error {
	delete(s.banners, id)
	if then != nil {
		return then(nil)
	}
	return nil
}

func (s *fakeBannerStore) PageBanners(_ context.Context, _ api.AdminBannerQuery) ([]api.BannerAnnouncement, int64, error) {
	rows := make([]api.BannerAnnouncement, 0, len(s.banners))
	for _, banner := range s.banners {
		rows = append(rows, banner)
	}
	return rows, int64(len(rows)), nil
}

func (s *fakeBannerStore) ActiveBanners(_ context.Context, _ time.Time) ([]api.BannerAnnouncement, error) {
	rows := make([]api.BannerAnnouncement, 0)
	for _, banner := range s.banners {
		if banner.Status == api.BannerActive {
			rows = append(rows, banner)
		}
	}
	return rows, nil
}

func (s *fakeBannerStore) GetBanner(_ context.Context, id string) (api.BannerAnnouncement, bool, error) {
	banner, ok := s.banners[id]
	return banner, ok, nil
}

func newTestFacade(t *testing.T, store *fakeBannerStore) (*T, *fakeSink) {
	t.Helper()
	sink := &fakeSink{}
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	f, err := New(Deps{
		Store: store,
		Audit: sink,
		Now:   func() time.Time { return now },
		NewID: func() (string, error) { return "banner-id-1", nil },
	})
	if err != nil {
		t.Fatalf("new facade: %v", err)
	}
	return f, sink
}

func TestCreateBannerPersistsAndAudits(t *testing.T) {
	store := newFakeBannerStore()
	f, sink := newTestFacade(t, store)

	banner, err := f.Create(context.Background(), "admin-1", api.CreateBannerInput{
		Title: "上新活动", NoticeType: api.NoticeUpdate, Status: api.BannerActive, SortOrder: 1,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if banner.ID != "banner-id-1" || banner.NoticeType != api.NoticeUpdate {
		t.Fatalf("banner = %+v", banner)
	}
	if len(sink.entries) != 1 || sink.entries[0].Action != "banner.create" {
		t.Fatalf("audit entries = %+v", sink.entries)
	}
}

func TestCreateBannerRejectsInvalidLink(t *testing.T) {
	f, _ := newTestFacade(t, newFakeBannerStore())
	_, err := f.Create(context.Background(), "admin-1", api.CreateBannerInput{
		Title: "横幅", Link: "ftp://example.com",
	})
	if !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("err = %v; want ErrInvalidRequest", err)
	}
}

func TestUpdateBannerMergesFields(t *testing.T) {
	store := newFakeBannerStore()
	f, _ := newTestFacade(t, store)
	created, _ := f.Create(context.Background(), "admin-1", api.CreateBannerInput{Title: "旧标题"})

	updated, err := f.Update(context.Background(), "admin-1", created.ID, api.UpdateBannerInput{
		Title: strPtr("新标题"),
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Title != "新标题" {
		t.Fatalf("updated = %+v", updated)
	}
}

func TestDeleteBannerRemovesRow(t *testing.T) {
	store := newFakeBannerStore()
	f, _ := newTestFacade(t, store)
	created, _ := f.Create(context.Background(), "admin-1", api.CreateBannerInput{Title: "横幅"})

	if err := f.Delete(context.Background(), "admin-1", created.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, ok := store.banners[created.ID]; ok {
		t.Fatalf("banner still present: %+v", store.banners)
	}
}

func TestUnknownBannerReturnsNotFound(t *testing.T) {
	f, _ := newTestFacade(t, newFakeBannerStore())
	_, err := f.Update(context.Background(), "admin-1", "missing", api.UpdateBannerInput{})
	if !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("err = %v; want ErrNotFound", err)
	}
}

func strPtr(v string) *string { return &v }
