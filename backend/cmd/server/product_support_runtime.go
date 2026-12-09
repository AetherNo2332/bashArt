package main

import (
	"errors"
	"gorm.io/gorm"
	"mime/multipart"
	"time"
	"yingce/backend/internal/announcement"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/assets/resource"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/feedback"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/referral"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

type productSupportRuntime struct {
	Announcement *announcement.Service
	Feedback     *feedback.Service
	Referral     *referral.Service
}

func newProductSupportRuntime(repo *repository.Repository, svc *service.Service) productSupportRuntime {
	// An absent store stays absent at the domain boundary; no typed nil repository is embedded.
	if repo == nil || svc == nil {
		return productSupportRuntime{Announcement: announcement.New(nil, announcement.Deps{}), Feedback: feedback.New(nil, nil), Referral: referral.New(nil, nil)}
	}
	store := productSupportStore{repo: repo}
	return productSupportRuntime{
		Announcement: announcement.New(announcementSupportStore{productSupportStore: store}, newAnnouncementResourceDeps(svc)),
		Feedback:     feedback.New(feedbackSupportStore{productSupportStore: store}, feedbackUploadAdapter{svc: svc}),
		Referral:     referral.New(referralSupportStore{productSupportStore: store}, referralSettingAudit{audit: channeladmin.New(repo, channeladmin.Deps{})}),
	}
}

type productSupportStore struct{ repo *repository.Repository }
type announcementSupportStore struct{ productSupportStore }
type feedbackSupportStore struct{ productSupportStore }
type referralSupportStore struct{ productSupportStore }

var _ announcement.Store = announcementSupportStore{}
var _ feedback.Store = feedbackSupportStore{}
var _ referral.Store = referralSupportStore{}

func announcementStoreError(err error) error {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return mapProductStoreError(err, announcement.ErrNotFound)
	case errors.Is(err, repository.ErrAnnouncementImageDraftUnavailable):
		return mapProductStoreError(err, announcement.ErrImageDraftUnavailable)
	case errors.Is(err, repository.ErrAnnouncementImageReferenced):
		return mapProductStoreError(err, announcement.ErrImageReferenced)
	default:
		return err
	}
}
func referralStoreError(err error) error {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return mapProductStoreError(err, referral.ErrNotFound)
	case errors.Is(err, repository.ErrReferralCodeTaken):
		return mapProductStoreError(err, referral.ErrCodeTaken)
	default:
		return err
	}
}

type feedbackUploadAdapter struct{ svc *service.Service }

var _ feedback.Uploader = feedbackUploadAdapter{}

func (h feedbackUploadAdapter) UploadFeedbackResource(userID string, header *multipart.FileHeader, kind string) (*model.Resource, error) {
	if h.svc == nil {
		return nil, kernel.NewAppError(503, "反馈附件上传不可用")
	}
	return h.svc.UploadResource(userID, header, kind, 0, 0, 0)
}

type referralSettingAudit struct{ audit *channeladmin.Service }

var _ referral.SettingAuditor = referralSettingAudit{}

func (h referralSettingAudit) SettingUpdated(actor *model.User, setting referral.ReferralSetting) error {
	if h.audit == nil {
		return kernel.NewAppError(503, "推广设置审计不可用")
	}
	return h.audit.AppendAdminAudit(actor, "referral.setting.update", "setting", "referral", "更新推广中心设置", setting)
}

func (s announcementSupportStore) AdminAnnouncements(keyword string, status model.AnnouncementStatus, limit, offset int) ([]model.Announcement, int64, error) {
	v0, v1, err := s.repo.AdminAnnouncements(keyword, status, limit, offset)
	return v0, v1, announcementStoreError(err)
}

func (s announcementSupportStore) AnnouncementFeed(userID string) ([]model.Announcement, int64, error) {
	v0, v1, err := s.repo.AnnouncementFeed(userID)
	return v0, v1, announcementStoreError(err)
}

func (s announcementSupportStore) Announcement(id string) (*model.Announcement, error) {
	v0, err := s.repo.Announcement(id)
	return v0, announcementStoreError(err)
}

func (s announcementSupportStore) CreateAnnouncementWithImage(row *model.Announcement) error {
	return announcementStoreError(s.repo.CreateAnnouncementWithImage(row))
}

func (s announcementSupportStore) UpdateAnnouncementWithImage(row *model.Announcement, userID, newDraft string, old *model.Resource, job *model.ResourceDeletionJob) error {
	return announcementStoreError(s.repo.UpdateAnnouncementWithImage(row, userID, newDraft, old, job))
}

func (s announcementSupportStore) CloseAnnouncement(id string, at time.Time) (bool, error) {
	v0, err := s.repo.CloseAnnouncement(id, at)
	return v0, announcementStoreError(err)
}

func (s announcementSupportStore) MarkAnnouncementsRead(userID string, ids []string, at time.Time) error {
	return announcementStoreError(s.repo.MarkAnnouncementsRead(userID, ids, at))
}

func (s announcementSupportStore) ActiveBannerAnnouncements(at time.Time) ([]model.BannerAnnouncement, error) {
	v0, err := s.repo.ActiveBannerAnnouncements(at)
	return v0, announcementStoreError(err)
}

func (s announcementSupportStore) AdminBannerAnnouncements(keyword, status string, limit, offset int) ([]model.BannerAnnouncement, int64, error) {
	v0, v1, err := s.repo.AdminBannerAnnouncements(keyword, status, limit, offset)
	return v0, v1, announcementStoreError(err)
}

func (s announcementSupportStore) BannerAnnouncement(id string) (*model.BannerAnnouncement, error) {
	v0, err := s.repo.BannerAnnouncement(id)
	return v0, announcementStoreError(err)
}

func (s announcementSupportStore) CreateBannerAnnouncement(row *model.BannerAnnouncement) error {
	return announcementStoreError(s.repo.CreateBannerAnnouncement(row))
}

func (s announcementSupportStore) UpdateBannerAnnouncement(row *model.BannerAnnouncement) error {
	return announcementStoreError(s.repo.UpdateBannerAnnouncement(row))
}

func (s announcementSupportStore) DeleteBannerAnnouncement(id string) error {
	return announcementStoreError(s.repo.DeleteBannerAnnouncement(id))
}

func (s announcementSupportStore) CreateAnnouncementImageDraft(row *model.AnnouncementImageDraft) error {
	return announcementStoreError(s.repo.CreateAnnouncementImageDraft(row))
}

func (s announcementSupportStore) AnnouncementImageDraftForUser(userID, id string) (*model.AnnouncementImageDraft, error) {
	v0, err := s.repo.AnnouncementImageDraftForUser(userID, id)
	return v0, announcementStoreError(err)
}

func (s announcementSupportStore) DeleteAnnouncementImageDraft(userID, id string) error {
	return announcementStoreError(s.repo.DeleteAnnouncementImageDraft(userID, id))
}

func (s announcementSupportStore) StaleAnnouncementImageDrafts(before time.Time, limit int) ([]model.AnnouncementImageDraft, error) {
	v0, err := s.repo.StaleAnnouncementImageDrafts(before, limit)
	return v0, announcementStoreError(err)
}

func (s announcementSupportStore) DiscardAnnouncementImageDraft(userID string, row *model.Resource, job *model.ResourceDeletionJob) error {
	return announcementStoreError(s.repo.DiscardAnnouncementImageDraft(userID, row, job))
}

func (s announcementSupportStore) Resource(id string) (*model.Resource, error) {
	v0, err := s.repo.Resource(id)
	return v0, announcementStoreError(err)
}

func (s announcementSupportStore) ResourceForUser(userID, id string) (*model.Resource, error) {
	v0, err := s.repo.ResourceForUser(userID, id)
	return v0, announcementStoreError(err)
}

func (s announcementSupportStore) DeleteResource(userID, id string) error {
	return announcementStoreError(s.repo.DeleteResource(userID, id))
}

func (s announcementSupportStore) ResourceStorageReferenceCount(row *model.Resource, excluded []string) (int64, error) {
	v0, err := s.repo.ResourceStorageReferenceCount(row, excluded)
	return v0, announcementStoreError(err)
}

func (s feedbackSupportStore) CreateFeedback(row *model.UserFeedback) error {
	return s.repo.CreateFeedback(row)
}

func (s feedbackSupportStore) ListFeedbacksByUser(userID string) ([]model.UserFeedback, error) {
	return s.repo.ListFeedbacksByUser(userID)
}

func (s feedbackSupportStore) GetFeedback(id string) (*model.UserFeedback, error) {
	return s.repo.GetFeedback(id)
}

func (s feedbackSupportStore) UpdateFeedback(row *model.UserFeedback) error {
	return s.repo.UpdateFeedback(row)
}

func (s feedbackSupportStore) DeleteFeedback(id string) error {
	return s.repo.DeleteFeedback(id)
}

func (s referralSupportStore) SystemSetting(key string) (*model.SystemSetting, error) {
	v0, err := s.repo.SystemSetting(key)
	return v0, referralStoreError(err)
}

func (s referralSupportStore) SaveSystemSetting(row *model.SystemSetting) error {
	return referralStoreError(s.repo.SaveSystemSetting(row))
}

func (s referralSupportStore) User(id string) (*model.User, error) {
	v0, err := s.repo.User(id)
	return v0, referralStoreError(err)
}

func (s referralSupportStore) ReferralProfileByUser(id string) (*model.ReferralProfile, error) {
	v0, err := s.repo.ReferralProfileByUser(id)
	return v0, referralStoreError(err)
}

func (s referralSupportStore) ReferralProfileByCode(code string) (*model.ReferralProfile, error) {
	v0, err := s.repo.ReferralProfileByCode(code)
	return v0, referralStoreError(err)
}

func (s referralSupportStore) CreateReferralProfile(row *model.ReferralProfile) (*model.ReferralProfile, error) {
	v0, err := s.repo.CreateReferralProfile(row)
	return v0, referralStoreError(err)
}

func (s referralSupportStore) CreateReferralBinding(row *model.ReferralBinding) (bool, error) {
	v0, err := s.repo.CreateReferralBinding(row)
	return v0, referralStoreError(err)
}

func (s referralSupportStore) ReferralBindingByInvitee(id string) (*model.ReferralBinding, error) {
	v0, err := s.repo.ReferralBindingByInvitee(id)
	return v0, referralStoreError(err)
}

func (s referralSupportStore) GrantReferralCommission(row *model.ReferralCommission, note string) (bool, error) {
	v0, err := s.repo.GrantReferralCommission(row, note)
	return v0, referralStoreError(err)
}

func (s announcementSupportStore) ResourceReferenceSnapshot(userID, canvasID string, ids []string) (assets.ReferenceSnapshot, error) {
	row, err := s.repo.ResourceReferenceSnapshot(userID, canvasID, ids)
	if err != nil {
		return assets.ReferenceSnapshot{}, announcementStoreError(err)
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
func (s feedbackSupportStore) ListAllFeedbacks(filter feedback.FeedbackFilter) ([]model.UserFeedback, int64, error) {
	return s.repo.ListAllFeedbacks(repository.FeedbackFilter{Type: filter.Type, Status: filter.Status, Keyword: filter.Keyword, Archived: filter.Archived, Page: filter.Page, Limit: filter.Limit})
}
func (s referralSupportStore) ReferralStats(id string) (referral.Stats, error) {
	row, err := s.repo.ReferralStats(id)
	return referral.Stats{InviteeCount: row.InviteeCount, PaidInviteeCount: row.PaidInviteeCount, CommissionCount: row.CommissionCount, OrderAmountFen: row.OrderAmountFen, CommissionMicrocredits: row.CommissionMicrocredits}, referralStoreError(err)
}
func (s referralSupportStore) ReferralInvitees(id string, limit, offset int) ([]referral.InviteeRow, int64, error) {
	rows, total, err := s.repo.ReferralInvitees(id, limit, offset)
	if err != nil {
		return nil, 0, referralStoreError(err)
	}
	result := make([]referral.InviteeRow, 0, len(rows))
	for _, row := range rows {
		result = append(result, referral.InviteeRow{UserID: row.UserID, Username: row.Username, DisplayName: row.DisplayName, CreatedAt: row.CreatedAt})
	}
	return result, total, nil
}
func (s referralSupportStore) ReferralCommissions(id string, limit, offset int) ([]referral.CommissionRow, int64, error) {
	rows, total, err := s.repo.ReferralCommissions(id, limit, offset)
	if err != nil {
		return nil, 0, referralStoreError(err)
	}
	result := make([]referral.CommissionRow, 0, len(rows))
	for _, row := range rows {
		result = append(result, referral.CommissionRow{ReferralCommission: row.ReferralCommission, InviterUsername: row.InviterUsername, InviterDisplayName: row.InviterDisplayName, InviteeUsername: row.InviteeUsername, InviteeDisplayName: row.InviteeDisplayName})
	}
	return result, total, nil
}

// productStoreMappedError preserves the original text and complete cause chain,
// while exposing the domain sentinel through the standard multi-error traversal.
type productStoreMappedError struct {
	cause  error
	domain error
}

func (e productStoreMappedError) Error() string   { return e.cause.Error() }
func (e productStoreMappedError) Unwrap() []error { return []error{e.cause, e.domain} }
func mapProductStoreError(cause, domain error) error {
	return productStoreMappedError{cause: cause, domain: domain}
}

func newAnnouncementResourceDeps(svc *service.Service) announcement.Deps {
	return announcement.Deps{
		LockImages: func() (func(), error) {
			locker := svc.ResourceStorageLocker()
			if locker == nil {
				return nil, errors.New("resource lock is required")
			}
			locker.Lock()
			return locker.Unlock, nil
		},
		Upload: func(userID string, header *multipart.FileHeader, kind string) (*model.Resource, error) {
			return svc.UploadResource(userID, header, kind, 0, 0, 0)
		},
		DeleteObject: func(userID string, item *model.Resource) error {
			return svc.ResourceService.DeleteStoredResourceObject(userID, item)
		},
		DeletionJobs: func(item *model.Resource) []model.ResourceDeletionJob {
			if item == nil {
				return nil
			}
			return resource.DeletionJobs(item.UserID, []model.Resource{*item})
		},
		OpenRange: func(userID string, item *model.Resource, rangeHeader string) (*assets.ResourceStream, error) {
			return svc.ResourceService.OpenStoredResourceRange(userID, item, rangeHeader)
		},
		PrepareDelivery: func(userID string, item *model.Resource, options assets.AccessOptions, rangeHeader string) (*assets.ResourceDelivery, error) {
			return svc.ResourceService.PrepareStoredResourceDelivery(userID, item, options, rangeHeader)
		},
	}
}
