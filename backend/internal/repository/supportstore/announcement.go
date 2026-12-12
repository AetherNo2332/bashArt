package supportstore

import (
	"time"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
)

func (s *Store) AdminAnnouncements(keyword string, status model.AnnouncementStatus, limit, offset int) ([]model.Announcement, int64, error) {
	v0, v1, err := s.Repository.AdminAnnouncements(keyword, status, limit, offset)
	return v0, v1, MapAnnouncementError(err)
}

func (s *Store) AnnouncementFeed(userID string) ([]model.Announcement, int64, error) {
	v0, v1, err := s.Repository.AnnouncementFeed(userID)
	return v0, v1, MapAnnouncementError(err)
}

func (s *Store) Announcement(id string) (*model.Announcement, error) {
	v0, err := s.Repository.Announcement(id)
	return v0, MapAnnouncementError(err)
}

func (s *Store) CreateAnnouncementWithImage(row *model.Announcement) error {
	return MapAnnouncementError(s.Repository.CreateAnnouncementWithImage(row))
}

func (s *Store) UpdateAnnouncementWithImage(row *model.Announcement, userID, newDraft string, old *model.Resource, job *model.ResourceDeletionJob) error {
	return MapAnnouncementError(s.Repository.UpdateAnnouncementWithImage(row, userID, newDraft, old, job))
}

func (s *Store) CloseAnnouncement(id string, at time.Time) (bool, error) {
	v0, err := s.Repository.CloseAnnouncement(id, at)
	return v0, MapAnnouncementError(err)
}

func (s *Store) MarkAnnouncementsRead(userID string, ids []string, at time.Time) error {
	return MapAnnouncementError(s.Repository.MarkAnnouncementsRead(userID, ids, at))
}

func (s *Store) ActiveBannerAnnouncements(at time.Time) ([]model.BannerAnnouncement, error) {
	v0, err := s.Repository.ActiveBannerAnnouncements(at)
	return v0, MapAnnouncementError(err)
}

func (s *Store) AdminBannerAnnouncements(keyword, status string, limit, offset int) ([]model.BannerAnnouncement, int64, error) {
	v0, v1, err := s.Repository.AdminBannerAnnouncements(keyword, status, limit, offset)
	return v0, v1, MapAnnouncementError(err)
}

func (s *Store) BannerAnnouncement(id string) (*model.BannerAnnouncement, error) {
	v0, err := s.Repository.BannerAnnouncement(id)
	return v0, MapAnnouncementError(err)
}

func (s *Store) CreateBannerAnnouncement(row *model.BannerAnnouncement) error {
	return MapAnnouncementError(s.Repository.CreateBannerAnnouncement(row))
}

func (s *Store) UpdateBannerAnnouncement(row *model.BannerAnnouncement) error {
	return MapAnnouncementError(s.Repository.UpdateBannerAnnouncement(row))
}

func (s *Store) DeleteBannerAnnouncement(id string) error {
	return MapAnnouncementError(s.Repository.DeleteBannerAnnouncement(id))
}

func (s *Store) CreateAnnouncementImageDraft(row *model.AnnouncementImageDraft) error {
	return MapAnnouncementError(s.Repository.CreateAnnouncementImageDraft(row))
}

func (s *Store) AnnouncementImageDraftForUser(userID, id string) (*model.AnnouncementImageDraft, error) {
	v0, err := s.Repository.AnnouncementImageDraftForUser(userID, id)
	return v0, MapAnnouncementError(err)
}

func (s *Store) DeleteAnnouncementImageDraft(userID, id string) error {
	return MapAnnouncementError(s.Repository.DeleteAnnouncementImageDraft(userID, id))
}

func (s *Store) StaleAnnouncementImageDrafts(before time.Time, limit int) ([]model.AnnouncementImageDraft, error) {
	v0, err := s.Repository.StaleAnnouncementImageDrafts(before, limit)
	return v0, MapAnnouncementError(err)
}

func (s *Store) DiscardAnnouncementImageDraft(userID string, row *model.Resource, job *model.ResourceDeletionJob) error {
	return MapAnnouncementError(s.Repository.DiscardAnnouncementImageDraft(userID, row, job))
}

func (s *Store) Resource(id string) (*model.Resource, error) {
	v0, err := s.Repository.Resource(id)
	return v0, MapAnnouncementError(err)
}

func (s *Store) ResourceForUser(userID, id string) (*model.Resource, error) {
	v0, err := s.Repository.ResourceForUser(userID, id)
	return v0, MapAnnouncementError(err)
}

func (s *Store) DeleteResource(userID, id string) error {
	return MapAnnouncementError(s.Repository.DeleteResource(userID, id))
}

func (s *Store) ResourceStorageReferenceCount(row *model.Resource, excluded []string) (int64, error) {
	v0, err := s.Repository.ResourceStorageReferenceCount(row, excluded)
	return v0, MapAnnouncementError(err)
}

func (s *Store) ResourceReferenceSnapshot(userID, canvasID string, ids []string) (assets.ReferenceSnapshot, error) {
	row, err := s.Repository.ResourceReferenceSnapshot(userID, canvasID, ids)
	if err != nil {
		return assets.ReferenceSnapshot{}, MapAnnouncementError(err)
	}
	result := assets.ReferenceSnapshot{Direct: make([]assets.DirectReference, 0, len(row.Direct)), Documents: make([]assets.DocumentReference, 0, len(row.Documents))}
	for _, ref := range row.Direct {
		result.Direct = append(result.Direct, assets.DirectReference{ResourceID: ref.ResourceID, Kind: ref.Kind, ID: ref.ID, Title: ref.Title})
	}
	for _, doc := range row.Documents {
		result.Documents = append(result.Documents, assets.DocumentReference{Kind: doc.Kind, ID: doc.ID, Title: doc.Title, TaskStatus: string(doc.TaskStatus), PrimaryJSON: doc.PrimaryJSON, SecondaryJSON: doc.SecondaryJSON})
	}
	return result, nil
}
